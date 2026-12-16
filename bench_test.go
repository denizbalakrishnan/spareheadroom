package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

// streamServer answers a chat request with lines as llama-server streams them.
func streamServer(t *testing.T, status int, lines ...string) string {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if status != http.StatusOK {
			http.Error(w, "loading model", status)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		time.Sleep(5 * time.Millisecond) // Windows's clock can read an instant answer as 0 ms
		for _, l := range lines {
			fmt.Fprintf(w, "data: %s\n\n", l)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestBenchOnce(t *testing.T) {
	url := streamServer(t, http.StatusOK,
		`{"choices":[{"delta":{"reasoning_content":"Hm"}}]}`,
		`{"choices":[{"delta":{"content":"Hi"}}]}`,
		`{"choices":[],"timings":{"prompt_per_second":30,"predicted_per_second":7.5,"predicted_n":80}}`,
		`[DONE]`)
	got, err := benchOnce(url, 80, benchOptions{})
	if err != nil || got.GenPerSec != 7.5 || got.PromptPerSec != 30 || got.Tokens != 80 || got.FirstTokenMs <= 0 {
		t.Errorf("benchOnce = %+v, %v; want 7.5 tok/s, 30 for the prompt, 80 tokens and a first-token time", got, err)
	}
	if got.ReasoningChunks != 1 || got.AnswerChunks != 1 || got.FirstAnswerMs < got.FirstTokenMs || got.DraftN != nil {
		t.Errorf("benchOnce = %+v; want 1 reasoning and 1 answer chunk, the answer no earlier than the first token, no drafting", got)
	}

	url = streamServer(t, http.StatusOK, `{"choices":[{"delta":{"content":"Hi"}}]}`, `[DONE]`)
	if _, err := benchOnce(url, 80, benchOptions{}); err == nil || !strings.Contains(err.Error(), "timing figures") {
		t.Errorf("a stream without timings: %v", err)
	}
	url = streamServer(t, http.StatusServiceUnavailable)
	if _, err := benchOnce(url, 80, benchOptions{}); err == nil || !strings.Contains(err.Error(), "503") {
		t.Errorf("a 503 answer: %v", err)
	}
}

func TestMedian(t *testing.T) {
	for _, c := range []struct {
		xs   []float64
		want float64
	}{
		{[]float64{3, 1, 2}, 2},
		{[]float64{4, 1, 3, 2}, 2.5},
		{nil, 0},
	} {
		if got := median(c.xs); got != c.want {
			t.Errorf("median(%v) = %v, want %v", c.xs, got, c.want)
		}
	}
}

// The default request is byte for byte the one bench sent before it had options,
// so its figures stay comparable with the dated ones.
func TestBenchDefaultBody(t *testing.T) {
	const before = `{"cache_prompt":false,"max_tokens":200,"messages":[{"content":"Summarize the following in three sentences.\n\nA relay team is only as fast as the sum of its legs. Each runner covers a fixed stretch of track and hands a baton to the next. The baton is light, so the handoff costs little as long as both runners are ready. Swapping a slow runner for a faster one helps in proportion to how long that runner's leg is. Making the baton lighter helps almost not at all. Coaches therefore give the longest stretch to the fastest runner and keep the slowest runner's leg as short as the rules allow.","role":"user"}],"stream":true,"stream_options":{"include_usage":true}}`
	url, bodies := captureServer(t)
	if _, err := benchOnce(url, 200, benchOptions{}); err != nil {
		t.Fatal(err)
	}
	if got := (<-bodies); got != before {
		t.Errorf("default body changed:\n got %s\nwant %s", got, before)
	}
}

func TestBenchOptionsBody(t *testing.T) {
	url, bodies := captureServer(t)
	seed := 7
	run, err := benchOnce(url, 200, benchOptions{Prompt: "code", Seed: &seed, NoThink: true})
	if err != nil {
		t.Fatal(err)
	}
	var req struct {
		Messages []struct{ Content string }
		Seed     *int
		Kwargs   map[string]bool `json:"chat_template_kwargs"`
	}
	if err := json.Unmarshal([]byte(<-bodies), &req); err != nil {
		t.Fatal(err)
	}
	if req.Messages[0].Content != benchPrompts["code"] || req.Seed == nil || *req.Seed != 7 || run.Seed == nil || *run.Seed != 7 {
		t.Errorf("body %+v, run seed %v; want the code prompt and seed 7", req, run.Seed)
	}
	if think, ok := req.Kwargs["enable_thinking"]; !ok || think {
		t.Errorf("chat_template_kwargs = %v; want enable_thinking false", req.Kwargs)
	}
}

// captureServer answers like llama-server and hands over each request body.
func captureServer(t *testing.T) (string, chan string) {
	bodies := make(chan string, 10)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		bodies <- string(b)
		fmt.Fprintf(w, "data: %s\n\n", `{"choices":[{"delta":{"content":"Hi"}}]}`)
		fmt.Fprintf(w, "data: %s\n\n", `{"choices":[],"timings":{"prompt_per_second":30,"predicted_per_second":7.5,"predicted_n":80}}`)
	}))
	t.Cleanup(srv.Close)
	return srv.URL, bodies
}

