package main

import (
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
	"time"
)

// Workers answer a broadcast question on this UDP port, so the host can list
// them without anyone typing an address.
const (
	discoveryPort = 50051
	probeText     = "llmpool?"
)

// Each encrypted handshake can take up to its deadline, so without a limit
// anyone who can reach a worker could hold any number of them open; with one
// limit for all, a single machine could fill it and lock the host out. A host
// needs only a few at once, and established links do not count.
const (
	maxHandshakes      = 32
	maxHandshakesPerIP = 2
)

type handshakeLimit struct {
	mu        sync.Mutex
	total     int
	perIP     map[string]int
	lastNoted time.Time
}

// take reserves a handshake for ip, or reports that there is no room.
func (l *handshakeLimit) take(ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.total >= maxHandshakes || l.perIP[ip] >= maxHandshakesPerIP {
		return false
	}
	l.total++
	l.perIP[ip]++
	return true
}

func (l *handshakeLimit) give(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.total--
	if l.perIP[ip]--; l.perIP[ip] == 0 {
		delete(l.perIP, ip)
	}
}

// shouldLog allows one line a minute about refused connections, so a flood
// does not also flood the worker's window.
func (l *handshakeLimit) shouldLog(now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if now.Sub(l.lastNoted) < time.Minute {
		return false
	}
	l.lastNoted = now
	return true
}

// answerProbes replies to "who is there" with this worker's config entry, to
// "how much memory" with what mem reports and to "what holds it" with what
// held reports, if they can tell. The last only to a host named in -allow.
func answerProbes(conn net.PacketConn, entry string, allowed []net.IP, mem func() (Memory, bool), held func() ([]Held, bool)) {
	buf := make([]byte, 64)
	for {
		n, from, err := conn.ReadFrom(buf)
		if errors.Is(err, net.ErrClosed) {
			return
		}
		// Windows reports an earlier reply that reached no one as an error on
		// the next read; the socket is still good.
		if err != nil || !permitted(allowed, from) {
			continue
		}
		switch string(buf[:n]) {
		case probeText:
			conn.WriteTo([]byte(entry), from)
		case memProbe:
			if m, ok := mem(); ok {
				reply, _ := json.Marshal(m)
				conn.WriteTo(reply, from)
			}
		case heldProbe:
			if !answersHeld(allowed, from) {
				continue
			}
			if h, ok := held(); ok {
				reply, _ := json.Marshal(h)
				conn.WriteTo(reply, from)
			}
		}
	}
}

// findWorkers asks dests which machines are running `llmpool worker` and
// collects the answers for the length of wait. ignored counts the machines
// whose answers were unusable. It asks twice: Wi-Fi drops a broadcast now and
// then, and a worker that has only just started is not listening yet.
func findWorkers(conn *net.UDPConn, dests []*net.UDPAddr, wait time.Duration) (found []Worker, ignored int) {
	ask := func() {
		for _, d := range dests {
			conn.WriteToUDP([]byte(probeText), d)
		}
	}
	ask()
	again := time.Now().Add(wait / 3)
	deadline := time.Now().Add(wait)
	conn.SetReadDeadline(again)

	seen, bad := map[string]bool{}, map[string]bool{}
	buf := make([]byte, 2048)
	for time.Now().Before(deadline) {
		n, from, err := conn.ReadFromUDP(buf)
		if err != nil {
			if !again.IsZero() && !time.Now().Before(again) {
				ask()
				again = time.Time{}
				conn.SetReadDeadline(deadline)
			}
			continue
		}
		w, ok := readAnswer(buf[:n], from)
		if !ok {
			bad[from.String()] = true
			continue
		}
		// Each probe is answered, so one machine answers several times. The same
		// name from another address is kept: it may be a machine posing as this one.
		if key := w.Name + " " + w.Addr + " " + w.claimed; !seen[key] {
			seen[key] = true
			found = append(found, w)
		}
	}
	slices.SortFunc(found, func(a, b Worker) int { return strings.Compare(a.Name, b.Name) })
	return found, len(bad)
}

