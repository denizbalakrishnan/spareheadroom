// llmpool runs one model across several machines. llama.cpp does the
// inference; llmpool decides the split and starts and stops the pieces.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
)

// version is set by the release build.
var version = "dev"

const usage = `llmpool - run one AI model across several computers (llama.cpp underneath)

Once, on every machine:
  llmpool setup  [-backend cuda|vulkan|cpu] [-force]
                                           download the llama.cpp build llmpool uses

On each helper machine (a worker):
  llmpool worker -listen ADDRESS:PORT [-allow HOST_ADDRESS] [-secret] [-devices A,B] [-threads N] [-cache]
                                           lend this machine; -allow refuses every machine but the host; -secret encrypts the link

On the machine you use (the host):
  llmpool init   [-config llmpool.json] MODEL.gguf
                                           write a settings file for this model, with the workers found on the network
  llmpool find                             list the workers on the network
  llmpool start  [-config llmpool.json]    start the pool and wait until it answers
  llmpool stop                             stop everything this machine started
  llmpool status                           show what is running
  llmpool plan   [-config llmpool.json]    show how the model would be split, without loading it
  llmpool bench  [-n 3] [-max-tokens 200] [-json]
                                           measure the running pool

  llmpool version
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
	case "setup":
		dir := fs.String("dir", defaultLlamaDir(), "folder to put llama.cpp in")
		backend := fs.String("backend", "", "cuda, vulkan or cpu (default: cuda if an NVIDIA card is found; Macs always use Metal)")
		force := fs.Bool("force", false, "replace an existing install")
		fs.Parse(args)
		err = cmdSetup(*dir, *backend, *force)
	case "init":
		path := fs.String("config", "llmpool.json", "settings file to write")
		fs.Parse(args)
		if fs.NArg() != 1 {
			err = errors.New("usage: llmpool init [-config llmpool.json] MODEL.gguf")
			break
		}
		err = cmdInit(*path, fs.Arg(0), lanWorkers)
	case "find":
		err = cmdFind()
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
		llamaDir := fs.String("llama", defaultLlamaDir(), "folder holding llama.cpp")
		listen := fs.String("listen", "127.0.0.1:50052", "address the host will connect to")
		devices := fs.String("devices", "", "devices to lend, fastest first (default: all GPUs, or the CPU if none)")
		threads := fs.Int("threads", 0, "CPU threads for the CPU device (0 = llama.cpp default)")
		cache := fs.Bool("cache", false, "keep received model data on disk so later loads skip the network")
		allow := fs.String("allow", "", "accept connections only from these addresses, comma-separated (your host's)")
		secret := fs.Bool("secret", false, "encrypt the link and accept only a host that has this worker's secret")
		fs.Parse(args)
		err = cmdWorker(*llamaDir, *listen, *devices, *allow, *threads, *cache, *secret)
	case "tunnel": // started by `llmpool start` for each worker with a secret
		listen := fs.String("listen", "", "local address llama.cpp connects to")
		to := fs.String("to", "", "address of the worker")
		fs.Parse(args)
		err = cmdTunnel(*listen, *to, os.Getenv("LLMPOOL_SECRET"))
	case "version":
		fmt.Printf("llmpool %s (llama.cpp %s)\n", version, llamaBuild)
	default:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "llmpool:", err)
		os.Exit(1)
	}
}
