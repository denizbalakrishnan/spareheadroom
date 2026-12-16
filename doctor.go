package main

import (
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// finding is one line of `llmpool doctor`: "ok", "not ok" or "skipped", and what was found.
type finding struct{ status, text string }

func pass(format string, a ...any) finding { return finding{"ok", fmt.Sprintf(format, a...)} }
func fail(format string, a ...any) finding { return finding{"not ok", fmt.Sprintf(format, a...)} }
func skip(format string, a ...any) finding { return finding{"skipped", fmt.Sprintf(format, a...)} }

// probe is what the network checks use, so tests can point them at local sockets.
type probe struct {
	udpPort  int
	udpWait  time.Duration // for an answer to the discovery question
	tcpWait  time.Duration // for a connection, and for the encrypted handshake
	openWait time.Duration // a connection still open after this counts as accepted
	dial     func(network, addr string, timeout time.Duration) (net.Conn, error)
}

var realProbe = probe{discoveryPort, 2 * time.Second, 3 * time.Second, time.Second, net.DialTimeout}

// cmdDoctor checks each link the pool needs and changes nothing. With host
// set it checks this machine's side as a worker instead.
func cmdDoctor(path, host string, out io.Writer) error {
	var found []finding
	if host != "" {
		found = workerSide(host, defaultLlamaDir(), realProbe)
	} else {
		found = hostSide(path, realProbe)
	}
	bad := 0
	for _, f := range found {
		fmt.Fprintf(out, "%-7s  %s\n", f.status, f.text)
		if f.status == "not ok" {
			bad++
		}
	}
	if bad > 0 {
		return fmt.Errorf("%d of %d checks not ok", bad, len(found))
	}
	return nil
}

func hostSide(path string, p probe) []finding {
	cfg, err := readSettings(path)
	if err != nil {
		return []finding{fail("settings: %v", err)}
	}
	programs := []string{"llama-server", "llama-fit-params"}
	if slices.ContainsFunc(cfg.Workers, func(w Worker) bool { return w.Local }) {
		programs = append(programs, "ggml-rpc-server")
	}
	st, _ := loadState()
	holder, broken := poolHolder(st, apiURL(cfg))
	found := []finding{
		pass("settings: %s", path),
		checkPrograms(cfg.LlamaDir, programs, "set \"llama_dir\" in "+path),
		checkModel(cfg.Model),
		checkListen(strings.TrimPrefix(apiURL(cfg), "http://"), holder, broken, p.tcpWait),
	}
	each := make([][]finding, len(cfg.Workers))
	var wg sync.WaitGroup
	for i, w := range cfg.Workers {
		wg.Go(func() { each[i] = checkWorker(w, p) })
	}
	wg.Wait()
	for _, f := range each {
		found = append(found, f...)
	}
	return found
}

// readSettings reads llmpool.json as loadConfig does, but leaves the model
// and llama.cpp to checks of their own, so that one missing file does not
// hide what else is wrong.
func readSettings(path string) (*Config, error) {
	cfg := &Config{Listen: "127.0.0.1:9931", Ctx: 8192, Parallel: 1}
	f, err := os.Open(path)
	if err == nil {
		defer f.Close()
		dec := json.NewDecoder(f)
		dec.DisallowUnknownFields()
		err = dec.Decode(cfg)
	}
	if err != nil {
		// loadConfig stops at the same point and says what to do about it.
		if _, lerr := loadConfig(path); lerr != nil {
			err = lerr
		}
		return nil, err
	}
	if cfg.Model == "" {
		return nil, fmt.Errorf("%s: \"model\" is required: the path to a .gguf file", path)
	}
	if cfg.LlamaDir == "" {
		cfg.LlamaDir = defaultLlamaDir()
	}
	if _, _, err := net.SplitHostPort(cfg.Listen); err != nil {
		return nil, fmt.Errorf("listen: %w", err)
	}
	if cfg.Parallel < 1 {
		return nil, fmt.Errorf("%s: parallel must be 1 or more", path)
	}
	if err := checkServerArgs(path, cfg.ServerArgs); err != nil {
		return nil, err
	}
	if err := checkWorkers(path, cfg.Workers); err != nil {
		return nil, err
	}
	return cfg, nil
}

func checkPrograms(dir string, programs []string, otherwise string) finding {
	for _, p := range programs {
		if checkLlama(dir, p, "") != nil {
			return fail("llama.cpp: %s is not in %s. Run `llmpool setup`, or %s", exeName(p), dir, otherwise)
		}
	}
	label, ok := installedBuild(dir)
	switch {
	case !ok:
		return skip("llama.cpp in %s: all there, but its build was not recorded, so whether it is %s was not checked. `llmpool setup -force` reinstalls %s and records it", dir, llamaBuild, llamaBuild)
	case !strings.HasPrefix(label, llamaBuild+" "):
		return fail("llama.cpp in %s is %s, but this llmpool needs %s, and machines on different builds refuse each other. `llmpool setup -force` replaces it", dir, label, llamaBuild)
	}
	return pass("llama.cpp: %s in %s", label, dir)
}

func checkModel(path string) finding {
	f, err := os.Open(path)
	if err != nil {
		// The system's own message ends in a full stop on Windows, so it goes in brackets.
		if inner := errors.Unwrap(err); inner != nil {
			err = inner
		}
		return fail("model: %s cannot be opened (%v). That usually means \"model\" in llmpool.json has a typo, or the file was moved", path, err)
	}
	f.Close()
	if _, err := blockCount(path); err != nil {
		return fail("model: %s cannot be read as a model file (%v). That usually means its download was cut short", path, err)
	}
	// The table of weights says where each starts, so a file that ends before
	// the last one starts is found. One cut within the last is not.
	if _, err := blockBytes(path); err != nil {
		return fail("model: %s cannot be read as a model file (%v). That usually means its download was cut short", path, err)
	}
	return pass("model: %s", path)
}

// poolHolder names what of this pool holds url's port, by the state file, or
// returns "" when nothing does. With "relay" that is the relay, and
// llama-server behind it on the upstream address must be running too;
// broken says so when it is not.
func poolHolder(st *State, url string) (holder, broken string) {
	if st == nil || st.URL != url {
		return "", ""
	}
	h := st.find("host")
	server := h >= 0 && alive(st.Procs[h])
	if st.Upstream == "" {
		if server {
			return fmt.Sprintf("this pool's llama-server (pid %d)", st.Procs[h].PID), ""
		}
		return "", ""
	}
	r := st.find("relay")
	if r < 0 || !alive(st.Procs[r]) {
		return "", ""
	}
	holder = fmt.Sprintf("this pool's relay (pid %d)", st.Procs[r].PID)
	if !server {
		return holder, fmt.Sprintf("llama-server behind it on %s is not running. That usually means it ended, or the supervisor is starting it again; `llmpool status` says which", st.Upstream)
	}
	return holder + fmt.Sprintf(", in front of llama-server (pid %d) on %s", st.Procs[h].PID, st.Upstream), ""
}

// checkListen connects rather than listens: listening could raise a firewall prompt.
func checkListen(addr, holder, broken string, wait time.Duration) finding {
	c, err := net.DialTimeout("tcp", addr, wait)
	if err != nil {
		return pass("port %s: free", addr)
	}
	c.Close()
	switch {
	case holder == "":
		return fail("port %s: another program listens there, so llama-server could not. Stop that program, or set \"listen\" in llmpool.json to another port", addr)
	case broken != "":
		return fail("port %s: held by %s, but %s", addr, holder, broken)
	}
	return pass("port %s: held by %s", addr, holder)
}

// reach is how a worker's TCP port took a connection: kept open, closed
// straight away, refused (the machine answered that nothing listens there),
// silent until the timeout, or any other failure, such as no route.
type reach int

const (
	tcpOpen reach = iota
	tcpClosed
	tcpRefused
	tcpSilent
	tcpOther
)

func probeTCP(addr string, p probe) (reach, error) {
	c, err := p.dial("tcp", addr, p.tcpWait)
	if err != nil {
		// Windows reports a refusal as WSAECONNREFUSED, which syscall does not name.
		if errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.Errno(10061)) {
			return tcpRefused, err
		}
		if isTimeout(err) {
			return tcpSilent, err
		}
		return tcpOther, err
	}
	defer c.Close()
	// rpc-server and the encrypted link wait for the host to speak first. A
	// worker's guard closes a connection from an address not in -allow at once.
	c.SetReadDeadline(time.Now().Add(p.openWait))
	if _, err := c.Read(make([]byte, 1)); err != nil && !isTimeout(err) {
		return tcpClosed, err
	}
	return tcpOpen, nil
}

