package main

import (
	"encoding/binary"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os/exec"
	"path"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf16"
)

// Held is a program and the fast memory it holds: graphics memory on a Windows
// PC, RAM on a Mac, where the two are one. Every layer that does not fit in
// that memory runs on the host's processor, the slowest place for it.
type Held struct {
	Name  string `json:"name"`
	MiB   int    `json:"mib"`
	Fixed bool   `json:"fixed,omitempty"` // Windows itself, which cannot be closed
}

const (
	heldProbe = "sphr held?"
	// Less than this is not worth closing a program for: a layer of the 16 GB
	// test model is about 240 MiB. Every program on a Mac holds some RAM, so
	// the bar is higher there.
	cardWorthMiB = 100
	macWorthMiB  = 300
	maxHeld      = 6
	maxHeldName  = 40
	maxHeldMiB   = 1 << 20
	// A worker reads its programs at most this often, however often it is asked.
	heldCacheFor = 10 * time.Second
)

// heldWait is how long the host waits for all workers together; tests shorten it.
var heldWait = 1500 * time.Millisecond

// What reads or touches the machine, as variables so tests can stand in for them.
var (
	gpuHeld         = readGPUHeld  // each program's graphics memory, and the card it is on
	gpuInUse        = readGPUInUse // graphics memory in use on one card
	macHeld         = readMacHeld
	macMemory       = localMemory
	runningPrograms = listPrograms
	askClose        = requestClose
	// The programs this process runs in, itself and its parents, read once;
	// nil if they cannot be read.
	runsIn = sync.OnceValue(readRunsIn)
)

// runsThis reports whether key names a program this process runs in, such as
// the editor whose terminal started it. Closing that would end the worker.
// Windows Terminal can host a shell without being its parent, so it may not
// be found this way.
func runsThis(key string) bool {
	return slices.ContainsFunc(runsIn(), func(name string) bool { return programKey(name) == key })
}

// procNode is a process as the chain of parents is read: its parent's id and
// its program's name.
type procNode struct {
	parent int
	name   string
}

// chainFrom names the program of pid and of each parent up from it. An id seen
// before ends it, and so does a parent's id that reused says now belongs to a
// process newer than the child: the parent is gone and its id was given again.
func chainFrom(pid int, procs map[int]procNode, reused func(parent, child int) bool) []string {
	var names []string
	for seen := map[int]bool{}; pid > 0 && !seen[pid]; {
		p, ok := procs[pid]
		if !ok {
			break
		}
		seen[pid] = true
		names = append(names, p.name)
		if reused != nil && reused(p.parent, pid) {
			break
		}
		pid = p.parent
	}
	return names
}

// parsePS reads `ps -axo pid=,ppid=,comm=`. A name may hold spaces, and a
// Mac gives the program's path, which is named as machineHeld names it.
func parsePS(out string) map[int]procNode {
	procs := map[int]procNode{}
	for _, line := range strings.Split(out, "\n") {
		pidField, rest, _ := strings.Cut(strings.TrimSpace(line), " ")
		ppidField, comm, _ := strings.Cut(strings.TrimSpace(rest), " ")
		pid, err1 := strconv.Atoi(pidField)
		ppid, err2 := strconv.Atoi(ppidField)
		comm = strings.TrimSpace(comm)
		if err1 != nil || err2 != nil || comm == "" {
			continue
		}
		name := macProgram(comm)
		if name == "" {
			name = path.Base(comm)
		}
		procs[pid] = procNode{ppid, name}
	}
	return procs
}

