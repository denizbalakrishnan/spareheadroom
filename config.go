package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Worker is a helper machine (or a helper process on this machine) that lends
// its devices to the pool through llama.cpp's rpc-server.
type Worker struct {
	Name    string   `json:"name"`
	Addr    string   `json:"addr"`              // host:port the host connects to
	Devices []string `json:"devices"`           // device names on the worker, fastest first (e.g. CUDA0, CPU)
	Local   bool     `json:"local,omitempty"`   // true: this machine starts and stops the worker itself
	Threads int      `json:"threads,omitempty"` // CPU threads for the worker's CPU device; 0 = llama.cpp default
	Secret  string   `json:"secret,omitempty"`  // set: the link is encrypted and only a host with this secret can use the worker

	via    string // 127.0.0.1 address of the tunnel llama.cpp uses instead of Addr
	locked bool   // from the network: the worker wants a secret
}

// rpcAddr is the address llama.cpp is given for this worker.
func (w Worker) rpcAddr() string {
	if w.via != "" {
		return w.via
	}
	return w.Addr
}

type Config struct {
	LlamaDir   string         `json:"llama_dir"`   // folder holding llama.cpp; default is where `llmpool setup` puts it
	Model      string         `json:"model"`       // path to a .gguf file
	Listen     string         `json:"listen"`      // where the OpenAI-style API is served
	Ctx        int            `json:"ctx"`         // context size in tokens
	MarginMiB  map[string]int `json:"margin_mib"`  // memory to leave free per device label
	Workers    []Worker       `json:"workers"`     // helpers, in priority order
	Parallel   int            `json:"parallel"`    // requests answered at the same time; more than 1 turns drafting off
	ServerArgs []string       `json:"server_args"` // extra llama-server arguments, passed through
	Supervise  bool           `json:"supervise"`   // true: start llama-server again by itself once a lost worker answers

	path       string        // absolute path of this file, for the supervisor
	deviceWait time.Duration // limit on asking the workers for their devices; 0 waits as long as it takes
	guards     []*memGuard   // Macs whose memory is watched while the pool loads
	notes      []string      // lines about those Macs, shown with the plan
}

const (
	defaultMarginMiB = 1024
	// Metal reports about three quarters of a Mac's RAM as free whatever else is
	// running, so a Mac needs more headroom than a graphics card.
	metalMarginMiB = 3072
)