// readAnswer turns an answer from the network into a Worker, or reports that
// it is unusable. Everything in it ends up on the terminal and in
// llmpool.json, so a name, device, port or build that could hold control
// characters or anything else unexpected is refused rather than cleaned up.
func readAnswer(data []byte, from *net.UDPAddr) (Worker, bool) {
	var a struct {
		Name    string   `json:"name"`
		Addr    string   `json:"addr"`
		Devices []string `json:"devices"`
		Locked  bool     `json:"locked"`
		Build   string   `json:"build"`
	}
	if json.Unmarshal(data, &a) != nil || !validName(a.Name) || len(a.Devices) == 0 || len(a.Devices) > maxDevices {
		return Worker{}, false
	}
	// Older workers send no build, and nothing is claimed about theirs.
	if a.Build != "" && !validBuild(a.Build) {
		return Worker{}, false
	}
	for _, d := range a.Devices {
		if !validDevice(d) {
			return Worker{}, false
		}
	}
	host, port, err := net.SplitHostPort(a.Addr)
	if err != nil || !validPort(port) {
		return Worker{}, false
	}
	claimed := net.ParseIP(host)
	if host == "" {
		claimed = net.IPv4zero
	}
	if claimed == nil {
		return Worker{}, false
	}
	// The answer came off the network: only these fields are taken from it and
	// the rest is ignored, so it can neither bring a secret nor mark the worker
	// as one this machine starts. The address is the one the answer came from,
	// which it cannot make up; a worker listening on every address could not
	// know it anyway.
	w := Worker{Name: a.Name, Addr: net.JoinHostPort(from.IP.String(), port), Devices: a.Devices, locked: a.Locked, build: a.Build}
	if !claimed.IsUnspecified() && !claimed.Equal(from.IP) {
		w.claimed = net.JoinHostPort(claimed.String(), port)
	}
	return w, true
}

const maxDevices = 16

// validName allows what hostName gives on every system: letters, digits, '.', '-' and '_'.
func validName(s string) bool {
	if len(s) == 0 || len(s) > 63 {
		return false
	}
	for _, r := range s {
		if !isAlnum(r) && r != '.' && r != '-' && r != '_' {
			return false
		}
	}
	return true
}

// validDevice allows names such as CUDA0, Vulkan1, MTL0 and CPU.
func validDevice(s string) bool {
	if len(s) == 0 || len(s) > 32 {
		return false
	}
	for _, r := range s {
		if !isAlnum(r) && r != '_' {
			return false
		}
	}
	return true
}

