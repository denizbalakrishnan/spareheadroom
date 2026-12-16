package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestMoveLateSystem(t *testing.T) {
	const msgs, chat = "/v1/messages", "/v1/chat/completions"
	for _, c := range []struct {
		name, path, in string
		want           string // "" means the very same bytes back
		moved          int
	}{
		{"system first only", chat, `{"messages":[{"role":"system","content":"a"},{"role":"user","content":"u"}]}`, "", 0},
		{"no system", msgs, `{"system":"a", "messages": [{"role":"user","content":"u"}]}`, "", 0},
		{"anthropic, system absent", msgs,
			`{"model":"m","messages":[{"role":"user","content":"hi"},{"role":"system","content":"be brief"}]}`,
			`{"messages":[{"role":"user","content":"hi"}],"model":"m","system":[{"text":"be brief","type":"text"}]}`, 1},
		{"anthropic, system a string", msgs,
			`{"system":"base","messages":[{"role":"user","content":"hi"},{"role":"system","content":"be brief"}]}`,
			`{"messages":[{"role":"user","content":"hi"}],"system":[{"text":"base","type":"text"},{"text":"be brief","type":"text"}]}`, 1},
		{"anthropic, system a list", msgs,
			`{"system":[{"type":"text","text":"base","cache_control":{"type":"ephemeral"}}],"messages":[{"role":"user","content":"hi"},{"role":"system","content":[{"type":"text","text":"be brief"}]}]}`,
			`{"messages":[{"role":"user","content":"hi"}],"system":[{"type":"text","text":"base","cache_control":{"type":"ephemeral"}},{"text":"be brief","type":"text"}]}`, 1},
		{"openai, system first and again later", chat,
			`{"messages":[{"role":"system","content":"a"},{"role":"user","content":"u"},{"role":"system","content":"b"}]}`,
			`{"messages":[{"content":"a\n\nb","role":"system"},{"role":"user","content":"u"}]}`, 1},
		{"openai, system second", chat,
			`{"messages":[{"role":"user","content":"u"},{"role":"system","content":"b"}]}`,
			`{"messages":[{"content":"b","role":"system"},{"role":"user","content":"u"}]}`, 1},
		{"openai, first system with parts", chat,
			`{"messages":[{"role":"system","content":[{"type":"text","text":"a"}]},{"role":"user","content":"u"},{"role":"system","content":"b"}]}`,
			`{"messages":[{"content":[{"type":"text","text":"a"},{"text":"b","type":"text"}],"role":"system"},{"role":"user","content":"u"}]}`, 1},
		{"openai, several late, one in parts", chat,
			`{"messages":[{"role":"user","content":"u"},{"role":"system","content":"b"},{"role":"assistant","content":"x"},` +
				`{"role":"system","content":[{"type":"text","text":"c1"},{"type":"text","text":"c2"}]}]}`,
			`{"messages":[{"content":"b\n\nc1\nc2","role":"system"},{"role":"user","content":"u"},{"role":"assistant","content":"x"}]}`, 2},
		{"openai, developer in the opening run", chat, `{"messages":[{"role":"system","content":"a"},{"role":"developer","content":"d"},{"role":"user","content":"u"}]}`, "", 0},
		{"openai, developer first and system later", chat,
			`{"messages":[{"role":"developer","content":"d"},{"role":"user","content":"u"},{"role":"system","content":"b"}]}`,
			`{"messages":[{"content":"d\n\nb","role":"developer"},{"role":"user","content":"u"}]}`, 1},
		{"openai, developer late after a system", chat,
			`{"messages":[{"role":"system","content":"a"},{"role":"user","content":"u"},{"role":"developer","content":"d"}]}`,
			`{"messages":[{"content":"a\n\nd","role":"system"},{"role":"user","content":"u"}]}`, 1},
		{"openai, developer late and nothing first", chat,
			`{"messages":[{"role":"user","content":"u"},{"role":"developer","content":"d"}]}`,
			`{"messages":[{"content":"d","role":"system"},{"role":"user","content":"u"}]}`, 1},
		{"openai, late text joins the last of the opening run", chat,
			`{"messages":[{"role":"system","content":"a"},{"role":"developer","content":"d"},{"role":"user","content":"u"},{"role":"system","content":"b"}]}`,
			`{"messages":[{"role":"system","content":"a"},{"content":"d\n\nb","role":"developer"},{"role":"user","content":"u"}]}`, 1},
		{"openai, opening system messages joined in order", chat,
			`{"messages":[{"role":"system","content":"a"},{"role":"system","content":"b"},{"role":"developer","content":"d"},{"role":"system","content":"c"},{"role":"user","content":"u"}]}`,
			`{"messages":[{"content":"a\n\nb","role":"system"},{"content":"d\n\nc","role":"developer"},{"role":"user","content":"u"}]}`, 2},
		{"openai, late message with an image", chat, `{"messages":[{"role":"user","content":"u"},{"role":"system","content":"b"},{"role":"system","content":[{"type":"text","text":"c"},{"type":"image_url","image_url":{"url":"x"}}]}]}`, "", 0},
		{"anthropic, late message with an image", msgs, `{"messages":[{"role":"user","content":"u"},{"role":"system","content":[{"type":"image","source":{}}]}]}`, "", 0},
		{"anthropic, developer is not a role there", msgs, `{"messages":[{"role":"user","content":"u"},{"role":"developer","content":"d"}]}`, "", 0},
		{"unknown fields and numbers kept", msgs,
			`{"temperature":1.50,"max_tokens":1e3,"x_extra":{"a": [1, 2.0]},"messages":[{"role":"user","content":"<b>&</b>","n":10.0},{"role":"system","content":"s"}]}`,
			`{"max_tokens":1e3,"messages":[{"role":"user","content":"<b>&</b>","n":10.0}],"system":[{"text":"s","type":"text"}],"temperature":1.50,"x_extra":{"a": [1, 2.0]}}`, 1},
		// Only the exact keys count, as in llama-server; of a key given twice, the last.
		{"Role beside role", chat, `{"messages":[{"role":"user","content":"u"},{"role":"user","Role":"system","content":"X"}]}`, "", 0},
		{"Content beside content", chat,
			`{"messages":[{"role":"user","content":"u"},{"role":"system","Content":"no","content":"b"}]}`,
			`{"messages":[{"content":"b","role":"system"},{"role":"user","content":"u"}]}`, 1},
		{"Messages without messages", chat, `{"Messages":[{"role":"user","content":"u"},{"role":"system","content":"b"}]}`, "", 0},
		{"Messages beside messages, nothing to move", chat,
			`{"Messages":[{"role":"user","content":"u"},{"role":"system","content":"b"}],"messages":[{"role":"user","content":"u"}]}`, "", 0},
		{"Messages beside messages, kept as it was", chat,
			`{"Messages":[1],"messages":[{"role":"user","content":"u"},{"role":"system","content":"b"}]}`,
			`{"Messages":[1],"messages":[{"content":"b","role":"system"},{"role":"user","content":"u"}]}`, 1},
		{"role twice, user last", chat, `{"messages":[{"role":"user","content":"u"},{"role":"system","role":"user","content":"b"}]}`, "", 0},
		{"role twice, system last", chat,
			`{"messages":[{"role":"user","content":"u"},{"role":"user","role":"system","content":"b"}]}`,
			`{"messages":[{"content":"b","role":"system"},{"role":"user","content":"u"}]}`, 1},
		{"content twice", chat,
			`{"messages":[{"role":"user","content":"u"},{"role":"system","content":"old","content":"b"}]}`,
			`{"messages":[{"content":"b","role":"system"},{"role":"user","content":"u"}]}`, 1},
		{"messages twice, the last with a late system", chat,
			`{"messages":[{"role":"user","content":"x"}],"messages":[{"role":"user","content":"u"},{"role":"system","content":"b"}]}`,
			`{"messages":[{"content":"b","role":"system"},{"role":"user","content":"u"}]}`, 1},
		{"messages twice, the last with nothing to move", chat,
			`{"messages":[{"role":"user","content":"u"},{"role":"system","content":"b"}],"messages":[{"role":"user","content":"u"}]}`, "", 0},
		{"Type in a part", chat, `{"messages":[{"role":"user","content":"u"},{"role":"system","content":[{"Type":"text","text":"c"}]}]}`, "", 0},
		{"Text in a part", msgs, `{"messages":[{"role":"user","content":"u"},{"role":"system","content":[{"type":"text","Text":"c"}]}]}`, "", 0},
		{"invalid JSON", chat, `{"messages":[{"role":"user","content":"u"},{"role":"system"`, "", 0},
		{"not an object", chat, `[{"role":"user"},{"role":"system","content":"b"}]`, "", 0},
		{"no messages", msgs, `{"prompt":"hi"}`, "", 0},
	} {
		in := []byte(c.in)
		out, n := moveLateSystem(c.path, in)
		if c.want == "" {
			if n != 0 || len(out) != len(in) || &out[0] != &in[0] {
				t.Errorf("%s: got %q, %d; want the same bytes back", c.name, out, n)
			}
			continue
		}
		if string(out) != c.want || n != c.moved {
			t.Errorf("%s:\n got %s, %d\nwant %s, %d", c.name, out, n, c.want, c.moved)
		}
	}
}