// A whole bench against a fake pool: the first run is labelled and stays in the
// median, the seed steps per run, and drafting and reasoning lines appear only
// for the runs whose stream carried them.
func TestBenchOutput(t *testing.T) {
	var n int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n++
		var req struct{ Seed int }
		b, _ := io.ReadAll(r.Body)
		json.Unmarshal(b, &req)
		if req.Seed != 4+n {
			t.Errorf("run %d sent seed %d, want %d", n, req.Seed, 4+n)
		}
		if n == 2 {
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"Hm\"}}]}\n\n")
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Hi\"}}]}\n\n")
		timings := fmt.Sprintf(`"prompt_per_second":30,"predicted_per_second":%d,"predicted_n":80`, n)
		if n == 3 {
			timings += `,"draft_n":50,"draft_n_accepted":31`
		}
		fmt.Fprintf(w, "data: {\"choices\":[],\"timings\":{%s}}\n\n", timings)
	}))
	defer srv.Close()
	dir := t.TempDir()
	for _, v := range []string{"HOME", "XDG_CACHE_HOME", "LOCALAPPDATA"} {
		t.Setenv(v, dir)
	}
	os.MkdirAll(stateDir(), 0o755)
	// This test's own process stands in for llama-server, alive.
	st, _ := json.Marshal(State{URL: srv.URL, Model: "m.gguf", Procs: []Proc{{Name: thisProgram(), PID: os.Getpid(), Log: "host.log"}}})
	if err := os.WriteFile(statePath(), st, 0o644); err != nil {
		t.Fatal(err)
	}

	seed := 5
	var err error
	out := supervisorSays(t, func() { err = cmdBench(3, 80, false, benchOptions{Prompt: "prose", Seed: &seed, NoThink: true}) })
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"options: prompt prose; seed 5 for run 1, one more for each later run; thinking off\n",
		"run 1: first run of this bench;",
		"run 2: 1 reasoning chunks, then 1 answer chunks; first answer token after",
		"run 3: drafting: 31 of 50 drafted tokens accepted\n",
		"median: 2.00 tok/s",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	for _, unwanted := range []string{"run 2: first run", "run 1: drafting", "run 2: drafting", "run 1: 1 reasoning", "run 3: 1 reasoning"} {
		if strings.Contains(out, unwanted) {
			t.Errorf("output has %q:\n%s", unwanted, out)
		}
	}

	n = 0
	out = supervisorSays(t, func() { err = cmdBench(1, 80, true, benchOptions{Seed: &seed}) })
	var res benchResult
	if err != nil || json.Unmarshal([]byte(out), &res) != nil || !res.Runs[0].First || res.Runs[0].Seed == nil || res.Runs[0].DraftN != nil {
		t.Errorf("JSON %s, %v; want run 1 marked first, its seed, no drafting", out, err)
	}
}

// Without options bench prints no options line, and a plain run adds nothing to today's line.
func TestBenchQuietByDefault(t *testing.T) {
	out := supervisorSays(t, func() {
		benchOptionsLine(benchOptions{})
		benchRunLines(2, benchRun{AnswerChunks: 3})
	})
	if out != "" {
		t.Errorf("printed %q, want nothing", out)
	}
}

// Nonsense counts are refused before bench looks for a pool, so these need none.
func TestBenchRefusesNonsense(t *testing.T) {
	if err := cmdBench(0, 80, false, benchOptions{}); err == nil || !strings.Contains(err.Error(), "-n must be 1 or more") {
		t.Errorf("-n 0: %v", err)
	}
	if err := cmdBench(3, 0, false, benchOptions{}); err == nil || !strings.Contains(err.Error(), "-max-tokens must be 1 or more") {
		t.Errorf("-max-tokens 0: %v", err)
	}
	if err := cmdBench(3, 80, false, benchOptions{Prompt: "poem"}); err == nil || err.Error() != `unknown prompt "poem"; the prompts are code, prose, relay` {
		t.Errorf("-prompt poem: %v", err)
	}
	seed := -2
	if err := cmdBench(3, 80, false, benchOptions{Seed: &seed}); err == nil || !strings.Contains(err.Error(), "-seed must be 0 or more") {
		t.Errorf("-seed -2: %v", err)
	}
}
