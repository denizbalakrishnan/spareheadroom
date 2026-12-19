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

// The texts of the seeded test the dated records in BASELINES.md were taken
// with; "relay" is the default prompt above.
var benchPrompts = map[string]string{
	"relay": benchPrompt,
	"code": `Rewrite this Python function with type hints and a docstring. Keep the logic exactly the same and output only the code.

def merge_intervals(intervals):
    if not intervals:
        return []
    intervals = sorted(intervals, key=lambda x: x[0])
    merged = [list(intervals[0])]
    for start, end in intervals[1:]:
        last = merged[-1]
        if start <= last[1]:
            last[1] = max(last[1], end)
        else:
            merged.append([start, end])
    result = []
    for start, end in merged:
        result.append((start, end))
    return result


def total_covered(intervals):
    total = 0
    for start, end in merge_intervals(intervals):
        total += end - start
    return total


def find_gaps(intervals, lo, hi):
    gaps = []
    cursor = lo
    for start, end in merge_intervals(intervals):
        if start > cursor:
            gaps.append((cursor, min(start, hi)))
        cursor = max(cursor, end)
        if cursor >= hi:
            break
    if cursor < hi:
        gaps.append((cursor, hi))
    return gaps
`,
	"prose": `Write a short, original story of about 300 words about a lighthouse keeper who finds an unexpected visitor on the rocks one winter night. Use vivid, specific details and no dialogue tags like "said".`,
}

// benchOptions change the request; their zero value sends the default one.
type benchOptions struct {
	Prompt  string // a name in benchPrompts; "" is "relay"
	Seed    *int   // seed of run 1, each later run the next; nil sends none
	NoThink bool
	key     string // the pool's API key; "" sends none
}

type benchRun struct {
	FirstTokenMs    float64 `json:"first_token_ms"`
	GenPerSec       float64 `json:"gen_tokens_per_s"`
	PromptPerSec    float64 `json:"prompt_tokens_per_s"`
	Tokens          int     `json:"tokens"`
	Error           string  `json:"error,omitempty"`
	First           bool    `json:"first_run,omitempty"`
	Seed            *int    `json:"seed,omitempty"`
	FirstAnswerMs   float64 `json:"first_answer_ms,omitempty"`
	ReasoningChunks int     `json:"reasoning_chunks,omitempty"`
	AnswerChunks    int     `json:"answer_chunks,omitempty"`
	DraftN          *int    `json:"draft_n,omitempty"`
	DraftAccepted   *int    `json:"draft_n_accepted,omitempty"`
}

type benchResult struct {
	Model              string         `json:"model"`
	Prompt             string         `json:"prompt,omitempty"`
	ThinkingOff        bool           `json:"thinking_off,omitempty"`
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
		DraftN             *int    `json:"draft_n"`
		DraftAccepted      *int    `json:"draft_n_accepted"`
	} `json:"timings"`
}

