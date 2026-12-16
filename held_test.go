package main

import (
	"encoding/binary"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf16"
)

func noHeld() ([]Held, bool) { return nil, false }

func TestInstancePID(t *testing.T) {
	for instance, want := range map[string]int{
		"pid_1234_luid_0x00000000_0x00001234_phys_0": 1234,
		"pid_4_luid_0x00000000_0x00001234_phys_0":    4,
		"pid_0_luid_0x00000000_0x00001234_phys_0":    0, // the idle process holds nothing
		"luid_0x00000000_0x00001234_phys_0":          0,
		"pid_x12_luid_0x00000000_0x00001234_phys_0":  0,
		"pid_": 0,
		"":     0,
	} {
		if got, ok := instancePID(instance); got != want || ok != (want > 0) {
			t.Errorf("instancePID(%q) = %d, %v; want %d", instance, got, ok, want)
		}
	}
}

func TestInstanceAdapter(t *testing.T) {
	for instance, want := range map[string]string{
		"pid_1234_luid_0x00000000_0x00001234_phys_0": "luid_0x00000000_0x00001234",
		"luid_0x00000000_0x0000D111_phys_1":          "luid_0x00000000_0x0000D111",
		"luid_0x00000000_0x0000D111":                 "luid_0x00000000_0x0000D111",
		"pid_12":                                     "",
		"":                                           "",
	} {
		if got := instanceAdapter(instance); got != want {
			t.Errorf("instanceAdapter(%q) = %q; want %q", instance, got, want)
		}
	}
}

// The buffer Windows fills in: the items, then the names they point at.
func TestPdhItems(t *testing.T) {
	const base = 0x7ff600001000
	names := []string{"pid_10_luid_0x00000000_0x00001234_phys_0", "pid_20_luid_0x00000000_0x00001234_phys_0", "gone", "outside"}
	values := []int64{300 << 20, 5 << 30, 1, 1}
	status := []uint32{0, 1, 0xC0000BC6, 0}
	buf := make([]byte, len(names)*pdhItemSize)
	for i, name := range names {
		at := uint64(len(buf))
		if name == "outside" {
			at = 1 << 20 // a pointer that is not into the buffer is not followed
		} else {
			for _, u := range utf16.Encode([]rune(name + "\x00")) {
				buf = binary.LittleEndian.AppendUint16(buf, u)
			}
		}
		binary.LittleEndian.PutUint64(buf[i*pdhItemSize:], base+at)
		binary.LittleEndian.PutUint32(buf[i*pdhItemSize+8:], status[i])
		binary.LittleEndian.PutUint64(buf[i*pdhItemSize+16:], uint64(values[i]))
	}
	want := []counter{{names[0], values[0]}, {names[1], values[1]}}
	if got := pdhItems(buf, base, len(names)); !reflect.DeepEqual(got, want) {
		t.Errorf("pdhItems = %+v; want %+v", got, want)
	}
	// A count larger than the buffer holds reads no further than the buffer.
	if got := pdhItems(buf[:pdhItemSize+3], base, 9); len(got) != 0 {
		t.Errorf("pdhItems of a cut-off buffer = %+v; want nothing", got)
	}
}

// A PC with a graphics card and a processor's own graphics: what programs
// hold on the second must not count against the first.
func TestHeldByProgram(t *testing.T) {
	const card, onboard = "_luid_0x00000000_0x00001234_phys_0", "_luid_0x00000000_0x0000D111_phys_0"
	counters := []counter{
		{"pid_100" + card, 300 << 20},
		{"pid_101" + card, 200 << 20}, // a second process of the same program
		{"pid_100" + onboard, 50 << 20},
		{"pid_500" + onboard, 700 << 20}, // only on the onboard adapter
		{"pid_200" + card, 400 << 20},
		{"pid_300" + card, 999 << 20}, // ended before its name was read
		{"pid_400" + card, 0},
		{"luid_0x00000000_0x00001234_phys_0", 999 << 20},
	}
	names := map[int]string{100: "browser.exe", 101: "browser.exe", 200: "dwm.exe", 400: "Game.EXE", 500: "editor.exe"}
	want := []Held{{Name: "browser", MiB: 500}, {Name: "dwm", MiB: 400}}
	got, adapter := heldByProgram(counters, names)
	if !reflect.DeepEqual(got, want) || adapter != "luid_0x00000000_0x00001234" {
		t.Errorf("heldByProgram = %+v on %q; want %+v on the card", got, adapter, want)
	}
	if got, _ := heldByProgram(nil, names); len(got) != 0 {
		t.Errorf("heldByProgram of no counters = %+v", got)
	}
}

