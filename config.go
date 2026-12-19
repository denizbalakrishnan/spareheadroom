package main

import (
	"bufio"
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

	via     string // 127.0.0.1 address of the tunnel llama.cpp uses instead of Addr
	locked  bool   // from the network: the worker wants a secret
	claimed string // from the network: the address the answer named, when it is not the one it came from
	build   string // from the network: the llama.cpp build the worker runs, such as b12774, when it said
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
	Relay      bool           `json:"relay"`       // true: serve through `llmpool relay`, which moves late system messages up
	APIKey     *bool          `json:"api_key"`     // absent: ask for a key when other machines can reach "listen"; true: always; false: never

	path       string        // absolute path of this file, for the supervisor
	upstream   string        // with "relay": the 127.0.0.1 address llama-server listens on behind the relay
	noDraft    bool          // llama.cpp could not use this model's draft layer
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
	seen, named := map[string]bool{}, map[string]bool{}
	for _, w := range ws {
		if w.Name == "" || len(w.Devices) == 0 {
			return fmt.Errorf("%s: worker at %q needs a name and at least one device", path, w.Addr)
		}
		// The name is printed and becomes part of file names.
		if !validName(w.Name) {
			return fmt.Errorf("%s: worker name %q: use only letters, digits, '.', '-' and '_', at most 63 of them", path, w.Name)
		}
		if len(w.Devices) > maxDevices {
			return fmt.Errorf("%s: worker %q lists %d devices; at most %d are allowed", path, w.Name, len(w.Devices), maxDevices)
		}
		for _, d := range w.Devices {
			if !validDevice(d) {
				return fmt.Errorf("%s: worker %q: device %q: use the name llama.cpp gives it, such as CUDA0, MTL0 or CPU (letters, digits and '_', at most 32)", path, w.Name, d)
			}
		}
		host, port, err := net.SplitHostPort(w.Addr)
		if err != nil {
			return fmt.Errorf("%s: worker %q addr: %w", path, w.Name, err)
		}
		if !validPort(port) {
			return fmt.Errorf("%s: worker %q: the port in %q must be a number from 1 to 65535", path, w.Name, w.Addr)
		}
		// localhost and 127.0.0.1 are one rpc-server.
		if strings.EqualFold(host, "localhost") {
			host = "127.0.0.1"
		}
		addr := net.JoinHostPort(host, port)
		if seen[addr] {
			return fmt.Errorf("%s: two workers share the address %s", path, w.Addr)
		}
		seen[addr] = true
		// Device labels, encrypted links and log files are all told apart by
		// name, and some systems do not tell capitals apart in file names.
		if named[strings.ToLower(w.Name)] {
			return fmt.Errorf("%s: two workers are named %q, counting capitals as the same. Rename one of them", path, w.Name)
		}
		named[strings.ToLower(w.Name)] = true
		// The host starts this rpc-server itself with no secret, so it must not take connections from the network.
		if w.Local && reachable(w.Addr) {
			return fmt.Errorf("%s: worker %q is started by this machine with no secret, so other machines must not reach %q. Use 127.0.0.1:PORT", path, w.Name, w.Addr)
		}
		if w.Secret == "" {
			continue
		}
		if _, err := parseSecret(w.Secret); err != nil {
			return fmt.Errorf("%s: worker %q: %w", path, w.Name, err)
		}
		if w.Local {
			return fmt.Errorf("%s: worker %q is started by this machine and needs no secret", path, w.Name)
		}
	}
	return nil
}

