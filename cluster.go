package main

import (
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
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Proc is a background process this machine started for the pool.
type Proc struct {
	Name string `json:"name"` // checked before killing, so a reused PID is never hit
	PID  int    `json:"pid"`
	Log  string `json:"log"`
}

// State is what start leaves on disk so stop, status and bench can find the pool.
type State struct {
	URL   string `json:"url"`
	Model string `json:"model"`
	Procs []Proc `json:"procs"`
}

func stateDir() string {
	base, err := os.UserCacheDir()
	if err != nil {
		base = os.TempDir()
	}
	return filepath.Join(base, "llmpool")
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
	return os.WriteFile(statePath(), data, 0o644)
}

// spawn starts a detached process and records it at once, so stop can clean
// up even after an interrupted start. env adds variables to this process's own.
func (s *State) spawn(logName string, env []string, prog string, args ...string) error {
	logPath := filepath.Join(stateDir(), logName+".log")
	logFile, err := os.Create(logPath)
	if err != nil {
		return err
	}
	defer logFile.Close()

	cmd := exec.Command(prog, args...)
	cmd.Stdout, cmd.Stderr = logFile, logFile
	if env != nil {
		cmd.Env = append(os.Environ(), env...)
	}
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	name := strings.TrimSuffix(filepath.Base(prog), ".exe")
	s.Procs = append(s.Procs, Proc{Name: name, PID: cmd.Process.Pid, Log: logPath})
	cmd.Process.Release()
	return s.save()
}

func alive(p Proc) bool {
	name, _, ok := procInfo(p.PID)
	return ok && strings.Contains(name, p.Name)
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

func waitPort(addr string, timeout time.Duration) error {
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
		time.Sleep(300 * time.Millisecond)
	}
}

// waitHealthy has no time limit: a large model sent over a slow link can take
// many minutes. It gives up only if the server process dies.
func waitHealthy(url string, host Proc) error {
	client := &http.Client{Timeout: 2 * time.Second}
	for {
		if resp, err := client.Get(url + "/health"); err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
		}
		if !alive(host) {
			log, _ := os.ReadFile(host.Log)
			return fmt.Errorf("llama-server exited while loading. Last lines of %s:\n%s", host.Log, tail(string(log), 15))
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// bringUp starts local workers, checks that every worker is reachable and
// works out the split.
func bringUp(cfg *Config, st *State) ([]Device, Plan, error) {
	if err := os.MkdirAll(stateDir(), 0o755); err != nil {
		return nil, Plan{}, err
	}
	for i, w := range cfg.Workers {
		if w.Local {
			host, port, _ := net.SplitHostPort(w.Addr)
			args := []string{"-H", host, "-p", port, "-d", strings.Join(w.Devices, ",")}
			if w.Threads > 0 {
				args = append(args, "-t", strconv.Itoa(w.Threads))
			}
			if err := st.spawn("worker-"+w.Name, nil, exe(cfg, "ggml-rpc-server"), args...); err != nil {
				return nil, Plan{}, fmt.Errorf("worker %q: %w", w.Name, err)
			}
		}
		if err := waitPort(w.Addr, 20*time.Second); err != nil {
			if w.Local {
				return nil, Plan{}, fmt.Errorf("worker %q did not come up; see %s", w.Name, filepath.Join(stateDir(), "worker-"+w.Name+".log"))
			}
			return nil, Plan{}, fmt.Errorf("worker %q at %s is not reachable. Start it on that machine with `llmpool worker`", w.Name, w.Addr)
		}
		if w.Secret == "" {
			continue
		}
		// Try the secret from here: a wrong one would otherwise show up only as a
		// worker that offers no devices. loadConfig has checked that it is well formed.
		key, _ := parseSecret(w.Secret)
		c, err := dialSecure(w.Addr, key)
		if err != nil {
			return nil, Plan{}, fmt.Errorf("worker %q at %s: %w", w.Name, w.Addr, err)
		}
		c.Close()
		// llama.cpp cannot encrypt, so it talks to a local process that does.
		self, err := os.Executable()
		if err != nil {
			return nil, Plan{}, fmt.Errorf("worker %q: %w", w.Name, err)
		}
		port, err := freePort()
		if err != nil {
			return nil, Plan{}, fmt.Errorf("worker %q: %w", w.Name, err)
		}
		via := net.JoinHostPort("127.0.0.1", port)
		// The secret goes in the environment: a command line can be read by other users.
		if err := st.spawn("tunnel-"+w.Name, []string{"LLMPOOL_SECRET=" + w.Secret}, self, "tunnel", "-listen", via, "-to", w.Addr); err != nil {
			return nil, Plan{}, fmt.Errorf("worker %q: %w", w.Name, err)
		}
		if err := waitPort(via, 20*time.Second); err != nil {
			return nil, Plan{}, fmt.Errorf("the encrypted link to worker %q did not start; see %s", w.Name, filepath.Join(stateDir(), "tunnel-"+w.Name+".log"))
		}
		cfg.Workers[i].via = via
	}
	devs, err := listDevices(cfg)
	if err != nil {
		return nil, Plan{}, err
	}
	cfg.notes = cfg.useMemory(devs, readMemory)
	plan, err := makePlan(cfg, devs)
	return devs, plan, err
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
		// The advice takes every layer as the same size, which a mixture-of-experts model is not.
		if info, err := os.Stat(cfg.Model); err == nil && p.CPUExperts == 0 {
			fmt.Println("  " + spillAdvice(info.Size(), n, p.Total))
		}
	}
	if p.CPUExperts > 0 {
		fmt.Printf("  %-18s %3d layers' experts, from RAM. Each token reads only a few experts, so these cost far less than whole layers.\n", "this machine's CPU", p.CPUExperts)
	}
	if note := moeAdvice(p); note != "" {
		fmt.Println("  " + note)
	}
	if p.Saved > 0 {
		fmt.Printf("  A smaller processing batch (-ub %s) made room for %d more layers on the devices above. Long prompts are read a little slower.\n", smallBatch, p.Saved)
	}
}

// spillAdvice says how much of the model fits on no device, taking every
// layer as the same size.
func spillAdvice(fileBytes int64, hostLayers, total int) string {
	gb := float64(fileBytes) * float64(hostLayers) / float64(total) / 1e9
	return fmt.Sprintf("About %.1f GB of the model fits on no device. A model file about that much smaller would leave nothing on the processor, and a smaller \"ctx\" makes some room too. `llmpool plan` shows the result of either without loading the model.", gb)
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
	if st, _ := loadState(); st != nil && st.anyAlive() {
		return errors.New("the pool is already running; run `llmpool stop` first")
	}
	return nil
}

// draftArgs switches on speculative decoding when the model file carries its
// own draft layer. Drafting is for one request at a time: with several slots it
// costs more memory and the pool produces more without it. A --spec-type in
// server_args replaces this choice, because llama-server ignores a second one.
func draftArgs(cfg *Config, p Plan) []string {
	n, _, _ := metaUint(cfg.Model, ".nextn_predict_layers")
	if n == 0 || cfg.Parallel > 1 || slices.Contains(cfg.ServerArgs, "--spec-type") {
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

func cmdStart(cfg *Config) error {
	if err := refuseIfRunning(); err != nil {
		return err
	}
	began := time.Now()
	st := &State{URL: apiURL(cfg), Model: cfg.Model}
	devs, plan, err := bringUp(cfg, st)
	if err != nil {
		stopAll(st)
		return err
	}
	printPlan(cfg, devs, plan)

	host, port, _ := net.SplitHostPort(cfg.Listen)
	args := []string{"-m", cfg.Model, "--host", host, "--port", port}
	if len(cfg.Workers) > 0 {
		// With layers on another machine, every context checkpoint is pulled
		// back over the network while a prompt is read.
		args = append(args, "--rpc", rpcList(cfg), "--ctx-checkpoints", "0")
	}
	args = append(args, plan.Args...)
	args = append(args, "-np", strconv.Itoa(cfg.Parallel))
	// Batches (draft checks, prompts) are limited by arithmetic and gain from
	// every logical core; single tokens are not. A Mac's extra cores are slow ones.
	if runtime.GOOS != "darwin" {
		args = append(args, "-tb", strconv.Itoa(runtime.NumCPU()))
	}
	d := draftArgs(cfg, plan)
	if d != nil {
		args = append(args, d...)
		fmt.Println("This model file has a draft layer: speculative decoding is on.")
	}
	args = append(args, noHostArgs(cfg, plan, d != nil)...)
	args = append(args, cfg.ServerArgs...)
	if err := cfg.waitForMemory(); err != nil {
		stopAll(st)
		return err
	}
	if err := st.spawn("host", nil, exe(cfg, "llama-server"), args...); err != nil {
		stopAll(st)
		return err
	}
	fmt.Println("Loading the model...")
	if err := waitHealthy(st.URL, st.Procs[len(st.Procs)-1]); err != nil {
		stopAll(st)
		return err
	}
	fmt.Printf("Ready after %s\n  chat page:   %s\n  OpenAI API:  %s/v1\n  logs:        %s\n",
		time.Since(began).Round(time.Second), st.URL, st.URL, stateDir())
	return nil
}

// cmdPlan shows the split without loading the model. Local workers run only
// long enough to report their memory.
func cmdPlan(cfg *Config) error {
	if err := refuseIfRunning(); err != nil {
		return err
	}
	st := &State{}
	devs, plan, err := bringUp(cfg, st)
	stopAll(st)
	if err != nil {
		return err
	}
	printPlan(cfg, devs, plan)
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
	stopAll(st)
	fmt.Println("Stopped.")
	return nil
}

func cmdStatus() error {
	st, err := loadState()
	if err != nil {
		return err
	}
	if st == nil {
		fmt.Println("Not running.")
		return nil
	}
	for _, p := range st.Procs {
		if _, rssKB, ok := procInfo(p.PID); ok && alive(p) {
			fmt.Printf("  %-18s running, %d MiB in memory (pid %d)\n", p.Name, rssKB/1024, p.PID)
		} else {
			fmt.Printf("  %-18s NOT RUNNING; see %s\n", p.Name, p.Log)
		}
	}
	if why := st.lostWorker(); why != "" {
		fmt.Println("  " + why)
	}
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get(st.URL + "/health")
	if err != nil {
		fmt.Printf("  %s is not answering\n", st.URL)
		return nil
	}
	resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		fmt.Printf("  %s is ready (%s)\n", st.URL, filepath.Base(st.Model))
	} else {
		fmt.Printf("  %s is still loading\n", st.URL)
	}
	return nil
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
func cmdWorker(llamaDir, listen, devices, allow string, threads int, cache, secret bool) error {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return fmt.Errorf("-listen: %w", err)
	}
	allowed, err := parseAllow(allow)
	if err != nil {
		return err
	}
	var key []byte
	if secret {
		if key, err = workerSecret(filepath.Join(stateDir(), "worker-secret")); err != nil {
			return err
		}
	}
	if err := checkLlama(llamaDir, "ggml-rpc-server", "pass -llama DIR"); err != nil {
		return err
	}
	if devs := announce(llamaDir, listen, devices, allowed, hex.EncodeToString(key)); devs != nil {
		// A second worker on this machine finds the port taken and is simply
		// not listed; the line it printed still works.
		if conn, err := net.ListenPacket("udp4", fmt.Sprintf(":%d", discoveryPort)); err == nil {
			// The answer says that a secret is needed, never what it is.
			go answerProbes(conn, workerEntry(hostName(), listen, devs, "", key != nil), allowed, localMemory)
		}
	}

	var guard net.Listener
	var open func(net.Conn) (net.Conn, error)
	if allowed != nil || key != nil {
		// rpc-server can neither refuse a caller nor encrypt, so it listens on
		// this machine only and llmpool passes on the connections it accepts:
		// those from -allow addresses, and with -secret only over the encrypted
		// link and only from a host that knows the secret.
		if key != nil {
			if open, err = secureServer(key); err != nil {
				return err
			}
		}
		if guard, err = net.Listen("tcp", listen); err != nil {
			return err
		}
		host = "127.0.0.1"
		if port, err = freePort(); err != nil {
			return err
		}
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
	go func() {
		backend := net.JoinHostPort(host, port)
		if waitPort(backend, 20*time.Second) == nil {
			serveGuard(guard, backend, allowed, open)
		}
	}()
	return cmd.Wait()
}

// announce tells whoever started the worker how the host can reach it. It
// returns the devices the worker lends, or nil when no other machine can use it.
// secret is the worker's secret in hex, or "" without -secret.
func announce(llamaDir, listen, devices string, allowed []net.IP, secret string) []string {
	host, port, _ := net.SplitHostPort(listen)
	ip := net.ParseIP(host)
	addrs := lanAddrs()
	if ip != nil && ip.IsLoopback() {
		fmt.Println("This worker accepts connections from this machine only.")
		if len(addrs) > 0 {
			fmt.Printf("To lend it to another computer, start it with -listen ADDRESS:%s, where ADDRESS is this machine's: %s\n",
				port, strings.Join(addrs, " or "))
		}
		return nil
	}
	if allowed == nil && secret == "" {
		fmt.Fprintln(os.Stderr, "WARNING: llama.cpp's rpc-server has no password. Anyone who can reach",
			listen, "can use this machine. Only do this on a network you trust, or pass -secret to encrypt the link, or -allow with your host's address.")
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
		return nil
	}
	guessed := ip != nil && ip.IsUnspecified() && len(addrs) > 0
	shown := listen
	if guessed {
		shown = net.JoinHostPort(addrs[0], port)
	}
	fmt.Printf("`llmpool init` on the host looks for this worker on the network. To add it by hand, put this in \"workers\" in llmpool.json:\n  %s\n", workerEntry(hostName(), shown, devs, secret, false))
	if guessed && len(addrs) > 1 {
		fmt.Printf("This machine has more than one address. If the host cannot connect, use %s in that line instead.\n", strings.Join(addrs[1:], " or "))
	}
	return devs
}

// workerEntry is the line for "workers" in llmpool.json. locked is for the
// answer to a network search, which says a secret is needed but never what it is.
func workerEntry(name, addr string, devices []string, secret string, locked bool) string {
	entry, _ := json.Marshal(struct {
		Name    string   `json:"name"`
		Addr    string   `json:"addr"`
		Devices []string `json:"devices"`
		Secret  string   `json:"secret,omitempty"`
		Locked  bool     `json:"locked,omitempty"`
	}{name, addr, devices, secret, locked})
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
