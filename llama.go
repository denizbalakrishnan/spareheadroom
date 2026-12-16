package main

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Device is one place layers can live: a GPU on this machine, or a device a
// worker lends over the network.
type Device struct {
	ID      string // llama.cpp's name on the host: CUDA0, MTL0, RPC0, ...
	Desc    string // llama.cpp's description; for RPC devices this is the worker address
	Label   string // our name: "CUDA0" for the host's own, "worker/CUDA0" for a lent one
	FreeMiB int
}

// Plan says how many layers each device gets.
type Plan struct {
	Devices    []Device // devices in use, highest priority first
	Layers     []int    // layers on each of Devices
	Total      int      // layers in the model, counting the output layer
	Args       []string // llama-server arguments that produce exactly this split
	Saved      int      // layers kept off the host's processor by using a smaller batch
	CPUExperts int      // layers whose expert weights the fitter keeps in the host's RAM
}

// HostLayers is how many layers fit on no device and fall back to the host's CPU.
func (p Plan) HostLayers() int {
	n := p.Total
	for _, l := range p.Layers {
		n -= l
	}
	return n
}

var (
	deviceLine = regexp.MustCompile(`(?m)^\s+(\S+): (.+) \((\d+) MiB, (\d+) MiB free\)\s*$`)
	nglArg     = regexp.MustCompile(`-ngl (-?\d+)`)
	tsArg      = regexp.MustCompile(`-ts ([\d,]+)`)
	otArg      = regexp.MustCompile(`-ot "([^"]+)"`)
	otLayer    = regexp.MustCompile(`blk\\\.(\d+)\\\.`)
)

func exe(cfg *Config, name string) string {
	return filepath.Join(cfg.LlamaDir, exeName(name))
}

func rpcList(cfg *Config) string {
	addrs := make([]string, len(cfg.Workers))
	for i, w := range cfg.Workers {
		addrs[i] = w.rpcAddr()
	}
	return strings.Join(addrs, ",")
}

func parseDevices(out string) []Device {
	var devs []Device
	for _, m := range deviceLine.FindAllStringSubmatch(out, -1) {
		// macOS lists BLAS as a device with no memory. Offered to the fitter,
		// it makes everything appear to fit.
		if m[3] == "0" {
			continue
		}
		free, _ := strconv.Atoi(m[4])
		devs = append(devs, Device{ID: m[1], Desc: m[2], FreeMiB: free})
	}
	return devs
}

// listDevices returns the devices in priority order: the host's own first,
// then each worker's as the config lists them. llama.cpp silently drops a
// worker it cannot reach, so a worker showing fewer devices than the config
// promises is an error. Once ctx ends, it stops llama-server and returns ctx's error.
func listDevices(ctx context.Context, cfg *Config) ([]Device, error) {
	// --list-devices acts the moment it is parsed, so --rpc must come before it.
	var args []string
	if len(cfg.Workers) > 0 {
		args = append(args, "--rpc", rpcList(cfg))
	}
	args = append(args, "--list-devices")
	// A worker that takes the connection but never answers would hold this
	// forever. The supervisor, which has no one watching it, sets a limit.
	wait := ctx
	if cfg.deviceWait > 0 {
		var cancel context.CancelFunc
		wait, cancel = context.WithTimeout(ctx, cfg.deviceWait)
		defer cancel()
	}
	out, err := exec.CommandContext(wait, exe(cfg, "llama-server"), args...).CombinedOutput()
	if err != nil && ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil && wait.Err() != nil {
		return nil, fmt.Errorf("llama-server --list-devices had no answer after %s: a worker is taking connections without answering. Start `llmpool worker` again on each helper machine, then try again", cfg.deviceWait)
	}
	if err != nil {
		return nil, fmt.Errorf("llama-server --list-devices: %w\n%s", err, out)
	}
	return orderDevices(cfg, parseDevices(string(out)))
}