// cmdInit writes a starting config, so nobody has to type a path into JSON by hand.
// find looks for workers; it runs only once the model has been checked. Any
// machine can answer the search under any name and would then get its share of
// the model and of every prompt, so a found worker is added only when the person
// says yes to it on answers, or with trustAll. answers is nil when standard
// input is not a terminal: nobody is there to ask, so none is added.
func cmdInit(path, model string, find func() []Worker, trustAll bool, answers *bufio.Reader) error {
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
	found := find()
	if len(found) > 0 {
		fmt.Println("These machines answered on your network:")
		for _, w := range found {
			if w.claimed != "" {
				fmt.Printf("  %s\n", claimedLine(w))
				continue
			}
			note := strings.Join(w.Devices, ",")
			if w.locked {
				note += "   asks for a secret: paste the line it printed between the [ ] of \"workers\""
			}
			fmt.Printf("  %-18s %-21s %s\n", w.Name, w.Addr, note)
			if note := buildNote(w); note != "" {
				fmt.Printf("    %s\n", note)
			}
		}
	}
	ambiguous := warnSameName(found)
	workers, open := []Worker{}, 0
	added := map[string]Worker{}
	for _, w := range found {
		// A worker that wants a secret cannot be added: the secret is not sent over the network.
		if w.locked || w.claimed != "" {
			continue
		}
		open++
		name := strings.ToLower(w.Name)
		switch {
		case trustAll && ambiguous[name]:
			fmt.Printf("Skipped %s at %s: more than one machine answered as %q, and -yes cannot tell which is yours. Add the right one by hand: paste the line its worker printed between the [ ] of \"workers\".\n", w.Name, w.Addr, w.Name)
			continue
		case !trustAll && (answers == nil || !confirm(answers, w)):
			continue
		}
		if first, ok := added[name]; ok {
			fmt.Printf("Not added: %s at %s is already added, and two workers cannot share a name. If %s is the right machine, put that address in place of %s in %s.\n", first.Name, first.Addr, w.Addr, first.Addr, path)
			continue
		}
		added[name] = w
		workers = append(workers, w)
	}
	data, _ := json.MarshalIndent(map[string]any{"model": filepath.ToSlash(model), "workers": workers}, "", "  ")
	// The file may later hold a worker's secret. Created only if it is not
	// there yet: the check at the top was only to fail before the search.
	if err := createFile(path, append(data, '\n')); errors.Is(err, os.ErrExist) {
		return fmt.Errorf("%s already exists. Edit it, or pass -config FILE to write another", path)
	} else if err != nil {
		return err
	}
	fmt.Printf("Wrote %s for %s.\n", path, filepath.Base(model))
	switch {
	case len(found) == 0:
		fmt.Println("No workers answered on this network. Start `llmpool worker` on each helper machine and run `llmpool find`, or paste the line each worker prints between the [ ] of \"workers\". Then run `llmpool start`.")
	case open > 0 && !trustAll && answers == nil:
		fmt.Printf("None of them was added: standard input is not a terminal (Git Bash on Windows is not one), so nobody could be asked. Delete %s and run `llmpool init` again from PowerShell or Terminal, which asks about each one. Or paste the line `llmpool find` prints for each machine you know between the [ ] of \"workers\". Last, `llmpool init -yes` adds every machine that answered without asking; it trusts every answer, and any machine on the network can claim to be a worker.\n", path)
	case len(workers) > 0:
		fmt.Printf("Added %d of them. They are used in the order listed, so put the fastest first in the file, then run `llmpool start`.\n", len(workers))
	case open > 0:
		fmt.Println("None of them was added. To add one later, paste the line `llmpool find` prints for it between the [ ] of \"workers\".")
	}
	return nil
}

// confirm asks whether to add w and takes anything but yes as no.
func confirm(answers *bufio.Reader, w Worker) bool {
	fmt.Printf("Add %s at %s (%s)? [y/N] ", w.Name, w.Addr, strings.Join(w.Devices, ","))
	line, _ := answers.ReadString('\n')
	a := strings.ToLower(strings.TrimSpace(line))
	return a == "y" || a == "yes"
}

// warnSameName warns about a name that answered from more than one address.
// Nothing proves a name, so one of them may be another machine posing as the
// worker. Capitals do not count. It returns the names it warned about, in
// small letters.
func warnSameName(found []Worker) map[string]bool {
	warned := map[string]bool{}
	addrs := map[string][]string{}
	var names []string
	for _, w := range found {
		key := strings.ToLower(w.Name)
		if addrs[key] == nil {
			names = append(names, w.Name)
		}
		addrs[key] = append(addrs[key], w.Addr)
	}
	for _, n := range names {
		if key := strings.ToLower(n); len(addrs[key]) > 1 {
			warned[key] = true
			fmt.Printf("WARNING: more than one machine answered as %q: %s. That can be one machine with two network connections; if not, one of them is not the machine you think it is. Check the address on %s itself before you add it.\n", n, strings.Join(addrs[key], " and "), n)
		}
	}
	return warned
}

// isTerminal reports whether f is a terminal a person can answer on.
func isTerminal(f *os.File) bool {
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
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