// windowsParts are programs that are Windows itself. What they hold is shown
// as one line, and spareheadroom never asks one of them to close.
var windowsParts = map[string]bool{
	"dwm": true, "explorer": true, "csrss": true, "winlogon": true, "services": true,
	"lsass": true, "svchost": true, "system": true, "smss": true, "wininit": true,
	"fontdrvhost": true, "sihost": true, "taskhostw": true, "conhost": true, "dllhost": true,
	"ctfmon": true, "logonui": true, "lockapp": true, "runtimebroker": true,
	"applicationframehost": true, "shellexperiencehost": true, "shellhost": true,
	"startmenuexperiencehost": true, "searchhost": true, "textinputhost": true,
	"system idle process": true, "registry": true, "memory compression": true,
}

// macParts are the same for a Mac.
var macParts = map[string]bool{
	"finder": true, "dock": true, "windowserver": true, "loginwindow": true,
	"systemuiserver": true, "controlcenter": true, "control center": true,
	"notificationcenter": true, "spotlight": true, "launchd": true, "kernel_task": true,
}

// programKey is a program's name as names are compared: without regard to
// capitals, and with or without .exe or .app.
func programKey(name string) string {
	key := strings.ToLower(strings.TrimSpace(name))
	key = strings.TrimSuffix(key, ".exe")
	return strings.TrimSuffix(key, ".app")
}

// ownProgram reports whether key is spareheadroom or one of llama.cpp's programs.
func ownProgram(key string) bool {
	return key == "sphr" || strings.HasPrefix(key, "sphr-") || strings.HasPrefix(key, "llama-") ||
		key == "ggml-rpc-server" || key == "rpc-server"
}

// cleanName makes a program's name safe to print: it may come from another
// machine, and a file can be named anything.
func cleanName(name string) string {
	name = printable(name)
	if r := []rune(name); len(r) > maxHeldName {
		name = string(r[:maxHeldName])
	}
	return strings.TrimSpace(name)
}

// printable drops every character that does not print, such as the codes
// that move a terminal's cursor.
func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, s)
}

// counter is one instance of a Windows performance counter and its value.
type counter struct {
	instance string
	value    int64
}

// pdhItemSize is the size of PDH_FMT_COUNTERVALUE_ITEM_W on 64-bit Windows: a
// pointer to the instance's name, a status, four bytes of padding, the value.
const pdhItemSize = 24

// pdhItems reads the array Windows fills in for a counter with many
// instances. The names sit in the same buffer after the items, each item
// pointing at its own; base is the address the buffer had when it was filled.
func pdhItems(buf []byte, base uint64, count int) []counter {
	var out []counter
	for i := 0; i < count && (i+1)*pdhItemSize <= len(buf); i++ {
		item := buf[i*pdhItemSize:]
		at := binary.LittleEndian.Uint64(item) - base
		// Status 0 and 1 are a good reading; anything else is an instance that went away.
		if at >= uint64(len(buf)) || binary.LittleEndian.Uint32(item[8:]) > 1 {
			continue
		}
		var name []uint16
		for b := buf[at:]; len(b) >= 2 && (b[0] != 0 || b[1] != 0); b = b[2:] {
			name = append(name, binary.LittleEndian.Uint16(b))
		}
		out = append(out, counter{string(utf16.Decode(name)), int64(binary.LittleEndian.Uint64(item[16:]))})
	}
	return out
}

// instancePID takes the process id out of the name Windows gives a process's
// graphics memory, such as pid_1234_luid_0x00000000_0x00001234_phys_0.
func instancePID(instance string) (int, bool) {
	rest, ok := strings.CutPrefix(instance, "pid_")
	digits, _, _ := strings.Cut(rest, "_")
	pid, err := strconv.Atoi(digits)
	return pid, ok && err == nil && pid > 0
}

// instanceAdapter names the graphics adapter an instance belongs to, such as
// luid_0x00000000_0x00001234, or "" if it names none.
func instanceAdapter(instance string) string {
	i := strings.Index(instance, "luid_")
	if i < 0 {
		return ""
	}
	adapter, _, _ := strings.Cut(instance[i:], "_phys")
	return adapter
}

