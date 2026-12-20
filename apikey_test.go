package main

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestReachable(t *testing.T) {
	for listen, want := range map[string]bool{
		"127.0.0.1:9931":          false,
		"127.0.0.2:9931":          false,
		"localhost:9931":          false,
		"LocalHost:9931":          false,
		"[::1]:9931":              false,
		"[::ffff:127.0.0.1]:9931": false,
		"0.0.0.0:9931":            true,
		"[::]:9931":               true,
		":9931":                   true,
		"192.168.1.10:9931":       true,
		"[fe80::1]:9931":          true,
		"[2001:db8::1]:9931":      true,
		"pool.example:9931":       true,
	} {
		if got := reachable(listen); got != want {
			t.Errorf("reachable(%q) = %v, want %v", listen, got, want)
		}
	}
}

// useStateDir points stateDir at a fresh folder on every system.
func useStateDir(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	for _, v := range []string{"HOME", "XDG_CACHE_HOME", "LOCALAPPDATA"} {
		t.Setenv(v, dir)
	}
	if err := os.MkdirAll(stateDir(), 0o755); err != nil {
		t.Fatal(err)
	}
}

// With "api_key" absent on loopback, and whenever server_args carry a key,
// the command line is today's. Absent on a reachable address, or true on any,
// adds the key file; false never does.
func TestStartArgsKey(t *testing.T) {
	useStateDir(t)
	model := tinyGGUF(t)
	plan := Plan{Devices: []Device{{ID: "CUDA0", Label: "CUDA0"}}, Total: 10, Layers: []int{10}, Args: []string{"-dev", "CUDA0", "-ngl", "10"}}
	line := func(host, key string) string {
		s := "-m " + model + " --host " + host + " --port 9931 -dev CUDA0 -ngl 10 -np 1"
		if runtime.GOOS != "darwin" {
			s += " -tb " + strconv.Itoa(runtime.NumCPU())
		}
		if d := draftArgs(&Config{Model: model, Parallel: 1}, plan); d != nil {
			s += " " + strings.Join(d, " ")
		}
		return s + key + " --jinja"
	}
	on, off := true, false
	withKey := " --api-key-file " + keyPath()
	for _, c := range []struct {
		name, listen string
		apiKey       *bool
		own          []string
		want         string
	}{
		{"loopback", "127.0.0.1:9931", nil, nil, line("127.0.0.1", "")},
		{"localhost", "localhost:9931", nil, nil, line("localhost", "")},
		{"IPv6 loopback", "[::1]:9931", nil, nil, line("::1", "")},
		{"loopback, api_key true", "127.0.0.1:9931", &on, nil, line("127.0.0.1", withKey)},
		{"loopback, api_key false", "127.0.0.1:9931", &off, nil, line("127.0.0.1", "")},
		{"every address", "0.0.0.0:9931", nil, nil, line("0.0.0.0", withKey)},
		{"a network address, api_key true", "192.168.1.10:9931", &on, nil, line("192.168.1.10", withKey)},
		{"api_key false", "0.0.0.0:9931", &off, nil, line("0.0.0.0", "")},
		{"own key", "0.0.0.0:9931", nil, []string{"--api-key", "k"}, line("0.0.0.0", "") + " --api-key k"},
		{"own key, api_key true", "127.0.0.1:9931", &on, []string{"--api-key", "k"}, line("127.0.0.1", "") + " --api-key k"},
		{"own key file", "0.0.0.0:9931", nil, []string{"--api-key-file=/keys"}, line("0.0.0.0", "") + " --api-key-file=/keys"},
	} {
		cfg := &Config{Model: model, Listen: c.listen, Parallel: 1, APIKey: c.apiKey, ServerArgs: append([]string{"--jinja"}, c.own...)}
		args, _ := startArgs(cfg, plan)
		if got := strings.Join(args, " "); got != c.want {
			t.Errorf("%s: startArgs = %q\nwant %q", c.name, got, c.want)
		}
		if i := slices.Index(args, "--api-key-file"); i >= 0 && c.own == nil && args[i+1] != keyPath() {
			t.Errorf("%s: the key file is not one argument: %q", c.name, args)
		}
	}
}

// With the relay, llama-server listens on 127.0.0.1, but the relay's reachable
// address still makes it ask for the key, also when the supervisor restarts it.
func TestStartArgsKeyRelay(t *testing.T) {
	useStateDir(t)
	cfg := &Config{Model: tinyGGUF(t), Listen: "0.0.0.0:9931", Parallel: 1, Relay: true}
	plan := Plan{Devices: []Device{{ID: "CUDA0", Label: "CUDA0"}}, Total: 10, Layers: []int{10}, Args: []string{"-dev", "CUDA0", "-ngl", "10"}}
	started := *cfg
	started.upstream = "127.0.0.1:41234"
	again, err := freshConfig(cfg, &State{Upstream: started.upstream})
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]*Config{"start": &started, "restart": again} {
		args, _ := startArgs(c, plan)
		i := slices.Index(args, "--api-key-file")
		if !slices.Contains(args, "127.0.0.1") || i < 0 || args[i+1] != keyPath() {
			t.Errorf("%s: startArgs = %q; want llama-server on 127.0.0.1 with --api-key-file %s", name, args, keyPath())
		}
	}
}

