package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

// With "relay": true, llama-server listens on 127.0.0.1 only and `llmpool
// relay` takes the pool's address in its place. It passes every request on
// and changes one thing: a system or developer message that comes late in
// "messages" is moved up to where the system prompt goes. Some chat templates refuse a late
// one ("System message must be at the beginning"), llama-server then answers
// 500, and one agent program sends one (2026-12-13).

const (
	// maxRelayBody is the most of a chat request the relay reads to rewrite it:
	// far more text than any context a pool holds, so only a broken or hostile
	// client reaches it.
	maxRelayBody = 64 << 20
	// relayUp is the log line the relay writes once it takes connections, which start waits for.
	relayUp = "relay listening on"
)

// startRelay starts `llmpool relay` on the pool's address, in front of
// llama-server on st.Upstream, and waits until it takes connections.
func startRelay(cfg *Config, st *State) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	if err := st.spawn("relay", nil, self, "relay", "-listen", cfg.Listen, "-to", st.Upstream); err != nil {
		return err
	}
	relay := st.Procs[len(st.Procs)-1]
	// Its own line, not a connection: another program on the address would answer too.
	for deadline := time.Now().Add(10 * time.Second); !logTailHas(relay.Log, relayUp); time.Sleep(200 * time.Millisecond) {
		if !alive(relay) {
			log, _ := os.ReadFile(relay.Log)
			return fmt.Errorf("it ended. Last lines of %s:\n%s", relay.Log, tail(string(log), 5))
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("it did not start listening on %s; see %s", cfg.Listen, relay.Log)
		}
	}
	return nil
}

// serverURL is where llama-server itself answers: behind the relay when there is one.
func (s *State) serverURL() string {
	if s.Upstream != "" {
		return "http://" + s.Upstream
	}
	return s.URL
}

func cmdRelay(listen, to string) error {
	if listen == "" || to == "" {
		return errors.New("relay needs -listen and -to")
	}
	ln, err := net.Listen("tcp", listen)
	if err != nil {
		return err
	}
	// No limit on a whole request or answer: a pooled answer can take many
	// minutes. Only a client that never finishes its headers is cut off.
	srv := &http.Server{Handler: relayHandler(to), ReadHeaderTimeout: 30 * time.Second}
	say("%s %s, passing requests to %s", relayUp, listen, to)
	return srv.Serve(ln)
}

// relayHandler passes every request to llama-server at to, rewriting only the
// bodies of chat requests, and streams each answer as it comes.
func relayHandler(to string) http.Handler {
	proxy := &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(&url.URL{Scheme: "http", Host: to})
		},
		FlushInterval: -1, // each piece of a streamed answer goes out as it arrives
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			say("llama-server did not answer %s %s: %v", r.Method, r.URL.Path, err)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadGateway)
			w.Write(downBody(r.URL.Path))
		},
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && (r.URL.Path == "/v1/messages" || r.URL.Path == "/v1/chat/completions") {
			body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxRelayBody))
			var tooBig *http.MaxBytesError
			switch {
			case errors.As(err, &tooBig):
				http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
				return
			case err != nil:
				http.Error(w, "could not read the request body", http.StatusBadRequest)
				return
			}
			body, _ = moveLateSystem(r.URL.Path, body)
			r.Body = io.NopCloser(bytes.NewReader(body))
			r.ContentLength = int64(len(body))
			r.Header.Set("Content-Length", strconv.Itoa(len(body)))
		}
		proxy.ServeHTTP(w, r)
	})
}

// downBody is the relay's answer while llama-server is not answering, in the
// error shape of the route's API, so a client shows the reason and not just a
// status code.
func downBody(path string) []byte {
	const msg = "llama-server is not answering behind llmpool's relay; `llmpool status` on the host says why"
	var body any = map[string]any{"error": map[string]string{"message": msg, "type": "server_error"}}
	if path == "/v1/messages" {
		body = map[string]any{"type": "error", "error": map[string]string{"type": "api_error", "message": msg}}
	}
	b, _ := json.Marshal(body)
	return b
}