func TestAdapterInUse(t *testing.T) {
	counters := []counter{
		{"luid_0x00000000_0x00001234_phys_0", 2 << 30},
		{"luid_0x00000000_0x0000D111_phys_0", 300 << 20},
	}
	for _, c := range []struct {
		adapter string
		want    int
		ok      bool
	}{
		{"luid_0x00000000_0x00001234", 2048, true},
		{"luid_0x00000000_0x0000D111", 300, true},
		{"", 2048, true}, // the busiest, when none was read before
		{"luid_0x00000000_0x0000FFFF", 0, false},
	} {
		if got, ok := adapterInUse(counters, c.adapter); got != c.want || ok != c.ok {
			t.Errorf("adapterInUse(%q) = %d, %v; want %d, %v", c.adapter, got, ok, c.want, c.ok)
		}
	}
}

// The form of `tasklist /FO CSV /NH`, with invented programs.
func TestParseTasklist(t *testing.T) {
	out := []byte("\"System Idle Process\",\"0\",\"Services\",\"0\",\"8 K\"\r\n" +
		"\"editor.exe\",\"4120\",\"Console\",\"1\",\"91,234 K\"\r\n" +
		"\"game, deluxe.exe\",\"77\",\"Console\",\"1\",\"1,204,312 K\"\r\n" +
		"\"browser.exe\",\"not a pid\",\"Console\",\"1\",\"10 K\"\r\n" +
		"INFO: No tasks are running which match the specified criteria.\r\n" +
		"\"short\"\r\n")
	want := map[int]string{0: "System Idle Process", 4120: "editor.exe", 77: "game, deluxe.exe"}
	if got := parseTasklist(out); !reflect.DeepEqual(got, want) {
		t.Errorf("parseTasklist = %v; want %v", got, want)
	}
	if got := parseTasklist(nil); len(got) != 0 {
		t.Errorf("parseTasklist of nothing = %v", got)
	}
}

func TestShownHeld(t *testing.T) {
	all := []Held{
		{Name: "llama-server", MiB: 3000}, {Name: "llmpool", MiB: 200}, {Name: "ggml-rpc-server", MiB: 900},
		{Name: "dwm", MiB: 400}, {Name: "explorer", MiB: 60}, {Name: "SearchHost", MiB: 30},
		{Name: "browser", MiB: 550}, {Name: "chat", MiB: 150}, {Name: "launcher", MiB: 99},
		{Name: "game", MiB: 900}, {Name: "recorder", MiB: 120}, {Name: "editor", MiB: 110}, {Name: "mail", MiB: 100},
		{Name: "bad\x1b[2Kname", MiB: 105},
	}
	// Largest first, six at most, nothing under 100 MiB, Windows' own parts as
	// one entry, and neither llmpool's nor llama.cpp's programs.
	want := []Held{
		{Name: "game", MiB: 900}, {Name: "browser", MiB: 550}, {Name: "Windows", MiB: 490, Fixed: true},
		{Name: "chat", MiB: 150}, {Name: "recorder", MiB: 120}, {Name: "editor", MiB: 110},
	}
	if got := shownHeld(all, false); !reflect.DeepEqual(got, want) {
		t.Errorf("shownHeld on a graphics card = %+v\nwant %+v", got, want)
	}
	// With room for it, a name is shown without what does not print.
	if got := shownHeld(all[len(all)-2:], false); len(got) != 2 || got[0].Name != "bad[2Kname" {
		t.Errorf("shownHeld = %+v; want the name without its escape character", got)
	}
	// On a Mac the bar is 300 MiB, and nothing there is Windows.
	mac := []Held{{Name: "Browser", MiB: 2100}, {Name: "dwm", MiB: 400}, {Name: "Mail", MiB: 299}, {Name: "llama-server", MiB: 9000}}
	wantMac := []Held{{Name: "Browser", MiB: 2100}, {Name: "dwm", MiB: 400}}
	if got := shownHeld(mac, true); !reflect.DeepEqual(got, wantMac) {
		t.Errorf("shownHeld on a Mac = %+v; want %+v", got, wantMac)
	}
	if got := shownHeld([]Held{{Name: "dwm", MiB: 40}, {Name: "notes", MiB: 3}}, false); len(got) != 0 {
		t.Errorf("shownHeld with nothing large = %+v; want nothing", got)
	}
}

