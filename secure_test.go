package main

import (
	"bytes"
	"encoding/hex"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func listenLocal(t *testing.T) net.Listener {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	return ln
}

func TestSecureLink(t *testing.T) {
	key, otherKey := []byte("0123456789abcdef"), []byte("fedcba9876543210")

	var accepted atomic.Int32
	backend := listenLocal(t)
	go func() {
		for {
			c, err := backend.Accept()
			if err != nil {
				return
			}
			accepted.Add(1)
			go func() { defer c.Close(); io.Copy(c, c) }()
		}
	}()

	open, err := secureServer(key, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	guard, tunnel := listenLocal(t), listenLocal(t)
	go serveGuard(guard, backend.Addr().String(), nil, open)
	go serveTunnel(tunnel, guard.Addr().String(), key)

	c, err := net.Dial("tcp", tunnel.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(5 * time.Second))
	c.Write([]byte("ping"))
	buf := make([]byte, 4)
	if _, err := io.ReadFull(c, buf); err != nil || string(buf) != "ping" {
		t.Fatalf("through the tunnel and the guard: got %q, %v; want the backend's echo", buf, err)
	}
	if n := accepted.Load(); n != 1 {
		t.Fatalf("backend accepted %d connections, want 1", n)
	}

	// A host with another secret is turned away before rpc-server hears of it.
	if w, err := dialSecure(guard.Addr().String(), otherKey); err == nil {
		w.Close()
		t.Error("dialSecure with the wrong secret succeeded")
	}

	// So is anyone who does not speak TLS at all.
	plain, err := net.Dial("tcp", guard.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer plain.Close()
	plain.SetDeadline(time.Now().Add(5 * time.Second))
	// More than a TLS record header, so the guard can tell it is not TLS at once.
	plain.Write([]byte("ping, in the clear"))
	got, err := io.ReadAll(plain)
	if os.IsTimeout(err) || bytes.Contains(got, []byte("ping")) {
		t.Errorf("a plain connection got %q, %v; want the guard to hang up", got, err)
	}

	time.Sleep(100 * time.Millisecond)
	if n := accepted.Load(); n != 1 {
		t.Errorf("backend accepted %d connections, want 1: a refused host got through", n)
	}
}

// checkPrivate fails the test unless only the owner can read path. Windows
// reports 0666 whatever the file's access list says, so there it is skipped.
func checkPrivate(t *testing.T, path string) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("%s has mode %v; want 0600", filepath.Base(path), info.Mode().Perm())
	}
}

// Connections that never finish the handshake hold a place until its
// deadline. Past the limit for their address they are closed at once, and a
// host still gets in while there is room. A link once open no longer holds a
// place, and neither does a handshake that failed or ran out of time.
func TestHandshakeLimit(t *testing.T) {
	key := []byte("0123456789abcdef")
	backend := listenLocal(t)
	go func() {
		for {
			c, err := backend.Accept()
			if err != nil {
				return
			}
			go func() { defer c.Close(); io.Copy(c, c) }()
		}
	}()
	open, err := secureServer(key, 300*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	guard := listenLocal(t)
	go serveGuard(guard, backend.Addr().String(), nil, open)

	dial := func() net.Conn {
		c, err := net.Dial("tcp", guard.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		return c
	}
	// hungUp reports whether the guard closed c, rather than leaving it waiting.
	hungUp := func(c net.Conn) bool {
		c.SetDeadline(time.Now().Add(3 * time.Second))
		_, err := io.ReadAll(c)
		return !os.IsTimeout(err)
	}
	echoes := func(c net.Conn) bool {
		c.SetDeadline(time.Now().Add(5 * time.Second))
		c.Write([]byte("ping"))
		buf := make([]byte, 4)
		_, err := io.ReadFull(c, buf)
		return err == nil && string(buf) == "ping"
	}

	// All connections here come from 127.0.0.1, so they share one address's limit.
	var silent []net.Conn
	for range maxHandshakesPerIP - 1 {
		silent = append(silent, dial())
	}
	host, err := dialSecure(guard.Addr().String(), key)
	if err != nil {
		t.Fatalf("with %d handshakes pending, the host was refused: %v", maxHandshakesPerIP-1, err)
	}
	defer host.Close()
	if !echoes(host) {
		t.Fatal("the host's link does not reach the backend")
	}

	silent = append(silent, dial())
	extra := dial()
	extra.SetDeadline(time.Now().Add(3 * time.Second))
	if _, err := extra.Read(make([]byte, 1)); err == nil || os.IsTimeout(err) {
		t.Errorf("a connection past the limit got %v; want it closed at once", err)
	}
	if _, err := dialSecure(guard.Addr().String(), key); err == nil || !strings.Contains(err.Error(), "busy") {
		t.Errorf("a host past the limit got %v; want an error saying the worker may be busy", err)
	}
	if !echoes(host) {
		t.Error("the host's open link stopped working")
	}

	// Timed out: the silent ones are closed at the deadline and their places return.
	for _, c := range silent {
		if !hungUp(c) {
			t.Fatal("a silent connection was not closed at the handshake deadline")
		}
	}
	// Failed: connections that do not speak TLS are refused and give their places back.
	for range maxHandshakesPerIP {
		plain := dial()
		plain.Write([]byte("ping, in the clear"))
		if !hungUp(plain) {
			t.Fatal("a plain connection was not refused")
		}
	}
	again, err := dialSecure(guard.Addr().String(), key)
	if err != nil {
		t.Fatalf("after failed and timed-out handshakes, the host was refused: %v", err)
	}
	again.Close()
}

// Two workers starting together must end up with one secret, or the host's
// line would match only one of them.
func TestWorkerSecretRace(t *testing.T) {
	path := filepath.Join(t.TempDir(), "llmpool", "worker-secret")
	keys := make([][]byte, 8)
	var wg sync.WaitGroup
	for i := range keys {
		wg.Add(1)
		go func() {
			defer wg.Done()
			key, _, err := workerSecret(path)
			if err != nil {
				t.Error(err)
			}
			keys[i] = key
		}()
	}
	wg.Wait()
	for _, k := range keys[1:] {
		if !bytes.Equal(k, keys[0]) {
			t.Fatalf("workers starting together got different secrets: %x and %x", keys[0], k)
		}
	}
	checkPrivate(t, path)
}

// `llmpool worker` prints the secret on its first start and with -show-secret only.
func TestSecretForWorker(t *testing.T) {
	path := filepath.Join(t.TempDir(), "worker-secret")
	if key, show, err := secretForWorker(path, false, true); key != nil || show || err != nil {
		t.Errorf("without -secret = %x, %v, %v; want no key and nothing shown", key, show, err)
	}
	for _, c := range []struct {
		showSecret, want bool
	}{{false, true}, {false, false}, {true, true}} {
		if _, show, err := secretForWorker(path, true, c.showSecret); err != nil || show != c.want {
			t.Errorf("secretForWorker(-show-secret %v) shows %v, %v; want %v", c.showSecret, show, err, c.want)
		}
	}
}

// A worker prints its secret when it makes it and, unless asked, never again,
// so the secret does not pile up in scrollback and logs.
func TestAnnounceSecret(t *testing.T) {
	const secret = "00112233445566778899aabbccddeeff"
	for _, show := range []bool{true, false} {
		out := supervisorSays(t, func() { announce("", "192.168.1.20:50052", "CPU", nil, secret, show) })
		if got := strings.Contains(out, secret); got != show {
			t.Errorf("announce(show %v) printed the secret: %v; output %q", show, got, out)
		}
		if !strings.Contains(out, `"addr":"192.168.1.20:50052"`) {
			t.Errorf("announce(show %v) said %q; want the worker's line either way", show, out)
		}
		if !show && !strings.Contains(out, "-show-secret") {
			t.Errorf("announce said %q; want it to say how to see the secret again", out)
		}
	}
}

func TestWorkerSecret(t *testing.T) {
	path := filepath.Join(t.TempDir(), "llmpool", "worker-secret")
	first, made, err := workerSecret(path)
	if err != nil || len(first) != 16 || !made {
		t.Fatalf("first call = %x, %v, %v; want 16 new bytes, made", first, made, err)
	}
	again, made, err := workerSecret(path)
	if err != nil || !bytes.Equal(again, first) || made {
		t.Errorf("second call = %x, %v, %v; want the same %x, not made", again, made, err, first)
	}
	checkPrivate(t, path)
	back, err := parseSecret(hex.EncodeToString(first))
	if err != nil || !bytes.Equal(back, first) {
		t.Errorf("parseSecret(hex) = %x, %v; want %x", back, err, first)
	}
	if _, err := parseSecret("abc"); err == nil {
		t.Error("parseSecret should refuse a secret that is not 32 hex characters")
	}

	// Replacing it would leave every host's entry stale without a word.
	stray := filepath.Join(t.TempDir(), "worker-secret")
	os.WriteFile(stray, []byte("not a secret"), 0o600)
	if _, _, err := workerSecret(stray); err == nil || !strings.Contains(err.Error(), stray) {
		t.Errorf("a file that holds no secret: got %v; want an error naming the file", err)
	}
	if data, _ := os.ReadFile(stray); string(data) != "not a secret" {
		t.Errorf("the file was changed to %q; want it left alone", data)
	}
}
