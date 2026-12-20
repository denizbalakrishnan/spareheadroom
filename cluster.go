package main

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Proc is a background process this machine started for the pool.
type Proc struct {
	Name string `json:"name"` // checked before killing, so a reused PID is never hit
	PID  int    `json:"pid"`
	Log  string `json:"log"`
}

// role is what the process is to the pool, from its log's name: "host",
// "worker-NAME", "tunnel-NAME", "supervise" or "relay".
func (p Proc) role() string { return strings.TrimSuffix(filepath.Base(p.Log), ".log") }

// State is what start leaves on disk so stop, status and bench can find the pool.
type State struct {
	URL     string            `json:"url"`
	Model   string            `json:"model"`
	Procs   []Proc            `json:"procs"`
	Config  string            `json:"config,omitempty"`  // absolute path of the settings file
	Tunnels map[string]string `json:"tunnels,omitempty"` // worker name: local address of its encrypted link
	// With "relay": llama-server's own 127.0.0.1 address, kept so the
	// supervisor starts it again on the port the relay passes to.
	Upstream string `json:"upstream,omitempty"`
	// With an API key: the file holding it, so status, bench and the
	// supervisor can send it.
	KeyFile string `json:"key_file,omitempty"`
	// llama.cpp could not use this model's draft layer, so the supervisor must
	// not switch drafting on again either.
	NoDraft bool `json:"no_draft,omitempty"`
}

// find returns the index of the process with the given role, or -1.
func (s *State) find(role string) int {
	return slices.IndexFunc(s.Procs, func(p Proc) bool { return p.role() == role })
}

// stateDir is llmpool's folder. The temp folder stands in only on Windows,
// where it is the account's own; elsewhere run refuses first.
func stateDir() string {
	base, err := os.UserCacheDir()
	if err != nil {
		base = os.TempDir()
	}
	return filepath.Join(base, "llmpool")
}

// stateDirMissing says why llmpool's folder cannot be found on goos, given
// what os.UserCacheDir returned, or nil when it can.
func stateDirMissing(goos string, cacheErr error) error {
	if goos == "windows" || cacheErr == nil {
		return nil
	}
	set := "HOME, or XDG_CACHE_HOME,"
	if goos == "darwin" {
		set = "HOME"
	}
	return fmt.Errorf("llmpool keeps its secret, API key and llama.cpp in a folder in this account's home folder, and found no home folder for this account (%v). It does not use the temp folder instead, as other accounts can see into it. Set %s to a folder this account owns, then run the command again", cacheErr, set)
}

func stateDirErr() error {
	_, err := os.UserCacheDir()
	return stateDirMissing(runtime.GOOS, err)
}

func statePath() string { return filepath.Join(stateDir(), "state.json") }

// loadState returns nil when the pool is not running.
func loadState() (*State, error) {
	data, err := os.ReadFile(statePath())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	st := &State{}
	return st, json.Unmarshal(data, st)
}

func (s *State) save() error {
	data, _ := json.MarshalIndent(s, "", "  ")
	return writeAtomic(statePath(), data)
}

// writeAtomic replaces path in one step, so a reader never sees half a file:
// the supervisor rewrites state.json while stop and status read it.
func writeAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "state-*.tmp")
	if err != nil {
		return err
	}
	_, err = tmp.Write(data)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp.Name(), 0o644)
	}
	if err == nil {
		err = renameRetry(tmp.Name(), path)
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}

// renameRetry renames, trying again for a moment: Windows refuses to replace a
// file that another process has open, and status or stop may be reading it.
func renameRetry(from, to string) error {
	var err error
	for tries := 0; tries < 20; tries++ {
		if err = os.Rename(from, to); err == nil || errors.Is(err, os.ErrNotExist) {
			return err
		}
		time.Sleep(50 * time.Millisecond)
	}
	return err
}

// launch starts a detached process that writes to logName.log in stateDir.
func launch(logName string, env []string, prog string, args ...string) (*os.Process, Proc, error) {
	logPath := filepath.Join(stateDir(), logName+".log")
	// Other accounts on a Mac or Linux have no need of what the pool logs.
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, Proc{}, err
	}
	logFile.Chmod(0o600) // a log an older llmpool left keeps its mode otherwise
	defer logFile.Close()

	cmd := exec.Command(prog, args...)
	cmd.Stdout, cmd.Stderr = logFile, logFile
	if env != nil {
		cmd.Env = append(os.Environ(), env...)
	}
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return nil, Proc{}, err
	}
	name := strings.TrimSuffix(filepath.Base(prog), ".exe")
	return cmd.Process, Proc{Name: name, PID: cmd.Process.Pid, Log: logPath}, nil
}

// spawn starts a detached process and records it at once, so stop can clean
// up even after an interrupted start. env adds variables to this process's own.
func (s *State) spawn(logName string, env []string, prog string, args ...string) error {
	proc, p, err := launch(logName, env, prog, args...)
	if err != nil {
		return err
	}
	s.Procs = append(s.Procs, p)
	proc.Release()
	return s.save()
}

// respawn starts the process in slot i again, in the same slot, and keeps its
// previous log as ROLE.prev.log.
func (s *State) respawn(i int, env []string, prog string, args ...string) error {
	old := s.Procs[i].Log
	renameRetry(old, strings.TrimSuffix(old, ".log")+".prev.log")
	proc, p, err := launch(s.Procs[i].role(), env, prog, args...)
	if err != nil {
		return err
	}
	// The supervisor outlives what it starts. Waiting reaps a process that ends;
	// unreaped, it would stay listed and look alive.
	go proc.Wait()
	s.Procs[i] = p
	return s.save()
}

// alive reports whether p's process id still runs p's program. The id may
// have gone to another program since, which stop must not kill.
func alive(p Proc) bool {
	name, _, ok := procInfo(p.PID)
	return ok && sameProgram(name, p.Name)
}

// sameProgram reports whether name, as procInfo gives it, is the program
// recorded as want: by the name alone, without .exe, and on Windows without
// regard to capitals. ps gives a Mac's full path, which may hold spaces. Linux
// cuts a name to 15 characters, and tasklist may cut a long one, so a cut name
// that begins want is taken as want: a running program must never look ended.
func sameProgram(name, want string) bool {
	got := filepath.Base(name)
	if runtime.GOOS == "windows" {
		got, want = strings.ToLower(got), strings.ToLower(want)
	}
	if trimExe(got) == want {
		return true
	}
	return len(got) >= 15 && strings.HasPrefix(want+".exe", got)
}