// busiestAdapter is the adapter with the most dedicated memory in use. A PC
// with a processor's own graphics as well as a card has two, and the card is
// the one llama.cpp lends.
func busiestAdapter(counters []counter) string {
	total := map[string]int64{}
	for _, c := range counters {
		if a := instanceAdapter(c.instance); a != "" && c.value > 0 {
			total[a] += c.value
		}
	}
	best := ""
	for a, n := range total {
		if best == "" || n > total[best] || n == total[best] && a < best {
			best = a
		}
	}
	return best
}

// heldByProgram adds graphics memory up per program, on the busiest adapter
// only: a program is often several processes, and a process has one counter
// for each adapter. names is the program each process id runs. It returns the
// adapter it counted.
func heldByProgram(counters []counter, names map[int]string) ([]Held, string) {
	adapter := busiestAdapter(counters)
	total := map[string]int64{}
	for _, c := range counters {
		pid, ok := instancePID(c.instance)
		if name := names[pid]; ok && name != "" && c.value > 0 && instanceAdapter(c.instance) == adapter {
			total[trimExe(name)] += c.value
		}
	}
	held := make([]Held, 0, len(total))
	for name, bytes := range total {
		held = append(held, Held{Name: name, MiB: int(bytes >> 20)})
	}
	sortHeld(held)
	return held, adapter
}

// adapterInUse is the dedicated memory in use on one adapter, in MiB, from
// the adapters' own counters. With no adapter named it takes the busiest.
func adapterInUse(counters []counter, adapter string) (int, bool) {
	if adapter == "" {
		adapter = busiestAdapter(counters)
	}
	var bytes int64
	found := false
	for _, c := range counters {
		if adapter != "" && instanceAdapter(c.instance) == adapter {
			bytes += c.value
			found = true
		}
	}
	return int(bytes >> 20), found
}

func trimExe(name string) string {
	if n := len(name) - 4; n > 0 && strings.EqualFold(name[n:], ".exe") {
		return name[:n]
	}
	return name
}

// parseTasklist reads the output of `tasklist /FO CSV /NH`: the program each
// process runs, by process id.
func parseTasklist(out []byte) map[int]string {
	names := map[int]string{}
	rows := csv.NewReader(strings.NewReader(string(out)))
	rows.FieldsPerRecord = -1
	for {
		rec, err := rows.Read()
		if errors.Is(err, io.EOF) {
			return names
		}
		if err != nil || len(rec) < 2 {
			continue
		}
		if pid, err := strconv.Atoi(strings.TrimSpace(rec[1])); err == nil && rec[0] != "" {
			names[pid] = rec[0]
		}
	}
}

// psHeld adds the output of `ps -axo rss=,comm=` up per application.
func psHeld(out string) []Held {
	total := map[string]int{}
	for _, line := range strings.Split(out, "\n") {
		rss, comm, _ := strings.Cut(strings.TrimSpace(line), " ")
		kb, err := strconv.Atoi(rss)
		if name := macProgram(strings.TrimSpace(comm)); err == nil && name != "" {
			total[name] += kb
		}
	}
	held := make([]Held, 0, len(total))
	for name, kb := range total {
		held = append(held, Held{Name: name, MiB: kb >> 10})
	}
	sortHeld(held)
	return held
}

// macProgram names the application a process belongs to: an application's
// helpers run from inside its own folder. It returns "" for macOS itself.
func macProgram(comm string) string {
	for _, own := range []string{"/System/Library/", "/usr/libexec/", "/usr/sbin/", "/sbin/", "/Library/Apple/"} {
		if strings.HasPrefix(comm, own) {
			return ""
		}
	}
	if app, _, inside := strings.Cut(comm, ".app/"); inside {
		return path.Base(app)
	}
	return path.Base(comm)
}

func readMacHeld() ([]Held, bool) {
	out, err := exec.Command("ps", "-axo", "rss=,comm=").Output()
	if err != nil {
		return nil, false
	}
	return psHeld(string(out)), true
}

