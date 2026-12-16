package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// What llama-server b12774 printed for Qwen3 1.7B, which has no draft layer,
// started with --spec-type draft-mtp (2026-12-16).
const noDraftLayerLog = `0.02.068.570 W operator(): failed to measure the memory of the extra model, fitting without it: failed to create llama_context from model
0.17.804.740 I common_speculative_init_result: creating MTP draft context against the target model 'm.gguf'
0.17.804.747 W llama_init_from_model: context type MTP requested but model doesn't contain MTP layers
0.17.808.227 E common_speculative_init_result: failed to create MTP context
0.17.913.192 E srv  server_run_i: exiting due to model loading error
`

func TestDraftFailure(t *testing.T) {
	for _, c := range []struct{ name, log, want string }{
		{"no draft layer", noDraftLayerLog, "context type MTP requested but"},
		{"a draft layer llama.cpp cannot run", `x.cpp:10: GGML_ASSERT(head_w && "GLM4 MTP: missing LM head") failed` + "\n", "GLM4 MTP"},
		{"too little memory for it", "E ggml_gallocr_reserve_n: failed to allocate CUDA0 buffer of size 1\n" + noDraftLayerLog, ""},
		{"a lost worker", noDraftLayerLog + rpcGaveUp + "\n", ""},
		{"another failure", "E load_model: failed to open m.gguf\n", ""},
		{"drafting that worked", "I creating MTP draft context against the target model 'm.gguf'\n", ""},
	} {
		if got := draftFailure(c.log); (got == "") != (c.want == "") || !strings.Contains(got, c.want) {
			t.Errorf("%s: draftFailure = %q; want a line with %q", c.name, got, c.want)
		}
	}
}

// fakeServer stands in for llama-server: it prints its arguments, and with
// drafting on it prints says and ends. Without, it answers /health.
func fakeServer(says string, args []string) int {
	fmt.Println("args:", strings.Join(args, " "))
	if slices.Contains(args, "draft-mtp") {
		fmt.Print(says)
		return 1
	}
	i := slices.Index(args, "--port")
	fmt.Println(http.ListenAndServe("127.0.0.1:"+args[i+1], http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})))
	return 1
}

