package main

import (
	"bytes"
	"encoding/hex"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// testProbe asks a fake worker at udpPort. Its waits are short, except the
// connection's: Windows tries a refused connection again for about a second.
func testProbe(udpPort int) probe {
	return probe{udpPort, 300 * time.Millisecond, 5 * time.Second, 200 * time.Millisecond, net.DialTimeout}
}

// fakeWorker answers the discovery question on a local UDP port with entry,
// and returns that port.
func fakeWorker(t *testing.T, entry string) int {
	t.Helper()
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	go answerProbes(conn, entry, nil, func() (Memory, bool) { return Memory{}, false }, noHeld)
	return conn.LocalAddr().(*net.UDPAddr).Port
}

// quietPort is a local UDP port where nothing answers.
func quietPort(t *testing.T) int {
	t.Helper()
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return conn.LocalAddr().(*net.UDPAddr).Port
}

// closedPort is a local TCP address where nothing listens.
func closedPort(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	return addr
}

// hangUp accepts every connection and closes it at once, as a worker's guard
// does for an address not in -allow.
func hangUp(t *testing.T) string {
	ln := listenLocal(t)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	return ln.Addr().String()
}

// hearThenHangUp waits for the first bytes of each connection, then closes
// it, as rpc-server does with a TLS hello it cannot read.
func hearThenHangUp(t *testing.T) string {
	ln := listenLocal(t)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() { c.Read(make([]byte, 1)); c.Close() }()
		}
	}()
	return ln.Addr().String()
}

func statuses(found []finding) string {
	var s []string
	for _, f := range found {
		s = append(s, f.status)
	}
	return strings.Join(s, ", ")
}

func TestProbeTCP(t *testing.T) {
	p := testProbe(0)
	// Nothing accepts, but the system completes the connection and holds it.
	open := listenLocal(t).Addr().String()
	for _, c := range []struct {
		name string
		addr string
		dial func(network, addr string, timeout time.Duration) (net.Conn, error)
		want reach
	}{
		{"open", open, net.DialTimeout, tcpOpen},
		{"hang-up", hangUp(t), net.DialTimeout, tcpClosed},
		{"closed", closedPort(t), net.DialTimeout, tcpRefused},
		{"dropped", open, func(string, string, time.Duration) (net.Conn, error) { return nil, os.ErrDeadlineExceeded }, tcpSilent},
		{"no route", open, func(string, string, time.Duration) (net.Conn, error) { return nil, errors.New("no route to host") }, tcpOther},
	} {
		p.dial = c.dial
		if got, err := probeTCP(c.addr, p); got != c.want {
			t.Errorf("%s: probeTCP = %d (%v), want %d", c.name, got, err, c.want)
		}
	}
}

func TestCheckWorker(t *testing.T) {
	open := listenLocal(t).Addr().String()
	_, port, _ := net.SplitHostPort(open)
	entry := func(port string, locked bool) string {
		return workerEntry("mac", "0.0.0.0:"+port, []string{"MTL0"}, "", locked, "")
	}
	for _, c := range []struct {
		name    string
		addr    string
		udpPort int
		want    string // statuses
		text    string // in the output
	}{
		{"healthy", open, fakeWorker(t, entry(port, false)), "ok, ok", `answers on UDP`},
		{"other port", open, fakeWorker(t, entry("50099", false)), "not ok, ok", "listens on port 50099"},
		{"wants a secret", open, fakeWorker(t, entry(port, true)), "not ok, ok", "has none for it"},
		{"same build", open, fakeWorker(t, workerEntry("mac", "0.0.0.0:"+port, []string{"MTL0"}, "", false, llamaBuild)), "ok, ok", "on llama.cpp " + llamaBuild},
		{"other build", open, fakeWorker(t, workerEntry("mac", "0.0.0.0:"+port, []string{"MTL0"}, "", false, "b1")), "not ok, ok", "runs llama.cpp b1, but this spareheadroom needs " + llamaBuild},
		{"udp blocked", open, quietPort(t), "not ok, ok", "lets that port through but not UDP"},
		{"allow", hangUp(t), quietPort(t), "not ok, not ok", "-allow"},
		{"not running", closedPort(t), quietPort(t), "not ok, not ok", "refused the connection at once"},
	} {
		found := checkWorker(Worker{Name: "mac", Addr: c.addr, Devices: []string{"MTL0"}}, testProbe(c.udpPort))
		var text bytes.Buffer
		for _, f := range found {
			text.WriteString(f.text + "\n")
		}
		if statuses(found) != c.want || !strings.Contains(text.String(), c.text) {
			t.Errorf("%s: got %s\n%s\nwant %s, with %q", c.name, statuses(found), text.String(), c.want, c.text)
		}
	}

	p := testProbe(quietPort(t))
	p.dial = func(string, string, time.Duration) (net.Conn, error) { return nil, os.ErrDeadlineExceeded }
	found := checkWorker(Worker{Name: "mac", Addr: open, Devices: []string{"MTL0"}}, p)
	if statuses(found) != "not ok, not ok" || !strings.Contains(found[1].text, "firewall on the worker drops") {
		t.Errorf("dropped: got %+v", found)
	}

	if found := checkWorker(Worker{Name: "pc", Addr: closedPort(t), Devices: []string{"CPU"}, Local: true}, testProbe(quietPort(t))); statuses(found) != "ok" {
		t.Errorf("local worker: got %+v, want one ok line", found)
	}
}