func isTimeout(err error) bool {
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

// askWorker puts the discovery question to one address and returns the
// answer that came from it, or nil.
func askWorker(addr string, wait time.Duration) *Worker {
	to, err := net.ResolveUDPAddr("udp4", addr)
	if err != nil {
		return nil
	}
	conn, err := net.ListenUDP("udp4", nil)
	if err != nil {
		return nil
	}
	defer conn.Close()
	found, _ := findWorkers(conn, []*net.UDPAddr{to}, wait)
	for _, w := range found {
		if h, _, _ := net.SplitHostPort(w.Addr); net.ParseIP(h).Equal(to.IP) {
			return &w
		}
	}
	return nil
}

func checkWorker(w Worker, p probe) []finding {
	if w.Local {
		return []finding{pass("%s: started on this machine by `llmpool start`; nothing to reach over the network", w.Name)}
	}
	host, _, _ := net.SplitHostPort(w.Addr)
	var answer *Worker
	var wg sync.WaitGroup
	wg.Go(func() { answer = askWorker(net.JoinHostPort(host, strconv.Itoa(p.udpPort)), p.udpWait) })
	r, err := probeTCP(w.Addr, p)
	wg.Wait()
	found := []finding{udpFinding(w, answer, r, p), tcpFinding(w.Name, w.Addr, r, err, p)}
	if w.Secret == "" {
		return found
	}
	if r != tcpOpen {
		return append(found, skip("%s: encrypted handshake not tried, as the TCP port did not take the connection", w.Name))
	}
	key, _ := parseSecret(w.Secret)
	if err := tryHandshake(w.Addr, key, p); err != nil {
		return append(found, fail("%s: %v", w.Name, err))
	}
	return append(found, pass("%s: the encrypted handshake succeeded with the secret in llmpool.json", w.Name))
}

func udpFinding(w Worker, a *Worker, r reach, p probe) finding {
	if a == nil {
		why := "See the TCP line for the likely reason."
		switch r {
		case tcpOpen:
			why = fmt.Sprintf("Its TCP port does take connections, so that usually means a firewall on the worker lets that port through but not UDP %d, or another worker on that machine answers in its place. `start` works without this answer, but cannot ask a Mac how much memory is free.", p.udpPort)
		case tcpClosed:
			why = "With the TCP line, that usually means the worker was started with -allow naming another address, not this machine's."
		}
		return fail("%s: no answer on UDP %d within %s. %s", w.Name, p.udpPort, p.udpWait, why)
	}
	_, want, _ := net.SplitHostPort(w.Addr)
	_, got, _ := net.SplitHostPort(a.Addr)
	switch {
	case a.claimed != "":
		return fail("%s: answers as %q but says it listens on %s, not %s. If that is the same machine, use %s in its \"addr\"", w.Name, a.Name, a.claimed, w.Addr, a.claimed)
	case got != want:
		return fail("%s: answers as %q but says it listens on port %s, not %s. That usually means the worker was started with another -listen; use port %s in its \"addr\"", w.Name, a.Name, got, want, got)
	case a.locked && w.Secret == "":
		return fail("%s: answers as %q and asks for a secret, but llmpool.json has none for it. Paste the line the worker printed, with its \"secret\"", w.Name, a.Name)
	case !a.locked && w.Secret != "":
		return fail("%s: answers as %q without asking for a secret, but llmpool.json has one for it. That usually means the worker was started without -secret", w.Name, a.Name)
	case buildNote(*a) != "":
		return fail("%s: answers as %q and %s", w.Name, a.Name, buildNote(*a))
	case a.build != "":
		return pass("%s: answers on UDP %d as %q, on llama.cpp %s", w.Name, p.udpPort, a.Name, a.build)
	}
	return pass("%s: answers on UDP %d as %q", w.Name, p.udpPort, a.Name)
}

func tcpFinding(name, addr string, r reach, err error, p probe) finding {
	switch r {
	case tcpOpen:
		return pass("%s: TCP %s takes connections", name, addr)
	case tcpClosed:
		return fail("%s: TCP %s took the connection and closed it at once. That usually means the worker was started with -allow and this machine's address is not in it, or the rpc-server behind it has stopped; the worker's window says which", name, addr)
	case tcpRefused:
		return fail("%s: TCP %s refused the connection at once: the machine was reached, and nothing listens on that port. That usually means `llmpool worker` is not running there, or it listens on another port or on 127.0.0.1 only", name, addr)
	case tcpSilent:
		return fail("%s: no answer on TCP %s within %s. That usually means a firewall on the worker drops the connection (allow llmpool through it on that machine), the network keeps the machines apart (a guest Wi-Fi), or the address is wrong or the machine is asleep", name, addr, p.tcpWait)
	}
	return fail("%s: TCP %s could not be reached (%v). That usually means the address is wrong, or this machine is not on the worker's network", name, addr, err)
}

// tryHandshake makes the encrypted link as dialSecure does, within p's
// timeout, and closes it. The worker treats that like start's own check.
func tryHandshake(addr string, key []byte, p probe) error {
	c, err := p.dial("tcp", addr, p.tcpWait)
	if err != nil {
		return err
	}
	defer c.Close()
	t := tls.Client(c, &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS13})
	t.SetDeadline(time.Now().Add(p.tcpWait))
	if err := t.Handshake(); err != nil {
		return fmt.Errorf("the encrypted handshake failed (%v). That usually means the worker was started without -secret, or is busy with other connection attempts", err)
	}
	if err := sendProof(t, key, "host"); err != nil {
		return err
	}
	return checkProof(t, key, "worker")
}