// relayPair starts an upstream with handler h and a relay with key in front of it.
func relayPair(t *testing.T, key string, h http.HandlerFunc) string {
	t.Helper()
	up := httptest.NewServer(h)
	t.Cleanup(up.Close)
	relay := httptest.NewServer(relayHandler(up.Listener.Addr().String(), key))
	t.Cleanup(relay.Close)
	return relay.URL
}

func TestRelayRewrites(t *testing.T) {
	type seen struct {
		path, auth, body string
		length           int64
	}
	got := make(chan seen, 1)
	url := relayPair(t, "", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got <- seen{r.URL.Path, r.Header.Get("Authorization"), string(body), r.ContentLength}
		w.Write([]byte("ok"))
	})
	late := `{"messages":[{"role":"user","content":"u"},{"role":"system","content":"b"}]}`
	for _, c := range []struct{ path, want string }{
		{"/v1/chat/completions", `{"messages":[{"content":"b","role":"system"},{"role":"user","content":"u"}]}`},
		{"/chat/completions", `{"messages":[{"content":"b","role":"system"},{"role":"user","content":"u"}]}`},
		{"/v1/messages?beta=true", `{"messages":[{"role":"user","content":"u"}],"system":[{"text":"b","type":"text"}]}`},
		{"/v1/completions", late},
	} {
		req, _ := http.NewRequest(http.MethodPost, url+c.path, strings.NewReader(late))
		req.Header.Set("Authorization", "Bearer k")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		reply, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		s := <-got
		if s.body != c.want || s.length != int64(len(c.want)) || s.auth != "Bearer k" || string(reply) != "ok" {
			t.Errorf("%s: upstream got %q (length %d, auth %q), client got %q; want %q", c.path, s.body, s.length, s.auth, reply, c.want)
		}
	}
}