// moveLateSystem moves each system message that is not first in "messages" to
// where a system prompt goes, and returns the body and how many it moved. On
// /v1/messages (Anthropic style) the system prompt is the top-level "system",
// which comes before every message, so every system message there is late;
// its text is added to "system" as one more text block. On
// /v1/chat/completions (OpenAI style) it is added to the last of the system
// and developer messages that open the list, or becomes a new first message.
// A "developer" message there, OpenAI's newer name for the role, is moved the
// same way once the conversation has begun: llama-server does not rename the
// role, and a template that refuses a late system message refused a late
// developer message too (2026-12-16). Anything it does not understand, a
// message to move that holds more than text, and a body with nothing to move
// come back as they were.
func moveLateSystem(path string, body []byte) ([]byte, int) {
	var req map[string]json.RawMessage
	if json.Unmarshal(body, &req) != nil {
		return body, 0
	}
	var msgs []json.RawMessage
	if json.Unmarshal(req["messages"], &msgs) != nil {
		return body, 0
	}
	anthropic := path == "/v1/messages"
	var keep []json.RawMessage
	lead, opening := 0, true              // the system and developer messages keep opens with, and whether more may follow
	joins, moved := map[int][]string{}, 0 // texts for keep[i]; -1 is a new first message
	for i, m := range msgs {
		var head struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		}
		ok := json.Unmarshal(m, &head) == nil
		system, developer := ok && head.Role == "system", ok && head.Role == "developer"
		// A second system message right after the first is joined to it: some
		// templates take only one.
		if system && (i > 0 || anthropic) || developer && !opening && !anthropic {
			text, ok := textOf(head.Content)
			if !ok {
				return body, 0
			}
			joins[lead-1] = append(joins[lead-1], text)
			moved++
			continue
		}
		opening = opening && (system || developer) && !anthropic
		if opening {
			lead++
		}
		keep = append(keep, m)
	}
	if moved == 0 {
		return body, 0
	}
	if anthropic {
		system, ok := appendSystem(req["system"], joins[-1])
		if !ok {
			return body, 0
		}
		req["system"] = system
	} else if texts := joins[-1]; texts != nil {
		msg := rawObject(map[string]json.RawMessage{"role": rawJSON("system"), "content": rawJSON(strings.Join(texts, "\n\n"))})
		keep = append([]json.RawMessage{msg}, keep...)
	} else {
		for i, texts := range joins {
			m, ok := appendTexts(keep[i], texts)
			if !ok {
				return body, 0
			}
			keep[i] = m
		}
	}
	req["messages"] = rawArray(keep)
	return rawObject(req), moved
}

// appendSystem adds texts to an Anthropic-style "system", which may be absent,
// a string or a list of blocks, as one text block each.
func appendSystem(system json.RawMessage, texts []string) (json.RawMessage, bool) {
	var blocks []json.RawMessage
	var s string
	switch {
	case len(system) == 0 || string(system) == "null":
	case json.Unmarshal(system, &s) == nil:
		blocks = append(blocks, textBlock(s))
	case json.Unmarshal(system, &blocks) == nil:
	default:
		return nil, false
	}
	for _, t := range texts {
		blocks = append(blocks, textBlock(t))
	}
	return rawArray(blocks), true
}

// appendTexts adds texts to an OpenAI-style message.
func appendTexts(msg json.RawMessage, texts []string) (json.RawMessage, bool) {
	var fields map[string]json.RawMessage
	if json.Unmarshal(msg, &fields) != nil {
		return nil, false
	}
	var s string
	var parts []json.RawMessage
	switch content := fields["content"]; {
	case json.Unmarshal(content, &s) == nil:
		if s != "" {
			s += "\n\n"
		}
		fields["content"] = rawJSON(s + strings.Join(texts, "\n\n"))
	case json.Unmarshal(content, &parts) == nil:
		for _, t := range texts {
			parts = append(parts, textBlock(t))
		}
		fields["content"] = rawArray(parts)
	default:
		return nil, false
	}
	return rawObject(fields), true
}

// textOf is the text of a message's content: a string, or a list of text
// parts. It reports false for anything else, such as an image, which moving
// the text alone would lose.
func textOf(content json.RawMessage) (string, bool) {
	var s string
	if len(content) == 0 || json.Unmarshal(content, &s) == nil {
		return s, true
	}
	var parts []struct {
		Type string  `json:"type"`
		Text *string `json:"text"`
	}
	if json.Unmarshal(content, &parts) != nil {
		return "", false
	}
	var texts []string
	for _, p := range parts {
		if p.Type != "text" || p.Text == nil {
			return "", false
		}
		texts = append(texts, *p.Text)
	}
	return strings.Join(texts, "\n"), true
}

func textBlock(text string) json.RawMessage {
	return rawObject(map[string]json.RawMessage{"type": rawJSON("text"), "text": rawJSON(text)})
}

// rawJSON encodes v without escaping <, > and &, which json.Marshal would.
func rawJSON(v any) json.RawMessage {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.Encode(v)
	return bytes.TrimSuffix(b.Bytes(), []byte("\n"))
}

// rawObject and rawArray write their values as they came. json.Marshal would
// compact them and escape <, > and & inside strings.
func rawObject(obj map[string]json.RawMessage) json.RawMessage {
	b := []byte{'{'}
	for i, k := range slices.Sorted(maps.Keys(obj)) {
		if i > 0 {
			b = append(b, ',')
		}
		b = append(b, rawJSON(k)...)
		b = append(b, ':')
		b = append(b, obj[k]...)
	}
	return append(b, '}')
}

func rawArray(items []json.RawMessage) json.RawMessage {
	b := []byte{'['}
	for i, v := range items {
		if i > 0 {
			b = append(b, ',')
		}
		b = append(b, v...)
	}
	return append(b, ']')
}