func orderDevices(cfg *Config, found []Device) ([]Device, error) {
	var devs []Device
	for _, d := range found {
		if !strings.HasPrefix(d.ID, "RPC") {
			d.Label = d.ID
			devs = append(devs, d)
		}
	}
	for _, w := range cfg.Workers {
		n := 0
		for _, d := range found {
			if strings.HasPrefix(d.ID, "RPC") && d.Desc == w.rpcAddr() {
				if n < len(w.Devices) {
					d.Label = w.Name + "/" + w.Devices[n]
					devs = append(devs, d)
				}
				n++
			}
		}
		if n != len(w.Devices) {
			// A worker started with -secret turns away a host that has none, and
			// llama.cpp then just drops it.
			hint := ""
			if n == 0 && w.Secret == "" {
				hint = `. If it was started with -secret, paste the line it printed, with its "secret", into llmpool.json`
			}
			if n == 0 {
				hint += ". If it runs a different llama.cpp build, the host cannot use it: compare `llmpool version` on both machines"
			}
			return nil, fmt.Errorf("worker %q at %s offers %d devices but the config lists %d (%s)%s",
				w.Name, w.Addr, n, len(w.Devices), strings.Join(w.Devices, ","), hint)
		}
	}
	if len(devs) == 0 {
		return nil, fmt.Errorf("no GPU on this machine and no workers configured: nothing to pool")
	}
	return devs, nil
}

// makePlan adds devices one at a time, in priority order, and stops as soon as
// the whole model fits. A model that fits on the fastest device alone is not
// spread over slower ones.
func makePlan(ctx context.Context, cfg *Config, devs []Device) (Plan, error) {
	var p Plan
	for k := 1; k <= len(devs); k++ {
		var err error
		if p, err = fit(ctx, cfg, devs[:k]); err != nil {
			return p, err
		}
		if p.HostLayers() == 0 {
			break
		}
	}
	// A smaller processing batch shrinks llama.cpp's working buffers, which can
	// move layers off the host's CPU, the slowest place for them. It also slows
	// prompt reading, so it is kept only when it moves layers.
	if p.HostLayers() > 0 && !slices.Contains(cfg.ServerArgs, "-ub") && !slices.Contains(cfg.ServerArgs, "--ubatch-size") {
		q, err := fit(ctx, cfg, devs, "-ub", smallBatch)
		if ctx.Err() != nil {
			return Plan{}, ctx.Err()
		}
		if err == nil && q.HostLayers() < p.HostLayers() {
			q.Saved = p.HostLayers() - q.HostLayers()
			q.Args = append(q.Args, "-ub", smallBatch)
			p = q
		}
	}
	return p, nil
}

const smallBatch = "128"

// memoryFlags and memorySwitches are the server_args that change how much
// memory a load needs, as llama-fit-params b12774 lists them in its --help.
// The fitter rejects arguments it does not know, so only these reach it.
var (
	memoryFlags = map[string]bool{
		"-b": true, "--batch-size": true,
		"-ub": true, "--ubatch-size": true,
		"-ctk": true, "--cache-type-k": true,
		"-ctv": true, "--cache-type-v": true,
		"-fa": true, "--flash-attn": true,
	}
	memorySwitches = map[string]bool{"-nkvo": true, "--no-kv-offload": true, "--swa-full": true, "--no-op-offload": true}
)

// fitterArgs returns the settings the fitter needs in order to measure the
// same load the server will make.
func fitterArgs(cfg *Config) []string {
	args := []string{"-np", strconv.Itoa(cfg.Parallel)}
	sa := cfg.ServerArgs
	for i := 0; i < len(sa); i++ {
		switch a := sa[i]; {
		case memorySwitches[a]:
			args = append(args, a)
		case a == "-fa" || a == "--flash-attn":
			// Its value may be left out.
			args = append(args, a)
			if i+1 < len(sa) && slices.Contains([]string{"on", "off", "auto"}, sa[i+1]) {
				args = append(args, sa[i+1])
				i++
			}
		case memoryFlags[a] && i+1 < len(sa):
			args = append(args, a, sa[i+1])
			i++
		}
	}
	return args
}