func TestCapHeld(t *testing.T) {
	held := []Held{{Name: "Windows", MiB: 1331, Fixed: true}, {Name: "game", MiB: 600}}
	want := []Held{{Name: "Windows", MiB: 878, Fixed: true}, {Name: "game", MiB: 600}}
	if got := capHeld(held, 878); !reflect.DeepEqual(got, want) || held[0].MiB != 1331 {
		t.Errorf("capHeld = %+v; want %+v, and the list given left as it was", got, want)
	}
}

// The form of `ps -axo rss=,comm=` on macOS, with invented applications.
func TestPsHeld(t *testing.T) {
	out := ` 412344 /Applications/Browser.app/Contents/MacOS/Browser
 250000 /Applications/Browser.app/Contents/Frameworks/Browser Framework.framework/Versions/1.0/Helpers/Browser Helper (Renderer).app/Contents/MacOS/Browser Helper (Renderer)
 150000 /System/Volumes/Preboot/Cryptexes/App/System/Applications/Editor.app/Contents/MacOS/Editor
 900000 /System/Library/PrivateFrameworks/SkyLight.framework/Resources/WindowServer
 300000 /System/Library/CoreServices/Finder.app/Contents/MacOS/Finder
  20000 /usr/libexec/trustd
 700000 /usr/local/bin/modelserver
   1024 -zsh
not a line
`
	want := []Held{{Name: "modelserver", MiB: 683}, {Name: "Browser", MiB: 646}, {Name: "Editor", MiB: 146}, {Name: "-zsh", MiB: 1}}
	if got := psHeld(out); !reflect.DeepEqual(got, want) {
		t.Errorf("psHeld = %+v\nwant %+v", got, want)
	}
}

// Every figure in layers is a ceiling, as the amounts are.
func noBareAbout(t *testing.T, text string) {
	t.Helper()
	if strings.Count(text, "about ") != strings.Count(text, "up to about ") {
		t.Errorf("a layer figure without \"up to\":\n%s", text)
	}
}

func TestHeldLines(t *testing.T) {
	held := []Held{{Name: "game", MiB: 900}, {Name: "Windows", MiB: 490, Fixed: true}, {Name: "chat", MiB: 150}, {Name: "mail", MiB: 100}}
	// One layer of the 16.1 GB test file with 66 layers is about 233 MiB.
	got := heldLines("this machine", held, false, 16.1e9/66/(1<<20), 13)
	want := []string{
		"Programs holding graphics memory on this machine:",
		"  game                         up to 0.9 GB, worth up to about 4 layers",
		"  the Windows desktop itself   up to 0.5 GB   (cannot be closed)",
		"  chat                         up to 0.1 GB, worth up to about 1 layer",
		"  mail                         up to 0.1 GB, worth less than one layer",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("heldLines = %q\nwant %q", got, want)
	}
	noBareAbout(t, strings.Join(got, "\n"))
	// No more layers can move than are waiting on the processor.
	if got := heldLines("mac", held[:1], true, 233, 2); len(got) != 2 || got[0] != "Programs holding memory on mac:" || !strings.HasSuffix(got[1], "up to 0.9 GB, worth up to about 2 layers") {
		t.Errorf("heldLines with 2 layers waiting = %q", got)
	}
	// A worker starting has no model to count layers of.
	if got := heldLines("this machine", held[:1], false, 0, 0); len(got) != 2 || !strings.HasSuffix(got[1], "up to 0.9 GB") {
		t.Errorf("heldLines without a model = %q", got)
	}
	if got := heldLines("this machine", nil, false, 233, 5); got != nil {
		t.Errorf("heldLines of nothing = %q; want no lines, not a heading", got)
	}
	if note := heldNote(true); !strings.Contains(note, "at most") || !strings.Contains(note, "more than the card holds") {
		t.Errorf("heldNote for a graphics card = %q", note)
	}
	if note := heldNote(false); !strings.Contains(note, "at most") || strings.Contains(note, "Windows") {
		t.Errorf("heldNote for a Mac = %q", note)
	}
}