func TestRelayStreams(t *testing.T) {
	release := make(chan struct{})
	url := relayPair(t, "", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Write([]byte("data: one\n\n"))
		w.(http.Flusher).Flush()
		<-release
		w.Write([]byte("data: two\n\n"))
	})
	resp, err := http.Post(url+"/v1/chat/completions", "application/json", strings.NewReader(`{"stream":true,"messages":[]}`))
	if err != nil {
		close(release)
		t.Fatal(err)
	}
	defer resp.Body.Close()
	r := bufio.NewReader(resp.Body)
	first := make(chan string, 1)
	go func() { line, _ := r.ReadString('\n'); first <- line }()
	select {
	case line := <-first:
		if line != "data: one\n" {
			t.Errorf("first line = %q", line)
		}
	case <-time.After(5 * time.Second):
		t.Error("the first chunk did not arrive while the upstream was still answering")
	}
	close(release)
	rest, _ := io.ReadAll(r)
	if !strings.Contains(string(rest), "data: two") {
		t.Errorf("rest = %q; want the second chunk", rest)
	}
}

func TestRelayLimits(t *testing.T) {
	var called atomic.Bool
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called.Store(true) }))
	defer up.Close()
	// Served without a socket: a client still sending a refused body can see
	// the connection close before it reads the answer.
	rec := httptest.NewRecorder()
	relayHandler(up.Listener.Addr().String(), "").ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/messages", bytes.NewReader(make([]byte, maxRelayBody+1))))
	if rec.Code != http.StatusRequestEntityTooLarge || called.Load() {
		t.Errorf("oversized body: status %d, upstream called %v; want 413 and not called", rec.Code, called.Load())
	}

	port, err := freePort()
	if err != nil {
		t.Fatal(err)
	}
	relay := httptest.NewServer(relayHandler(net.JoinHostPort("127.0.0.1", port), ""))
	defer relay.Close()
	resp, err := http.Get(relay.URL + "/health")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadGateway {
		t.Errorf("upstream down: status %d; want 502", resp.StatusCode)
	}

	// Each route's error comes in the shape its clients read.
	for _, path := range []string{"/v1/chat/completions", "/v1/models", "/v1/messages"} {
		resp, err := http.Post(relay.URL+path, "application/json", strings.NewReader(`{"messages":[]}`))
		if err != nil {
			t.Fatal(err)
		}
		var body struct {
			Type  string
			Error struct{ Type, Message string }
		}
		err = json.NewDecoder(resp.Body).Decode(&body)
		resp.Body.Close()
		wantType, wantErr := "", "server_error"
		if path == "/v1/messages" {
			wantType, wantErr = "error", "api_error"
		}
		if resp.StatusCode != http.StatusBadGateway || resp.Header.Get("Content-Type") != "application/json" || err != nil ||
			body.Type != wantType || body.Error.Type != wantErr || !strings.Contains(body.Error.Message, "llama-server is not answering") {
			t.Errorf("%s with upstream down: %d %q %+v, %v", path, resp.StatusCode, resp.Header.Get("Content-Type"), body, err)
		}
	}
}