func sortHeld(held []Held) {
	slices.SortFunc(held, func(a, b Held) int {
		if a.MiB != b.MiB {
			return b.MiB - a.MiB
		}
		return strings.Compare(a.Name, b.Name)
	})
}

// shownHeld keeps what is worth a person's attention: the few programs
// holding the most, without spareheadroom's own and llama.cpp's, and with the parts
// of Windows as one entry.
func shownHeld(all []Held, mac bool) []Held {
	worth := cardWorthMiB
	if mac {
		worth = macWorthMiB
	}
	windows := Held{Name: "Windows", Fixed: true}
	var shown []Held
	for _, h := range all {
		key := programKey(h.Name)
		switch {
		case ownProgram(key):
		case !mac && windowsParts[key]:
			windows.MiB += h.MiB
		default:
			shown = append(shown, Held{Name: cleanName(h.Name), MiB: h.MiB})
		}
	}
	shown = append(shown, windows)
	shown = slices.DeleteFunc(shown, func(h Held) bool { return h.MiB < worth || h.Name == "" })
	sortHeld(shown)
	return shown[:min(len(shown), maxHeld)]
}

// machineHeld is every program on this machine with the fast memory it holds,
// and on a PC the graphics adapter that was read. ok is false where spareheadroom
// cannot tell: on Linux, and on a Windows without the counters.
func machineHeld(mac bool) (held []Held, adapter string, ok bool) {
	if mac {
		held, ok = macHeld()
		return held, "", ok
	}
	return gpuHeld()
}

// localHeld is what this machine reports, to its owner and to a host that asks.
func localHeld() ([]Held, bool) {
	mac := runtime.GOOS == "darwin"
	all, adapter, ok := machineHeld(mac)
	if !ok {
		return nil, false
	}
	shown := shownHeld(all, mac)
	if !mac {
		if inUse, ok := gpuInUse(adapter); ok {
			shown = capHeld(shown, inUse)
		}
	}
	return shown, true
}

// capHeld keeps every amount within what the card has in use. Memory that
// programs share is counted for each of them, and the parts of Windows
// together can count more than the card holds.
func capHeld(held []Held, inUseMiB int) []Held {
	out := slices.Clone(held)
	for i := range out {
		out[i].MiB = min(out[i].MiB, inUseMiB)
	}
	return out
}

// answerCache keeps a worker's answer for keep, so that being asked often
// costs it no more than one reading in that time. A failed reading is kept
// no longer than a good one.
type answerCache[T any] struct {
	mu   sync.Mutex
	read func() (T, bool)
	now  func() time.Time
	keep time.Duration
	at   time.Time
	val  T
	ok   bool
}

func (c *answerCache[T]) get() (T, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if t := c.now(); c.at.IsZero() || t.Before(c.at) || t.Sub(c.at) >= c.keep {
		c.val, c.ok = c.read()
		c.at = t
	}
	return c.val, c.ok
}

// answersHeld reports whether a worker tells the machine at from which
// programs hold its memory. That is a list of what its owner is running, so
// only a worker started with -allow tells, and only the machines it names.
func answersHeld(allowed []net.IP, from net.Addr) bool {
	return allowed != nil && permitted(allowed, from)
}

// readHeld reads what holds memory on this machine, or asks the worker at workerAddr.
func readHeld(workerAddr string) ([]Held, bool) {
	if workerAddr == "" {
		return localHeld()
	}
	host, _, err := net.SplitHostPort(workerAddr)
	if err != nil {
		return nil, false
	}
	return askHeld(net.JoinHostPort(host, strconv.Itoa(discoveryPort)), heldWait)
}

