package main

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"strings"
)

// Worker is a helper machine (or a helper process on this machine) that lends
// its devices to the pool through llama.cpp's rpc-server.
type Worker struct {
	Name    string   `json:"name"`
	Addr    string   `json:"addr"`    // host:port the host connects to
	Devices []string `json:"devices"` // device names on the worker, fastest first (e.g. CUDA0, CPU)
	Local   bool     `json:"local"`   // true: this machine starts and stops the worker itself
	Threads int      `json:"threads"` // CPU threads for the worker's CPU device; 0 = llama.cpp default
}

type Config struct {
	LlamaDir   string         `json:"llama_dir"`   // folder holding llama-server and ggml-rpc-server
	Model      string         `json:"model"`       // path to a .gguf file
	Listen     string         `json:"listen"`      // where the OpenAI-style API is served
	Ctx        int            `json:"ctx"`         // context size in tokens
	MarginMiB  map[string]int `json:"margin_mib"`  // memory to leave free per device label
	Workers    []Worker       `json:"workers"`     // helpers, in priority order
	Parallel   int            `json:"parallel"`    // requests answered at the same time; more than 1 turns drafting off
	ServerArgs []string       `json:"server_args"` // extra llama-server arguments, passed through
}

const (
	defaultMarginMiB = 1024
	// A Mac's graphics memory is its RAM, and Metal reports about three quarters
	// of that RAM as free whatever else is running. With 1 GB spare, a 16 GB
	// MacBook worker was left with 1% of its memory free and swapped until it
	// barely responded. With 3 GB spare it kept 12% free at the same speed.
	metalMarginMiB = 3072
)

func loadConfig(path string) (*Config, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	cfg := &Config{Listen: "127.0.0.1:9931", Ctx: 8192, Parallel: 1}
	dec := json.NewDecoder(f)
	dec.DisallowUnknownFields() // a misspelled key should be an error, not a silent default
	if err := dec.Decode(cfg); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}

	if cfg.LlamaDir == "" || cfg.Model == "" {
		return nil, fmt.Errorf("%s: llama_dir and model are required", path)
	}
	if _, err := os.Stat(cfg.Model); err != nil {
		return nil, fmt.Errorf("model: %w", err)
	}
	if _, _, err := net.SplitHostPort(cfg.Listen); err != nil {
		return nil, fmt.Errorf("listen: %w", err)
	}
	if cfg.Parallel < 1 {
		return nil, fmt.Errorf("%s: parallel must be 1 or more", path)
	}
	seen := map[string]bool{}
	for _, w := range cfg.Workers {
		if w.Name == "" || len(w.Devices) == 0 {
			return nil, fmt.Errorf("worker at %q needs a name and at least one device", w.Addr)
		}
		if _, _, err := net.SplitHostPort(w.Addr); err != nil {
			return nil, fmt.Errorf("worker %q addr: %w", w.Name, err)
		}
		if seen[w.Addr] {
			return nil, fmt.Errorf("two workers share the address %s", w.Addr)
		}
		seen[w.Addr] = true
	}
	return cfg, nil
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