// servePool sets up what loadModel needs: the stand-in as llama-server, a model
// with a draft layer, and one worker that answers.
func servePool(t *testing.T, says string) (*Config, Plan, *State) {
	useStateDir(t)
	if err := os.MkdirAll(stateDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(self)
	if err == nil {
		err = os.WriteFile(filepath.Join(dir, exeName("llama-server")), data, 0o755)
	}
	if err != nil {
		t.Fatal(err)
	}
	port, err := freePort()
	if err != nil {
		t.Fatal(err)
	}
	ln := listenLocal(t)
	fakeRPC(ln)
	t.Setenv("LLMPOOL_TEST_SERVER", says)
	cfg := &Config{LlamaDir: dir, Model: tinyGGUF(t), Listen: "127.0.0.1:" + port, Parallel: 1,
		Workers: []Worker{{Name: "mac", Addr: ln.Addr().String(), Devices: []string{"MTL0"}}}}
	plan := Plan{Devices: []Device{{ID: "RPC0", Label: "mac/MTL0"}}, Total: 29, Layers: []int{29}, Args: []string{"-dev", "RPC0", "-ngl", "29"}}
	st := &State{URL: apiURL(cfg)}
	t.Cleanup(func() {
		stopAll(st)
		// Windows does not delete the folder of a program that still runs.
		for i := 0; st.anyAlive() && i < 100; i++ {
			time.Sleep(50 * time.Millisecond)
		}
	})
	return cfg, plan, st
}

func setPauses(t *testing.T, d time.Duration) {
	mac, worker := macPause, workerPause
	macPause, workerPause = d, d
	t.Cleanup(func() { macPause, workerPause = mac, worker })
}

func readLog(name string) string {
	data, _ := os.ReadFile(filepath.Join(stateDir(), name))
	return string(data)
}

func TestLoadWithoutDraft(t *testing.T) {
	setPauses(t, 10*time.Millisecond)
	cfg, plan, st := servePool(t, noDraftLayerLog)
	args, drafting := startArgs(cfg, plan)
	if !drafting {
		t.Fatal("the test model should switch drafting on")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := loadModel(ctx, cfg, plan, st, args, drafting, true); err != nil {
		t.Fatalf("loadModel = %v; want the second load to work", err)
	}
	if first, second := readLog("host.prev.log"), readLog("host.log"); !strings.Contains(first, "draft-mtp") || strings.Contains(second, "spec") || !strings.Contains(second, "args:") {
		t.Errorf("first load:\n%s\nsecond load:\n%s\nwant drafting in the first only", first, second)
	}
	if len(st.Procs) != 1 || !st.anyAlive() {
		t.Errorf("processes after the second load: %v; want one, running", st.Procs)
	}

	// The supervisor reads the state file and must not draft again either.
	saved, err := loadState()
	if err != nil || saved == nil || !saved.NoDraft {
		t.Fatalf("state after the second load = %+v, %v; want no_draft", saved, err)
	}
	again, err := freshConfig(&Config{Model: cfg.Model, Parallel: 1}, saved)
	if err != nil {
		t.Fatal(err)
	}
	if _, drafting := startArgs(again, plan); drafting {
		t.Error("the supervisor would switch drafting on again")
	}
}

// Any other failure is reported at once, not tried again.
func TestLoadOtherFailure(t *testing.T) {
	setPauses(t, 10*time.Millisecond)
	cfg, plan, st := servePool(t, "E ggml_gallocr_reserve_n: failed to allocate CUDA0 buffer of size 1\n"+noDraftLayerLog)
	args, drafting := startArgs(cfg, plan)
	err := loadModel(context.Background(), cfg, plan, st, args, drafting, true)
	if err == nil || !strings.Contains(err.Error(), "failed to allocate") || !strings.Contains(err.Error(), `"--spec-type", "none"`) {
		t.Errorf("loadModel = %v; want the log and how to turn drafting off", err)
	}
	if st.NoDraft || readLog("host.prev.log") != "" {
		t.Error("the model was loaded a second time")
	}
}

// A worker that stopped answering is named, and the model is not loaded on it.
func TestLoadWorkerGone(t *testing.T) {
	setPauses(t, 10*time.Millisecond)
	cfg, plan, st := servePool(t, noDraftLayerLog)
	gone := listenLocal(t)
	cfg.Workers[0].Addr = gone.Addr().String()
	gone.Close()
	args, drafting := startArgs(cfg, plan)
	if err := loadModel(context.Background(), cfg, plan, st, args, drafting, true); err == nil || !strings.Contains(err.Error(), `worker "mac"`) {
		t.Errorf("loadModel = %v; want an error naming the worker", err)
	}
	if readLog("host.prev.log") != "" {
		t.Error("the model was loaded a second time")
	}
}

// Ctrl+C, or `llmpool stop` in another window, in the pause between the two
// loads ends start, and nothing is started.
func TestLoadEndedInPause(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	for _, c := range []struct {
		name string
		end  func()
		want error
	}{
		{"llmpool stop", func() { os.Remove(statePath()) }, errStopped},
		{"Ctrl+C", cancel, context.Canceled},
	} {
		t.Run(c.name, func(t *testing.T) {
			setPauses(t, time.Hour)
			cfg, plan, st := servePool(t, noDraftLayerLog)
			args, drafting := startArgs(cfg, plan)
			done := make(chan error, 1)
			go func() { done <- loadModel(ctx, cfg, plan, st, args, drafting, true) }()
			for i := 0; i < 600 && !strings.Contains(readLog("host.log"), "exiting due to"); i++ {
				time.Sleep(50 * time.Millisecond)
			}
			time.Sleep(2 * time.Second) // loadModel looks every half second whether it ended
			c.end()
			select {
			case err := <-done:
				if !errors.Is(err, c.want) {
					t.Errorf("loadModel = %v; want %v", err, c.want)
				}
			case <-time.After(30 * time.Second):
				t.Fatal("loadModel still waits 30 s later")
			}
			if st.NoDraft || readLog("host.prev.log") != "" || st.anyAlive() {
				t.Error("something was started afterwards")
			}
		})
	}
}