func benchOnce(url string, maxTokens int, opt benchOptions) (benchRun, error) {
	prompt := benchPrompt
	if opt.Prompt != "" {
		prompt = benchPrompts[opt.Prompt]
	}
	req := map[string]any{
		"messages":       []map[string]string{{"role": "user", "content": prompt}},
		"stream":         true,
		"max_tokens":     maxTokens,
		"cache_prompt":   false, // otherwise runs after the first skip reading the prompt
		"stream_options": map[string]bool{"include_usage": true},
	}
	var run benchRun
	if opt.Seed != nil {
		req["seed"] = *opt.Seed
		run.Seed = opt.Seed
	}
	if opt.NoThink {
		// How llama-server passes a switch to the model's chat template.
		req["chat_template_kwargs"] = map[string]bool{"enable_thinking": false}
	}
	body, _ := json.Marshal(req)
	post, err := http.NewRequest(http.MethodPost, url+"/v1/chat/completions", bytes.NewReader(body))
	if err != nil {
		return run, err
	}
	post.Header.Set("Content-Type", "application/json")
	authorize(post, opt.key)
	sent := time.Now()
	resp, err := http.DefaultClient.Do(post)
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
		if len(c.Choices) > 0 {
			if c.Choices[0].Delta.Reasoning != "" {
				run.ReasoningChunks++
			}
			if c.Choices[0].Delta.Content != "" {
				run.AnswerChunks++
				if run.FirstAnswerMs == 0 {
					run.FirstAnswerMs = float64(time.Since(sent).Microseconds()) / 1000
				}
			}
		}
		if c.Timings != nil {
			run.GenPerSec = c.Timings.PredictedPerSecond
			run.PromptPerSec = c.Timings.PromptPerSecond
			run.Tokens = c.Timings.PredictedN
			run.DraftN, run.DraftAccepted = c.Timings.DraftN, c.Timings.DraftAccepted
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

// benchOptionsLine says which options changed the request; with none it prints nothing.
func benchOptionsLine(opt benchOptions) {
	var on []string
	if opt.Prompt != "" {
		on = append(on, "prompt "+opt.Prompt)
	}
	if opt.Seed != nil {
		on = append(on, fmt.Sprintf("seed %d for run 1, one more for each later run", *opt.Seed))
	}
	if opt.NoThink {
		on = append(on, "thinking off")
	}
	if len(on) > 0 {
		fmt.Printf("options: %s\n", strings.Join(on, "; "))
	}
}

// benchRunLines prints what a run showed beyond today's figures, only when it is there.
func benchRunLines(i int, run benchRun) {
	if run.First {
		fmt.Printf("run %d: first run of this bench; if it is the first request since the pool loaded, it starts cold. It counts in the median.\n", i)
	}
	if run.ReasoningChunks > 0 {
		if run.AnswerChunks > 0 {
			fmt.Printf("run %d: %d reasoning chunks, then %d answer chunks; first answer token after %.0f ms\n",
				i, run.ReasoningChunks, run.AnswerChunks, run.FirstAnswerMs)
		} else {
			fmt.Printf("run %d: %d reasoning chunks and no answer within -max-tokens\n", i, run.ReasoningChunks)
		}
	}
	if run.DraftN != nil && run.DraftAccepted != nil && *run.DraftN > 0 {
		fmt.Printf("run %d: drafting: %d of %d drafted tokens accepted\n", i, *run.DraftAccepted, *run.DraftN)
	}
}

func cmdBench(runs, maxTokens int, asJSON bool, opt benchOptions) error {
	if runs < 1 {
		return errors.New("-n must be 1 or more")
	}
	if maxTokens < 1 {
		return errors.New("-max-tokens must be 1 or more")
	}
	if _, ok := benchPrompts[opt.Prompt]; opt.Prompt != "" && !ok {
		return fmt.Errorf("unknown prompt %q; the prompts are %s", opt.Prompt, strings.Join(slices.Sorted(maps.Keys(benchPrompts)), ", "))
	}
	if opt.Seed != nil && *opt.Seed < 0 {
		return errors.New("-seed must be 0 or more")
	}
	st, err := loadState()
	if err != nil {
		return err
	}
	if st == nil {
		return errors.New("the pool is not running; run `llmpool start` first")
	}
	// bench sends the key, so only once the process that should hold the
	// pool's address is running; any other program there would receive it.
	switch holder, broken := poolHolder(st, st.URL); {
	case broken != "":
		return fmt.Errorf("bench sent nothing to %s: %s", st.URL, broken)
	case holder == "":
		return fmt.Errorf("bench sent nothing to %s: the pool's own process there is not running; `llmpool status` says why", st.URL)
	}
	if opt.key, err = st.apiKey(); err != nil {
		return err
	}
	res := benchResult{Model: st.Model, Prompt: opt.Prompt, ThinkingOff: opt.NoThink, ProcessMiB: map[string]int{}}
	if !asJSON {
		benchOptionsLine(opt)
	}
	var speeds, firsts []float64
	for i := 1; i <= runs; i++ {
		o := opt
		if opt.Seed != nil {
			seed := *opt.Seed + i - 1
			o.Seed = &seed
		}
		run, err := benchOnce(st.URL, maxTokens, o)
		run.First = i == 1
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
				benchRunLines(i, run)
			}
		}
	}
	res.MedianGenPerSec, res.MedianFirstTokenMs = median(speeds), median(firsts)
	for _, p := range st.Procs {
		if name, rssKB, ok := procInfo(p.PID); ok && sameProgram(name, p.Name) {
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