func (s *State) anyAlive() bool {
	for _, p := range s.Procs {
		if alive(p) {
			return true
		}
	}
	return false
}

// stopAll kills what this machine started, host first.
func stopAll(s *State) {
	for i := len(s.Procs) - 1; i >= 0; i-- {
		p := s.Procs[i]
		if !alive(p) {
			continue
		}
		if proc, err := os.FindProcess(p.PID); err == nil {
			proc.Kill()
		}
	}
	os.Remove(statePath())
}

// waitPort returns ctx's error as soon as ctx ends.
func waitPort(ctx context.Context, addr string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		conn, err := net.DialTimeout("tcp", addr, time.Second)
		if err == nil {
			conn.Close()
			return nil
		}
		if time.Now().After(deadline) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(300 * time.Millisecond):
		}
	}
}

// waitHealthy has no time limit: a large model sent over a slow link can take
// many minutes. It gives up only if the server process dies. note, if set, is
// told how long it has waited a minute in and every two minutes after. It
// returns ctx's error as soon as ctx ends. It sends no API key: /health needs
// none, and the program answering on the port may not be this pool's.
func waitHealthy(ctx context.Context, url string, host Proc, note func(time.Duration)) error {
	client := &http.Client{Timeout: 2 * time.Second}
	began, next := time.Now(), time.Minute
	for {
		if req, err := http.NewRequestWithContext(ctx, http.MethodGet, url+"/health", nil); err == nil {
			if resp, err := client.Do(req); err == nil {
				resp.Body.Close()
				if resp.StatusCode == http.StatusOK {
					return nil
				}
			}
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !alive(host) {
			log, _ := os.ReadFile(host.Log)
			return fmt.Errorf("llama-server exited while loading. Last lines of %s:\n%s", host.Log, tail(string(log), 15))
		}
		if waited := time.Since(began); note != nil && waited >= next {
			note(waited.Round(time.Second))
			next += 2 * time.Minute
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// loadingNote is printed while start waits, so a long first load does not look like a hang.
func loadingNote(waited time.Duration, workers bool) string {
	s := fmt.Sprintf("  still loading after %s.", waited)
	if workers {
		s += " The first load sends each worker its share of the model, which can take many minutes over Wi-Fi; with `llmpool worker -cache`, later loads skip that."
	}
	return s + " `llmpool status` shows what is running."
}

// loadHint adds what to try when llama-server ended while loading with drafting
// on: llama.cpp may not support the draft layer of every model that carries one.
func loadHint(err error, drafting bool) error {
	if err == nil || !drafting {
		return err
	}
	return fmt.Errorf("%w\nThis model file's draft layer was switched on. If the lines above mention the draft, MTP or speculative decoding, add \"--spec-type\", \"none\" to \"server_args\" in llmpool.json and run `llmpool start` again.", err)
}

// What llama.cpp b12774 prints when it cannot use a model's draft layer: it
// refuses, or stops at an assertion that names MTP.
var (
	draftRefused = regexp.MustCompile(`context type MTP requested but|failed to create MTP context|has no MTP graph|GGML_ASSERT\(.*MTP`)
	ranOut       = regexp.MustCompile(`(?i)out of memory|OutOfDeviceMemory|insufficient memory|(failed|unable) to allocate`)
)

// draftFailure returns the line of llama-server's log that shows the draft
// layer ended the load, or "". A shortage of memory or a lost worker can end in
// the same message; neither is the draft layer's fault, and a second load would
// meet it too.
func draftFailure(log string) string {
	if ranOut.MatchString(log) || strings.Contains(log, rpcGaveUp) {
		return ""
	}
	for line := range strings.Lines(log) {
		if draftRefused.MatchString(line) {
			return strings.TrimSpace(line)
		}
	}
	return ""
}

// loadModel starts llama-server with args and waits until it answers. If llama.cpp
// cannot use the model's draft layer, it loads the model once more without
// drafting. On an error the caller stops what is left running.
func loadModel(ctx context.Context, cfg *Config, p Plan, st *State, args []string, drafting, pooled bool) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err := st.spawn("host", nil, exe(cfg, "llama-server"), args...); err != nil {
		return err
	}
	h := len(st.Procs) - 1
	fmt.Println("Loading the model...")
	noting := func(waited time.Duration) { fmt.Println(loadingNote(waited, pooled)) }
	err := waitHealthy(ctx, st.serverURL(), st.Procs[h], noting)
	if err == nil || ctx.Err() != nil || !drafting {
		return err
	}
	log, _ := os.ReadFile(st.Procs[h].Log)
	reason := draftFailure(string(log))
	if reason == "" {
		return loadHint(err, true)
	}

	fmt.Printf("llama.cpp could not use this model's draft layer, so the model is loaded once more without drafting. It said:\n  %s\n", reason)
	fmt.Println("To skip the failed try next time, add \"--spec-type\", \"none\" to \"server_args\" in llmpool.json.")
	if err := readyAgain(ctx, cfg, st, pooled); err != nil {
		return err
	}
	if stopped(st) {
		return errStopped
	}
	cfg.noDraft, st.NoDraft = true, true
	args, _ = startArgs(cfg, p)
	if err := st.respawn(h, nil, exe(cfg, "llama-server"), args...); err != nil {
		return err
	}
	fmt.Println("Loading the model...")
	return waitHealthy(ctx, st.serverURL(), st.Procs[h], noting)
}

var errStopped = errors.New("the pool was stopped by `llmpool stop` before the second load")

// stopped reports whether `llmpool stop` ended this start from another window:
// it removes the state file, or a later start has written its own.
func stopped(st *State) bool {
	now, err := loadState()
	return err == nil && (now == nil || !slices.Equal(now.Procs, st.Procs))
}

// readyAgain waits, after a load that failed, until the pool may be loaded
// again: a Mac has had time to take its memory back, and every worker answers.
func readyAgain(ctx context.Context, cfg *Config, st *State, pooled bool) error {
	mac := hasMac(cfg)
	if !pooled && !mac {
		return ctx.Err()
	}
	now := time.Now()
	wait := reloadAt(now, now, mac).Sub(now)
	fmt.Printf("Waiting %s first, so that every machine has its memory back.\n", wait)
	for end := now.Add(wait); time.Now().Before(end); {
		if stopped(st) {
			return errStopped
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(min(time.Second, time.Until(end))):
		}
	}
	if err := cfg.waitForMemory(ctx); err != nil {
		return err
	}
	if !pooled {
		return nil
	}
	for _, w := range cfg.Workers {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if ask(w) != answered {
			return fmt.Errorf("worker %q no longer answers after the failed load. Start `llmpool worker` again on that machine, then run `llmpool start`", w.Name)
		}
	}
	return nil
}

// bringUp starts local workers, checks that every worker is reachable and
// works out the split. Once ctx ends it starts nothing more.
func bringUp(ctx context.Context, cfg *Config, st *State) ([]Device, Plan, error) {
	if err := reachWorkers(ctx, cfg, st); err != nil {
		return nil, Plan{}, err
	}
	return planPool(ctx, cfg)
}

// reachWorkers starts local workers and the encrypted links, and checks that
// every worker is reachable. Once ctx ends it starts nothing more.
func reachWorkers(ctx context.Context, cfg *Config, st *State) error {
	if err := os.MkdirAll(stateDir(), 0o755); err != nil {
		return err
	}
	for i, w := range cfg.Workers {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if w.Local {
			if err := st.spawn("worker-"+w.Name, nil, exe(cfg, "ggml-rpc-server"), localWorkerArgs(w)...); err != nil {
				return fmt.Errorf("worker %q: %w", w.Name, err)
			}
		}
		if err := waitPort(ctx, w.Addr, 20*time.Second); err != nil {
			if ctx.Err() != nil {
				return err
			}
			if w.Local {
				return fmt.Errorf("worker %q did not come up; see %s", w.Name, filepath.Join(stateDir(), "worker-"+w.Name+".log"))
			}
			return fmt.Errorf("worker %q at %s is not reachable. Start it on that machine with `llmpool worker`", w.Name, w.Addr)
		}
		if w.Secret == "" {
			continue
		}
		// Try the secret from here: a wrong one would otherwise show up only as a
		// worker that offers no devices. loadConfig has checked that it is well formed.
		key, _ := parseSecret(w.Secret)
		c, err := dialSecure(w.Addr, key)
		if err != nil {
			return fmt.Errorf("worker %q at %s: %w", w.Name, w.Addr, err)
		}
		c.Close()
		// llama.cpp cannot encrypt, so it talks to a local process that does.
		self, err := os.Executable()
		if err != nil {
			return fmt.Errorf("worker %q: %w", w.Name, err)
		}
		port, err := freePort()
		if err != nil {
			return fmt.Errorf("worker %q: %w", w.Name, err)
		}
		via := net.JoinHostPort("127.0.0.1", port)
		if cfg.Supervise {
			if st.Tunnels == nil {
				st.Tunnels = map[string]string{}
			}
			st.Tunnels[w.Name] = via
		}
		env, args := tunnelArgs(w, via)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := st.spawn("tunnel-"+w.Name, env, self, args...); err != nil {
			return fmt.Errorf("worker %q: %w", w.Name, err)
		}
		if err := waitPort(ctx, via, 20*time.Second); err != nil {
			if ctx.Err() != nil {
				return err
			}
			return fmt.Errorf("the encrypted link to worker %q did not start; see %s", w.Name, filepath.Join(stateDir(), "tunnel-"+w.Name+".log"))
		}
		cfg.Workers[i].via = via
	}
	return nil
}

// planPool asks every device how much memory it has and works out the split.
// Each call watches the Macs afresh, so it can plan again for a running pool.
func planPool(ctx context.Context, cfg *Config) ([]Device, Plan, error) {
	devs, err := listDevices(ctx, cfg)
	if err != nil {
		return nil, Plan{}, err
	}
	cfg.guards = nil
	cfg.notes = cfg.useMemory(ctx, devs, readMemory)
	if ctx.Err() != nil {
		return nil, Plan{}, ctx.Err()
	}
	plan, err := makePlan(ctx, cfg, devs)
	return devs, plan, err
}

// localWorkerArgs is the rpc-server command line for a worker this machine starts.
func localWorkerArgs(w Worker) []string {
	host, port, _ := net.SplitHostPort(w.Addr)
	args := []string{"-H", host, "-p", port, "-d", strings.Join(w.Devices, ",")}
	if w.Threads > 0 {
		args = append(args, "-t", strconv.Itoa(w.Threads))
	}
	return args
}

// tunnelArgs is the environment and command line of the encrypted link to w.
// The secret goes in the environment: a command line can be read by other users.
func tunnelArgs(w Worker, via string) (env, args []string) {
	return []string{"LLMPOOL_SECRET=" + w.Secret}, []string{"tunnel", "-listen", via, "-to", w.Addr}
}

func printPlan(cfg *Config, devs []Device, p Plan) {
	fmt.Printf("%s: %d layers, context %d\n", filepath.Base(cfg.Model), p.Total, cfg.Ctx)
	for i, d := range devs {
		if i >= len(p.Devices) {
			fmt.Printf("  %-18s not needed\n", d.Label)
			continue
		}
		fmt.Printf("  %-18s %3d layers   (%d MiB free, keeping %d MiB spare)\n", d.Label, p.Layers[i], d.FreeMiB, cfg.margin(d.Label))
	}
	for _, note := range cfg.notes {
		fmt.Println("  " + note)
	}
	if n := p.HostLayers(); n > 0 {
		fmt.Printf("  %-18s %3d layers   WARNING: these fit on no device and will run from this machine's RAM\n", "this machine's CPU", n)
		// The fitter keeps a mixture-of-experts model's experts in RAM, not whole layers.
		if spill, ok := spillBytes(cfg.Model, n, p.Total); ok && p.CPUExperts == 0 {
			fmt.Println("  " + spillAdvice(spill))
			if name, sure, ok := smallerSibling(cfg.Model); ok && sure {
				fmt.Printf("  Faster choice: %s, in the same folder, is a smaller, more compressed copy of this model. It is likely to fit with fewer or no layers on the processor, and its answers can differ slightly. llmpool uses \"model\" in llmpool.json until you change it.\n", name)
			} else if ok {
				fmt.Printf("  Possibly faster: %s, in the same folder, may be a smaller, more compressed copy of this model: its architecture, size label and layer count are the same, under another name. Check that it is the model you want before you switch. llmpool uses \"model\" in llmpool.json until you change it.\n", name)
			}
		}
	}
	if p.CPUExperts > 0 {
		fmt.Printf("  %-18s %3d layers' experts, from RAM. Each token reads only a few experts, so these cost far less than whole layers.\n", "this machine's CPU", p.CPUExperts)
	}
	if note := moeAdvice(p); note != "" {
		fmt.Println("  " + note)
	}
	if p.Saved > 0 {
		layers := "layers"
		if p.Saved == 1 {
			layers = "layer"
		}
		fmt.Printf("  A smaller processing batch (-ub %s) made room for %d more %s on the devices above. Long prompts are read a little slower.\n", smallBatch, p.Saved, layers)
	}
}

// spillBytes is the size of the layers left on the host's processor, which
// llama.cpp takes from the start of the model. Blocks differ in size, so it
// sums theirs; without a readable tensor table it takes every layer as the
// same size.
func spillBytes(path string, hostLayers, total int) (int64, bool) {
	info, err := os.Stat(path)
	if err != nil || total == 0 {
		return 0, false
	}
	blocks, err := blockBytes(path)
	if err != nil || len(blocks) == 0 {
		return int64(float64(info.Size()) * float64(hostLayers) / float64(total)), true
	}
	var sum int64
	for _, b := range blocks[:min(hostLayers, len(blocks))] {
		sum += b
	}
	return sum, true
}

// spillAdvice says how much of the model, spill bytes, fits on no device.
func spillAdvice(spill int64) string {
	gb := float64(spill) / 1e9
	return fmt.Sprintf("About %.1f GB of the model fits on no device. A model file about that much smaller would leave nothing on the processor, and a smaller \"ctx\" makes some room too. `llmpool plan` shows the result of either without loading the model.", gb)
}

// smallerSibling names another file in the model's folder that is the same
// model in less space. sure means the files' metadata give the same
// architecture, layer count, name, size label and fine-tune: a base model
// beside its instruct one shares the rest. Without it only architecture, layer
// count, size label and fine-tune agree and the names differ, as copies from
// two uploaders do. Of several it names the largest, the least changed from the
// model, and a sure one first. The first part of a split file is not a whole
// model, and a file whose weights cannot be placed, such as a partial
// download, cannot be loaded; both are passed over.
func smallerSibling(path string) (name string, sure, ok bool) {
	id := func(p string) (exact, loose string, ok bool) {
		if parts, _, _ := metaUint(p, "split.count"); parts > 1 {
			return "", "", false
		}
		arch, _, err := metaString(p, "general.architecture")
		blocks, berr := blockCount(p)
		if err != nil || berr != nil {
			return "", "", false
		}
		base, found, _ := metaString(p, "general.basename")
		if !found {
			base, _, _ = metaString(p, "general.name")
		}
		label, _, _ := metaString(p, "general.size_label")
		tune, _, _ := metaString(p, "general.finetune")
		if base != "" {
			exact = fmt.Sprintf("%s\x00%d\x00%s\x00%s\x00%s", arch, blocks, base, label, tune)
		}
		if label != "" {
			loose = fmt.Sprintf("%s\x00%d\x00%s\x00%s", arch, blocks, label, tune)
		}
		return exact, loose, exact != "" || loose != ""
	}
	self, err := os.Stat(path)
	exact, loose, ok := id(path)
	if err != nil || !ok {
		return "", false, false
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	var best, alt string
	var bestSize, altSize int64
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() || !strings.EqualFold(filepath.Ext(e.Name()), ".gguf") ||
			info.Size() >= self.Size() || info.Size() <= bestSize && info.Size() <= altSize {
			continue
		}
		file := filepath.Join(filepath.Dir(path), e.Name())
		gotExact, gotLoose, ok := id(file)
		sure := false
		switch {
		case !ok:
			continue
		case exact != "" && gotExact == exact:
			if info.Size() <= bestSize {
				continue
			}
			sure = true
		case loose != "" && gotLoose == loose && info.Size() > altSize:
		default:
			continue
		}
		if _, err := blockBytes(file); err != nil {
			continue
		}
		if sure {
			best, bestSize = e.Name(), info.Size()
		} else {
			alt, altSize = e.Name(), info.Size()
		}
	}
	if best != "" {
		return best, true, true
	}
	return alt, false, alt != ""
}

// moeAdvice is for a mixture-of-experts model spread over workers. Such a model
// reads little per token, so the trip over the network can cost more than the
// layers it moves: Qwen3.6-35B-A3B generated at 10.5 tokens per second on the
// test pair and 16.7 on the PC alone (2026-11-30), though the pair read
// prompts faster.
func moeAdvice(p Plan) string {
	if p.CPUExperts == 0 {
		return ""
	}
	for i, d := range p.Devices {
		// A worker's device can be in the plan with no layers on it.
		if strings.Contains(d.Label, "/") && i < len(p.Layers) && p.Layers[i] > 0 {
			return "A mixture-of-experts model can generate faster on this machine alone, where no token waits on the network, though it then reads prompts more slowly. A copy of llmpool.json with no workers tries that."
		}
	}
	return ""
}

// apiURL is where this machine can reach the server it started.
func apiURL(cfg *Config) string {
	host, port, _ := net.SplitHostPort(cfg.Listen)
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port)
}

func refuseIfRunning() error {
	st, _ := loadState()
	if st == nil || !st.anyAlive() {
		return nil
	}
	if _, waiting := st.restarting(); waiting {
		return errors.New("the pool's supervisor is waiting to start llama-server again (`llmpool status` says for what); run `llmpool stop` first")
	}
	return errors.New("the pool is already running; run `llmpool stop` first")
}

// draftArgs switches on speculative decoding when the model file carries its
// own draft layer. Drafting is for one request at a time: with several slots it
// costs more memory and the pool produces more without it. A --spec-type in
// server_args replaces this choice, because llama-server ignores a second one.
func draftArgs(cfg *Config, p Plan) []string {
	n, _, _ := metaUint(cfg.Model, ".nextn_predict_layers")
	if n == 0 || cfg.noDraft || cfg.Parallel > 1 || slices.Contains(cfg.ServerArgs, "--spec-type") {
		return nil
	}
	// No confidence gate: drafts of one length let llama.cpp reuse the previous
	// trip's compute graph, which a pool needs more than it needs fewer checks.
	// Against a 50% gate on the test pair: prose 7 to 28% faster, code 2 to 7%
	// (2026-11-30).
	args := []string{"--spec-type", "draft-mtp", "--spec-draft-p-min", "0"}
	// Each extra drafted token is checked by every layer, and the host's processor
	// is where that costs most. Drafting 5 instead of llama.cpp's 3, on the test
	// pair: with 4 layers on the processor, code 27% faster and prose 6% slower;
	// with 18 there, code 18% faster and prose 13% slower (2026-11-30).
	if p.HostLayers() <= deepDraftHostLayers {
		args = append(args, "--spec-draft-n-max", "5")
	}
	return args
}

const deepDraftHostLayers = 4

// noHostArgs lets llama.cpp repack the weights of the layers on this machine's
// processor into its faster layout, which it skips when a graphics card is
// present. Drafting checks several tokens per trip, and that is what the repack
// speeds up: on the test pair, with 17 layers on the processor, each trip took
// 404 ms instead of 449 and generation was 8% faster, but prompts were read 18%
// slower and the server kept 2.9 GB more of its own memory (2026-11-30).
func noHostArgs(cfg *Config, p Plan, drafting bool) []string {
	if !drafting || p.HostLayers() == 0 || slices.Contains(cfg.ServerArgs, "--no-host") {
		return nil
	}
	return []string{"--no-host"}
}

// startArgs is the whole llama-server command line for a plan, and whether it
// drafts. The supervisor starts llama-server again with the same line.
func startArgs(cfg *Config, plan Plan) ([]string, bool) {
	host, port, _ := net.SplitHostPort(cfg.Listen)
	if cfg.upstream != "" {
		host, port, _ = net.SplitHostPort(cfg.upstream)
	}
	if host == "" {
		host = "0.0.0.0" // "listen": ":PORT"; llama-server would be given an empty --host
	}
	args := []string{"-m", cfg.Model, "--host", host, "--port", port}
	split := plan.Args
	if workersUsed(cfg, plan) {
		// With layers on another machine, every context checkpoint is pulled
		// back over the network while a prompt is read.
		args = append(args, "--rpc", rpcList(cfg), "--ctx-checkpoints", "0")
	} else {
		split = hostDevices(plan.Args)
	}
	args = append(args, split...)
	args = append(args, "-np", strconv.Itoa(cfg.Parallel))
	// Batches (draft checks, prompts) are limited by arithmetic and gain from
	// every logical core; single tokens are not. A Mac's extra cores are slow ones.
	if runtime.GOOS != "darwin" {
		args = append(args, "-tb", strconv.Itoa(runtime.NumCPU()))
	}
	d := draftArgs(cfg, plan)
	args = append(args, d...)
	args = append(args, noHostArgs(cfg, plan, d != nil)...)
	if cfg.needsKey() {
		args = append(args, "--api-key-file", keyPath())
	}
	args = append(args, cfg.ServerArgs...)
	return args, d != nil
}

// workersUsed reports whether any worker's device holds part of the model:
// layers in the plan, or tensors its -ot rules send there. A split pinned in
// server_args, or a plan with no device of this machine, counts as using them.
func workersUsed(cfg *Config, p Plan) bool {
	if slices.ContainsFunc(cfg.ServerArgs, func(a string) bool {
		return slices.Contains([]string{"-ts", "--tensor-split", "-ot", "--override-tensor", "-mg", "--main-gpu", "-sm", "--split-mode"}, a)
	}) {
		return len(cfg.Workers) > 0
	}
	ot := ""
	if i := slices.Index(p.Args, "-ot"); i >= 0 && i+1 < len(p.Args) {
		ot = p.Args[i+1]
	}
	local := false
	for i, d := range p.Devices {
		if !strings.HasPrefix(d.ID, "RPC") {
			local = true
		} else if i < len(p.Layers) && p.Layers[i] > 0 || strings.Contains(ot, "="+d.ID) {
			return true
		}
	}
	return len(cfg.Workers) > 0 && !local
}

// hostDevices removes the workers' devices, which hold nothing, from a split's
// -dev list and their entries from -ts, which follows the same order. Without
// --rpc llama-server does not know their names.
func hostDevices(split []string) []string {
	out := slices.Clone(split)
	d, t := slices.Index(out, "-dev"), slices.Index(out, "-ts")
	if d < 0 || d+1 >= len(out) {
		return out
	}
	ids := strings.Split(out[d+1], ",")
	var ts []string
	if t >= 0 && t+1 < len(out) {
		ts = strings.Split(out[t+1], ",")
	}
	var keepIDs, keepTS []string
	for i, id := range ids {
		if strings.HasPrefix(id, "RPC") {
			continue
		}
		keepIDs = append(keepIDs, id)
		if len(ts) == len(ids) {
			keepTS = append(keepTS, ts[i])
		}
	}
	out[d+1] = strings.Join(keepIDs, ",")
	if keepTS != nil {
		out[t+1] = strings.Join(keepTS, ",")
	}
	return out
}

func cmdStart(cfg *Config) error {
	if err := refuseIfRunning(); err != nil {
		return err
	}
	began := time.Now()
	st := &State{URL: apiURL(cfg), Model: cfg.Model}
	// What this start runs is detached and does not get a Ctrl+C, so without
	// this one at any point would leave it running. ctx is checked before each
	// process is started.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if cfg.Supervise {
		st.Config = cfg.path
	}
	if cfg.Relay {
		port, err := freePort()
		if err != nil {
			return fmt.Errorf("relay: %w", err)
		}
		cfg.upstream = net.JoinHostPort("127.0.0.1", port)
		st.Upstream = cfg.upstream
	}
	if cfg.needsKey() {
		if err := makeKey(keyPath()); err != nil {
			return fmt.Errorf("API key: %w", err)
		}
		st.KeyFile = keyPath()
	}
	devs, plan, err := bringUp(ctx, cfg, st)
	if err != nil {
		stopAll(st)
		if ctx.Err() != nil {
			return errInterrupted
		}
		return err
	}
	printPlan(cfg, devs, plan)
	printHeld(cfg, devs, plan)
	pooled := workersUsed(cfg, plan)
	if len(cfg.Workers) > 0 && !pooled {
		// Local workers and encrypted links were started only to ask for memory.
		stopAll(st)
		st.Procs, st.Tunnels = nil, nil
		fmt.Println("The model fits on this machine, so the workers are not used.")
	}

	args, drafting := startArgs(cfg, plan)
	if drafting {
		fmt.Println("This model file has a draft layer: speculative decoding is on.")
	}
	for _, line := range keyLines(cfg) {
		fmt.Println(line)
	}
	if err := cfg.waitForMemory(ctx); err != nil {
		stopAll(st)
		if ctx.Err() != nil {
			return errInterrupted
		}
		return err
	}
	if err := loadModel(ctx, cfg, plan, st, args, drafting, pooled); err != nil {
		if errors.Is(err, errStopped) {
			return err // all is ended already, and the state file may be a later start's
		}
		stopAll(st)
		if ctx.Err() != nil {
			return errInterrupted
		}
		return err
	}
	if cfg.Relay {
		if ctx.Err() != nil {
			stopAll(st)
			return errInterrupted
		}
		if err := startRelay(cfg, st); err != nil {
			stopAll(st)
			return fmt.Errorf("the relay did not start: %w. Everything was stopped; run `llmpool start` again, or set \"relay\" to false", err)
		}
	}
	// The supervisor waits for lost workers; with none in use it has no job.
	supervised := cfg.Supervise && (pooled || len(cfg.Workers) == 0)
	if supervised {
		if ctx.Err() != nil {
			stopAll(st)
			return errInterrupted
		}
		if err := startSupervisor(cfg, st); err != nil {
			stopAll(st)
			return fmt.Errorf("the supervisor did not start: %w. Everything was stopped; run `llmpool start` again, or set \"supervise\" to false", err)
		}
	}
	// A Ctrl+C during the last start is seen here. stop ends ctx too, so it
	// comes after; from then on the pool runs on.
	if ctx.Err() != nil {
		stopAll(st)
		return errInterrupted
	}
	stop()
	fmt.Printf("Ready after %s\n  chat page:   %s\n  OpenAI API:  %s/v1\n  logs:        %s\n",
		time.Since(began).Round(time.Second), st.URL, st.URL, stateDir())
	if supervised {
		fmt.Println("  supervised:  llama-server starts again by itself once a lost worker answers")
	}
	if cfg.Relay {
		fmt.Println("  relay:       on; a system message that is not first in a chat request is moved to the start")
	}
	return nil
}

var errInterrupted = errors.New("interrupted; everything this start had begun is stopped again")

// startSupervisor starts `llmpool supervise`, which outlives this command.
func startSupervisor(cfg *Config, st *State) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	// Left by a stop that was cut short, the marker would end the supervisor at once.
	os.Remove(stoppingPath())
	return st.spawn("supervise", nil, self, "supervise", "-config", cfg.path)
}

