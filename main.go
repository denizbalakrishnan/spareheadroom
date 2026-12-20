// llmpool runs one model across several machines. llama.cpp does the
// inference; llmpool decides the split and starts and stops the pieces.
package main

import (
	"bufio"
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
)

// version is set by the release build.
var version = "dev"

const usage = `llmpool - run one AI model across several computers (llama.cpp underneath)

Once, on every machine:
  llmpool setup  [-backend cuda|vulkan|cpu] [-force]
                                           download the llama.cpp build llmpool uses

On each helper machine (a worker):
  llmpool worker -listen ADDRESS:PORT [-allow HOST_ADDRESS] [-secret [-show-secret] | -new-secret] [-awake] [-devices A,B] [-threads N] [-cache]
                 [-close PROGRAMS]
                                           lend this machine; -allow refuses every machine but the host; -secret encrypts the link
                                           (its secret is printed only the first time; -show-secret prints it again;
                                           -new-secret replaces it, and hosts need the new line);
                                           -awake keeps the machine from sleeping while the worker runs;
                                           -close "editor,game" first asks every window of those programs to close and forces none;
                                           a program that does not close is reported and left running
  llmpool doctor -host HOST_ADDRESS        check this machine's side: llama.cpp, that its worker answers, and the way to the host
  llmpool dedicate [worker options]        write, but do not install, a definition that starts this worker when the machine
                                           starts, before anyone logs in, and print the commands to install and remove it

On the machine you use (the host):
  llmpool model  [-dir FOLDER] [NAME]      list the model files llmpool can download, with their sizes and licences;
                                           with NAME, download that one, continue it if it was cut off, and check it
  llmpool init   [-config llmpool.json] [-yes] MODEL.gguf
                                           write a settings file for this model, asking which workers found on the network to add;
                                           -yes adds them all without asking, trusting every machine that answers
  llmpool find                             list the workers on the network, and any on another llama.cpp build than this one needs
  llmpool start  [-config llmpool.json]    start the pool and wait until it answers
  llmpool stop                             stop everything this machine started
  llmpool status [-show-key]               show what is running; -show-key also prints the pool's API key
  llmpool doctor [-config llmpool.json]    check, without changing anything, each link the pool needs and say which is broken
  llmpool plan   [-config llmpool.json]    show how the model would be split, without loading it
  llmpool bench  [-n 3] [-max-tokens 200] [-json] [-prompt relay|code|prose] [-seed N] [-no-think]
                                           measure the running pool

  llmpool version                          show this llmpool's version and the llama.cpp it needs and finds

Each command shows its options with -h.
`

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

// run carries out one command line and returns the exit code: 0 done, 1 the
// command failed, 2 the command line itself was wrong.
func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	cmd, args := args[0], args[1:]
	switch cmd {
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
		return 0
	case "-v", "--version":
		cmd = "version"
	}
	fs := flag.NewFlagSet("llmpool "+cmd, flag.ContinueOnError)
	var flagOut bytes.Buffer
	fs.SetOutput(&flagOut)

	var do func() error
	switch cmd {
	case "setup":
		dir := fs.String("dir", defaultLlamaDir(), "folder to put llama.cpp in")
		backend := fs.String("backend", "", "cuda, vulkan or cpu (default: cuda if an NVIDIA card is found; Macs always use Metal)")
		force := fs.Bool("force", false, "replace an existing install")
		do = func() error { return cmdSetup(*dir, *backend, *force) }
	case "init":
		path := fs.String("config", "llmpool.json", "settings file to write")
		yes := fs.Bool("yes", false, "add every worker that answers on the network without asking. This trusts every answer: any machine on the network can claim to be a worker and would get part of the model and of every prompt")
		do = func() error {
			if fs.NArg() != 1 {
				return errors.New("usage: llmpool init [-config llmpool.json] [-yes] MODEL.gguf")
			}
			var answers *bufio.Reader
			if isTerminal(os.Stdin) {
				answers = bufio.NewReader(os.Stdin)
			}
			return cmdInit(*path, fs.Arg(0), lanWorkers, *yes, answers)
		}
	case "model":
		dir := fs.String("dir", ".", "folder to download the model file into")
		path := fs.String("config", "llmpool.json", "settings file of the pool to compare the files with, if it exists")
		do = func() error {
			if fs.NArg() > 1 {
				return errors.New("usage: llmpool model [-dir FOLDER] [NAME]; options go before NAME")
			}
			return cmdModel(fs.Arg(0), *dir, *path, stdout)
		}
	case "find":
		do = cmdFind
	case "start", "plan":
		path := fs.String("config", "llmpool.json", "settings file")
		do = func() error {
			cfg, err := loadConfig(*path)
			if err != nil {
				return err
			}
			if cmd == "start" {
				return cmdStart(cfg)
			}
			return cmdPlan(cfg)
		}
	case "doctor":
		path := fs.String("config", "llmpool.json", "settings file")
		host := fs.String("host", "", "run on a worker: check this machine's side, and its way to the host at this address")
		do = func() error { return cmdDoctor(*path, *host, stdout) }
	case "stop":
		do = cmdStop
	case "status":
		showKey := fs.Bool("show-key", false, "also print the pool's API key, if llmpool made one")
		do = func() error { return cmdStatus(*showKey) }
	case "bench":
		runs := fs.Int("n", 3, "number of runs")
		maxTokens := fs.Int("max-tokens", 200, "tokens to generate per run")
		asJSON := fs.Bool("json", false, "print results as JSON")
		prompt := fs.String("prompt", "", "built-in prompt: relay (the default), code or prose")
		seed := fs.Int("seed", -1, "seed for run 1, each later run the next number, so a bench can be repeated (default: none)")
		noThink := fs.Bool("no-think", false, "switch the model's thinking off for these requests")
		do = func() error {
			opt := benchOptions{Prompt: *prompt, NoThink: *noThink}
			if *seed != -1 {
				opt.Seed = seed
			}
			return cmdBench(*runs, *maxTokens, *asJSON, opt)
		}
	case "worker":
		do = workerFlags(fs)
	case "dedicate":
		workerFlags(fs) // the dedicated worker takes the same options
		do = func() error { return cmdDedicate(fs, stdout) }
	case "tunnel": // started by `llmpool start` for each worker with a secret
		listen := fs.String("listen", "", "local address llama.cpp connects to")
		to := fs.String("to", "", "address of the worker")
		do = func() error { return cmdTunnel(*listen, *to, os.Getenv("LLMPOOL_SECRET")) }
	case "supervise": // started by `llmpool start` when "supervise" is true
		path := fs.String("config", "", "settings file")
		do = func() error { return cmdSupervise(*path) }
	case "relay": // started by `llmpool start` when "relay" is true
		listen := fs.String("listen", "", "the pool's address, where clients connect")
		to := fs.String("to", "", "llama-server's 127.0.0.1 address")
		keyFile := fs.String("key-file", "", "the pool's API key file; chat requests without the key are passed on unread")
		do = func() error { return cmdRelay(*listen, *to, *keyFile) }
	case "version":
		do = func() error {
			found := "llama.cpp: not looked for, as llmpool's folder could not be found: this account has no home folder"
			if stateDirErr() == nil {
				found = llamaStatus(defaultLlamaDir())
			}
			fmt.Fprintf(stdout, "llmpool %s (llama.cpp %s)\n  %s\n", version, llamaBuild, found)
			return nil
		}
	default:
		fmt.Fprintf(stderr, "llmpool: unknown command %q\n\n%s", cmd, usage)
		return 2
	}

	if err := fs.Parse(args); err != nil {
		// Asked for, the options are an answer; after a mistake they are part of the error.
		if errors.Is(err, flag.ErrHelp) {
			stdout.Write(flagOut.Bytes())
			return 0
		}
		stderr.Write(flagOut.Bytes())
		return 2
	}
	err := strayArgs(cmd, fs)
	// Checked once here rather than at each use of the folder. These commands
	// never use it, and version reports it missing itself.
	switch cmd {
	case "version", "find", "init", "tunnel", "relay":
	default:
		if err == nil {
			err = stateDirErr()
		}
	}
	if err == nil {
		err = do()
	}
	if err != nil {
		fmt.Fprintln(stderr, "llmpool:", err)
		return 1
	}
	return 0
}