func TestKeyLines(t *testing.T) {
	useStateDir(t)
	on, off := true, false
	reach := keyLines(&Config{Listen: "0.0.0.0:9931"})
	if len(reach) != 2 || !strings.Contains(reach[0], "other machines can reach") || !strings.Contains(reach[1], keyPath()) || !strings.Contains(reach[1], "status -show-key") {
		t.Errorf("reachable: %q", reach)
	}
	forced := keyLines(&Config{Listen: "127.0.0.1:9931", APIKey: &on})
	if len(forced) != 2 || !strings.Contains(forced[0], `"api_key" is true`) || !strings.Contains(forced[1], keyPath()) {
		t.Errorf("loopback, api_key true: %q", forced)
	}
	if open := keyLines(&Config{Listen: "0.0.0.0:9931", APIKey: &off}); len(open) != 1 || !strings.Contains(open[0], "every machine that can reach 0.0.0.0:9931") {
		t.Errorf("api_key false: %q", open)
	}
	for _, cfg := range []*Config{{Listen: "127.0.0.1:9931"}, {Listen: "127.0.0.1:9931", APIKey: &off}, {Listen: "0.0.0.0:9931", ServerArgs: []string{"--api-key", "k"}}} {
		if got := keyLines(cfg); got != nil {
			t.Errorf("listen %s, server_args %q: %q; want nothing", cfg.Listen, cfg.ServerArgs, got)
		}
	}
}

// The key is made once, as one line of 64 hex characters only its owner can
// read, and kept after that.
func TestMakeKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "spareheadroom", "api-key")
	if err := makeKey(path); err != nil {
		t.Fatal(err)
	}
	first, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	key, found := strings.CutSuffix(string(first), "\n")
	if b, err := hex.DecodeString(key); !found || err != nil || len(key) != 64 || len(b) != keyLen {
		t.Errorf("key file holds %q; want 64 hex characters and a newline", first)
	}
	if info, err := os.Stat(path); err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("key file: %v, %v; want mode 0600", info.Mode(), err)
	}
	if err := makeKey(path); err != nil {
		t.Fatal(err)
	}
	if again, _ := os.ReadFile(path); string(again) != string(first) {
		t.Errorf("second start replaced the key: %q, was %q", again, first)
	}
	if got, err := readKey(path); err != nil || got != key {
		t.Errorf("readKey = %q, %v; want %q", got, err, key)
	}

	other := filepath.Join(filepath.Dir(path), "other")
	os.WriteFile(other, []byte("not a key"), 0o600)
	if err := makeKey(other); err == nil || !strings.Contains(err.Error(), "does not hold an API key") {
		t.Errorf("a file holding something else: %v", err)
	}
	if kept, _ := os.ReadFile(other); string(kept) != "not a key" {
		t.Errorf("a file holding something else was replaced: %q", kept)
	}

	if key, err := (&State{}).apiKey(); key != "" || err != nil {
		t.Errorf("no key file: %q, %v; want none", key, err)
	}
	if _, err := (&State{KeyFile: filepath.Join(filepath.Dir(path), "gone")}).apiKey(); err == nil || !strings.Contains(err.Error(), "that file is gone") {
		t.Errorf("missing key file: %v", err)
	}
}

// fakePool answers like llama-server started with key, or with none when key
// is "": /health with or without a key, as this llama.cpp build does
// (2026-12-16), the rest only with it. It records each request's path and
// Authorization header, joined by a space.
func fakePool(t *testing.T, key string) (string, *[]string) {
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got := r.Header.Get("Authorization")
		seen = append(seen, r.URL.Path+" "+got)
		if r.URL.Path == "/health" {
			fmt.Fprint(w, `{"status":"ok"}`)
			return
		}
		if key != "" && got != "Bearer "+key {
			http.Error(w, `{"error":{"message":"Invalid API Key"}}`, http.StatusUnauthorized)
			return
		}
		fmt.Fprintf(w, "data: %s\n\n", `{"choices":[{"delta":{"content":"Hi"}}]}`)
		fmt.Fprintf(w, "data: %s\n\n", `{"choices":[],"timings":{"prompt_per_second":30,"predicted_per_second":7.5,"predicted_n":80}}`)
	}))
	t.Cleanup(srv.Close)
	return srv.URL, &seen
}