// cmdPlan shows the split without loading the model. Local workers run only
// long enough to report their memory.
func cmdPlan(cfg *Config) error {
	if err := refuseIfRunning(); err != nil {
		return err
	}
	st := &State{}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	devs, plan, err := bringUp(ctx, cfg, st)
	stopAll(st)
	if ctx.Err() != nil {
		return errors.New("interrupted; the workers and links this plan started are stopped again")
	}
	if err != nil {
		return err
	}
	printPlan(cfg, devs, plan)
	printHeld(cfg, devs, plan)
	return nil
}

func cmdStop() error {
	st, err := loadState()
	if err != nil {
		return err
	}
	if st == nil {
		fmt.Println("Nothing to stop.")
		return nil
	}
	if i := st.find("supervise"); i >= 0 {
		if st, err = stopSupervisor(st, st.Procs[i]); err != nil {
			return err
		}
		defer os.Remove(stoppingPath())
	}
	stopAll(st)
	fmt.Println("Stopped.")
	return nil
}

// supervisorGrace is how long stop lets the supervisor end by itself before it
// kills it: three of its rounds, or one wait between asking the workers.
// Tests shorten it.
var supervisorGrace = 6 * time.Second

// stopSupervisor ends the supervisor before anything else, so it cannot start
// llama-server again behind stop's back, and returns the state as the
// supervisor left it: it may have just replaced llama-server.
func stopSupervisor(st *State, sup Proc) (*State, error) {
	if err := os.WriteFile(stoppingPath(), nil, 0o644); err != nil {
		return nil, err
	}
	// Killed at once, it could be between starting a process and recording it.
	// It looks for the marker every supervisePoll and after each start, so it
	// mostly ends by itself in this time.
	for deadline := time.Now().Add(supervisorGrace); alive(sup) && time.Now().Before(deadline); {
		time.Sleep(200 * time.Millisecond)
	}
	if alive(sup) {
		if proc, err := os.FindProcess(sup.PID); err == nil {
			proc.Kill()
		}
	}
	for deadline := time.Now().Add(10 * time.Second); alive(sup); time.Sleep(200 * time.Millisecond) {
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("the supervisor (pid %d) did not end. End that process yourself, then run `llmpool stop` again", sup.PID)
		}
	}
	if now, err := loadState(); err == nil && now != nil {
		return now, nil
	}
	return st, nil
}

