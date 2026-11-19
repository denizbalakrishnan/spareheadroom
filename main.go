// llmpool runs one model across several machines. llama.cpp does the
// inference; this program decides the split and starts and stops the pieces.
package main

import (
	"flag"
	"fmt"
	"os"
)

const usage = `llmpool - run one AI model across several computers (llama.cpp underneath)

On the machine you use (the host):
  llmpool start  [-config llmpool.json]    start the pool and wait until it answers
  llmpool stop                             stop everything this machine started
  llmpool status                           show what is running
  llmpool plan   [-config llmpool.json]    show how the model would be split; loads nothing
  llmpool bench  [-n 3] [-max-tokens 200] [-json]
                                           measure the running pool

On each other machine (a worker):
  llmpool worker -llama DIR [-listen HOST:PORT] [-devices A,B] [-threads N] [-cache]
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	cmd, args := os.Args[1], os.Args[2:]
	fs := flag.NewFlagSet("llmpool "+cmd, flag.ExitOnError)

	var err error
	switch cmd {
	case "start", "plan":
		path := fs.String("config", "llmpool.json", "settings file")
		fs.Parse(args)
		var cfg *Config
		if cfg, err = loadConfig(*path); err != nil {
			break
		}
		if cmd == "start" {
			err = cmdStart(cfg)
		} else {
			err = cmdPlan(cfg)
		}
	case "stop":
		err = cmdStop()
	case "status":
		err = cmdStatus()
	case "bench":
		runs := fs.Int("n", 3, "number of runs")
		maxTokens := fs.Int("max-tokens", 200, "tokens to generate per run")
		asJSON := fs.Bool("json", false, "print results as JSON")
		fs.Parse(args)
		err = cmdBench(*runs, *maxTokens, *asJSON)
	case "worker":
		llamaDir := fs.String("llama", "", "folder holding ggml-rpc-server (required)")
		listen := fs.String("listen", "127.0.0.1:50052", "address the host will connect to")
		devices := fs.String("devices", "", "devices to lend, fastest first (default: all GPUs, or the CPU if none)")
		threads := fs.Int("threads", 0, "CPU threads for the CPU device (0 = llama.cpp default)")
		cache := fs.Bool("cache", false, "keep received model data on disk so later loads skip the network")
		fs.Parse(args)
		if *llamaDir == "" {
			fmt.Fprintln(os.Stderr, "llmpool worker: -llama is required")
			os.Exit(2)
		}
		err = cmdWorker(*llamaDir, *listen, *devices, *threads, *cache)
	default:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "llmpool:", err)
		os.Exit(1)
	}
}