// validBuild allows a llama.cpp build tag such as b12774.
func validBuild(s string) bool {
	if len(s) < 2 || len(s) > 8 || s[0] != 'b' {
		return false
	}
	for _, r := range s[1:] {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// buildNote says that w runs another llama.cpp build than this llmpool needs,
// or is "" when it runs the same one or did not say.
func buildNote(w Worker) string {
	if w.build == "" || w.build == llamaBuild {
		return ""
	}
	return fmt.Sprintf("runs llama.cpp %s, but this llmpool needs %s, and machines on different builds refuse each other. `llmpool setup -force` on that machine replaces it", w.build, llamaBuild)
}

func isAlnum(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9'
}

func validPort(s string) bool {
	n, err := strconv.Atoi(s)
	return err == nil && n >= 1 && n <= 65535 && s == strconv.Itoa(n)
}

// broadcastAddrs is every local network's broadcast address. The general one
// (255.255.255.255) leaves by one network card only, so each is named too.
func broadcastAddrs() []*net.UDPAddr {
	out := []*net.UDPAddr{{IP: net.IPv4bcast, Port: discoveryPort}}
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		n, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		ip, mask := n.IP.To4(), n.Mask
		if ip == nil || !ip.IsPrivate() {
			continue
		}
		if len(mask) == net.IPv6len {
			mask = mask[12:]
		}
		b := make(net.IP, net.IPv4len)
		for i := range b {
			b[i] = ip[i] | ^mask[i]
		}
		out = append(out, &net.UDPAddr{IP: b, Port: discoveryPort})
	}
	return out
}

func lanWorkers() []Worker {
	conn, err := net.ListenUDP("udp4", nil)
	if err != nil {
		return nil
	}
	defer conn.Close()
	found, ignored := findWorkers(conn, broadcastAddrs(), 2*time.Second)
	if ignored > 0 {
		fmt.Printf("Ignored the answers of %d machine(s) with an unusable name, device, address or build.\n", ignored)
	}
	return found
}

func cmdFind() error {
	found := lanWorkers()
	if len(found) == 0 {
		fmt.Println("No workers answered. Start `llmpool worker -listen 0.0.0.0:50052` on each helper machine, on the same network as this one. A firewall on either machine can also hide them.")
		return nil
	}
	fmt.Println("Workers on this network, as lines for \"workers\" in llmpool.json:")
	for _, w := range found {
		if w.claimed != "" {
			fmt.Printf("  %s\n", claimedLine(w))
			continue
		}
		fmt.Printf("  %s\n", workerEntry(w.Name, w.Addr, w.Devices, "", false, ""))
		if w.locked {
			fmt.Println("    asks for a secret: paste the line that worker printed instead")
		}
		if note := buildNote(w); note != "" {
			fmt.Printf("    %s\n", note)
		}
	}
	warnSameName(found)
	fmt.Println("Any machine on the network can answer, under any name. Add a line only if its address is one of your machines.")
	return nil
}

// claimedLine describes an answer that came from one address and names
// another. That is either a worker on a machine with two network connections
// or a machine pointing the host somewhere else; nothing here can tell which.
func claimedLine(w Worker) string {
	from, _, _ := net.SplitHostPort(w.Addr)
	return fmt.Sprintf("%s answered from %s but says it listens on %s; not added. If %s is one of your machines, paste the line its worker printed between the [ ] of \"workers\".", w.Name, from, w.claimed, w.claimed)
}

func parseAllow(list string) ([]net.IP, error) {
	if list == "" {
		return nil, nil
	}
	var ips []net.IP
	for _, s := range strings.Split(list, ",") {
		ip := net.ParseIP(strings.TrimSpace(s))
		if ip == nil {
			return nil, fmt.Errorf("-allow: %q is not an address such as 192.168.1.10", s)
		}
		ips = append(ips, ip)
	}
	return ips, nil
}

// permitted reports whether from may use this worker. A nil list permits
// everyone. This machine itself always may: it can reach rpc-server directly.
func permitted(allowed []net.IP, from net.Addr) bool {
	if allowed == nil {
		return true
	}
	host, _, _ := net.SplitHostPort(from.String())
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	return ip.IsLoopback() || slices.ContainsFunc(allowed, ip.Equal)
}

// serveGuard passes connections from permitted addresses on to rpc-server,
// which cannot refuse a caller itself, and drops the rest. With open, a
// connection must also get through it first (the encrypted link and the secret).
func serveGuard(ln net.Listener, backend string, allowed []net.IP, open func(net.Conn) (net.Conn, error)) {
	limit := &handshakeLimit{perIP: map[string]int{}}
	for {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		if !permitted(allowed, c.RemoteAddr()) {
			fmt.Fprintf(os.Stderr, "Refused a connection from %s: it is not in -allow.\n", c.RemoteAddr())
			c.Close()
			continue
		}
		ip, _, _ := net.SplitHostPort(c.RemoteAddr().String())
		if open != nil && !limit.take(ip) {
			c.Close()
			if limit.shouldLog(time.Now()) {
				fmt.Fprintf(os.Stderr, "Closed a connection from %s at once: too many encrypted handshakes are under way (at most %d from one address, %d in all). Someone may be flooding this worker's port.\n", ip, maxHandshakesPerIP, maxHandshakes)
			}
			continue
		}
		go func() {
			conn := c
			if open != nil {
				s, err := open(c)
				limit.give(ip)
				if err != nil {
					c.Close()
					// Closing before the handshake is the host checking that the port is up.
					// Go's TLS server reports that as either kind of end of file.
					if !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
						fmt.Fprintf(os.Stderr, "Refused a connection from %s: %v\n", c.RemoteAddr(), err)
					}
					return
				}
				conn = s
			}
			relay(conn, backend)
		}()
	}
}

func relay(c net.Conn, backend string) {
	b, err := net.Dial("tcp", backend)
	if err != nil {
		c.Close()
		return
	}
	pipe(c, b)
}

// pipe copies both ways until either side closes, then closes both.
func pipe(a, b net.Conn) {
	defer a.Close()
	defer b.Close()
	done := make(chan struct{}, 2)
	go func() { io.Copy(a, b); done <- struct{}{} }()
	go func() { io.Copy(b, a); done <- struct{}{} }()
	<-done
}

func freePort() (string, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	defer ln.Close()
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	return port, nil
}