// workerSide checks, on a worker, what can be checked from there: llama.cpp,
// that the worker on this machine answers, and the way to host. Whether the
// host gets through this machine's firewall shows only from the host.
func workerSide(host, llamaDir string, p probe) []finding {
	found := []finding{checkPrograms(llamaDir, []string{"ggml-rpc-server", "llama-server"}, "start the worker with -llama DIR; this check looks only in llmpool's own folder")}
	const here = "worker on this machine"
	a := askWorker(net.JoinHostPort("127.0.0.1", strconv.Itoa(p.udpPort)), p.udpWait)
	if a == nil {
		found = append(found,
			fail("%s: no answer on UDP %d. That usually means `llmpool worker` is not running here, or it listens on 127.0.0.1 only, which no other machine can reach: start it with -listen 0.0.0.0:50052", here, p.udpPort),
			skip("%s: TCP port not checked, as no worker here said which one it listens on", here))
	} else {
		addr := a.Addr
		if a.claimed != "" {
			addr = a.claimed
		}
		r, err := probeTCP(addr, p)
		found = append(found, pass("%s: answers on UDP %d as %q", here, p.udpPort, a.Name), tcpFinding(here, addr, r, err, p))
	}
	return append(found, checkRoute(host))
}

// checkRoute says whether host is on one of this machine's networks and which
// address of this machine faces it. Nothing is sent: a UDP socket only picks a route.
func checkRoute(host string) finding {
	ip := net.ParseIP(host)
	if ip == nil {
		return fail("host %s: not an address such as 192.168.1.10", host)
	}
	c, err := net.DialUDP("udp", nil, &net.UDPAddr{IP: ip, Port: discoveryPort})
	if err != nil {
		return fail("host %s: this machine has no way to it (%v). That usually means the two machines are not on the same network", host, err)
	}
	local := c.LocalAddr().(*net.UDPAddr).IP
	c.Close()
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.Contains(ip) {
			return pass("host %s: on this machine's network. The host's llmpool.json should give this worker the address %s, and -allow, if used, should name %s", host, local, host)
		}
	}
	return fail("host %s: not on any network this machine is on (it would be reached from %s through a router). That usually means the address is wrong, or the machines are on different networks, such as a guest Wi-Fi or a VPN", host, local)
}
