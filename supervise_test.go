package main

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestNextStep(t *testing.T) {
	now := time.Date(2026, 11, 30, 23, 10, 0, 0, time.UTC)
	three := []time.Time{now.Add(-50 * time.Minute), now.Add(-20 * time.Minute), now.Add(-time.Minute)}
	oneOld := []time.Time{now.Add(-61 * time.Minute), now.Add(-20 * time.Minute), now.Add(-time.Minute)}
	for _, c := range []struct {
		name               string
		stopping, up, lost bool
		restarts           []time.Time
		want               step
	}{
		{"stop wins over a lost worker", true, false, true, nil, leave},
		{"running", false, true, false, nil, watch},
		{"ended for another reason", false, false, false, nil, otherEnd},
		{"worker lost", false, false, true, nil, restart},
		{"three restarts this hour", false, false, true, three, tooMany},
		{"one of them more than an hour ago", false, false, true, oneOld, restart},
	} {
		if got := nextStep(c.stopping, c.up, c.lost, c.restarts, now); got != c.want {
			t.Errorf("%s: nextStep = %d, want %d", c.name, got, c.want)
		}
	}
}

func TestReloadAt(t *testing.T) {
	failed := time.Date(2026, 11, 30, 23, 10, 0, 0, time.UTC)
	soon, late := failed.Add(5*time.Second), failed.Add(5*time.Minute)
	for _, c := range []struct {
		name string
		back time.Time
		mac  bool
		want time.Time
	}{
		// A Mac that answers at once still gets a minute to take back its memory.
		{"Mac back at once", soon, true, failed.Add(time.Minute)},
		{"Mac back much later", late, true, late.Add(10 * time.Second)},
		{"no Mac", soon, false, soon.Add(10 * time.Second)},
	} {
		if got := reloadAt(failed, c.back, c.mac); !got.Equal(c.want) {
			t.Errorf("%s: reloadAt = %s, want %s", c.name, got.Format(time.TimeOnly), c.want.Format(time.TimeOnly))
		}
	}
}

func TestHasMac(t *testing.T) {
	mac := &Config{Workers: []Worker{{Name: "pc", Devices: []string{"CUDA0"}}, {Name: "mac", Devices: []string{"MTL0"}}}}
	if !hasMac(mac) {
		t.Error("a worker lending MTL0 is a Mac")
	}
	if runtime.GOOS == "darwin" {
		return // this machine is a Mac whatever the workers are
	}
	if hasMac(&Config{Workers: []Worker{{Name: "pc", Devices: []string{"CUDA0", "CPU"}}}}) {
		t.Error("no worker lends a Metal device, and this machine is not a Mac")
	}
}

func TestLastNews(t *testing.T) {
	log := "2026-11-30 23:10:00 watching llama-server (pid 42)\n" +
		"2026-11-30 23:10:02 llama-server stopped because a worker stopped answering\n" +
		"2026-11-30 23:10:02 waiting for worker mac at 1.2.3.4:50052 since 23:10:02\n"
	for text, want := range map[string]string{
		log:                                    "waiting for worker mac at 1.2.3.4:50052 since 23:10:02",
		log + "sphr: model file not found\r\n": "sphr: model file not found",
		"":                                     "",
	} {
		if got := lastNews(text); got != want {
			t.Errorf("lastNews = %q, want %q", got, want)
		}
	}
}

// The supervisor and every encrypted link are spareheadroom itself, so status names
// them by role.
func TestProcLabel(t *testing.T) {
	procs := []Proc{
		{Name: "ggml-rpc-server", Log: filepath.Join("x", "worker-pc.log")},
		{Name: "sphr", Log: filepath.Join("x", "tunnel-mac.log")},
		{Name: "llama-server", Log: filepath.Join("x", "host.log")},
		{Name: "sphr", Log: filepath.Join("x", "supervise.log")},
	}
	want := []string{"ggml-rpc-server", "tunnel-mac", "llama-server", "supervise"}
	for i, p := range procs {
		if got := procLabel(p, procs); got != want[i] {
			t.Errorf("procLabel(%s) = %q, want %q", p.Log, got, want[i])
		}
	}
	st := &State{Procs: procs}
	if st.find("host") != 2 || st.find("supervise") != 3 || st.find("tunnel-pc") != -1 {
		t.Errorf("find: host %d, supervise %d, tunnel-pc %d; want 2, 3, -1", st.find("host"), st.find("supervise"), st.find("tunnel-pc"))
	}
}