// askHeld asks the spareheadroom worker answering at addr what holds its memory. ok
// is false if nothing usable answers: an older worker, one without -allow for
// this machine, a firewall, or a machine that cannot tell.
func askHeld(addr string, wait time.Duration) ([]Held, bool) {
	conn, err := net.Dial("udp4", addr)
	if err != nil {
		return nil, false
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(wait))
	if _, err := conn.Write([]byte(heldProbe)); err != nil {
		return nil, false
	}
	buf := make([]byte, 2048)
	n, err := conn.Read(buf)
	if err != nil {
		return nil, false
	}
	return cleanHeld(buf[:n])
}

// cleanHeld reads a worker's answer. It came off the network and ends up on
// the terminal, so only a few entries are taken, their names are stripped of
// everything that does not print, and an amount no machine has is dropped.
func cleanHeld(data []byte) ([]Held, bool) {
	var got []Held
	if json.Unmarshal(data, &got) != nil {
		return nil, false
	}
	var held []Held
	for _, h := range got[:min(len(got), maxHeld)] {
		h.Name = cleanName(h.Name)
		if h.Name != "" && h.MiB > 0 && h.MiB <= maxHeldMiB {
			held = append(held, h)
		}
	}
	sortHeld(held)
	return held, true
}

// heldLines lists the programs holding memory on one machine. layerMiB is the
// size of one layer of the model being planned, or 0 to say nothing of
// layers; waiting is how many layers are on the host's processor for want of room.
func heldLines(where string, held []Held, mac bool, layerMiB float64, waiting int) []string {
	if len(held) == 0 {
		return nil
	}
	kind := "graphics memory"
	if mac {
		kind = "memory"
	}
	lines := []string{fmt.Sprintf("Programs holding %s on %s:", kind, where)}
	for _, h := range held {
		name, note := h.Name, ""
		switch {
		case h.Fixed:
			name, note = "the Windows desktop itself", "   (cannot be closed)"
		case layerMiB > 0:
			note = ", worth " + layersWorth(h.MiB, layerMiB, waiting)
		}
		lines = append(lines, fmt.Sprintf("  %-28s up to %.1f GB%s", name, float64(h.MiB)/1024, note))
	}
	return lines
}

// layersWorth says what an amount of memory is worth in layers. It is a
// ceiling, as the amount is, and no more layers can move than are waiting.
func layersWorth(mib int, layerMiB float64, waiting int) string {
	switch n := min(int(float64(mib)/layerMiB+0.5), waiting); {
	case n < 1:
		return "less than one layer"
	case n == 1:
		return "up to about 1 layer"
	default:
		return fmt.Sprintf("up to about %d layers", n)
	}
}

// heldNote is said once under the lists. On Windows the amounts overlap: the
// desktop (dwm) holds the windows of the other programs.
func heldNote(card bool) string {
	note := "Closing a program frees at most the amount beside it."
	if card {
		note += " On Windows the desktop's amount takes in the other programs' windows, so the amounts add up to more than the card holds."
	}
	return note
}

// replanNote follows figures in layers: the fitter counts freed memory only
// when it plans again.
const replanNote = "After closing programs, run `sphr plan` again: memory they free counts only in a new plan."

// closable reports whether any of held is a program a person could close.
func closable(held []Held) bool {
	return slices.ContainsFunc(held, func(h Held) bool { return !h.Fixed })
}

