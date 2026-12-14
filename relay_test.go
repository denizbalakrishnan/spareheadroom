package main

import (
	"bufio"
	"bytes"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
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
				`{"role":"system","content":[{"type":"text","text":"c1"},{"type":"image_url","image_url":{"url":"x"}},{"type":"text","text":"c2"}]}]}`,
			`{"messages":[{"content":"b\n\nc1\nc2","role":"system"},{"role":"user","content":"u"},{"role":"assistant","content":"x"}]}`, 2},
		{"unknown fields and numbers kept", msgs,
			`{"temperature":1.50,"max_tokens":1e3,"x_extra":{"a": [1, 2.0]},"messages":[{"role":"user","content":"<b>&</b>","n":10.0},{"role":"system","content":"s"}]}`,
			`{"max_tokens":1e3,"messages":[{"role":"user","content":"<b>&</b>","n":10.0}],"system":[{"text":"s","type":"text"}],"temperature":1.50,"x_extra":{"a": [1, 2.0]}}`, 1},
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

// relayPair starts an upstream with handler h and a relay in front of it.
func relayPair(t *testing.T, h http.HandlerFunc) string {
	t.Helper()
	up := httptest.NewServer(h)
	t.Cleanup(up.Close)
	relay := httptest.NewServer(relayHandler(up.Listener.Addr().String()))
	t.Cleanup(relay.Close)
	return relay.URL
}

func TestRelayRewrites(t *testing.T) {
	type seen struct {
		path, auth, body string
		length           int64
	}
	got := make(chan seen, 1)
	url := relayPair(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got <- seen{r.URL.Path, r.Header.Get("Authorization"), string(body), r.ContentLength}
		w.Write([]byte("ok"))
	})
	late := `{"messages":[{"role":"user","content":"u"},{"role":"system","content":"b"}]}`
	for _, c := range []struct{ path, want string }{
		{"/v1/chat/completions", `{"messages":[{"content":"b","role":"system"},{"role":"user","content":"u"}]}`},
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
	url := relayPair(t, func(w http.ResponseWriter, r *http.Request) {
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
	relayHandler(up.Listener.Addr().String()).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/messages", bytes.NewReader(make([]byte, maxRelayBody+1))))
	if rec.Code != http.StatusRequestEntityTooLarge || called.Load() {
		t.Errorf("oversized body: status %d, upstream called %v; want 413 and not called", rec.Code, called.Load())
	}

	port, err := freePort()
	if err != nil {
		t.Fatal(err)
	}
	relay := httptest.NewServer(relayHandler(net.JoinHostPort("127.0.0.1", port)))
	defer relay.Close()
	resp, err := http.Get(relay.URL + "/health")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadGateway {
		t.Errorf("upstream down: status %d; want 502", resp.StatusCode)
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