// cmdStatus shows what is running; showKey also prints the pool's API key.
func cmdStatus(showKey bool) error {
	st, err := loadState()
	if err != nil {
		return err
	}
	if st == nil {
		fmt.Println("Not running.")
		return nil
	}
	supervised := st.find("supervise") >= 0
	for _, p := range st.Procs {
		label := p.Name
		switch {
		case p.role() == "relay":
			label = "relay"
		case supervised:
			label = procLabel(p, st.Procs)
		}
		if name, rssKB, ok := procInfo(p.PID); ok && sameProgram(name, p.Name) {
			fmt.Printf("  %-18s running, %d MiB in memory (pid %d)\n", label, rssKB/1024, p.PID)
		} else {
			fmt.Printf("  %-18s NOT RUNNING; see %s\n", label, p.Log)
		}
	}
	news, restarting := st.restarting()
	why := st.lostWorker()
	if restarting {
		fmt.Println("  restarting: " + news)
	} else if why != "" {
		fmt.Println("  " + why)
	}
	key, err := st.apiKey()
	if err != nil {
		return err
	}
	switch {
	case showKey && key != "":
		fmt.Printf("  API key:   %s\n", key)
	case showKey:
		fmt.Println("  llmpool gave this pool no API key")
	}
	// Asked now, a relay still running in front would make it look as if loading.
	if h := st.find("host"); h >= 0 && !alive(st.Procs[h]) {
		line := fmt.Sprintf("  %s is not answering: llama-server is not running.", st.URL)
		if !restarting && why == "" {
			line += " Run `llmpool stop`, then `llmpool start`."
		}
		fmt.Println(line)
		return nil
	}
	// No key: /health needs none, and a key sent to whatever holds the port would be given away.
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get(st.URL + "/health")
	if err != nil {
		fmt.Printf("  %s is not answering\n", st.URL)
		return nil
	}
	resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
		fmt.Printf("  %s is ready (%s)\n", st.URL, filepath.Base(st.Model))
	default:
		fmt.Printf("  %s is still loading\n", st.URL)
	}
	return nil
}