// With a key, only chat requests that carry it are read and rewritten; the
// rest reach llama-server as they came, for it to refuse.
func TestRelayKey(t *testing.T) {
	const key = "k3y"
	got := make(chan string, 1)
	url := relayPair(t, key, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got <- string(body)
	})
	late := `{"messages":[{"role":"user","content":"u"},{"role":"system","content":"b"}]}`
	moved := `{"messages":[{"content":"b","role":"system"},{"role":"user","content":"u"}]}`
	for _, c := range []struct{ name, header, value, want string }{
		{"no key", "", "", late},
		{"Bearer", "Authorization", "Bearer " + key, moved},
		{"x-api-key", "x-api-key", key, moved},
		{"wrong Bearer", "Authorization", "Bearer nope", late},
		{"wrong x-api-key", "x-api-key", "nope", late},
		{"key without Bearer", "Authorization", key, late},
	} {
		req, _ := http.NewRequest(http.MethodPost, url+"/v1/chat/completions", strings.NewReader(late))
		if c.header != "" {
			req.Header.Set(c.header, c.value)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if body := <-got; body != c.want {
			t.Errorf("%s: upstream got %s; want %s", c.name, body, c.want)
		}
	}
}

// A client that stops partway through a chat body is cut off once the body's
// time is up, and llama-server never sees the request.
func TestRelayBodyDeadline(t *testing.T) {
	defer func(d time.Duration) { relayBodyTime = d }(relayBodyTime)
	relayBodyTime = 300 * time.Millisecond
	var called atomic.Bool
	url := relayPair(t, "", func(w http.ResponseWriter, r *http.Request) { called.Store(true) })
	conn, err := net.Dial("tcp", strings.TrimPrefix(url, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(5 * time.Second))
	began := time.Now()
	io.WriteString(conn, "POST /v1/chat/completions HTTP/1.1\r\nHost: relay\r\nContent-Length: 100\r\n\r\n{\"messages\":")
	resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatalf("no answer to a stalled body: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusRequestTimeout || called.Load() || time.Since(began) > 3*time.Second {
		t.Errorf("stalled body: status %d after %s, upstream called %v; want 408 soon after %s, not called",
			resp.StatusCode, time.Since(began), called.Load(), relayBodyTime)
	}
}

// The body's deadline ends with the body: an answer that streams for longer is not cut.
func TestRelayLongAnswer(t *testing.T) {
	defer func(d time.Duration) { relayBodyTime = d }(relayBodyTime)
	relayBodyTime = 200 * time.Millisecond
	url := relayPair(t, "", func(w http.ResponseWriter, r *http.Request) {
		io.ReadAll(r.Body)
		w.Write([]byte("data: one\n\n"))
		w.(http.Flusher).Flush()
		time.Sleep(4 * relayBodyTime)
		w.Write([]byte("data: two\n\n"))
	})
	resp, err := http.Post(url+"/v1/chat/completions", "application/json", strings.NewReader(`{"stream":true,"messages":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil || string(body) != "data: one\n\ndata: two\n\n" {
		t.Errorf("answer = %q, %v; want both chunks", body, err)
	}
}

// The path a client sent is logged quoted and cut, so it cannot start lines of
// its own, and at most one line a second however many requests fail.
func TestRelayLogsQuoted(t *testing.T) {
	port, err := freePort()
	if err != nil {
		t.Fatal(err)
	}
	relay := httptest.NewServer(relayHandler(net.JoinHostPort("127.0.0.1", port), ""))
	defer relay.Close()
	began := time.Now()
	out := supervisorSays(t, func() {
		for range 3 {
			resp, err := http.Get(relay.URL + "/v1/x%0Afake%1B%5B2K" + strings.Repeat("a", 300))
			if err != nil {
				t.Error(err)
				return
			}
			resp.Body.Close()
		}
	})
	took := time.Since(began)
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	// On Windows a refused connection can take seconds, letting more lines through.
	if len(lines) < 1 || len(lines) > 1+int(took/time.Second) {
		t.Errorf("%d lines in %s:\n%s", len(lines), took, out)
	}
	for _, line := range lines {
		if strings.ContainsFunc(line, func(r rune) bool { return r < 0x20 || r == 0x7f }) ||
			!strings.Contains(line, `"/v1/x\nfake\x1b[2K`+strings.Repeat("a", 186)+`"`) {
			t.Errorf("log line %q; want the path quoted and cut to 200 bytes", line)
		}
	}
}

// With "relay" off nothing about llama-server's command line changes; with it
// on only --host and --port do, and the supervisor's restart gets the same port.
func TestStartArgsRelay(t *testing.T) {
	cfg := &Config{Model: tinyGGUF(t), Listen: "0.0.0.0:9931", Parallel: 1, ServerArgs: []string{"--jinja"}}
	plan := Plan{Devices: []Device{{ID: "CUDA0", Label: "CUDA0"}}, Total: 10, Layers: []int{10}, Args: []string{"-dev", "CUDA0", "-ngl", "10"}}
	off, _ := startArgs(cfg, plan)
	if !strings.HasPrefix(strings.Join(off, " "), "-m "+cfg.Model+" --host 0.0.0.0 --port 9931 -dev CUDA0 -ngl 10 -np 1") {
		t.Errorf("relay off: startArgs = %q", off)
	}
	on := *cfg
	on.Relay = true
	if got, _ := startArgs(&on, plan); !slices.Equal(got, off) {
		t.Errorf("relay on, no port chosen yet: startArgs = %q; want %q", got, off)
	}
	on.upstream = "127.0.0.1:41234"
	want := slices.Clone(off)
	want[3], want[5] = "127.0.0.1", "41234"
	if got, _ := startArgs(&on, plan); !slices.Equal(got, want) {
		t.Errorf("relay on: startArgs = %q; want %q", got, want)
	}
	again, err := freshConfig(cfg, &State{Upstream: on.upstream})
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := startArgs(again, plan); !slices.Equal(got, want) {
		t.Errorf("restart: startArgs = %q; want %q", got, want)
	}
}

// With llama-server ended, status says so instead of "still loading", with or
// without a relay still answering in front of it.
func TestStatusServerDown(t *testing.T) {
	useStateDir(t)
	const gone = 1 << 30 // no such process
	host := Proc{Name: "llama-server", PID: gone, Log: filepath.Join(stateDir(), "host.log")}
	loading := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer loading.Close()
	port, err := freePort()
	if err != nil {
		t.Fatal(err)
	}
	relay := httptest.NewServer(relayHandler(net.JoinHostPort("127.0.0.1", port), ""))
	defer relay.Close()
	self := Proc{Name: thisProgram(), PID: os.Getpid(), Log: filepath.Join(stateDir(), "relay.log")} // alive, as the relay would be

	for name, st := range map[string]State{
		"no relay":   {URL: loading.URL, Model: "m.gguf", Procs: []Proc{host}},
		"with relay": {URL: relay.URL, Model: "m.gguf", Upstream: net.JoinHostPort("127.0.0.1", port), Procs: []Proc{host, self}},
	} {
		writeState(t, st)
		out := supervisorSays(t, func() { err = cmdStatus(false) })
		if err != nil || strings.Contains(out, "still loading") || !strings.Contains(out, "is not answering: llama-server is not running. Run `llmpool stop`, then `llmpool start`.") {
			t.Errorf("%s: %v\n%s", name, err, out)
		}
	}
}
