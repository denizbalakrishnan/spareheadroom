package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// streamServer answers a chat request with lines as llama-server streams them.
func streamServer(t *testing.T, status int, lines ...string) string {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if status != http.StatusOK {
			http.Error(w, "loading model", status)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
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
	got, err := benchOnce(url, 80)
	if err != nil || got.GenPerSec != 7.5 || got.PromptPerSec != 30 || got.Tokens != 80 || got.FirstTokenMs <= 0 {
		t.Errorf("benchOnce = %+v, %v; want 7.5 tok/s, 30 for the prompt, 80 tokens and a first-token time", got, err)
	}

	url = streamServer(t, http.StatusOK, `{"choices":[{"delta":{"content":"Hi"}}]}`, `[DONE]`)
	if _, err := benchOnce(url, 80); err == nil || !strings.Contains(err.Error(), "timing figures") {
		t.Errorf("a stream without timings: %v", err)
	}
	url = streamServer(t, http.StatusServiceUnavailable)
	if _, err := benchOnce(url, 80); err == nil || !strings.Contains(err.Error(), "503") {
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

// Nonsense counts are refused before bench looks for a pool, so these need none.
func TestBenchRefusesNonsense(t *testing.T) {
	if err := cmdBench(0, 80, false); err == nil || !strings.Contains(err.Error(), "-n must be 1 or more") {
		t.Errorf("-n 0: %v", err)
	}
	if err := cmdBench(3, 0, false); err == nil || !strings.Contains(err.Error(), "-max-tokens must be 1 or more") {
		t.Errorf("-max-tokens 0: %v", err)
	}
}