// fit asks llama.cpp's own fitter how many layers each device can hold. The
// fitter does real test allocations, so context and compute buffers are counted.
func fit(ctx context.Context, cfg *Config, use []Device, extra ...string) (Plan, error) {
	if err := cfg.waitForMemory(ctx); err != nil {
		return Plan{}, err
	}
	// The fitter fills the last device in the list first, so priority order goes in reversed.
	n := len(use)
	ids, margins := make([]string, n), make([]string, n)
	for i, d := range use {
		ids[n-1-i] = d.ID
		margins[n-1-i] = strconv.Itoa(cfg.margin(d.Label))
	}
	dev := strings.Join(ids, ",")
	// --rpc must come before -dev, or llama.cpp does not know the RPC device names yet.
	var args []string
	if len(cfg.Workers) > 0 {
		args = append(args, "--rpc", rpcList(cfg))
	}
	args = append(args, "-m", cfg.Model, "-c", strconv.Itoa(cfg.Ctx), "-dev", dev, "-fitt", strings.Join(margins, ","))
	args = append(args, fitterArgs(cfg)...)
	args = append(args, extra...)
	cmd := exec.CommandContext(ctx, exe(cfg, "llama-fit-params"), args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return Plan{}, ctx.Err()
		}
		return Plan{}, fmt.Errorf("llama-fit-params: %w\n%s", err, tail(stderr.String(), 15))
	}
	blocks, err := blockCount(cfg.Model)
	if err != nil {
		return Plan{}, err
	}
	p, err := parseFit(stdout.String(), blocks, use)
	if err != nil {
		return p, err
	}
	p.Args = append([]string{"-dev", dev, "-fit", "off", "-c", strconv.Itoa(cfg.Ctx)}, p.Args...)
	return p, nil
}

// parseFit reads the fitter's answer, a line such as "-c 8192 -ngl 29 -ts 21,8",
// plus the -ot list it adds for a mixture-of-experts model.
// The -ts numbers are layers per device, in the reversed order fit passed them.
func parseFit(stdout string, blocks int, use []Device) (Plan, error) {
	p := Plan{Devices: use, Layers: make([]int, len(use))}
	p.Total = blocks + 1 // llama.cpp counts the output layer as one more

	m := nglArg.FindStringSubmatch(stdout)
	if m == nil {
		return p, fmt.Errorf("unexpected llama-fit-params answer: %q", strings.TrimSpace(stdout))
	}
	ngl, _ := strconv.Atoi(m[1])
	if ngl < 0 || ngl > p.Total {
		ngl = p.Total // -1 means "everything fits, nothing changed"
	}
	p.Args = []string{"-ngl", strconv.Itoa(ngl)}

	weights := make([]int, len(use))
	if m = tsArg.FindStringSubmatch(stdout); m != nil {
		parts := strings.Split(m[1], ",")
		if len(parts) != len(use) {
			return p, fmt.Errorf("fitter split %q does not match %d devices", m[1], len(use))
		}
		for i, s := range parts {
			weights[len(use)-1-i], _ = strconv.Atoi(s)
		}
		p.Args = append(p.Args, "-ts", m[1])
	} else {
		// No split given: llama.cpp divides in proportion to free memory.
		for i, d := range use {
			weights[i] = d.FreeMiB
		}
	}

	// For a mixture-of-experts model the fitter also says which layers' experts
	// stay in the host's RAM. Without that list the experts of every offloaded
	// layer would go to the card.
	if m = otArg.FindStringSubmatch(stdout); m != nil {
		p.Args = append(p.Args, "-ot", m[1])
		for _, rule := range strings.Split(m[1], ",") {
			if !strings.Contains(rule, "exps") || !strings.HasSuffix(rule, "=CPU") {
				continue
			}
			if !strings.Contains(rule, `blk\.`) {
				p.CPUExperts = blocks // a pattern with no layer number covers them all
				break
			}
			// The list runs one past the last block, the output layer, which has no experts.
			if lm := otLayer.FindStringSubmatch(rule); lm != nil {
				if n, _ := strconv.Atoi(lm[1]); n < blocks {
					p.CPUExperts++
				}
			}
		}
	}

	sum := 0
	for _, w := range weights {
		sum += w
	}
	if sum > 0 {
		given := 0
		for i, w := range weights {
			p.Layers[i] = ngl * w / sum
			given += p.Layers[i]
		}
		p.Layers[0] += ngl - given // rounding remainder; zero when -ts already holds layer counts
	}
	return p, nil
}

func tail(s string, lines int) string {
	all := strings.Split(strings.TrimRight(s, "\r\n"), "\n")
	if len(all) > lines {
		all = all[len(all)-lines:]
	}
	return strings.Join(all, "\n")
}