// procLabel names a process for status: by its program, or by its role when
// another process runs the same program, as the supervisor and every
// encrypted link are all llmpool itself.
func procLabel(p Proc, all []Proc) string {
	for _, q := range all {
		if q.Name == p.Name && q.Log != p.Log {
			return p.role()
		}
	}
	return p.Name
}

// rpcGaveUp is what llama.cpp's RPC client prints before it ends llama-server,
// which it does as soon as a worker stops answering.
const rpcGaveUp = "Remote RPC server crashed or returned malformed response"

// lostWorker explains a pool that stopped because a worker went away, or
// returns "" if llama-server is running or ended for another reason.
func (s *State) lostWorker() string {
	for _, p := range s.Procs {
		if p.Name != "llama-server" || alive(p) {
			continue
		}
		if logTailHas(p.Log, rpcGaveUp) {
			return "llama-server stopped because a worker stopped answering. Start `llmpool worker` again on any helper machine where it is no longer running, then run `llmpool stop` and `llmpool start`."
		}
	}
	return ""
}

// logTailHas reports whether text appears in the last 64 KiB of a log.
func logTailHas(path, text string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	const window = 64 << 10
	if info, err := f.Stat(); err == nil && info.Size() > window {
		f.Seek(-window, io.SeekEnd)
	}
	tail, _ := io.ReadAll(f)
	return strings.Contains(string(tail), text)
}