func TestCheckWorkerSecret(t *testing.T) {
	key, otherKey := []byte("0123456789abcdef"), []byte("fedcba9876543210")
	open, err := secureServer(key, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	ln := listenLocal(t)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				if s, err := open(c); err == nil {
					s.Close()
				}
				c.Close()
			}()
		}
	}()
	addr := ln.Addr().String()
	_, port, _ := net.SplitHostPort(addr)
	locked := fakeWorker(t, workerEntry("mac", "0.0.0.0:"+port, []string{"MTL0"}, "", true, ""))
	plain := fakeWorker(t, workerEntry("mac", "0.0.0.0:"+port, []string{"MTL0"}, "", false, ""))

	for _, c := range []struct {
		name    string
		key     []byte
		udpPort int
		addr    string
		want    string
		text    string
	}{
		{"right secret", key, locked, addr, "ok, ok, ok", "handshake succeeded"},
		{"wrong secret", otherKey, locked, addr, "ok, ok, not ok", "not the one it printed"},
		{"no -secret on the worker", key, plain, hearThenHangUp(t), "not ok, ok, not ok", "without -secret"},
		{"not reached", key, quietPort(t), closedPort(t), "not ok, not ok, skipped", "not tried"},
	} {
		secret := hex.EncodeToString(c.key)
		found := checkWorker(Worker{Name: "mac", Addr: c.addr, Devices: []string{"MTL0"}, Secret: secret}, testProbe(c.udpPort))
		var text bytes.Buffer
		for _, f := range found {
			text.WriteString(f.text + "\n")
		}
		if statuses(found) != c.want || !strings.Contains(text.String(), c.text) {
			t.Errorf("%s: got %s\n%s\nwant %s, with %q", c.name, statuses(found), text.String(), c.want, c.text)
		}
		if strings.Contains(text.String(), secret) {
			t.Errorf("%s: the output holds the secret:\n%s", c.name, text.String())
		}
	}
}

func TestCheckModel(t *testing.T) {
	dir := t.TempDir()
	cut := filepath.Join(dir, "cut.gguf")
	os.WriteFile(cut, []byte("GGUF"), 0o644)
	whole := filepath.Join(dir, "whole.gguf")
	writeGGUF(t, whole, map[string]string{"general.architecture": "qwen3"}, map[string]uint32{"qwen3.block_count": 2},
		[]string{"blk.0.attn_q.weight", "blk.1.attn_q.weight", "output.weight"}, []int{64, 64, 64})
	if got := checkModel(whole); got.status != "ok" {
		t.Errorf("checkModel(a model file) = %+v, want ok", got)
	}
	// Cut off in the weights, after its metadata: the last tensor starts past the end.
	data, _ := os.ReadFile(whole)
	inWeights := filepath.Join(dir, "in-weights.gguf")
	os.WriteFile(inWeights, data[:len(data)-100], 0o644)
	if _, err := blockCount(inWeights); err != nil {
		t.Fatalf("the cut file's metadata should still read: %v", err)
	}
	for _, path := range []string{filepath.Join(dir, "gone.gguf"), cut, inWeights} {
		if got := checkModel(path); got.status != "not ok" {
			t.Errorf("checkModel(%s) = %+v, want not ok", path, got)
		}
	}
}

func TestReadSettings(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	for _, c := range []struct {
		path, err string
	}{
		{filepath.Join(dir, "none.json"), "was not found"},
		{write("broken.json", `{"model": "C:\models\m.gguf"}`), "forward slashes"},
		{write("unknown.json", `{"model": "m.gguf", "modle": "x"}`), "unknown field"},
		{write("nomodel.json", `{"ctx": 4096}`), `"model" is required`},
		{write("badworker.json", `{"model": "m.gguf", "workers": [{"name": "mac", "addr": "nowhere", "devices": ["MTL0"]}]}`), "addr"},
	} {
		if _, err := readSettings(c.path); err == nil || !strings.Contains(err.Error(), c.err) {
			t.Errorf("readSettings(%s) = %v, want an error with %q", filepath.Base(c.path), err, c.err)
		}
	}
	// A missing model file is the model check's to report, not the settings'.
	cfg, err := readSettings(write("ok.json", `{"model": "gone.gguf", "workers": [{"name": "mac", "addr": "192.168.1.20:50052", "devices": ["MTL0"]}]}`))
	if err != nil || cfg.Model != "gone.gguf" || len(cfg.Workers) != 1 || cfg.Listen != "127.0.0.1:9931" {
		t.Errorf("readSettings(ok.json) = %+v, %v", cfg, err)
	}
}

