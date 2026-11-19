package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Proc is a background process this machine started for the pool.
type Proc struct {
	Name string `json:"name"` // program name, checked before killing so a reused PID is never hit
	PID  int    `json:"pid"`
	Log  string `json:"log"`
}

// State is what `start` leaves behind so `stop`, `status` and `bench` can find the pool.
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

// loadState returns nil when the pool was never started or was stopped cleanly.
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

// spawn starts a detached process logging to <logName>.log and records it at once,
// so `stop` can clean up even if `start` is interrupted halfway.
func (s *State) spawn(logName, prog string, args ...string) error {
	logPath := filepath.Join(stateDir(), logName+".log")
	logFile, err := os.Create(logPath)
	if err != nil {
		return err
	}
	defer logFile.Close()

	cmd := exec.Command(prog, args...)
	cmd.Stdout, cmd.Stderr = logFile, logFile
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

// stopAll kills what this machine started, host first, then forgets the pool.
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

// waitHealthy blocks until the server answers. There is no time limit, because
// a large model sent over a slow link can take many minutes; it gives up only
// if the server process dies.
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

// bringUp starts local workers, checks every worker is reachable with the
// devices the config promises, and works out the split.
func bringUp(cfg *Config, st *State) ([]Device, Plan, error) {
	if err := os.MkdirAll(stateDir(), 0o755); err != nil {
		return nil, Plan{}, err
	}
	for _, w := range cfg.Workers {
		if w.Local {
			host, port, _ := net.SplitHostPort(w.Addr)
			args := []string{"-H", host, "-p", port, "-d", strings.Join(w.Devices, ",")}
			if w.Threads > 0 {
				args = append(args, "-t", strconv.Itoa(w.Threads))
			}
			if err := st.spawn("worker-"+w.Name, exe(cfg, "ggml-rpc-server"), args...); err != nil {
				return nil, Plan{}, fmt.Errorf("worker %q: %w", w.Name, err)
			}
		}
		if err := waitPort(w.Addr, 20*time.Second); err != nil {
			if w.Local {
				return nil, Plan{}, fmt.Errorf("worker %q did not come up; see %s", w.Name, filepath.Join(stateDir(), "worker-"+w.Name+".log"))
			}
			return nil, Plan{}, fmt.Errorf("worker %q at %s is not reachable. Start it on that machine with `llmpool worker`", w.Name, w.Addr)
		}
	}
	devs, err := listDevices(cfg)
	if err != nil {
		return nil, Plan{}, err
	}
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
	if n := p.HostLayers(); n > 0 {
		fmt.Printf("  %-18s %3d layers   WARNING: these fit on no device and will run from this machine's RAM\n", "this machine's CPU", n)
	}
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
		args = append(args, "--rpc", rpcList(cfg))
		// llama-server snapshots its working memory while it reads a prompt. With
		// layers on another machine every snapshot is pulled back over the
		// network: about 250 MB for a 170-token prompt in our tests, which took
		// minutes on Wi-Fi. server_args can turn it back on; later arguments win.
		args = append(args, "--ctx-checkpoints", "0")
	}
	args = append(args, plan.Args...)
	args = append(args, cfg.ServerArgs...)
	if err := st.spawn("host", exe(cfg, "llama-server"), args...); err != nil {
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

// cmdPlan shows the split without loading the model. Local workers are started
// only long enough to ask them how much memory they have.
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

// cmdWorker runs rpc-server in the foreground on a helper machine. Ctrl+C stops it.
func cmdWorker(llamaDir, listen, devices string, threads int, cache bool) error {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return fmt.Errorf("-listen: %w", err)
	}
	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
		fmt.Fprintln(os.Stderr, "WARNING: llama.cpp's rpc-server has no password. Anyone who can reach",
			listen, "can use this machine. Only do this on a network you trust.")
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
	cmd := exec.Command(exe(&Config{LlamaDir: llamaDir}, "ggml-rpc-server"), args...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd.Run()
}