func writeState(t *testing.T, st State) {
	t.Helper()
	data, _ := json.Marshal(st)
	if err := os.WriteFile(statePath(), data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// Only bench sends the key. start's health check and status send none, also
// when the pool has one, and bench sends nothing while the pool's own process
// is not running.
func TestRequestsSendKey(t *testing.T) {
	useStateDir(t)
	if err := makeKey(keyPath()); err != nil {
		t.Fatal(err)
	}
	key, _ := readKey(keyPath())
	url, seen := fakePool(t, key)
	self := Proc{Name: thisProgram(), PID: os.Getpid()}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := waitHealthy(ctx, url, self, nil); err != nil {
		t.Errorf("health check: %v", err)
	}
	if _, err := benchOnce(url, 80, benchOptions{key: key}); err != nil {
		t.Errorf("bench with the key: %v", err)
	}
	if _, err := benchOnce(url, 80, benchOptions{}); err == nil || !strings.Contains(err.Error(), "401") {
		t.Errorf("bench without the key: %v; want 401", err)
	}

	// This test's own process stands in for llama-server, alive.
	host := Proc{Name: thisProgram(), PID: os.Getpid(), Log: filepath.Join(stateDir(), "host.log")}
	writeState(t, State{URL: url, Model: "m.gguf", KeyFile: keyPath(), Procs: []Proc{host}})
	var err error
	out := supervisorSays(t, func() { err = cmdStatus(false) })
	if err != nil || !strings.Contains(out, "is ready") || strings.Contains(out, key) {
		t.Errorf("status: %v\n%s\nwant ready, and the key not shown", err, out)
	}
	out = supervisorSays(t, func() { err = cmdStatus(true) })
	if err != nil || !strings.Contains(out, "API key:   "+key) {
		t.Errorf("status -show-key: %v\n%s", err, out)
	}
	out = supervisorSays(t, func() { err = cmdBench(1, 80, true, benchOptions{}) })
	if err != nil {
		t.Errorf("bench with the pool's key file: %v\n%s", err, out)
	}
	health, keyed := 0, 0
	for _, s := range *seen {
		path, auth, _ := strings.Cut(s, " ")
		switch {
		case path == "/health" && auth != "":
			t.Errorf("a health check sent %q", auth)
		case path == "/health":
			health++
		case auth == "Bearer "+key:
			keyed++
		}
	}
	if health < 3 || keyed < 2 {
		t.Errorf("%d health checks without a key and %d chat requests with it; want 3 and 2 at least: %q", health, keyed, *seen)
	}

	// A key set in server_args, unknown to spareheadroom, does not stop status.
	writeState(t, State{URL: url, Model: "m.gguf", Procs: []Proc{host}})
	if out = supervisorSays(t, func() { err = cmdStatus(false) }); err != nil || !strings.Contains(out, "is ready") {
		t.Errorf("status against a key spareheadroom does not know: %v\n%s", err, out)
	}
	writeState(t, State{URL: url, Model: "m.gguf", KeyFile: filepath.Join(stateDir(), "gone"), Procs: []Proc{host}})
	if err := cmdBench(1, 80, true, benchOptions{}); err == nil || !strings.Contains(err.Error(), "that file is gone") {
		t.Errorf("bench with the key file gone: %v", err)
	}

	gone := func(role string) Proc {
		return Proc{Name: "no-such-program", PID: os.Getpid(), Log: filepath.Join(stateDir(), role+".log")}
	}
	relay := Proc{Name: thisProgram(), PID: os.Getpid(), Log: filepath.Join(stateDir(), "relay.log")}
	for name, st := range map[string]State{
		"llama-server gone":           {Procs: []Proc{gone("host")}},
		"relay gone":                  {Upstream: "127.0.0.1:1", Procs: []Proc{host, gone("relay")}},
		"llama-server behind it gone": {Upstream: "127.0.0.1:1", Procs: []Proc{gone("host"), relay}},
	} {
		st.URL, st.Model, st.KeyFile = url, "m.gguf", keyPath()
		writeState(t, st)
		before := len(*seen)
		if err := cmdBench(1, 80, true, benchOptions{}); err == nil || !strings.Contains(err.Error(), "sphr status") || len(*seen) != before {
			t.Errorf("%s: bench %v after %d requests; want an error naming `sphr status` and none sent", name, err, len(*seen)-before)
		}
	}
}

// With no key, no request carries an Authorization header.
func TestRequestsWithoutKey(t *testing.T) {
	useStateDir(t)
	url, seen := fakePool(t, "")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := waitHealthy(ctx, url, Proc{Name: thisProgram(), PID: os.Getpid()}, nil); err != nil {
		t.Fatal(err)
	}
	writeState(t, State{URL: url, Model: "m.gguf", Procs: []Proc{{Name: thisProgram(), PID: os.Getpid(), Log: filepath.Join(stateDir(), "host.log")}}})
	var err error
	out := supervisorSays(t, func() { err = cmdStatus(true) })
	if err != nil || !strings.Contains(out, "is ready") || !strings.Contains(out, "no API key") {
		t.Errorf("status: %v\n%s", err, out)
	}
	if err := cmdBench(1, 80, true, benchOptions{}); err != nil {
		t.Fatal(err)
	}
	if len(*seen) < 3 || slices.ContainsFunc(*seen, func(s string) bool { return !strings.HasSuffix(s, " ") }) {
		t.Errorf("requests sent: %q; want no Authorization header on any", *seen)
	}
}
