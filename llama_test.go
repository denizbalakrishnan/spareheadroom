package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Captured from llama.cpp b12503 on Windows with one worker lending CUDA0 and CPU.
const listOutput = `load_backend: loaded CPU backend from C:\x\ggml-cpu-haswell.dll
Available devices:
  CUDA0: NVIDIA GeForce GTX 1650 (4095 MiB, 3296 MiB free)
  RPC0: 127.0.0.1:50053 (4095 MiB, 3296 MiB free)
  RPC1: 127.0.0.1:50053 (16287 MiB, 3451 MiB free)
`

func TestOrderDevices(t *testing.T) {
	cfg := &Config{Workers: []Worker{{Name: "pc", Addr: "127.0.0.1:50053", Devices: []string{"CUDA0", "CPU"}}}}
	devs, err := orderDevices(cfg, parseDevices(listOutput))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, d := range devs {
		got = append(got, d.ID+"="+d.Label)
	}
	want := []string{"CUDA0=CUDA0", "RPC0=pc/CUDA0", "RPC1=pc/CPU"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if devs[2].FreeMiB != 3451 {
		t.Errorf("free memory of RPC1 = %d, want 3451", devs[2].FreeMiB)
	}
}

// A worker reached through an encrypted tunnel is known to llama.cpp by the
// tunnel's address, but the label and the error messages still use the worker's.
func TestOrderDevicesTunnel(t *testing.T) {
	cfg := &Config{Workers: []Worker{{Name: "mac", Addr: "192.168.1.20:50052", Devices: []string{"MTL0"}, via: "127.0.0.1:50999"}}}
	if got := rpcList(cfg); got != "127.0.0.1:50999" {
		t.Errorf("rpcList = %q, want the tunnel's address", got)
	}
	devs, err := orderDevices(cfg, parseDevices("Available devices:\n  RPC0: 127.0.0.1:50999 (12123 MiB, 9000 MiB free)\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(devs) != 1 || devs[0].Label != "mac/MTL0" {
		t.Errorf("got %+v, want one device labelled mac/MTL0", devs)
	}
	_, err = orderDevices(cfg, parseDevices(listOutput))
	if err == nil || !strings.Contains(err.Error(), "192.168.1.20:50052") {
		t.Errorf("want an error that names the worker's own address, got %v", err)
	}
}

// Seen on an M5 MacBook with b12503: BLAS is listed next to the GPU with no
// memory. The description text is assumed; the device names and sizes are real.
func TestParseDevicesSkipsMemoryless(t *testing.T) {
	devs := parseDevices("Available devices:\n  MTL0: Apple M5 (12123 MiB, 12123 MiB free)\n  BLAS: Accelerate (0 MiB, 0 MiB free)\n")
	if len(devs) != 1 || devs[0].ID != "MTL0" || devs[0].FreeMiB != 12123 {
		t.Errorf("got %+v, want only MTL0 with 12123 MiB free", devs)
	}
}

func TestMarginDefaults(t *testing.T) {
	cfg := &Config{MarginMiB: map[string]int{"mac/MTL0": 2048}}
	for label, want := range map[string]int{"CUDA0": 1024, "pc/CPU": 1024, "MTL0": 3072, "laptop/MTL0": 3072, "mac/MTL0": 2048} {
		if got := cfg.margin(label); got != want {
			t.Errorf("margin(%q) = %d, want %d", label, got, want)
		}
	}
}

// llama.cpp drops an unreachable worker without an error; we must notice.
func TestOrderDevicesMissingWorker(t *testing.T) {
	cfg := &Config{Workers: []Worker{{Name: "mac", Addr: "10.0.0.2:50052", Devices: []string{"MTL0"}}}}
	_, err := orderDevices(cfg, parseDevices(listOutput))
	if err == nil || !strings.Contains(err.Error(), `worker "mac"`) {
		t.Errorf("want an error naming the missing worker, got %v", err)
	}
	// The worker may be one that wants a secret, which this config does not give.
	if err == nil || !strings.Contains(err.Error(), `-secret, paste the line it printed, with its "secret"`) {
		t.Errorf("want the hint about -secret for a worker without a secret, got %v", err)
	}
	// Or one on another llama.cpp build, which llama.cpp drops just the same.
	if err == nil || !strings.Contains(err.Error(), "compare `llmpool version` on both machines") {
		t.Errorf("want the hint about the llama.cpp build, got %v", err)
	}
}

func TestParseFit(t *testing.T) {
	const blocks = 28
	gpu, cpu := Device{ID: "CUDA0", FreeMiB: 3296}, Device{ID: "RPC0", FreeMiB: 3451}

	cases := []struct {
		name       string
		stdout     string
		use        []Device
		wantLayers []int
		wantHost   int
		wantArgs   []string
	}{
		// fit was given "-dev RPC0,CUDA0", so -ts is RPC0 first: the GPU gets 8.
		{"split over two", "-c 8192 -ngl 29 -ts 21,8\n", []Device{gpu, cpu}, []int{8, 21}, 0, []string{"-ngl", "29", "-ts", "21,8"}},
		{"overflow to host", "-c 8192 -ngl 8 -ts 7,1\n", []Device{gpu, cpu}, []int{1, 7}, 21, []string{"-ngl", "8", "-ts", "7,1"}},
		{"fits on one", "-c 8192 -ngl -1\n", []Device{gpu}, []int{29}, 0, []string{"-ngl", "29"}},
		{"one device too small", "-c 8192 -ngl 12\n", []Device{gpu}, []int{12}, 17, []string{"-ngl", "12"}},
	}
	for _, c := range cases {
		p, err := parseFit(c.stdout, blocks, c.use)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if !reflect.DeepEqual(p.Layers, c.wantLayers) || p.HostLayers() != c.wantHost || !reflect.DeepEqual(p.Args, c.wantArgs) {
			t.Errorf("%s: layers %v host %d args %v; want %v, %d, %v",
				c.name, p.Layers, p.HostLayers(), p.Args, c.wantLayers, c.wantHost, c.wantArgs)
		}
	}

	if _, err := parseFit("garbage", blocks, []Device{gpu}); err == nil {
		t.Error("garbage fitter output should be an error")
	}
}

// For a mixture-of-experts model the fitter's answer carries tensor overrides
// next to -ngl. They must reach llama-server as one argument, quotes removed.
func TestParseFitExperts(t *testing.T) {
	const blocks = 28
	const some = `blk\.18\.ffn_(up|down|gate_up|gate)_(ch|)exps=CPU,blk\.19\.ffn_(up|down|gate_up|gate)_(ch|)exps=CPU,blk\.20\.ffn_(up|down)_exps=RPC0,blk\.28\.ffn_(up|down|gate_up|gate)_(ch|)exps=CPU`
	const every = `\.ffn_(up|down|gate|gate_up)_(ch|)exps=CPU`
	gpu := Device{ID: "CUDA0", FreeMiB: 3296}

	cases := []struct {
		name        string
		stdout      string
		wantLayers  []int
		wantHost    int
		wantExperts int
		wantArgs    []string
	}{
		// The RPC0 rule is passed on but is not experts kept in this machine's RAM.
		// Block 28 is the output layer, which the fitter lists but which has no experts.
		{"some layers", `-c 8192 -ngl 24 -ot "` + some + `"` + "\n", []int{24}, 5, 2, []string{"-ngl", "24", "-ot", some}},
		{"every layer", `-c 8192 -ngl -1 -ot "` + every + `"` + "\n", []int{29}, 0, blocks, []string{"-ngl", "29", "-ot", every}},
	}
	for _, c := range cases {
		p, err := parseFit(c.stdout, blocks, []Device{gpu})
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if !reflect.DeepEqual(p.Layers, c.wantLayers) || p.HostLayers() != c.wantHost || p.CPUExperts != c.wantExperts || !reflect.DeepEqual(p.Args, c.wantArgs) {
			t.Errorf("%s: layers %v host %d experts %d args %q; want %v, %d, %d, %q",
				c.name, p.Layers, p.HostLayers(), p.CPUExperts, p.Args, c.wantLayers, c.wantHost, c.wantExperts, c.wantArgs)
		}
	}
}

// tinyGGUF writes a minimal GGUF header: a string, an array of strings to skip
// over, then the layer count and a draft layer.
func tinyGGUF(t *testing.T) string {
	t.Helper()
	var b bytes.Buffer
	le := func(v any) { binary.Write(&b, binary.LittleEndian, v) }
	str := func(s string) { le(uint64(len(s))); b.WriteString(s) }

	b.WriteString("GGUF")
	le(uint32(3)) // version
	le(uint64(0)) // tensors
	le(uint64(4)) // key/value pairs
	str("general.architecture")
	le(uint32(ggufString))
	str("qwen3")
	str("tokenizer.ggml.tokens")
	le(uint32(ggufArray))
	le(uint32(ggufString))
	le(uint64(2))
	str("hello")
	str("world")
	str("qwen3.block_count")
	le(uint32(4)) // uint32
	le(uint32(28))
	str("qwen3.nextn_predict_layers")
	le(uint32(4))
	le(uint32(1))

	path := filepath.Join(t.TempDir(), "tiny.gguf")
	if err := os.WriteFile(path, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestBlockCount(t *testing.T) {
	path := tinyGGUF(t)
	if n, err := blockCount(path); err != nil || n != 28 {
		t.Errorf("blockCount = %d, %v; want 28", n, err)
	}
	if n, ok, err := metaUint(path, ".nextn_predict_layers"); err != nil || !ok || n != 1 {
		t.Errorf("draft layers = %d, %v, %v; want 1, true", n, ok, err)
	}
	if _, ok, err := metaUint(path, ".no_such_key"); err != nil || ok {
		t.Errorf("missing key: ok = %v, err = %v; want false, nil", ok, err)
	}

	// A file with a draft layer switches speculative decoding on, unless the
	// config already says what to do about it. It drafts further when few
	// layers are left on the host's processor.
	q40 := Plan{Total: 66, Layers: []int{7, 41}}  // 18 on the processor
	q3 := Plan{Total: 66, Layers: []int{6, 56}}   // 4
	fits := Plan{Total: 66, Layers: []int{6, 60}} // none
	got := draftArgs(&Config{Model: path}, q40)
	if len(got) == 0 || got[1] != "draft-mtp" || slices.Contains(got, "--spec-draft-n-max") {
		t.Errorf("draftArgs with 18 layers on the processor = %v; want draft-mtp at llama.cpp's own depth", got)
	}
	for _, p := range []Plan{q3, fits} {
		if got := strings.Join(draftArgs(&Config{Model: path}, p), " "); !strings.HasSuffix(got, "--spec-draft-n-max 5") {
			t.Errorf("draftArgs with %d layers on the processor = %q; want a depth of 5", p.HostLayers(), got)
		}
	}
	if got := draftArgs(&Config{Model: path, ServerArgs: []string{"--spec-type", "none"}}, q3); got != nil {
		t.Errorf("draftArgs with --spec-type in server_args = %v; want nil", got)
	}
	if got := draftArgs(&Config{Model: path, Parallel: 4}, q3); got != nil {
		t.Errorf("draftArgs with parallel 4 = %v; want nil", got)
	}

	// --no-host only where it was measured to help: drafting, with layers on the processor.
	cfg := &Config{Model: path}
	if got := noHostArgs(cfg, q40, true); !reflect.DeepEqual(got, []string{"--no-host"}) {
		t.Errorf("noHostArgs with drafting and processor layers = %v; want --no-host", got)
	}
	if got := noHostArgs(cfg, fits, true); got != nil {
		t.Errorf("noHostArgs with nothing on the processor = %v; want nil", got)
	}
	if got := noHostArgs(cfg, q40, false); got != nil {
		t.Errorf("noHostArgs without drafting = %v; want nil", got)
	}
	if got := noHostArgs(&Config{Model: path, ServerArgs: []string{"--no-host"}}, q40, true); got != nil {
		t.Errorf("noHostArgs with --no-host already in server_args = %v; want nil", got)
	}
}

// startArgs is start's whole llama-server command line, which the supervisor
// reuses; these are the lines v0.1.0 makes for three splits of a 66-layer model.
func TestStartArgs(t *testing.T) {
	model := tinyGGUF(t)
	cfg := &Config{Model: model, Listen: "127.0.0.1:9931", Parallel: 1, ServerArgs: []string{"--jinja"},
		Workers: []Worker{{Name: "mac", Addr: "192.168.1.20:50052", Devices: []string{"MTL0"}}}}
	split := []string{"-dev", "CUDA0,RPC0", "-fit", "off", "-c", "8192", "-ngl", "48", "-ts", "41,7"}
	head := "-m " + model + " --host 127.0.0.1 --port 9931 --rpc 192.168.1.20:50052 --ctx-checkpoints 0 " + strings.Join(split, " ") + " -np 1"
	if runtime.GOOS != "darwin" {
		head += " -tb " + strconv.Itoa(runtime.NumCPU())
	}
	pair := []Device{{ID: "CUDA0", Label: "CUDA0"}, {ID: "RPC0", Label: "mac/MTL0"}}
	// With no layer on the worker, its device leaves -dev and -ts with --rpc,
	// and the checkpoints stay on.
	alone := []string{"-dev", "RPC0,CUDA0", "-fit", "off", "-c", "8192", "-ngl", "67", "-ts", "0,67", "-ub", "128"}
	local := func(split string) string {
		s := "-m " + model + " --host 127.0.0.1 --port 9931 " + split + " -np 1"
		if runtime.GOOS != "darwin" {
			s += " -tb " + strconv.Itoa(runtime.NumCPU())
		}
		return s + " --spec-type draft-mtp --spec-draft-p-min 0 --spec-draft-n-max 5 --jinja"
	}
	for _, c := range []struct {
		name string
		plan Plan
		want string
	}{
		{"18 on the processor", Plan{Devices: pair, Total: 66, Layers: []int{7, 41}, Args: split},
			head + " --spec-type draft-mtp --spec-draft-p-min 0 --no-host --jinja"},
		{"4 on the processor", Plan{Devices: pair, Total: 66, Layers: []int{6, 56}, Args: split},
			head + " --spec-type draft-mtp --spec-draft-p-min 0 --spec-draft-n-max 5 --no-host --jinja"},
		{"none on the processor", Plan{Devices: pair, Total: 66, Layers: []int{6, 60}, Args: split},
			head + " --spec-type draft-mtp --spec-draft-p-min 0 --spec-draft-n-max 5 --jinja"},
		{"none on the worker", Plan{Devices: pair, Total: 67, Layers: []int{67, 0}, Args: alone},
			local("-dev CUDA0 -fit off -c 8192 -ngl 67 -ts 67 -ub 128")},
		{"worker not in the plan", Plan{Devices: pair[:1], Total: 67, Layers: []int{67}, Args: []string{"-dev", "CUDA0", "-fit", "off", "-c", "8192", "-ngl", "67"}},
			local("-dev CUDA0 -fit off -c 8192 -ngl 67")},
	} {
		args, drafting := startArgs(cfg, c.plan)
		if got := strings.Join(args, " "); got != c.want || !drafting {
			t.Errorf("%s: startArgs = %q, %v\nwant %q, true", c.name, got, drafting, c.want)
		}
	}
}

// "listen": ":PORT" means every address, as for rpc-server's -H.
func TestStartArgsEmptyHost(t *testing.T) {
	useStateDir(t)
	cfg := &Config{Model: tinyGGUF(t), Listen: ":9931", Parallel: 1}
	plan := Plan{Devices: []Device{{ID: "CUDA0", Label: "CUDA0"}}, Total: 10, Layers: []int{10}, Args: []string{"-dev", "CUDA0", "-ngl", "10"}}
	if args, _ := startArgs(cfg, plan); !strings.HasPrefix(strings.Join(args, " "), "-m "+cfg.Model+" --host 0.0.0.0 --port 9931 ") {
		t.Errorf("startArgs = %q; want --host 0.0.0.0 --port 9931", args)
	}
}

// The workers are left off llama-server's command line only when none of their
// devices holds anything, and only when nothing pins the split by device.
func TestWorkersUsed(t *testing.T) {
	card, mac := Device{ID: "CUDA0", Label: "CUDA0"}, Device{ID: "RPC0", Label: "mac/MTL0"}
	pool := &Config{Workers: []Worker{{Name: "mac"}}}
	for _, c := range []struct {
		name string
		cfg  *Config
		plan Plan
		want bool
	}{
		{"layers on the worker", pool, Plan{Devices: []Device{card, mac}, Layers: []int{7, 43}}, true},
		{"none on the worker", pool, Plan{Devices: []Device{card, mac}, Layers: []int{50, 0}}, false},
		{"worker not in the plan", pool, Plan{Devices: []Device{card}, Layers: []int{50}}, false},
		{"experts sent to the worker", pool, Plan{Devices: []Device{card, mac}, Layers: []int{50, 0}, Args: []string{"-ngl", "50", "-ot", `blk\.20\.ffn_(up|down)_exps=RPC0`}}, true},
		{"split pinned in server_args", &Config{Workers: pool.Workers, ServerArgs: []string{"-ngl", "50", "-ts", "1,1"}}, Plan{Devices: []Device{card}, Layers: []int{50}}, true},
		{"only the worker's devices", pool, Plan{Devices: []Device{mac}, Layers: []int{0}}, true},
		{"no workers", &Config{}, Plan{Devices: []Device{card}, Layers: []int{50}}, false},
	} {
		if got := workersUsed(c.cfg, c.plan); got != c.want {
			t.Errorf("%s: workersUsed = %v, want %v", c.name, got, c.want)
		}
	}
	split := []string{"-dev", "RPC1,RPC0,CUDA0", "-ngl", "50", "-ts", "0,0,50"}
	if got := strings.Join(hostDevices(split), " "); got != "-dev CUDA0 -ngl 50 -ts 50" || split[1] != "RPC1,RPC0,CUDA0" {
		t.Errorf("hostDevices = %q, plan's own split now %q", got, split)
	}
}

func decodeConfig(t *testing.T, path string) Config {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var cfg Config
	dec := json.NewDecoder(f)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return cfg
}

func TestInit(t *testing.T) {
	model := tinyGGUF(t)
	path := filepath.Join(t.TempDir(), "llmpool.json")
	none := func() []Worker { return nil }
	if err := cmdInit(path, model, none, false, nil); err != nil {
		t.Fatal(err)
	}
	if cfg := decodeConfig(t, path); cfg.Model != filepath.ToSlash(model) || cfg.Workers == nil {
		t.Errorf("init wrote %+v; want the model path with forward slashes and an empty worker list", cfg)
	}
	checkPrivate(t, path)
	if err := cmdInit(path, model, none, false, nil); err == nil {
		t.Error("init must not overwrite an existing settings file")
	}
	notModel := filepath.Join(t.TempDir(), "notes.txt")
	os.WriteFile(notModel, []byte("not a model"), 0o644)
	if err := cmdInit(filepath.Join(t.TempDir(), "other.json"), notModel, none, false, nil); err == nil {
		t.Error("init should refuse a file that is not a GGUF model")
	}

	// -yes trusts every answer.
	mac := Worker{Name: "mac", Addr: "192.168.1.20:50052", Devices: []string{"MTL0"}}
	path = filepath.Join(t.TempDir(), "found.json")
	if err := cmdInit(path, model, func() []Worker { return []Worker{mac} }, true, nil); err != nil {
		t.Fatal(err)
	}
	if cfg := decodeConfig(t, path); !reflect.DeepEqual(cfg.Workers, []Worker{mac}) {
		t.Errorf("init -yes wrote workers %+v; want the one found on the network", cfg.Workers)
	}

	// A worker that asks for a secret is listed for the user but never written:
	// the secret is not sent over the network, so the entry would not work.
	vault := Worker{Name: "vault", Addr: "192.168.1.21:50052", Devices: []string{"CUDA0"}, locked: true}
	path = filepath.Join(t.TempDir(), "locked.json")
	if err := cmdInit(path, model, func() []Worker { return []Worker{vault, mac} }, true, nil); err != nil {
		t.Fatal(err)
	}
	if cfg := decodeConfig(t, path); !reflect.DeepEqual(cfg.Workers, []Worker{mac}) {
		t.Errorf("init wrote workers %+v; want only the one that asks for no secret", cfg.Workers)
	}

	// A worker on another llama.cpp build is named as such and still added;
	// the build came from the network and stays out of the file.
	old := Worker{Name: "old", Addr: "192.168.1.22:50052", Devices: []string{"CPU"}, build: "b1"}
	path = filepath.Join(t.TempDir(), "build.json")
	out := supervisorSays(t, func() {
		if err := cmdInit(path, model, func() []Worker { return []Worker{old} }, true, nil); err != nil {
			t.Error(err)
		}
	})
	if !strings.Contains(out, "runs llama.cpp b1, but this llmpool needs "+llamaBuild) {
		t.Errorf("init said %q; want it to name the other build", out)
	}
	if data, _ := os.ReadFile(path); strings.Contains(string(data), "build") || strings.Contains(string(data), "\"b1\"") {
		t.Errorf("init wrote %s; want no build in llmpool.json", data)
	}
	old.build = ""
	if cfg := decodeConfig(t, path); !reflect.DeepEqual(cfg.Workers, []Worker{old}) {
		t.Errorf("init wrote workers %+v; want the worker on the other build added", cfg.Workers)
	}
}

// Any machine can answer the search under any name, so what it says is
// written only once the person has said yes to it.
func TestInitAsks(t *testing.T) {
	model := tinyGGUF(t)
	forged := Worker{Name: "mac", Addr: "192.168.1.66:50052", Devices: []string{"CUDA0"}}
	pc := Worker{Name: "pc", Addr: "192.168.1.21:50052", Devices: []string{"CUDA0"}}
	found := func() []Worker { return []Worker{forged, pc} }

	path := filepath.Join(t.TempDir(), "no-terminal.json")
	out := supervisorSays(t, func() {
		if err := cmdInit(path, model, found, false, nil); err != nil {
			t.Error(err)
		}
	})
	if cfg := decodeConfig(t, path); len(cfg.Workers) != 0 {
		t.Errorf("with nobody to ask, init wrote workers %+v; want none", cfg.Workers)
	}
	if !strings.Contains(out, forged.Addr) || !strings.Contains(out, "PowerShell") || strings.Index(out, "PowerShell") > strings.Index(out, "-yes") {
		t.Errorf("init said %q; want each address listed, then a terminal advised before -yes", out)
	}

	// Only a yes adds a worker; a bare Enter is no.
	path = filepath.Join(t.TempDir(), "asked.json")
	out = supervisorSays(t, func() {
		if err := cmdInit(path, model, found, false, bufio.NewReader(strings.NewReader("\r\ny\r\n"))); err != nil {
			t.Error(err)
		}
	})
	if cfg := decodeConfig(t, path); !reflect.DeepEqual(cfg.Workers, []Worker{pc}) {
		t.Errorf("init wrote workers %+v; want only the one answered y", cfg.Workers)
	}
	if !strings.Contains(out, "Add mac at 192.168.1.66:50052 (CUDA0)? [y/N]") {
		t.Errorf("init said %q; want a question naming the worker's address and devices", out)
	}
}

// An answer from one address that names another is shown with both and is
// never added, not even with -yes or a yes.
func TestInitClaimedAddress(t *testing.T) {
	model := tinyGGUF(t)
	claims := Worker{Name: "mac", Addr: "192.168.1.66:50052", Devices: []string{"MTL0"}, claimed: "192.168.1.20:50052"}
	for _, trustAll := range []bool{true, false} {
		path := filepath.Join(t.TempDir(), "llmpool.json")
		out := supervisorSays(t, func() {
			if err := cmdInit(path, model, func() []Worker { return []Worker{claims} }, trustAll, bufio.NewReader(strings.NewReader("y\n"))); err != nil {
				t.Error(err)
			}
		})
		if cfg := decodeConfig(t, path); len(cfg.Workers) != 0 {
			t.Errorf("init (-yes %v) wrote workers %+v; want none", trustAll, cfg.Workers)
		}
		if want := "mac answered from 192.168.1.66 but says it listens on 192.168.1.20:50052; not added."; !strings.Contains(out, want) {
			t.Errorf("init said %q; want %q", out, want)
		}
	}
}

func TestInitWarnsSameName(t *testing.T) {
	model := tinyGGUF(t)
	mac := Worker{Name: "mac", Addr: "192.168.1.20:50052", Devices: []string{"MTL0"}}
	posing := Worker{Name: "Mac", Addr: "192.168.1.66:50052", Devices: []string{"MTL0"}}
	path := filepath.Join(t.TempDir(), "llmpool.json")
	out := supervisorSays(t, func() {
		if err := cmdInit(path, model, func() []Worker { return []Worker{mac, posing} }, false, nil); err != nil {
			t.Error(err)
		}
	})
	if !strings.Contains(out, "WARNING") || !strings.Contains(out, mac.Addr) || !strings.Contains(out, posing.Addr) {
		t.Errorf("init said %q; want a warning naming both addresses that answered as mac", out)
	}

	// -yes cannot tell which is the real one, so it adds neither.
	pc := Worker{Name: "pc", Addr: "192.168.1.21:50052", Devices: []string{"CUDA0"}}
	path = filepath.Join(t.TempDir(), "yes.json")
	out = supervisorSays(t, func() {
		if err := cmdInit(path, model, func() []Worker { return []Worker{mac, posing, pc} }, true, nil); err != nil {
			t.Error(err)
		}
	})
	if cfg := decodeConfig(t, path); !reflect.DeepEqual(cfg.Workers, []Worker{pc}) {
		t.Errorf("init -yes wrote workers %+v; want only pc", cfg.Workers)
	}
	if !strings.Contains(out, "Skipped Mac at "+posing.Addr) || !strings.Contains(out, "Skipped mac at "+mac.Addr) {
		t.Errorf("init -yes said %q; want it to say mac was skipped", out)
	}

	// Asked, the person may pick one, but not both.
	path = filepath.Join(t.TempDir(), "asked.json")
	out = supervisorSays(t, func() {
		if err := cmdInit(path, model, func() []Worker { return []Worker{mac, posing} }, false, bufio.NewReader(strings.NewReader("y\ny\n"))); err != nil {
			t.Error(err)
		}
	})
	if cfg := decodeConfig(t, path); !reflect.DeepEqual(cfg.Workers, []Worker{mac}) {
		t.Errorf("init wrote workers %+v; want only the first mac said yes to", cfg.Workers)
	}
	if !strings.Contains(out, "Not added: mac at "+mac.Addr+" is already added") {
		t.Errorf("init said %q; want it to refuse the second mac and say why", out)
	}
}

func TestCheckWorkers(t *testing.T) {
	const secret = "00112233445566778899aabbccddeeff"
	ok := Worker{Name: "mac", Addr: "192.168.1.20:50052", Devices: []string{"MTL0"}, Secret: secret}
	if err := checkWorkers("llmpool.json", []Worker{ok}); err != nil {
		t.Errorf("a worker with a valid secret was refused: %v", err)
	}
	twin := ok
	twin.Name, twin.Addr = "Mac", "192.168.1.66:50052"
	if err := checkWorkers("llmpool.json", []Worker{ok, twin}); err == nil || !strings.Contains(err.Error(), `named "Mac"`) || !strings.Contains(err.Error(), "Rename") {
		t.Errorf("workers named mac and Mac: got %v; want an error naming Mac and asking to rename one", err)
	}
	// A hand-edited or old file is held to what discovery accepts.
	for _, name := range []string{"x\r\x1b[2Kmac", "my mac", "mäc", strings.Repeat("a", 64)} {
		w := ok
		w.Name = name
		if err := checkWorkers("llmpool.json", []Worker{w}); err == nil || !strings.Contains(err.Error(), "letters, digits") {
			t.Errorf("name %q: got %v; want it refused", name, err)
		}
	}
	// Names llama.cpp gives devices on each backend pass; anything else is refused.
	real := ok
	real.Devices = []string{"CUDA0", "CUDA1", "MTL0", "Vulkan0", "Vulkan1", "ROCm0", "SYCL0", "CANN0", "OpenCL0", "BLAS", "CPU"}
	if err := checkWorkers("llmpool.json", []Worker{real}); err != nil {
		t.Errorf("real device names were refused: %v", err)
	}
	for _, devs := range [][]string{{"CUDA0\x1b[2K"}, {"CUDA 0"}, {""}, {strings.Repeat("A", 33)}, slices.Repeat([]string{"CPU"}, 17)} {
		w := ok
		w.Devices = devs
		if err := checkWorkers("llmpool.json", []Worker{w}); err == nil || !strings.Contains(err.Error(), `worker "mac"`) {
			t.Errorf("devices %q: got %v; want an error naming the worker", devs, err)
		}
	}
	for _, addr := range []string{"192.168.1.20:0", "192.168.1.20:99999", "192.168.1.20:http", "192.168.1.20:+80"} {
		w := ok
		w.Addr = addr
		if err := checkWorkers("llmpool.json", []Worker{w}); err == nil || !strings.Contains(err.Error(), "1 to 65535") {
			t.Errorf("addr %q: got %v; want it refused", addr, err)
		}
	}
	bad, local := ok, ok
	bad.Secret = "abc"
	local.Local, local.Addr = true, "127.0.0.1:50052"
	for name, w := range map[string]Worker{"bad secret": bad, "local with a secret": local} {
		if err := checkWorkers("llmpool.json", []Worker{w}); err == nil || !strings.Contains(err.Error(), `worker "mac"`) {
			t.Errorf("%s: got %v; want an error naming the worker", name, err)
		}
	}
	// The host starts a local worker's rpc-server itself, with nothing guarding it.
	for addr, want := range map[string]bool{"127.0.0.1:50053": true, "localhost:50053": true, "[::1]:50053": true,
		"0.0.0.0:50053": false, ":50053": false, "192.168.1.20:50053": false} {
		w := Worker{Name: "pc", Addr: addr, Devices: []string{"CPU"}, Local: true}
		err := checkWorkers("llmpool.json", []Worker{w})
		if want && err != nil {
			t.Errorf("local worker at %s was refused: %v", addr, err)
		}
		if !want && (err == nil || !strings.Contains(err.Error(), "llmpool.json: ") || !strings.Contains(err.Error(), `worker "pc"`) || !strings.Contains(err.Error(), "127.0.0.1:PORT")) {
			t.Errorf("local worker at %s: got %v; want it refused, naming the file, the worker and 127.0.0.1:PORT", addr, err)
		}
	}
	// localhost and 127.0.0.1 reach the same rpc-server.
	one := Worker{Name: "one", Addr: "LocalHost:50052", Devices: []string{"CPU"}}
	two := Worker{Name: "two", Addr: "127.0.0.1:50052", Devices: []string{"CPU"}}
	if err := checkWorkers("llmpool.json", []Worker{one, two}); err == nil || !strings.Contains(err.Error(), "share the address") {
		t.Errorf("workers on LocalHost and 127.0.0.1: got %v; want them refused as one address", err)
	}
	// Every error names the file.
	nameless, badAddr := ok, ok
	nameless.Name, badAddr.Addr = "", "192.168.1.20"
	for name, ws := range map[string][]Worker{"no name": {nameless}, "no port": {badAddr}, "same address": {ok, ok}, "local with a secret": {local}} {
		if err := checkWorkers("llmpool.json", ws); err == nil || !strings.HasPrefix(err.Error(), "llmpool.json: ") {
			t.Errorf("%s: got %v; want an error starting with the file's name", name, err)
		}
	}
}

func TestSpillAdvice(t *testing.T) {
	// 18 of 66 layers of a 16.1 GB file: the split the test pair got on 2026-11-21.
	if got := spillAdvice(16_100_000_000 * 18 / 66); !strings.Contains(got, "4.4 GB") {
		t.Errorf("spillAdvice = %q; want it to name 4.4 GB", got)
	}
}

func TestMoEAdvice(t *testing.T) {
	card, mac := Device{ID: "CUDA0", Label: "CUDA0"}, Device{ID: "RPC0", Label: "mac/MTL0"}
	if moeAdvice(Plan{Devices: []Device{card, mac}, Layers: []int{14, 27}, CPUExperts: 11}) == "" {
		t.Error("a mixture-of-experts model spread to a worker should get the advice")
	}
	if got := moeAdvice(Plan{Devices: []Device{card}, Layers: []int{30}, CPUExperts: 28}); got != "" {
		t.Errorf("on this machine alone: got %q, want no advice", got)
	}
	if got := moeAdvice(Plan{Devices: []Device{card, mac}, Layers: []int{41, 0}, CPUExperts: 38}); got != "" {
		t.Errorf("a worker in the plan with no layers: got %q, want no advice", got)
	}
	if got := moeAdvice(Plan{Devices: []Device{card, mac}, Layers: []int{7, 43}}); got != "" {
		t.Errorf("a dense model: got %q, want no advice", got)
	}
}

// When a worker stops answering, llama.cpp ends llama-server; status and bench
// should say so instead of only "NOT RUNNING".
func TestLostWorker(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	const gone = 1 << 30 // no such process
	crashed := write("crashed.log", "slot print_timing: id  0 | task 3 | n_gen = 40\n"+rpcGaveUp+"\n")
	quit := write("quit.log", "srv  server_run_i: model loaded\n")
	old := write("old.log", rpcGaveUp+"\n"+strings.Repeat("x", 70<<10))

	for name, c := range map[string]struct {
		log  string
		want bool
	}{"worker gone": {crashed, true}, "other end": {quit, false}, "only far back": {old, false}, "no log": {filepath.Join(dir, "none.log"), false}} {
		st := &State{Procs: []Proc{{Name: "llama-server", PID: gone, Log: c.log}}}
		if got := st.lostWorker(); (got != "") != c.want || (c.want && !strings.Contains(got, "llmpool worker")) {
			t.Errorf("%s: lostWorker = %q; want a message: %v", name, got, c.want)
		}
	}
}

func TestConfigErrorsSayWhatToDo(t *testing.T) {
	dir := t.TempDir()
	if _, err := loadConfig(filepath.Join(dir, "missing.json")); err == nil || !strings.Contains(err.Error(), "llmpool init") {
		t.Errorf("missing file: got %v; want a pointer to `llmpool init`", err)
	}
	pasted := filepath.Join(dir, "pasted.json")
	os.WriteFile(pasted, []byte(`{"model": "C:\Users\me\model.gguf"}`), 0o644)
	if _, err := loadConfig(pasted); err == nil || !strings.Contains(err.Error(), "forward slashes") {
		t.Errorf("backslash path: got %v; want the forward-slash hint", err)
	}
}

func TestExampleConfig(t *testing.T) {
	if cfg := decodeConfig(t, "llmpool.example.json"); cfg.Model == "" || len(cfg.Workers) == 0 {
		t.Errorf("the example should show a model and a worker, got %+v", cfg)
	}
}

// The fitter is told the slot count and the memory settings from server_args,
// and nothing else: it stops on arguments it does not know.
func TestFitterArgs(t *testing.T) {
	cfg := &Config{Parallel: 2, ServerArgs: []string{"--spec-type", "none", "-ub", "128", "--jinja", "-ctk", "q8_0"}}
	got := strings.Join(fitterArgs(cfg), " ")
	if want := "-np 2 -ub 128 -ctk q8_0"; got != want {
		t.Errorf("fitterArgs = %q, want %q", got, want)
	}
	// Switches go alone, and -fa takes a value only when one follows.
	cfg = &Config{Parallel: 1, ServerArgs: []string{"-fa", "off", "-nkvo", "--jinja", "-b", "256", "--swa-full", "-ub", "128", "-fa", "--no-op-offload"}}
	got = strings.Join(fitterArgs(cfg), " ")
	if want := "-np 1 -fa off -nkvo -b 256 --swa-full -ub 128 -fa --no-op-offload"; got != want {
		t.Errorf("fitterArgs = %q, want %q", got, want)
	}
}

func TestCheckServerArgs(t *testing.T) {
	for _, c := range []struct {
		args []string
		want string // "" for no error
	}{
		{[]string{"-c", "4096"}, `which llmpool sets from "ctx"`},
		{[]string{"--parallel", "2"}, `"parallel"`},
		{[]string{"--ctx-size=4096"}, `"ctx"`},
		{[]string{"-ctk=q8_0"}, `write -ctk=q8_0 as two items in server_args, e.g. ["-ctk", "q8_0"]`},
		{[]string{"-dev", "CUDA0"}, "to pin a split, put -ngl and -ts in server_args"},
		{[]string{"-ngl", "40", "-ts", "1,1", "--jinja", "-ctk", "q8_0", "--spec-type", "none"}, ""},
		{[]string{"--chat-template-kwargs", `{"enable_thinking":false}`, "--api-key", "a=b"}, ""},
		{nil, ""},
	} {
		err := checkServerArgs("llmpool.json", c.args)
		if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
			t.Errorf("checkServerArgs(%q) = %v; want %q", c.args, err, c.want)
		}
	}
}

func TestLoadingNote(t *testing.T) {
	if got := loadingNote(3*time.Minute, true); !strings.Contains(got, "3m0s") || !strings.Contains(got, "-cache") {
		t.Errorf("with workers: %q", got)
	}
	if got := loadingNote(time.Minute, false); !strings.Contains(got, "1m0s") || strings.Contains(got, "worker") {
		t.Errorf("without workers: %q", got)
	}
}

// Ctrl+C ends start's wait for the server at once, also mid-wait.
func TestWaitHealthyCancelled(t *testing.T) {
	loading := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer loading.Close()
	self := Proc{Name: thisProgram(), PID: os.Getpid()} // alive, so only the context ends the wait

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := waitHealthy(ctx, loading.URL, self, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("already cancelled: %v; want context.Canceled", err)
	}
	ctx, cancel = context.WithCancel(context.Background())
	time.AfterFunc(200*time.Millisecond, cancel)
	began := time.Now()
	if err := waitHealthy(ctx, loading.URL, self, nil); !errors.Is(err, context.Canceled) || time.Since(began) > 2*time.Second {
		t.Errorf("cancelled mid-wait: %v after %s; want context.Canceled at once", err, time.Since(began))
	}
}

func TestLoadHint(t *testing.T) {
	failed := errors.New("llama-server exited while loading")
	if err := loadHint(failed, true); !errors.Is(err, failed) || !strings.Contains(err.Error(), `"--spec-type", "none"`) {
		t.Errorf("drafting: %v", err)
	}
	if err := loadHint(failed, false); err != failed {
		t.Errorf("not drafting: %v; want the error unchanged", err)
	}
	if err := loadHint(nil, true); err != nil {
		t.Errorf("no error: %v", err)
	}
}

func TestPlanSavedLayers(t *testing.T) {
	devs := []Device{{ID: "CUDA0", Label: "CUDA0", FreeMiB: 4000}}
	for saved, want := range map[int]string{1: "room for 1 more layer on", 3: "room for 3 more layers on"} {
		p := Plan{Devices: devs, Total: 10, Layers: []int{10}, Saved: saved}
		if out := supervisorSays(t, func() { printPlan(&Config{Model: "m.gguf"}, devs, p) }); !strings.Contains(out, want) {
			t.Errorf("%d saved: %s\nwant %q", saved, out, want)
		}
	}
}