func TestWriteAtomic(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	if err := writeAtomic(path, []byte("first")); err != nil {
		t.Fatal(err)
	}
	// Windows will not replace a file a reader has open; save waits it out.
	reader, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	go func() { time.Sleep(100 * time.Millisecond); reader.Close() }()
	if err := writeAtomic(path, []byte("second")); err != nil {
		t.Fatalf("replacing a file being read: %v", err)
	}
	if got, _ := os.ReadFile(path); string(got) != "second" {
		t.Errorf("state.json holds %q, want %q", got, "second")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("the folder holds %d files, want only state.json", len(entries))
	}
}

func TestFreshConfig(t *testing.T) {
	const secret = "00112233445566778899aabbccddeeff"
	base := &Config{
		MarginMiB: map[string]int{"CUDA0": 512},
		Workers:   []Worker{{Name: "mac", Addr: "192.168.1.20:50052", Secret: secret}, {Name: "pc", Addr: "192.168.1.21:50052"}},
	}
	st := &State{Tunnels: map[string]string{"mac": "127.0.0.1:50999"}}
	cfg, err := freshConfig(base, st)
	if err != nil {
		t.Fatal(err)
	}
	if got := rpcList(cfg); got != "127.0.0.1:50999,192.168.1.21:50052" {
		t.Errorf("rpcList = %q; want the recorded link for mac and the plain address for pc", got)
	}
	// A plan writes the margins it works out into the copy, never into the settings.
	cfg.MarginMiB["mac/MTL0"] = 2815
	if _, set := base.MarginMiB["mac/MTL0"]; set || base.Workers[0].via != "" {
		t.Error("planning the copy changed the settings it came from")
	}
	if _, err := freshConfig(base, &State{}); err == nil || !strings.Contains(err.Error(), `"mac"`) {
		t.Errorf("no link recorded: got %v; want an error naming the worker", err)
	}
}

// fakeRPC answers llama.cpp's hello on ln as rpc-server b12774 does, one
// connection at a time. For each connection it reports whether the client
// closed cleanly after the reply, as rpc-server then waits for a command.
func fakeRPC(ln net.Listener) <-chan bool {
	goodbyes := make(chan bool, 16)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			clean := false
			req := make([]byte, 1+8+24)
			if _, err := io.ReadFull(c, req); err == nil && req[0] == 14 && binary.LittleEndian.Uint64(req[1:]) == 24 {
				rsp := make([]byte, 8+28)
				binary.LittleEndian.PutUint64(rsp, 28)
				rsp[8], rsp[10] = 10, 2 // version 10.0.2
				if _, err := c.Write(rsp); err == nil {
					n, err := c.Read(make([]byte, 1))
					clean = n == 0 && err == io.EOF
				}
			}
			c.Close()
			select {
			case goodbyes <- clean:
			default:
			}
		}
	}()
	return goodbyes
}

// silentRPC takes connections on ln and never answers, like an rpc-server
// still serving a host that is gone.
func silentRPC(ln net.Listener) {
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() { defer c.Close(); io.Copy(io.Discard, c) }()
		}
	}()
}

func shortHello(t *testing.T, wait time.Duration) {
	old := helloWait
	helloWait = wait
	t.Cleanup(func() { helloWait = old })
}