func TestCheckPrograms(t *testing.T) {
	dir := t.TempDir()
	programs := []string{"llama-server", "llama-fit-params"}
	check := func(want, text string) {
		t.Helper()
		if got := checkPrograms(dir, programs, "set llama_dir"); got.status != want || !strings.Contains(got.text, text) {
			t.Errorf("checkPrograms = %+v, want %s with %q", got, want, text)
		}
	}
	check("not ok", exeName("llama-server")+" is not in")
	for _, p := range programs {
		os.WriteFile(filepath.Join(dir, exeName(p)), nil, 0o755)
	}
	check("skipped", "not recorded")
	os.WriteFile(filepath.Join(dir, buildFile), []byte("b1000 cpu\n"), 0o644)
	check("not ok", "needs "+llamaBuild)
	os.WriteFile(filepath.Join(dir, buildFile), []byte(llamaBuild+" cpu\n"), 0o644)
	check("ok", llamaBuild+" cpu")
}

func TestCheckListen(t *testing.T) {
	held := listenLocal(t).Addr().String()
	free := closedPort(t)
	for _, c := range []struct {
		addr, holder, broken, want string
	}{
		{free, "", "", "ok"},
		{held, "", "", "not ok"},
		{held, "this pool's llama-server (pid 4242)", "", "ok"},
		{held, "this pool's relay (pid 4242)", "llama-server behind it is not running", "not ok"},
	} {
		if got := checkListen(c.addr, c.holder, c.broken, 5*time.Second); got.status != c.want {
			t.Errorf("checkListen(%s, %q, %q) = %+v, want %s", c.addr, c.holder, c.broken, got, c.want)
		}
	}
}

func TestPoolHolder(t *testing.T) {
	dir := t.TempDir()
	// This test's own process, under its own name, stands in for a running one.
	live := func(role string) Proc {
		return Proc{Name: thisProgram(), PID: os.Getpid(), Log: filepath.Join(dir, role+".log")}
	}
	dead := func(role string) Proc {
		return Proc{Name: "no-such-program", PID: os.Getpid(), Log: filepath.Join(dir, role+".log")}
	}
	const url, upstream = "http://127.0.0.1:9931", "127.0.0.1:50999"
	for _, c := range []struct {
		name           string
		st             *State
		holder, broken string // in what poolHolder returns; "" for nothing
	}{
		{"not running", nil, "", ""},
		{"another pool", &State{URL: "http://127.0.0.1:9932", Procs: []Proc{live("host")}}, "", ""},
		{"llama-server", &State{URL: url, Procs: []Proc{live("host")}}, "llama-server", ""},
		{"llama-server gone", &State{URL: url, Procs: []Proc{dead("host")}}, "", ""},
		{"relay", &State{URL: url, Upstream: upstream, Procs: []Proc{live("host"), live("relay")}}, "relay", ""},
		{"relay, llama-server gone", &State{URL: url, Upstream: upstream, Procs: []Proc{dead("host"), live("relay")}}, "relay", "not running"},
		{"relay gone", &State{URL: url, Upstream: upstream, Procs: []Proc{live("host"), dead("relay")}}, "", ""},
	} {
		holder, broken := poolHolder(c.st, url)
		if (c.holder == "") != (holder == "") || !strings.Contains(holder, c.holder) ||
			(c.broken == "") != (broken == "") || !strings.Contains(broken, c.broken) {
			t.Errorf("%s: poolHolder = %q, %q; want %q, %q", c.name, holder, broken, c.holder, c.broken)
		}
	}
}

func TestWorkerSide(t *testing.T) {
	dir := t.TempDir()
	for _, p := range []string{"ggml-rpc-server", "llama-server"} {
		os.WriteFile(filepath.Join(dir, exeName(p)), nil, 0o755)
	}
	os.WriteFile(filepath.Join(dir, buildFile), []byte(llamaBuild+" metal\n"), 0o644)
	_, port, _ := net.SplitHostPort(listenLocal(t).Addr().String())

	running := fakeWorker(t, workerEntry("mac", "0.0.0.0:"+port, []string{"MTL0"}, "", false, ""))
	if found := workerSide("127.0.0.1", dir, testProbe(running)); statuses(found) != "ok, ok, ok, ok" {
		t.Errorf("worker running: got %+v", found)
	}
	if found := workerSide("127.0.0.1", dir, testProbe(quietPort(t))); statuses(found) != "ok, not ok, skipped, ok" {
		t.Errorf("no worker: got %+v", found)
	}
	if got := checkRoute("not-an-address"); got.status != "not ok" {
		t.Errorf("checkRoute(not-an-address) = %+v", got)
	}
	// A documentation address: on no network of any machine.
	if got := checkRoute("203.0.113.5"); got.status != "not ok" {
		t.Errorf("checkRoute(203.0.113.5) = %+v", got)
	}
}

func TestDoctorExitCode(t *testing.T) {
	var stdout, stderr bytes.Buffer
	missing := filepath.Join(t.TempDir(), "none.json")
	if code := run([]string{"doctor", "-config", missing}, &stdout, &stderr); code != 1 ||
		!strings.HasPrefix(stdout.String(), "not ok   settings:") || !strings.Contains(stderr.String(), "1 of 1 checks not ok") {
		t.Errorf("doctor with no settings = %d\nstdout: %q\nstderr: %q", code, stdout.String(), stderr.String())
	}
}