// heldAdvice says, when layers are left on the host's processor, which
// programs hold the memory they could use, on this machine and on each worker
// that answers. With no layers there, freeing memory changes nothing, so it
// says nothing. read is readHeld, or a stand-in for it in tests.
func heldAdvice(cfg *Config, devs []Device, p Plan, read func(workerAddr string) ([]Held, bool)) []string {
	waiting := p.HostLayers()
	if waiting == 0 {
		return nil
	}
	// A layer here is the average of those waiting. A mixture-of-experts model
	// waits with its experts, not whole layers, so none are counted for it.
	layerMiB := 0.0
	if spill, ok := spillBytes(cfg.Model, waiting, p.Total); ok && p.CPUExperts == 0 {
		layerMiB = float64(spill) / float64(waiting) / (1 << 20)
	}
	type machine struct {
		where, addr string
		mac         bool
	}
	var machines []machine
	isMetal := func(id string) bool { return strings.HasPrefix(id, "MTL") }
	// A worker this machine starts itself shares this machine's memory.
	if slices.ContainsFunc(devs, func(d Device) bool { return !strings.Contains(d.Label, "/") }) ||
		slices.ContainsFunc(cfg.Workers, func(w Worker) bool { return w.Local }) {
		machines = append(machines, machine{"this machine", "", runtime.GOOS == "darwin"})
	}
	for _, w := range cfg.Workers {
		if !w.Local {
			machines = append(machines, machine{w.Name, w.Addr, slices.ContainsFunc(w.Devices, isMetal)})
		}
	}
	addrs := make([]string, len(machines))
	for i, m := range machines {
		addrs[i] = m.addr
	}
	answers := readAllHeld(addrs, read)

	var lines []string
	card, lent := false, false
	for i, m := range machines {
		held := answers[i]
		if len(held) == 0 {
			continue
		}
		lines = append(lines, heldLines(m.where, held, m.mac, layerMiB, waiting)...)
		card = card || !m.mac
		lent = lent || m.addr != "" && closable(held)
	}
	if len(lines) == 0 {
		return nil
	}
	lines = append(lines, heldNote(card))
	if layerMiB > 0 {
		lines = append(lines, replanNote)
	}
	if lent {
		lines = append(lines, "On a helper machine, `sphr worker -close NAMES` asks the programs named to close before it lends. It forces none.")
	}
	return lines
}

// readAllHeld asks every machine at once. This machine's own reading is
// waited for; the workers share one limit of heldWait, and one that has not
// answered by then is left out, as is one that does not answer at all.
func readAllHeld(addrs []string, read func(workerAddr string) ([]Held, bool)) [][]Held {
	var mu sync.Mutex
	got := make([][]Held, len(addrs))
	done := false
	var local sync.WaitGroup
	remote := make(chan struct{}, len(addrs))
	workers := 0
	for i, addr := range addrs {
		ask := func() {
			held, ok := read(addr)
			mu.Lock()
			if ok && !done {
				got[i] = held
			}
			mu.Unlock()
		}
		if addr == "" {
			local.Add(1)
			go func() { defer local.Done(); ask() }()
			continue
		}
		workers++
		go func() { ask(); remote <- struct{}{} }()
	}
	if workers > 0 {
		limit := time.NewTimer(heldWait)
		defer limit.Stop()
	wait:
		for left := workers; left > 0; left-- {
			select {
			case <-remote:
			case <-limit.C:
				break wait
			}
		}
	}
	local.Wait()
	mu.Lock()
	defer mu.Unlock()
	done = true
	return slices.Clone(got)
}

// printHeld shows heldAdvice under a plan.
func printHeld(cfg *Config, devs []Device, p Plan) {
	for _, line := range heldAdvice(cfg, devs, p, readHeld) {
		fmt.Println("  " + line)
	}
}

// workerHeld is what `sphr worker` says when it starts about the programs
// holding this machine's memory. hint adds how to ask them to close. A worker
// does not know the model, so it says nothing of layers.
func workerHeld(held []Held, mac, hint bool) []string {
	lines := heldLines("this machine", held, mac, 0, 0)
	if lines == nil {
		return nil
	}
	lines = append(lines, heldNote(!mac))
	var names []string
	for _, h := range held {
		if hint && !h.Fixed && !runsThis(programKey(h.Name)) && len(names) < 2 {
			names = append(names, h.Name)
		}
	}
	if len(names) > 0 {
		lines = append(lines, fmt.Sprintf("To ask some to close before lending, start the worker with -close and their names: -close %q. It asks, and forces none.", strings.Join(names, ",")))
	}
	return lines
}