// workerFlags defines the options of `llmpool worker` on fs and returns the command.
func workerFlags(fs *flag.FlagSet) func() error {
	llamaDir := fs.String("llama", defaultLlamaDir(), "folder holding llama.cpp")
	listen := fs.String("listen", "127.0.0.1:50052", "address the host will connect to")
	devices := fs.String("devices", "", "devices to lend, fastest first (default: all GPUs, or the CPU if none)")
	threads := fs.Int("threads", 0, "CPU threads for the CPU device (0 = llama.cpp default)")
	cache := fs.Bool("cache", false, "keep received model data on disk so later loads skip the network")
	allow := fs.String("allow", "", "accept connections only from these addresses, comma-separated (your host's)")
	secret := fs.Bool("secret", false, "encrypt the link and accept only a host that has this worker's secret")
	showSecret := fs.Bool("show-secret", false, "with -secret, print the line holding the secret again; it is printed by itself only when the secret is first made")
	newSecret := fs.Bool("new-secret", false, "as -secret, but first make a new secret in place of the old one and print the line holding it; a host with the old one is refused")
	awake := fs.Bool("awake", false, "keep this machine from sleeping while the worker runs")
	closing := fs.String("close", "", "programs to ask to close before lending, comma-separated, such as \"editor,game\". Every window of each program named is asked to close, as a click on its X asks; none is forced. A program that does not close is reported and left running")
	return func() error {
		// Without a secret there is nothing to show, and the worker would
		// start without the line the user asked for.
		if *showSecret && !*secret && !*newSecret {
			var with []string
			for _, a := range workerArgs(fs) {
				if a == "-show-secret" {
					with = append(with, "-secret")
				}
				with = append(with, a)
			}
			return fmt.Errorf("-show-secret needs -secret: it prints the line holding the worker's secret, and without -secret there is none. Nothing was started. Run:\n  llmpool %s", quoteArgs(with))
		}
		return cmdWorker(*llamaDir, *listen, *devices, *allow, *closing, *threads, *cache, *secret, *showSecret, *newSecret, *awake)
	}
}

// strayArgs refuses words after a command that takes none, before anything
// runs: `llmpool start my.json` would otherwise quietly use llmpool.json.
func strayArgs(cmd string, fs *flag.FlagSet) error {
	if cmd == "init" || cmd == "model" || fs.NArg() == 0 {
		return nil
	}
	err := fmt.Errorf("unexpected argument %q", fs.Arg(0))
	if (cmd == "start" || cmd == "plan") && strings.HasSuffix(fs.Arg(0), ".json") {
		err = fmt.Errorf("%w; to use that settings file, run llmpool %s -config %s", err, cmd, fs.Arg(0))
	}
	return err
}