// cmdWorker runs rpc-server in the foreground on a helper machine. Ctrl+C stops it.
func cmdWorker(llamaDir, listen, devices, allow, closing string, threads int, cache, secret, showSecret, newSecret, awake bool) error {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return fmt.Errorf("-listen: %w", err)
	}
	allowed, err := parseAllow(allow)
	if err != nil {
		return err
	}
	if err := checkLlama(llamaDir, "ggml-rpc-server", "pass -llama DIR"); err != nil {
		return err
	}
	// -new-secret takes the port before it replaces the secret, so a worker
	// already running there does not lose its secret to a start that fails.
	// -show-secret does not: it is used to read the secret while the worker runs.
	var guard net.Listener
	if newSecret {
		if at := answersOn(listen); at != "" {
			return fmt.Errorf("something on this machine already answers on port %s, at %s.\nThe secret was not changed. If that is a worker, stop it first, then start again with -new-secret", port, at)
		}
		if guard, err = net.Listen("tcp", listen); err != nil {
			return fmt.Errorf("%w\nThe secret was not changed. Stop the worker that runs on this port first, then start again with -new-secret", err)
		}
	}
	// After the checks above, so a mistyped option does not cost the old secret.
	key, show, err := secretForWorker(filepath.Join(stateDir(), "worker-secret"), secret, showSecret, newSecret)
	if err != nil {
		if guard != nil {
			guard.Close()
		}
		return err
	}
	if newSecret {
		fmt.Println("This worker has a new secret: a host with the old one is refused until its llmpool.json has the line with the new one.")
	}
	// Before anything is lent, so the host's plan counts what closing gives back.
	if closing != "" {
		closePrograms(os.Stdout, closing, runtime.GOOS)
	}
	if held, ok := localHeld(); ok {
		for _, line := range workerHeld(held, runtime.GOOS == "darwin", closing == "") {
			fmt.Println(line)
		}
	}
	if devs := announce(llamaDir, listen, devices, allowed, hex.EncodeToString(key), show); devs != nil {
		// A second worker on this machine finds the port taken and is simply
		// not listed; the line it printed still works.
		if conn, err := net.ListenPacket("udp4", fmt.Sprintf(":%d", discoveryPort)); err == nil {
			held := &answerCache[[]Held]{read: localHeld, now: time.Now, keep: heldCacheFor}
			mem := &answerCache[Memory]{read: localMemory, now: time.Now, keep: memCacheFor}
			// The answer says that a secret is needed, never what it is.
			go answerProbes(conn, workerEntry(hostName(), listen, devs, "", key != nil, recordedBuild(llamaDir)), allowed, mem.get, held.get)
		}
	}

	var open func(net.Conn) (net.Conn, error)
	if allowed != nil || key != nil {
		// rpc-server can neither refuse a caller nor encrypt, so it listens on
		// this machine only and llmpool passes on the connections it accepts:
		// those from -allow addresses, and with -secret only over the encrypted
		// link and only from a host that knows the secret.
		if key != nil {
			if open, err = secureServer(key, 10*time.Second); err != nil {
				return err
			}
		}
		if guard == nil {
			if guard, err = net.Listen("tcp", listen); err != nil {
				return err
			}
		}
		host = "127.0.0.1"
		if port, err = freePort(); err != nil {
			return err
		}
	}

	if host == "" {
		host = "0.0.0.0" // -listen :PORT; rpc-server would be given an empty -H
	}
	args := []string{"-H", host, "-p", port}
	if devices != "" {
		args = append(args, "-d", devices)
	}
	if threads > 0 {
		args = append(args, "-t", strconv.Itoa(threads))
	}
	if cache {
		args = append(args, "-c")
	}
	if awake {
		// Lid switches are handled apart from sleep requests, on every system.
		if err := keepAwake(); err != nil {
			fmt.Fprintf(os.Stderr, "WARNING: this machine could not be kept awake (%v), so it may sleep while lent. A closed lid sleeps it anyway.\n", err)
		} else {
			fmt.Println("This machine is kept awake while the worker runs. A closed lid still sleeps it.")
		}
	}
	// Without this, rpc-server dies of SIGPIPE when the host vanishes
	// mid-transfer. An ignored signal stays ignored in the child.
	signal.Ignore(syscall.SIGPIPE)
	cmd := exec.Command(exe(&Config{LlamaDir: llamaDir}, "ggml-rpc-server"), args...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if guard == nil {
		return cmd.Run()
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	// A slow start must not leave the guard unserved for good: this waits
	// for as long as rpc-server runs.
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	go func() {
		backend := net.JoinHostPort(host, port)
		for said := false; waitPort(ctx, backend, 20*time.Second) != nil; said = true {
			if ctx.Err() != nil {
				return
			}
			if !said {
				fmt.Println("The worker is still waiting for rpc-server to start.")
			}
		}
		serveGuard(guard, backend, allowed, open)
	}()
	return cmd.Wait()
}

// answersOn returns an address of this machine where something already takes
// connections on listen's port, or "". Windows and macOS let a second program
// listen on 127.0.0.1 beside one on 0.0.0.0, so getting the port does not show
// that no worker runs on it.
func answersOn(listen string) string {
	host, port, _ := net.SplitHostPort(listen)
	hosts := []string{"127.0.0.1", "::1"}
	if ip := net.ParseIP(host); ip != nil && !ip.IsUnspecified() {
		hosts = append(hosts, ip.String())
	}
	own, _ := net.InterfaceAddrs()
	for _, a := range own {
		// A link-local address cannot be dialled without its interface's name.
		if n, ok := a.(*net.IPNet); ok && !n.IP.IsLinkLocalUnicast() && !slices.Contains(hosts, n.IP.String()) {
			hosts = append(hosts, n.IP.String())
		}
	}
	answers := make([]bool, len(hosts))
	var wg sync.WaitGroup
	for i, h := range hosts {
		wg.Go(func() {
			// Short, and all at once: Windows takes seconds to say that nothing listens.
			if conn, err := net.DialTimeout("tcp", net.JoinHostPort(h, port), 500*time.Millisecond); err == nil {
				conn.Close()
				answers[i] = true
			}
		})
	}
	wg.Wait()
	if i := slices.Index(answers, true); i >= 0 {
		return net.JoinHostPort(hosts[i], port)
	}
	return ""
}

// announce tells whoever started the worker how the host can reach it. It
// returns the devices the worker lends, or nil when no other machine can use it.
// secret is the worker's secret in hex, or "" without -secret. It is printed
// only with showSecret, so that it does not end up in every log of every start.
// With showSecret it is always printed, also when there is no whole line to
// print: the next start takes a secret it finds as already shown.
func announce(llamaDir, listen, devices string, allowed []net.IP, secret string, showSecret bool) []string {
	host, port, _ := net.SplitHostPort(listen)
	ip := net.ParseIP(host)
	addrs := lanAddrs()
	secretAlone := func() {
		if secret != "" && showSecret {
			fmt.Printf("This worker's secret, for its line in llmpool.json on the host: \"secret\":\"%s\"\n", secret)
		}
	}
	if !reachable(listen) {
		fmt.Println("This worker accepts connections from this machine only.")
		if len(addrs) > 0 {
			fmt.Printf("To lend it to another computer, start it with -listen ADDRESS:%s, where ADDRESS is this machine's: %s\n",
				port, strings.Join(addrs, " or "))
		}
		secretAlone()
		return nil
	}
	if allowed == nil && secret == "" {
		fmt.Fprintln(os.Stderr, openWarning(listen))
	}
	if allowed != nil {
		names := make([]string, len(allowed))
		for i, a := range allowed {
			names[i] = a.String()
		}
		fmt.Printf("Only this machine and %s can connect to this worker.\n", strings.Join(names, ", "))
	}
	if secret != "" {
		fmt.Println("The link to this worker is encrypted, and only a host with its secret can use it.")
	}

	devs := strings.Split(devices, ",")
	if devices == "" {
		devs = localDevices(llamaDir)
	}
	if len(devs) == 0 {
		secretAlone()
		return nil
	}
	// No host, as in -listen :50052, listens on every address too.
	guessed := (host == "" || ip != nil && ip.IsUnspecified()) && len(addrs) > 0
	shown := listen
	if guessed {
		shown = net.JoinHostPort(addrs[0], port)
	}
	if secret != "" && !showSecret {
		fmt.Printf("To add this worker by hand, put this in \"workers\" in llmpool.json, with the \"secret\" this worker printed when it first started:\n  %s\n", workerEntry(hostName(), shown, devs, "", false, ""))
		fmt.Println("The secret is left out here so it does not land in logs. To print the line with it again, start the worker with -show-secret.")
	} else {
		fmt.Printf("`llmpool init` on the host looks for this worker on the network. To add it by hand, put this in \"workers\" in llmpool.json:\n  %s\n", workerEntry(hostName(), shown, devs, secret, false, ""))
	}
	if guessed && len(addrs) > 1 {
		fmt.Printf("This machine has more than one address. If the host cannot connect, use %s in that line instead.\n", strings.Join(addrs[1:], " or "))
	}
	return devs
}

// openWarning is what a worker with neither -allow nor -secret says about who can use it.
func openWarning(listen string) string {
	return "WARNING: llama.cpp's rpc-server has no password. Anyone who can reach " + listen +
		" can use this machine. Only do this on a network you trust, or pass -secret to encrypt the link, or -allow with your host's address."
}

// workerEntry is the line for "workers" in llmpool.json. locked and build are
// for the answer to a network search, which says a secret is needed but never
// what it is, and which llama.cpp build the worker runs.
func workerEntry(name, addr string, devices []string, secret string, locked bool, build string) string {
	entry, _ := json.Marshal(struct {
		Name    string   `json:"name"`
		Addr    string   `json:"addr"`
		Devices []string `json:"devices"`
		Secret  string   `json:"secret,omitempty"`
		Locked  bool     `json:"locked,omitempty"`
		Build   string   `json:"build,omitempty"`
	}{name, addr, devices, secret, locked, build})
	return string(entry)
}

// localDevices names what this machine's rpc-server lends by default: its
// GPUs, or the CPU if it has none. It returns nil if llama.cpp cannot be asked.
func localDevices(llamaDir string) []string {
	out, err := exec.Command(exe(&Config{LlamaDir: llamaDir}, "llama-server"), "--list-devices").CombinedOutput()
	if err != nil {
		return nil
	}
	var ids []string
	for _, d := range parseDevices(string(out)) {
		ids = append(ids, d.ID)
	}
	if len(ids) == 0 {
		return []string{"CPU"}
	}
	return ids
}

func lanAddrs() []string {
	var out []string
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && n.IP.IsPrivate() {
			out = append(out, n.IP.String())
		}
	}
	return out
}

func hostName() string {
	name, _ := os.Hostname()
	name, _, _ = strings.Cut(strings.ToLower(name), ".")
	if name == "" {
		return "worker"
	}
	return name
}
