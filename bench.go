package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// A fixed prompt of roughly 120 tokens, so "time to first token" includes a
// realistic amount of prompt reading.
const benchPrompt = `Summarize the following in three sentences.

A relay team is only as fast as the sum of its legs. Each runner covers a fixed stretch of track and hands a baton to the next. The baton is light, so the handoff costs little as long as both runners are ready. Swapping a slow runner for a faster one helps in proportion to how long that runner's leg is. Making the baton lighter helps almost not at all. Coaches therefore give the longest stretch to the fastest runner and keep the slowest runner's leg as short as the rules allow.`

type benchRun struct {
	FirstTokenMs float64 `json:"first_token_ms"`
	GenPerSec    float64 `json:"gen_tokens_per_s"`
	PromptPerSec float64 `json:"prompt_tokens_per_s"`
	Tokens       int     `json:"tokens"`
	Error        string  `json:"error,omitempty"`
}

type benchResult struct {
	Model              string         `json:"model"`
	Runs               []benchRun     `json:"runs"`
	Completed          int            `json:"completed"`
	MedianGenPerSec    float64        `json:"median_gen_tokens_per_s"`
	MedianFirstTokenMs float64        `json:"median_first_token_ms"`
	ProcessMiB         map[string]int `json:"process_mib"`  // this machine's pool processes, after the runs
	GPUUsedMiB         []int          `json:"gpu_used_mib"` // NVIDIA only; empty elsewhere
}

// streamChunk is the part of llama-server's streaming reply the benchmark reads.
// The speeds come from the server's own timers, so they exclude HTTP overhead.
type streamChunk struct {
	Choices []struct {
		Delta struct {
			Content   string `json:"content"`
			Reasoning string `json:"reasoning_content"`
		} `json:"delta"`
	} `json:"choices"`
	Timings *struct {
		PromptPerSecond    float64 `json:"prompt_per_second"`
		PredictedPerSecond float64 `json:"predicted_per_second"`
		PredictedN         int     `json:"predicted_n"`
	} `json:"timings"`
}

func benchOnce(url string, maxTokens int) (benchRun, error) {
	body, _ := json.Marshal(map[string]any{
		"messages":       []map[string]string{{"role": "user", "content": benchPrompt}},
		"stream":         true,
		"max_tokens":     maxTokens,
		"cache_prompt":   false, // otherwise runs after the first skip reading the prompt
		"stream_options": map[string]bool{"include_usage": true},
	})
	var run benchRun
	sent := time.Now()
	resp, err := http.Post(url+"/v1/chat/completions", "application/json", bytes.NewReader(body))
	if err != nil {
		return run, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 500))
		return run, fmt.Errorf("server answered %s: %s", resp.Status, msg)
	}

	lines := bufio.NewScanner(resp.Body)
	lines.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for lines.Scan() {
		data, ok := strings.CutPrefix(lines.Text(), "data: ")
		if !ok || data == "[DONE]" {
			continue
		}
		var c streamChunk
		if err := json.Unmarshal([]byte(data), &c); err != nil {
			return run, fmt.Errorf("unreadable stream line: %w", err)
		}
		// Thinking tokens count: the wait for them is real.
		if run.FirstTokenMs == 0 && len(c.Choices) > 0 && c.Choices[0].Delta.Content+c.Choices[0].Delta.Reasoning != "" {
			run.FirstTokenMs = float64(time.Since(sent).Microseconds()) / 1000
		}
		if c.Timings != nil {
			run.GenPerSec = c.Timings.PredictedPerSecond
			run.PromptPerSec = c.Timings.PromptPerSecond
			run.Tokens = c.Timings.PredictedN
		}
	}
	if err := lines.Err(); err != nil {
		return run, err
	}
	if run.Tokens == 0 {
		return run, errors.New("the stream ended without the server's timing figures")
	}
	return run, nil
}

func median(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	sort.Float64s(xs)
	mid := len(xs) / 2
	if len(xs)%2 == 1 {
		return xs[mid]
	}
	return (xs[mid-1] + xs[mid]) / 2
}

func gpuUsedMiB() []int {
	out, err := exec.Command("nvidia-smi", "--query-gpu=memory.used", "--format=csv,noheader,nounits").Output()
	if err != nil {
		return nil
	}
	var used []int
	for _, f := range strings.Fields(string(out)) {
		if n, err := strconv.Atoi(f); err == nil {
			used = append(used, n)
		}
	}
	return used
}

func cmdBench(runs, maxTokens int, asJSON bool) error {
	if runs < 1 {
		return errors.New("-n must be 1 or more")
	}
	if maxTokens < 1 {
		return errors.New("-max-tokens must be 1 or more")
	}
	st, err := loadState()
	if err != nil {
		return err
	}
	if st == nil {
		return errors.New("the pool is not running; run `llmpool start` first")
	}
	res := benchResult{Model: st.Model, ProcessMiB: map[string]int{}}
	var speeds, firsts []float64
	for i := 1; i <= runs; i++ {
		run, err := benchOnce(st.URL, maxTokens)
		if err != nil {
			run.Error = err.Error()
		} else {
			res.Completed++
			speeds = append(speeds, run.GenPerSec)
			firsts = append(firsts, run.FirstTokenMs)
		}
		res.Runs = append(res.Runs, run)
		if !asJSON {
			if err != nil {
				fmt.Printf("run %d: FAILED: %v\n", i, err)
			} else {
				fmt.Printf("run %d: %6.2f tok/s generating, %6.2f tok/s reading the prompt, first token after %.0f ms, %d tokens\n",
					i, run.GenPerSec, run.PromptPerSec, run.FirstTokenMs, run.Tokens)
			}
		}
	}
	res.MedianGenPerSec, res.MedianFirstTokenMs = median(speeds), median(firsts)
	for _, p := range st.Procs {
		if _, rssKB, ok := procInfo(p.PID); ok {
			res.ProcessMiB[fmt.Sprintf("%s (pid %d)", p.Name, p.PID)] = rssKB / 1024
		}
	}
	res.GPUUsedMiB = gpuUsedMiB()

	if asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(res)
	}
	fmt.Printf("median: %.2f tok/s, first token after %.0f ms, %d of %d runs completed\n",
		res.MedianGenPerSec, res.MedianFirstTokenMs, res.Completed, runs)
	names := slices.Sorted(maps.Keys(res.ProcessMiB))
	for _, name := range names {
		fmt.Printf("memory: %s holds %d MiB\n", name, res.ProcessMiB[name])
	}
	for i, mib := range res.GPUUsedMiB {
		fmt.Printf("memory: NVIDIA GPU %d has %d MiB in use (all programs)\n", i, mib)
	}
	fmt.Println("note: memory on other machines is not visible from here; measure it there.")
	if res.Completed < runs {
		if why := st.lostWorker(); why != "" {
			return fmt.Errorf("%d of %d runs failed. %s", runs-res.Completed, runs, why)
		}
		return fmt.Errorf("%d of %d runs failed", runs-res.Completed, runs)
	}
	return nil
}