func TestAsk(t *testing.T) {
	shortHello(t, 300*time.Millisecond)
	up, stuck := listenLocal(t), listenLocal(t)
	goodbyes := fakeRPC(up)
	silentRPC(stuck)
	closed := listenLocal(t)
	closedAddr := closed.Addr().String()
	closed.Close()

	// A worker started with -allow or -secret relays each connection to its
	// rpc-server, so the hello has to get through the relay.
	loopback := []net.IP{net.ParseIP("127.0.0.1")}
	key, otherKey := []byte("0123456789abcdef"), []byte("fedcba9876543210")
	open, err := secureServer(key, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	relay := func(backend net.Listener, allowed []net.IP, open func(net.Conn) (net.Conn, error)) string {
		g := listenLocal(t)
		go serveGuard(g, backend.Addr().String(), allowed, open)
		return g.Addr().String()
	}
	allowUp, allowStuck := relay(up, loopback, nil), relay(stuck, loopback, nil)
	secretUp, secretStuck := relay(up, nil, open), relay(stuck, nil, open)
	right, wrong := hex.EncodeToString(key), hex.EncodeToString(otherKey)

	for _, c := range []struct {
		name string
		w    Worker
		want reply
	}{
		{"rpc-server", Worker{Addr: up.Addr().String()}, answered},
		{"stuck rpc-server", Worker{Addr: stuck.Addr().String()}, silent},
		{"nothing there", Worker{Addr: closedAddr}, refused},
		{"-allow", Worker{Addr: allowUp}, answered},
		{"-allow, stuck", Worker{Addr: allowStuck}, silent},
		{"-secret", Worker{Addr: secretUp, Secret: right}, answered},
		{"-secret, stuck", Worker{Addr: secretStuck, Secret: right}, silent},
		{"-secret, another secret", Worker{Addr: secretUp, Secret: wrong}, refused},
		{"-secret, nothing there", Worker{Addr: closedAddr, Secret: right}, refused},
	} {
		if got := ask(c.w); got != c.want {
			t.Errorf("%s: ask = %d, want %d", c.name, got, c.want)
		}
	}
	// Each answered check leaves rpc-server as llama-server would find it.
	for i := 0; i < 3; i++ {
		select {
		case clean := <-goodbyes:
			if !clean {
				t.Error("a check did not close cleanly after rpc-server's reply")
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("rpc-server saw %d goodbyes, want 3", i)
		}
	}
}

func TestWaitingLine(t *testing.T) {
	since := time.Date(2026, 12, 2, 1, 15, 23, 0, time.UTC)
	mac := Worker{Name: "mac", Addr: "192.168.1.20:50052"}
	pc := Worker{Name: "pc", Addr: "127.0.0.1:50052", Local: true}
	for _, c := range []struct {
		w     Worker
		quiet bool
		want  string
	}{
		{mac, false, "waiting for worker mac at 192.168.1.20:50052 since 01:15:23"},
		{mac, true, "waiting for worker mac at 192.168.1.20:50052 since 01:15:23: it takes connections but does not answer. Start `sphr worker` again on that machine."},
		{pc, true, "waiting for worker pc at 127.0.0.1:50052 since 01:15:23: it takes connections but does not answer. Run `sphr stop`, then `sphr start`."},
	} {
		if got := waitingLine(c.w, c.quiet, since); got != c.want {
			t.Errorf("waitingLine(%s, %v) = %q\nwant %q", c.w.Name, c.quiet, got, c.want)
		}
	}
}

// thisProgram is the test program's name as Proc records a program's, for a
// test that stands in for a running process with its own.
func thisProgram() string {
	self, err := os.Executable()
	if err != nil {
		self = os.Args[0]
	}
	return strings.TrimSuffix(filepath.Base(self), ".exe")
}

// supervisorSays runs f with the supervisor's log lines going to the returned string.
func supervisorSays(t *testing.T, f func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	out := make(chan string)
	go func() { b, _ := io.ReadAll(r); out <- string(b) }()
	stdout := os.Stdout
	os.Stdout = w
	f()
	os.Stdout = stdout
	w.Close()
	return <-out
}

// The supervisor's last line stands in for the manual advice only while it
// runs and llama-server does not.
func TestRestarting(t *testing.T) {
	dir := t.TempDir()
	supLog := filepath.Join(dir, "supervise.log")
	os.WriteFile(supLog, []byte("2026-11-30 23:10:02 waiting for worker mac at 10.0.0.5:50052 since 23:10:02\n"), 0o644)
	// This test process stands in for a running supervisor or llama-server.
	me := Proc{Name: strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe"), PID: os.Getpid(), Log: supLog}
	deadHost := Proc{Name: "llama-server", PID: 1 << 30, Log: filepath.Join(dir, "host.log")}
	upHost := me
	upHost.Log = deadHost.Log
	deadSup := me
	deadSup.PID = 1 << 30

	for name, c := range map[string]struct {
		procs []Proc
		want  bool
	}{
		"waiting":          {[]Proc{deadHost, me}, true},
		"llama-server up":  {[]Proc{upHost, me}, false},
		"supervisor ended": {[]Proc{deadHost, deadSup}, false},
		"no supervisor":    {[]Proc{deadHost}, false},
	} {
		st := &State{Procs: c.procs}
		got, ok := st.restarting()
		if ok != c.want || (ok && got != "waiting for worker mac at 10.0.0.5:50052 since 23:10:02") {
			t.Errorf("%s: restarting = %q, %v; want the last line: %v", name, got, ok, c.want)
		}
	}
}

// waitForWorkers returns once every worker answers. The second worker here is
// first silent, then gone, then started again.
func TestWaitForWorkers(t *testing.T) {
	workerPoll = 20 * time.Millisecond
	defer func() { workerPoll = 5 * time.Second }()
	shortHello(t, 100*time.Millisecond)

	up, stuck := listenLocal(t), listenLocal(t)
	fakeRPC(up)
	silentRPC(stuck)
	addr := stuck.Addr().String()
	cfg := &Config{Workers: []Worker{{Name: "pc", Addr: up.Addr().String()}, {Name: "mac", Addr: addr}}}
	failed := time.Now()

	var err error
	said := supervisorSays(t, func() {
		done := make(chan error, 1)
		go func() { done <- waitForWorkers(cfg, &State{}, failed) }()
		time.Sleep(400 * time.Millisecond)
		stuck.Close()
		time.Sleep(400 * time.Millisecond)
		back, lerr := net.Listen("tcp", addr)
		if lerr != nil {
			t.Errorf("listening again on %s: %v", addr, lerr)
			return
		}
		defer back.Close()
		fakeRPC(back)
		select {
		case err = <-done:
		case <-time.After(5 * time.Second):
			t.Error("waitForWorkers did not notice the worker come back")
		}
	})
	if err != nil {
		t.Errorf("waitForWorkers = %v, want nil once both answer", err)
	}
	// Refused after being silent is what a stuck rpc-server's full queue looks
	// like, so the line does not change back.
	want := waitingLine(cfg.Workers[1], true, failed)
	if got := lastNews(said); got != want || strings.Count(said, "waiting for worker") != 1 {
		t.Errorf("the supervisor said:\n%s\nwant one line: %s", said, want)
	}
}

// After Ctrl+C, bringUp starts nothing more, and a wait for a port ends at once.
func TestBringUpInterrupted(t *testing.T) {
	useStateDir(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	cfg := &Config{LlamaDir: t.TempDir(), Workers: []Worker{{Name: "pc", Addr: "127.0.0.1:1", Devices: []string{"CPU"}, Local: true}}}
	st := &State{}
	if _, _, err := bringUp(ctx, cfg, st); err != context.Canceled || len(st.Procs) != 0 {
		t.Errorf("bringUp after Ctrl+C = %v and started %v; want %v and nothing started", err, st.Procs, context.Canceled)
	}
	ln := listenLocal(t)
	closed := ln.Addr().String()
	ln.Close()
	ctx, cancel = context.WithCancel(context.Background())
	time.AfterFunc(100*time.Millisecond, cancel)
	began := time.Now()
	if err := waitPort(ctx, closed, time.Minute); err != context.Canceled || time.Since(began) > 10*time.Second {
		t.Errorf("waitPort after Ctrl+C = %v after %s; want %v at once", err, time.Since(began), context.Canceled)
	}
}

// After Ctrl+C, a llama-server --list-devices or a fitter that never answers,
// as with a silent worker, is ended and its wait returns at once, also when
// the program itself never got the Ctrl+C.
func TestLlamaInterrupted(t *testing.T) {
	dir := t.TempDir()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"llama-server", "llama-fit-params"} {
		to := filepath.Join(dir, exeName(name))
		if os.Link(self, to) != nil {
			data, err := os.ReadFile(self)
			if err == nil {
				err = os.WriteFile(to, data, 0o755)
			}
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	t.Setenv("SPHR_TEST_HANG", "1")
	cfg := &Config{LlamaDir: dir, Model: filepath.Join(dir, "m.gguf"), Ctx: 4096, Parallel: 1}
	for name, run := range map[string]func(context.Context) error{
		"--list-devices": func(ctx context.Context) error { _, err := listDevices(ctx, cfg); return err },
		"the fitter": func(ctx context.Context) error {
			_, err := makePlan(ctx, cfg, []Device{{ID: "CUDA0", Label: "CUDA0"}})
			return err
		},
	} {
		ctx, cancel := context.WithCancel(context.Background())
		time.AfterFunc(300*time.Millisecond, cancel)
		done := make(chan error, 1)
		go func() { done <- run(ctx) }()
		select {
		case err := <-done:
			if err != context.Canceled {
				t.Errorf("%s after Ctrl+C = %v; want %v", name, err, context.Canceled)
			}
		case <-time.After(20 * time.Second):
			t.Fatalf("%s still waits 20 s after Ctrl+C", name)
		}
		cancel()
	}
}

// stopHelper stands in for a supervisor: run as a child of the test, it ends
// by itself once the stop marker is there, or never when asked to ignore it.
func TestStopHelper(t *testing.T) {
	marker := os.Getenv("SPHR_STOP_HELPER")
	if marker == "" {
		t.Skip("run by TestStopSupervisor only")
	}
	for {
		if _, err := os.Stat(marker); err == nil && os.Getenv("SPHR_STOP_IGNORE") == "" {
			os.Exit(0)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// stop lets a supervisor that sees the marker end by itself, and kills one
// that does not once supervisorGrace is over.
func TestStopSupervisor(t *testing.T) {
	useStateDir(t)
	grace := supervisorGrace
	defer func() { supervisorGrace = grace }()
	supervisorGrace = 3 * time.Second
	for _, ignore := range []bool{false, true} {
		os.Remove(stoppingPath())
		cmd := exec.Command(os.Args[0], "-test.run=^TestStopHelper$")
		cmd.Env = append(os.Environ(), "SPHR_STOP_HELPER="+stoppingPath())
		if ignore {
			cmd.Env = append(cmd.Env, "SPHR_STOP_IGNORE=1")
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		sup := Proc{Name: strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe"), PID: cmd.Process.Pid, Log: filepath.Join(stateDir(), "supervise.log")}
		st := &State{Procs: []Proc{sup}}
		if got, err := stopSupervisor(st, sup); err != nil || got != st {
			t.Errorf("stopSupervisor(ignoring the marker: %v) = %v, %v; want the state as it was", ignore, got, err)
		}
		err := cmd.Wait()
		if killed := err != nil; killed != ignore {
			t.Errorf("ignoring the marker: %v; the supervisor ended with %v, want it killed: %v", ignore, err, ignore)
		}
	}
}

// A process id given to another program after spareheadroom's ended is not taken for
// it, though its path holds the name; a name cut short still is.
func TestSameProgram(t *testing.T) {
	for _, c := range []struct {
		name, want string
		same       bool
	}{
		{"llama-server.exe", "llama-server", true},
		{"/Users/someone/spareheadroom/bin/llama-server", "llama-server", true},
		{"/Applications/Some App.app/Contents/MacOS/sphr", "sphr", true},
		{"/Users/someone/sphr/notes-app", "sphr", false},
		{"/Applications/sphr helper.app/Contents/MacOS/helper", "sphr", false},
		{"sphr-old.exe", "sphr", false},
		{"ggml-rpc-server", "ggml-rpc-server", true},
		{"a-long-program-", "a-long-program-name", true}, // Linux keeps 15 characters
		{"a-long-program-name-that.e", "a-long-program-name-that", true},
		{"sphr.ex", "sphr", false}, // too short to be a cut name
		{"another-long-program", "a-long-program-name", false},
		{"llama", "llama-server", false},
	} {
		if got := sameProgram(c.name, c.want); got != c.same {
			t.Errorf("sameProgram(%q, %q) = %v; want %v", c.name, c.want, got, c.same)
		}
	}
	if got := sameProgram("LLAMA-SERVER.EXE", "llama-server"); got != (runtime.GOOS == "windows") {
		t.Errorf("sameProgram with other capitals = %v; want it the same only on Windows", got)
	}
}
