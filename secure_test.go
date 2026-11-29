package main

import (
	"bytes"
	"encoding/hex"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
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

	open, err := secureServer(key)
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

func TestWorkerSecret(t *testing.T) {
	path := filepath.Join(t.TempDir(), "llmpool", "worker-secret")
	first, err := workerSecret(path)
	if err != nil || len(first) != 16 {
		t.Fatalf("first call = %x, %v; want 16 new bytes", first, err)
	}
	again, err := workerSecret(path)
	if err != nil || !bytes.Equal(again, first) {
		t.Errorf("second call = %x, %v; want the same %x", again, err, first)
	}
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
	if _, err := workerSecret(stray); err == nil || !strings.Contains(err.Error(), stray) {
		t.Errorf("a file that holds no secret: got %v; want an error naming the file", err)
	}
	if data, _ := os.ReadFile(stray); string(data) != "not a secret" {
		t.Errorf("the file was changed to %q; want it left alone", data)
	}
}
