package main

import (
	"bytes"
	"crypto/sha256"
	"crypto/tls"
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

// A machine in the middle that ends the host's TLS and opens its own to the
// worker holds two sessions, so the proof it passes on is for the wrong one and
// neither side opens the link. A relay that only copies bytes is just a wire.
func TestRelayInTheMiddle(t *testing.T) {
	key := []byte("0123456789abcdef")
	var accepted, received atomic.Int32
	backend := listenLocal(t)
	go func() {
		for {
			c, err := backend.Accept()
			if err != nil {
				return
			}
			accepted.Add(1)
			go func() {
				defer c.Close()
				buf := make([]byte, 256)
				for {
					n, err := c.Read(buf)
					received.Add(int32(n))
					if err != nil {
						return
					}
					c.Write(buf[:n])
				}
			}()
		}
	}()
	open, err := secureServer(key, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	refusals := make(chan error, 16)
	guard := listenLocal(t)
	go serveGuard(guard, backend.Addr().String(), nil, func(c net.Conn) (net.Conn, error) {
		s, err := open(c)
		if err != nil {
			refusals <- err
		}
		return s, err
	})

	cert, err := newCert()
	if err != nil {
		t.Fatal(err)
	}
	recorded := make(chan []byte, 16)
	middle := listenLocal(t)
	go func() {
		for {
			hc, err := middle.Accept()
			if err != nil {
				return
			}
			go func() {
				defer hc.Close()
				h := tls.Server(hc, &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS13})
				wc, err := net.Dial("tcp", guard.Addr().String())
				if err != nil {
					return
				}
				w := tls.Client(wc, &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS13})
				if h.Handshake() != nil || w.Handshake() != nil {
					wc.Close()
					return
				}
				p := make([]byte, sha256.Size)
				if _, err := io.ReadFull(h, p); err != nil {
					wc.Close()
					return
				}
				recorded <- p
				w.Write(p)
				pipe(h, w)
			}()
		}
	}()

	if c, err := dialSecure(middle.Addr().String(), key); err == nil {
		c.Close()
		t.Fatal("the host opened a link through a relay that ends TLS")
	}
	// A host that sends its proof and then a prompt at once, without waiting
	// for the worker's proof: the prompt must still not reach rpc-server.
	raw, err := net.Dial("tcp", middle.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	h := tls.Client(raw, &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS13})
	h.SetDeadline(time.Now().Add(5 * time.Second))
	if err := h.Handshake(); err != nil {
		t.Fatal(err)
	}
	sendProof(h, key, "host")
	h.Write([]byte("a prompt"))
	if got, err := io.ReadAll(h); len(got) != 0 || os.IsTimeout(err) {
		t.Errorf("through the relay the host read %q, %v; want the link closed with nothing sent", got, err)
	}
	h.Close()
	for range 2 {
		select {
		case err := <-refusals:
			if !strings.Contains(err.Error(), "did not know") {
				t.Errorf("the worker refused the relay with %v; want a failed proof", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("the worker did not refuse the relay's connection")
		}
	}

	// A proof recorded by the relay, replayed on a fresh connection, is refused too.
	proofSeen := <-recorded
	wc, err := net.Dial("tcp", guard.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	w := tls.Client(wc, &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS13})
	w.SetDeadline(time.Now().Add(5 * time.Second))
	if err := w.Handshake(); err != nil {
		t.Fatal(err)
	}
	w.Write(proofSeen)
	w.Write([]byte("a prompt"))
	if got, err := io.ReadAll(w); len(got) != 0 || os.IsTimeout(err) {
		t.Errorf("a replayed proof read %q, %v; want the link closed with nothing sent", got, err)
	}
	w.Close()
	select {
	case err := <-refusals:
		if !strings.Contains(err.Error(), "did not know") {
			t.Errorf("the worker refused the replay with %v; want a failed proof", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the worker did not refuse the replayed proof")
	}
	if a, r := accepted.Load(), received.Load(); a != 0 || r != 0 {
		t.Fatalf("rpc-server took %d connections and %d bytes from the relay; want none", a, r)
	}

	// A relay that only copies bytes changes nothing.
	wire := listenLocal(t)
	go func() {
		for {
			c, err := wire.Accept()
			if err != nil {
				return
			}
			go relay(c, guard.Addr().String())
		}
	}()
	c, err := dialSecure(wire.Addr().String(), key)
	if err != nil {
		t.Fatalf("through a relay that copies bytes: %v", err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(5 * time.Second))
	c.Write([]byte("ping"))
	buf := make([]byte, 4)
	if _, err := io.ReadFull(c, buf); err != nil || string(buf) != "ping" {
		t.Errorf("through a relay that copies bytes: got %q, %v; want the backend's echo", buf, err)
	}
}

// Two workers starting together must end up with one secret, or the host's
// line would match only one of them.
func TestWorkerSecretRace(t *testing.T) {
	path := filepath.Join(t.TempDir(), "spareheadroom", "worker-secret")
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

// `sphr worker` prints the secret on its first start and with -show-secret only.
func TestSecretForWorker(t *testing.T) {
	path := filepath.Join(t.TempDir(), "worker-secret")
	if key, show, err := secretForWorker(path, false, true, false); key != nil || show || err != nil {
		t.Errorf("without -secret = %x, %v, %v; want no key and nothing shown", key, show, err)
	}
	for _, c := range []struct {
		showSecret, want bool
	}{{false, true}, {false, false}, {true, true}} {
		if _, show, err := secretForWorker(path, true, c.showSecret, false); err != nil || show != c.want {
			t.Errorf("secretForWorker(-show-secret %v) shows %v, %v; want %v", c.showSecret, show, err, c.want)
		}
	}
}

// -new-secret replaces the secret, prints it once like a first start, and
// with no secret yet makes the first one.
func TestNewSecret(t *testing.T) {
	path := filepath.Join(t.TempDir(), "spareheadroom", "worker-secret")
	first, show, err := secretForWorker(path, false, false, true)
	if err != nil || len(first) != secretLen || !show {
		t.Fatalf("-new-secret with no secret yet = %x, %v, %v; want a new one, shown", first, show, err)
	}
	if kept, _, err := secretForWorker(path, true, false, false); err != nil || !bytes.Equal(kept, first) {
		t.Errorf("-secret after it = %x, %v; want the same %x", kept, err, first)
	}
	second, show, err := secretForWorker(path, true, false, true)
	if err != nil || len(second) != secretLen || bytes.Equal(second, first) || !show {
		t.Fatalf("-new-secret again = %x, %v, %v; want another secret than %x, shown", second, show, err, first)
	}
	if kept, _, err := workerSecret(path); err != nil || !bytes.Equal(kept, second) {
		t.Errorf("the next start reads %x, %v; want the new %x", kept, err, second)
	}
	checkPrivate(t, path)
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(path), "*.new")); len(left) > 0 {
		t.Errorf("left behind %v", left)
	}

	// A file that holds no secret is replaced too: that is how to recover from one.
	os.WriteFile(path, []byte("not a secret"), 0o600)
	if key, err := renewSecret(path); err != nil || len(key) != secretLen {
		t.Errorf("renewSecret over a stray file = %x, %v; want a new secret", key, err)
	}

	// When the new file cannot be written, the old secret stays.
	if runtime.GOOS != "windows" {
		dir := filepath.Dir(path)
		before, _ := os.ReadFile(path)
		os.Chmod(dir, 0o500)
		defer os.Chmod(dir, 0o755)
		if _, err := renewSecret(path); err == nil {
			t.Skip("this account can write to a read-only folder")
		}
		if after, _ := os.ReadFile(path); !bytes.Equal(after, before) {
			t.Errorf("a failed -new-secret left %q; want the old %q", after, before)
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

// A secret just made is printed even when the worker has no line to print, as
// on the default address; a later start would not print it.
func TestAnnounceSecretAlone(t *testing.T) {
	const secret = "00112233445566778899aabbccddeeff"
	for _, c := range []struct{ name, listen, devices string }{
		{"this machine only", "127.0.0.1:50052", "CPU"},
		{"no device found", "192.168.1.20:50052", ""},
	} {
		for _, show := range []bool{true, false} {
			out := supervisorSays(t, func() {
				if devs := announce(t.TempDir(), c.listen, c.devices, nil, secret, show); devs != nil {
					t.Errorf("%s: announce = %q, want none", c.name, devs)
				}
			})
			if got := strings.Count(out, `"secret":"`+secret+`"`); got != map[bool]int{true: 1, false: 0}[show] || strings.Count(out, secret) != got {
				t.Errorf("%s: announce(show %v) printed the secret %d times; output %q", c.name, show, got, out)
			}
		}
	}
}

func TestWorkerSecret(t *testing.T) {
	path := filepath.Join(t.TempDir(), "spareheadroom", "worker-secret")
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

// -new-secret with the port held by a running worker fails before the secret
// is touched, and says so.
func TestNewSecretPortTaken(t *testing.T) {
	useStateDir(t)
	path := filepath.Join(stateDir(), "worker-secret")
	old, _, err := workerSecret(path)
	if err != nil {
		t.Fatal(err)
	}
	llama := t.TempDir()
	if err := os.WriteFile(filepath.Join(llama, exeName("ggml-rpc-server")), nil, 0o755); err != nil {
		t.Fatal(err)
	}
	running := listenLocal(t)
	defer running.Close()
	var werr error
	supervisorSays(t, func() {
		werr = cmdWorker(llama, running.Addr().String(), "CPU", "", "", 0, false, false, false, true, false)
	})
	if werr == nil || !strings.Contains(werr.Error(), "not changed") {
		t.Errorf("cmdWorker -new-secret on a taken port = %v; want an error saying the secret was not changed", werr)
	}
	if now, _, err := workerSecret(path); err != nil || !bytes.Equal(now, old) {
		t.Errorf("the secret is now %x, %v; want the old %x", now, err, old)
	}
}

// A worker on another address of this machine holds the port just the same:
// the new start could listen beside it, and must not replace its secret.
func TestNewSecretPortTakenElsewhere(t *testing.T) {
	useStateDir(t)
	path := filepath.Join(stateDir(), "worker-secret")
	old, _, err := workerSecret(path)
	if err != nil {
		t.Fatal(err)
	}
	llama := t.TempDir()
	if err := os.WriteFile(filepath.Join(llama, exeName("ggml-rpc-server")), nil, 0o755); err != nil {
		t.Fatal(err)
	}
	running := listenLocal(t)
	_, port, _ := net.SplitHostPort(running.Addr().String())
	if at := answersOn("0.0.0.0:" + port); at != running.Addr().String() {
		t.Errorf("answersOn with a listener on %s = %q; want that address", running.Addr(), at)
	}
	var werr error
	supervisorSays(t, func() {
		werr = cmdWorker(llama, "127.0.0.2:"+port, "CPU", "", "", 0, false, false, false, true, false)
	})
	if werr == nil || !strings.Contains(werr.Error(), "not changed") || !strings.Contains(werr.Error(), running.Addr().String()) {
		t.Errorf("cmdWorker -new-secret beside a worker on %s = %v; want an error that names it and says the secret was not changed", running.Addr(), werr)
	}
	if now, _, err := workerSecret(path); err != nil || !bytes.Equal(now, old) {
		t.Errorf("the secret is now %x, %v; want the old %x", now, err, old)
	}
	running.Close()
	if at := answersOn("0.0.0.0:" + port); at != "" {
		t.Errorf("answersOn with nothing listening = %q; want none", at)
	}
	// Whatever address the other worker listens on, here the other loopback.
	six, err := net.Listen("tcp", "[::1]:"+port)
	if err != nil {
		t.Skipf("no IPv6 loopback on this machine: %v", err)
	}
	defer six.Close()
	if at := answersOn("127.0.0.1:" + port); at != six.Addr().String() {
		t.Errorf("answersOn with a listener on %s = %q; want that address", six.Addr(), at)
	}
}

// localhost is this machine only, and a worker with no host in -listen is
// shown at one of this machine's addresses, as with 0.0.0.0.
func TestAnnounceAddress(t *testing.T) {
	out := supervisorSays(t, func() {
		if devs := announce("", "localhost:50052", "CPU", nil, "", false); devs != nil {
			t.Errorf("announce(localhost) = %q; want none", devs)
		}
	})
	if !strings.Contains(out, "this machine only") || strings.Contains(out, `"addr"`) {
		t.Errorf("announce(localhost) said %q; want this machine only, and no line for the host", out)
	}
	addrs := lanAddrs()
	if len(addrs) == 0 {
		t.Skip("this machine has no private address to show")
	}
	for _, listen := range []string{":50052", "0.0.0.0:50052"} {
		out := supervisorSays(t, func() { announce("", listen, "CPU", nil, "", false) })
		if want := `"addr":"` + addrs[0] + `:50052"`; !strings.Contains(out, want) {
			t.Errorf("announce(%s) said %q; want %s", listen, out, want)
		}
	}
}