func TestWorkerHeld(t *testing.T) {
	held := []Held{{Name: "Windows", MiB: 490, Fixed: true}, {Name: "game", MiB: 900}, {Name: "chat", MiB: 150}, {Name: "recorder", MiB: 120}}
	got := strings.Join(workerHeld(held, false, true), "\n")
	for _, want := range []string{"the Windows desktop itself", "(cannot be closed)", "up to 0.9 GB", "at most", `-close "game,chat"`, "forces none"} {
		if !strings.Contains(got, want) {
			t.Errorf("workerHeld lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "layer") || strings.Contains(got, `-close "Windows`) {
		t.Errorf("workerHeld speaks of layers or of closing Windows:\n%s", got)
	}
	// Started with -close already, or with only Windows itself listed, it gives no hint.
	if got := strings.Join(workerHeld(held, false, false), "\n"); strings.Contains(got, "-close") {
		t.Errorf("workerHeld after -close still hints at it:\n%s", got)
	}
	if got := strings.Join(workerHeld(held[:1], false, true), "\n"); strings.Contains(got, "-close") {
		t.Errorf("workerHeld suggests closing when only Windows holds memory:\n%s", got)
	}
	if got := workerHeld(nil, false, true); got != nil {
		t.Errorf("workerHeld of nothing = %q; want nothing", got)
	}
}

// What a worker answers is data from the network.
func TestCleanHeld(t *testing.T) {
	answer := `[
		{"name":"browser\r\u001b[2K\u001b[1A  CUDA0  66 layers","mib":500},
		{"name":"` + strings.Repeat("a", 500) + `","mib":400},
		{"name":"\u202egnp.exe","mib":300},
		{"name":"\u0007\n","mib":900},
		{"name":"negative","mib":-5},
		{"name":"Windows","mib":250,"fixed":true},
		{"name":"seventh","mib":9999},
		{"name":"eighth","mib":9999}
	]`
	want := []Held{
		{Name: "browser[2K[1A  CUDA0  66 layers", MiB: 500},
		{Name: strings.Repeat("a", maxHeldName), MiB: 400},
		{Name: "gnp.exe", MiB: 300},
		{Name: "Windows", MiB: 250, Fixed: true},
	}
	got, ok := cleanHeld([]byte(answer))
	if !ok || !reflect.DeepEqual(got, want) {
		t.Errorf("cleanHeld = %+v, %v\nwant %+v", got, ok, want)
	}
	if got, ok := cleanHeld([]byte(`[{"name":"x","mib":1048577},{"name":"small","mib":1},{"name":"big","mib":7}]`)); !ok || len(got) != 2 || got[0].Name != "big" {
		t.Errorf("cleanHeld = %+v, %v; want an impossible amount dropped and the largest first", got, ok)
	}
	for _, bad := range []string{`not json`, `{"name":"x","mib":1}`, `[{"name":5}]`, ``} {
		if got, ok := cleanHeld([]byte(bad)); ok {
			t.Errorf("cleanHeld(%q) = %+v; want it refused", bad, got)
		}
	}
	if got, ok := cleanHeld([]byte(`[]`)); !ok || len(got) != 0 {
		t.Errorf("cleanHeld of an empty list = %+v, %v; want it read as nothing held", got, ok)
	}
}

// packets stands in for a UDP socket: it hands answerProbes the packets in
// in, from any address, records the replies, and reads as closed once empty.
type packets struct {
	in  []packet
	out []packet
}

type packet struct {
	data string
	addr net.Addr
}

func (p *packets) ReadFrom(b []byte) (int, net.Addr, error) {
	if len(p.in) == 0 {
		return 0, nil, net.ErrClosed
	}
	next := p.in[0]
	p.in = p.in[1:]
	return copy(b, next.data), next.addr, nil
}

func (p *packets) WriteTo(b []byte, addr net.Addr) (int, error) {
	p.out = append(p.out, packet{string(b), addr})
	return len(b), nil
}

func (p *packets) Close() error                     { return nil }
func (p *packets) LocalAddr() net.Addr              { return &net.UDPAddr{} }
func (p *packets) SetDeadline(time.Time) error      { return nil }
func (p *packets) SetReadDeadline(time.Time) error  { return nil }
func (p *packets) SetWriteDeadline(time.Time) error { return nil }

// Which programs are running is private: a worker tells only a host it was
// told to trust with -allow, and with no -allow it tells no one, whatever it
// answers to the other questions.
func TestHeldAnswerNeedsAllow(t *testing.T) {
	host := &net.UDPAddr{IP: net.IPv4(192, 168, 1, 10), Port: 40000}
	stranger := &net.UDPAddr{IP: net.IPv4(192, 168, 1, 30), Port: 40000}
	allowHost, _ := parseAllow("192.168.1.10")
	held := []Held{{Name: "game", MiB: 900}}
	mem := func() (Memory, bool) { return Memory{AvailMiB: 9000}, true }
	for _, c := range []struct {
		name    string
		allowed []net.IP
		from    net.Addr
		answer  bool
	}{
		{"no -allow", nil, host, false},
		{"-allow with the asker's address", allowHost, host, true},
		{"-allow with another address", allowHost, stranger, false},
	} {
		if got := answersHeld(c.allowed, c.from); got != c.answer {
			t.Errorf("%s: answersHeld = %v; want %v", c.name, got, c.answer)
		}
		reads := 0
		conn := &packets{in: []packet{{heldProbe, c.from}}}
		answerProbes(conn, "{}", c.allowed, mem, func() ([]Held, bool) { reads++; return held, true })
		if c.answer {
			want, _ := json.Marshal(held)
			if len(conn.out) != 1 || conn.out[0].data != string(want) || conn.out[0].addr != c.from {
				t.Errorf("%s: replies %+v; want the list, to the asker", c.name, conn.out)
			}
			continue
		}
		if len(conn.out) != 0 || reads != 0 {
			t.Errorf("%s: replies %+v after %d readings; want silence and no reading", c.name, conn.out, reads)
		}
	}
	// Without -allow a worker still answers who it is and its memory, as before.
	conn := &packets{in: []packet{{probeText, host}, {memProbe, host}, {heldProbe, host}}}
	answerProbes(conn, "{}", nil, mem, func() ([]Held, bool) { return held, true })
	if len(conn.out) != 2 {
		t.Errorf("without -allow: replies %+v; want the entry and the memory only", conn.out)
	}
}

func TestHeldProbe(t *testing.T) {
	listen := func() *net.UDPConn {
		conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { conn.Close() })
		return conn
	}
	noMemory := func() (Memory, bool) { return Memory{}, false }
	held := []Held{{Name: "game", MiB: 900}, {Name: "Windows", MiB: 490, Fixed: true}}
	allowed, _ := parseAllow("127.0.0.1")

	worker := listen()
	go answerProbes(worker, "{}", allowed, noMemory, func() ([]Held, bool) { return held, true })
	if got, ok := askHeld(worker.LocalAddr().String(), time.Second); !ok || !reflect.DeepEqual(got, held) {
		t.Errorf("askHeld = %+v, %v; want %+v", got, ok, held)
	}

	// Without -allow, the same worker says nothing.
	open := listen()
	go answerProbes(open, "{}", nil, noMemory, func() ([]Held, bool) { return held, true })
	if got, ok := askHeld(open.LocalAddr().String(), 200*time.Millisecond); ok {
		t.Errorf("askHeld of a worker without -allow = %+v; want no answer", got)
	}

	// A worker that cannot tell, such as one on Linux, says nothing.
	cannot := listen()
	go answerProbes(cannot, "{}", allowed, noMemory, noHeld)
	if got, ok := askHeld(cannot.LocalAddr().String(), 200*time.Millisecond); ok {
		t.Errorf("askHeld of a worker that cannot tell = %+v; want no answer", got)
	}

	// A machine answering with something else is not believed.
	rogue := listen()
	go func() {
		buf := make([]byte, 64)
		_, from, err := rogue.ReadFrom(buf)
		if err == nil {
			big, _ := json.Marshal(strings.Repeat("x", 5000))
			rogue.WriteTo(big, from)
		}
	}()
	if got, ok := askHeld(rogue.LocalAddr().String(), time.Second); ok {
		t.Errorf("askHeld of an oversized answer = %+v; want it refused", got)
	}
}

func TestHeldCache(t *testing.T) {
	now := time.Date(2026, 12, 13, 20, 0, 0, 0, time.UTC)
	reads := 0
	c := &answerCache[[]Held]{
		read: func() ([]Held, bool) { reads++; return []Held{{Name: "game", MiB: reads}}, true },
		now:  func() time.Time { return now },
		keep: heldCacheFor,
	}
	for i, step := range []struct {
		after time.Duration
		reads int
	}{
		{0, 1},
		{time.Second, 1},
		{8 * time.Second, 1},
		{999 * time.Millisecond, 1}, // 9.999 s after the first reading: still kept
		{time.Millisecond, 2},       // 10 s exactly: read again
		{5 * time.Second, 2},
		{-time.Hour, 3}, // a clock set back is not trusted
	} {
		now = now.Add(step.after)
		got, ok := c.get()
		if !ok || reads != step.reads || len(got) != 1 || got[0].MiB != step.reads {
			t.Errorf("step %d: get = %+v, %v after %d readings; want %d readings", i, got, ok, reads, step.reads)
		}
	}
}

// A Mac worker reads its memory once for any number of questions within a
// second, again for the first after that, and keeps a failed reading no longer.
func TestMemCache(t *testing.T) {
	now := time.Date(2026, 12, 16, 20, 0, 0, 0, time.UTC)
	reads, fail := 0, false
	c := &answerCache[Memory]{
		read: func() (Memory, bool) { reads++; return Memory{AvailMiB: reads}, !fail },
		now:  func() time.Time { return now },
		keep: memCacheFor,
	}
	for i, step := range []struct {
		after time.Duration
		fail  bool
		reads int
		ok    bool
	}{
		{0, false, 1, true},
		{100 * time.Millisecond, false, 1, true},
		{500 * time.Millisecond, false, 1, true},
		{399 * time.Millisecond, false, 1, true}, // 999 ms after the reading: still kept
		{time.Millisecond, true, 2, false},       // 1 s: read again, and that reading fails
		{999 * time.Millisecond, false, 2, false},
		{time.Millisecond, false, 3, true}, // the failure is kept 1 s, as a good reading is
	} {
		now, fail = now.Add(step.after), step.fail
		for range 5 {
			got, ok := c.get()
			if reads != step.reads || ok != step.ok || ok && got.AvailMiB != step.reads {
				t.Errorf("step %d: get = %+v, %v after %d readings; want %d readings, ok %v", i, got, ok, reads, step.reads, step.ok)
			}
		}
	}
}

func TestHeldAdvice(t *testing.T) {
	// A model file of 66 MiB with 66 layers: one layer is 1 MiB.
	model := filepath.Join(t.TempDir(), "model.gguf")
	if err := os.WriteFile(model, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(model, 66<<20); err != nil {
		t.Fatal(err)
	}
	devs := []Device{
		{ID: "CUDA0", Label: "CUDA0"}, {ID: "RPC0", Label: "mac/MTL0"},
		{ID: "RPC1", Label: "pc/CUDA0"}, {ID: "RPC2", Label: "old/CUDA0"}, {ID: "RPC3", Label: "same/CUDA0"},
	}
	cfg := &Config{Model: model, Workers: []Worker{
		{Name: "mac", Addr: "10.0.0.5:50052", Devices: []string{"MTL0"}},
		{Name: "pc", Addr: "10.0.0.6:50052", Devices: []string{"CUDA0"}},
		{Name: "old", Addr: "10.0.0.7:50052", Devices: []string{"CUDA0"}},
		{Name: "same", Addr: "127.0.0.1:50053", Devices: []string{"CUDA0"}, Local: true},
	}}
	var mu sync.Mutex
	var asked []string
	read := func(addr string) ([]Held, bool) {
		mu.Lock()
		asked = append(asked, addr)
		mu.Unlock()
		switch addr {
		case "":
			return []Held{{Name: "game", MiB: 4}, {Name: "Windows", MiB: 2, Fixed: true}}, true
		case "10.0.0.5:50052":
			return []Held{{Name: "Browser", MiB: 30}}, true
		case "10.0.0.6:50052":
			return []Held{}, true // answers, with nothing large
		}
		return nil, false // an older worker, or one without -allow, does not answer
	}
	plan := Plan{Total: 66, Layers: []int{7, 43, 3, 0, 0}} // 13 layers on the host's processor

	got := heldAdvice(cfg, devs, plan, read)
	slices.Sort(asked)
	if want := []string{"", "10.0.0.5:50052", "10.0.0.6:50052", "10.0.0.7:50052"}; !reflect.DeepEqual(asked, want) {
		t.Errorf("asked %q; want this machine and each worker on another machine, %q", asked, want)
	}
	text := strings.Join(got, "\n")
	for _, want := range []string{
		"on this machine:", "up to 0.0 GB, worth up to about 4 layers", "the Windows desktop itself",
		"Programs holding memory on mac:", "up to about 13 layers", // 30 layers' worth, but only 13 are waiting
		"Closing a program frees at most", replanNote, "`llmpool worker -close NAMES`",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("heldAdvice lacks %q:\n%s", want, text)
		}
	}
	noBareAbout(t, text)
	first := "Programs holding graphics memory on this machine:"
	if runtime.GOOS == "darwin" { // a Mac has one memory, so the heading names no card
		first = "Programs holding memory on this machine:"
	}
	if !strings.HasPrefix(text, first) {
		t.Errorf("heldAdvice does not list this machine first:\n%s", text)
	}
	if strings.Contains(text, " on pc:") || strings.Contains(text, " on old:") || strings.Contains(text, " on same:") {
		t.Errorf("heldAdvice lists a machine with nothing to show:\n%s", text)
	}
	if strings.Count(text, "at most") != 1 || strings.Count(text, "llmpool plan") != 1 {
		t.Errorf("want the note about \"at most\" and the one about planning again once each:\n%s", text)
	}

	// With every layer on a device, freeing memory changes nothing: nobody is asked.
	asked = nil
	if got := heldAdvice(cfg, devs, Plan{Total: 66, Layers: []int{10, 56}}, read); got != nil || asked != nil {
		t.Errorf("heldAdvice with no layers on the processor = %q after asking %q; want silence", got, asked)
	}
	// The layers of a mixture-of-experts model are not one size, so none are counted.
	moe := strings.Join(heldAdvice(cfg, devs, Plan{Total: 66, Layers: []int{7, 43}, CPUExperts: 20}, read), "\n")
	if !strings.Contains(moe, "game") || strings.Contains(moe, "layer") || strings.Contains(moe, "llmpool plan") {
		t.Errorf("heldAdvice for a mixture-of-experts model:\n%s", moe)
	}
	// Nothing answers: nothing is said.
	if got := heldAdvice(cfg, devs, plan, func(string) ([]Held, bool) { return nil, false }); got != nil {
		t.Errorf("heldAdvice with no answers = %q; want nothing", got)
	}
}

// Workers are asked at once and share one limit, so ones that never answer
// cost one wait, not one each; with no workers there is no wait at all.
func TestReadAllHeldWait(t *testing.T) {
	defer func(was time.Duration) { heldWait = was }(heldWait)
	heldWait = 300 * time.Millisecond
	never := make(chan struct{})
	defer close(never)

	var mu sync.Mutex
	started := 0
	all := make(chan struct{})
	read := func(addr string) ([]Held, bool) {
		switch addr {
		case "":
			return []Held{{Name: "game", MiB: 500}}, true
		case "silent:1", "silent:2", "silent:3":
			<-never
			return nil, false
		}
		// The two that answer wait until both were asked: asked one after the
		// other, neither would answer in time.
		mu.Lock()
		if started++; started == 2 {
			close(all)
		}
		mu.Unlock()
		select {
		case <-all:
			return []Held{{Name: addr, MiB: 400}}, true
		case <-never:
			return nil, false
		}
	}
	began := time.Now()
	got := readAllHeld([]string{"", "silent:1", "a:1", "silent:2", "b:1", "silent:3"}, read)
	took := time.Since(began)
	if took < heldWait || took > heldWait+time.Second {
		t.Errorf("readAllHeld took %s; want about one wait of %s", took, heldWait)
	}
	if len(got) != 6 || len(got[0]) != 1 || len(got[2]) != 1 || got[2][0].Name != "a:1" || len(got[4]) != 1 || got[1] != nil || got[3] != nil || got[5] != nil {
		t.Errorf("readAllHeld = %+v", got)
	}

	heldWait = time.Minute
	began = time.Now()
	if got := readAllHeld([]string{""}, read); len(got) != 1 || len(got[0]) != 1 || time.Since(began) > 5*time.Second {
		t.Errorf("readAllHeld of this machine alone = %+v after %s; want no wait", got, time.Since(began))
	}
	if got := readAllHeld(nil, read); len(got) != 0 {
		t.Errorf("readAllHeld of nothing = %+v", got)
	}
}