func loadConfig(path string) (*Config, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("%s was not found. Run `llmpool init MODEL.gguf` to create it, or pass -config FILE", path)
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()

	cfg := &Config{Listen: "127.0.0.1:9931", Ctx: 8192, Parallel: 1}
	dec := json.NewDecoder(f)
	dec.DisallowUnknownFields() // a misspelled key should be an error, not a silent default
	if err := dec.Decode(cfg); err != nil {
		if strings.Contains(err.Error(), "escape") {
			return nil, fmt.Errorf("%s: %w\nJSON reads a backslash as a code. Write Windows paths with forward slashes: \"C:/models/file.gguf\"", path, err)
		}
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if cfg.path, err = filepath.Abs(path); err != nil {
		return nil, err
	}

	if cfg.Model == "" {
		return nil, fmt.Errorf("%s: \"model\" is required: the path to a .gguf file", path)
	}
	if _, err := os.Stat(cfg.Model); err != nil {
		return nil, fmt.Errorf("model file not found: %s", cfg.Model)
	}
	if cfg.LlamaDir == "" {
		cfg.LlamaDir = defaultLlamaDir()
	}
	if err := checkLlama(cfg.LlamaDir, "llama-server", "set \"llama_dir\" in "+path); err != nil {
		return nil, err
	}
	if _, _, err := net.SplitHostPort(cfg.Listen); err != nil {
		return nil, fmt.Errorf("listen: %w", err)
	}
	if cfg.Parallel < 1 {
		return nil, fmt.Errorf("%s: parallel must be 1 or more", path)
	}
	if err := checkServerArgs(path, cfg.ServerArgs); err != nil {
		return nil, err
	}
	if err := checkWorkers(path, cfg.Workers); err != nil {
		return nil, err
	}
	return cfg, nil
}

// ownedArgs are llama-server arguments llmpool sets from llmpool.json or from
// its plan. Given again in server_args they reach llama-server after the
// plan's own, so the model would load with settings the split was not planned for.
var ownedArgs = map[string]string{
	"-c": `"ctx"`, "--ctx-size": `"ctx"`,
	"-np": `"parallel"`, "--parallel": `"parallel"`,
	"-m": `"model"`, "--model": `"model"`,
	"--host": `"listen"`, "--port": `"listen"`,
	"--rpc": `"workers"`,
	"-dev":  "the plan", "--device": "the plan", "-fit": "the plan", "--fit": "the plan",
}

// checkServerArgs refuses server_args that would load the model differently
// from its plan, and memory flags joined to their value, which the fitter
// would not see.
func checkServerArgs(path string, args []string) error {
	for _, a := range args {
		name, value, joined := strings.Cut(a, "=")
		switch owner, owned := ownedArgs[name]; {
		case owned && owner == "the plan":
			return fmt.Errorf("%s: server_args sets %s, which llmpool sets from the plan; to pin a split, put -ngl and -ts in server_args", path, name)
		case owned:
			return fmt.Errorf("%s: server_args sets %s, which llmpool sets from %s; set it there instead, so the split is planned for it", path, name, owner)
		case joined && memoryFlags[name]:
			return fmt.Errorf("%s: write %s as two items in server_args, e.g. [%q, %q], so llmpool can read it", path, a, name, value)
		}
	}
	return nil
}

func checkWorkers(path string, ws []Worker) error {
	seen := map[string]bool{}
	for _, w := range ws {
		if w.Name == "" || len(w.Devices) == 0 {
			return fmt.Errorf("worker at %q needs a name and at least one device", w.Addr)
		}
		if _, _, err := net.SplitHostPort(w.Addr); err != nil {
			return fmt.Errorf("worker %q addr: %w", w.Name, err)
		}
		if seen[w.Addr] {
			return fmt.Errorf("two workers share the address %s", w.Addr)
		}
		seen[w.Addr] = true
		if w.Secret == "" {
			continue
		}
		if _, err := parseSecret(w.Secret); err != nil {
			return fmt.Errorf("%s: worker %q: %w", path, w.Name, err)
		}
		if w.Local {
			return fmt.Errorf("worker %q is started by this machine and needs no secret", w.Name)
		}
	}
	return nil
}

// cmdInit writes a starting config, so nobody has to type a path into JSON by hand.
// find looks for workers; it runs only once the model has been checked.
func cmdInit(path, model string, find func() []Worker) error {
	if _, err := os.Stat(path); err == nil {
		return fmt.Errorf("%s already exists. Edit it, or pass -config FILE to write another", path)
	}
	model, err := filepath.Abs(model)
	if err != nil {
		return err
	}
	if _, err := os.Stat(model); err != nil {
		return fmt.Errorf("model file not found: %s", model)
	}
	if _, err := blockCount(model); err != nil {
		return err
	}
	// A worker that wants a secret cannot be added: the secret is not sent over the network.
	workers, locked := []Worker{}, []Worker{}
	for _, w := range find() {
		if w.locked {
			locked = append(locked, w)
		} else {
			workers = append(workers, w)
		}
	}
	data, _ := json.MarshalIndent(map[string]any{"model": filepath.ToSlash(model), "workers": workers}, "", "  ")
	if err := os.WriteFile(path, append(data, '\n'), 0o644); err != nil {
		return err
	}
	fmt.Printf("Wrote %s for %s.\n", path, filepath.Base(model))
	if len(workers) > 0 {
		fmt.Println("Found these workers on your network and added them:")
		for _, w := range workers {
			fmt.Printf("  %-18s %s   %s\n", w.Name, w.Addr, strings.Join(w.Devices, ","))
		}
		fmt.Println("Check that they are your machines. They are used in the order listed, so put the fastest first in the file, then run `llmpool start`.")
	}
	for _, w := range locked {
		fmt.Printf("  %-18s %s   asks for a secret: paste the line it printed between the [ ] of \"workers\"\n", w.Name, w.Addr)
	}
	if len(workers)+len(locked) == 0 {
		fmt.Println("No workers answered on this network. Start `llmpool worker` on each helper machine and run `llmpool find`, or paste the line each worker prints between the [ ] of \"workers\". Then run `llmpool start`.")
	}
	return nil
}

func (c *Config) margin(label string) int {
	if m, ok := c.MarginMiB[label]; ok {
		return m
	}
	// Labels are "MTL0" on the host and "worker/MTL0" on a worker.
	if strings.HasPrefix(label[strings.LastIndex(label, "/")+1:], "MTL") {
		return metalMarginMiB
	}
	return defaultMarginMiB
}
