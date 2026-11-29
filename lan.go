package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"slices"
	"strings"
	"time"
)

// Workers answer a broadcast question on this UDP port, so the host can list
// them without anyone typing an address.
const (
	discoveryPort = 50051
	probeText     = "llmpool?"
)

// answerProbes replies to "who is there" with this worker's config entry and
// to "how much memory" with what mem reports, if it can tell.
func answerProbes(conn net.PacketConn, entry string, allowed []net.IP, mem func() (Memory, bool)) {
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
		}
	}
}

// findWorkers asks dests which machines are running `llmpool worker` and
// collects the answers for the length of wait.
func findWorkers(conn *net.UDPConn, dests []*net.UDPAddr, wait time.Duration) []Worker {
	for _, d := range dests {
		conn.WriteToUDP([]byte(probeText), d)
	}
	deadline := time.Now().Add(wait)
	conn.SetReadDeadline(deadline)

	var found []Worker
	seen := map[string]bool{}
	buf := make([]byte, 2048)
	for time.Now().Before(deadline) {
		n, from, err := conn.ReadFromUDP(buf)
		if err != nil {
			continue
		}
		var a struct {
			Name    string   `json:"name"`
			Addr    string   `json:"addr"`
			Devices []string `json:"devices"`
			Locked  bool     `json:"locked"`
		}
		if json.Unmarshal(buf[:n], &a) != nil || a.Name == "" || len(a.Devices) == 0 {
			continue
		}
		host, port, err := net.SplitHostPort(a.Addr)
		if err != nil {
			continue
		}
		// A worker listening on every address cannot know which one this
		// machine can reach. The address its answer came from is one that works.
		if ip := net.ParseIP(host); ip == nil || ip.IsUnspecified() {
			a.Addr = net.JoinHostPort(from.IP.String(), port)
		}
		// A machine on two networks answers twice; keep its first answer.
		if key := a.Name + ":" + port; !seen[key] {
			seen[key] = true
			// The answer came off the network: only these fields are taken from it
			// and the rest is ignored, so it can neither bring a secret nor mark
			// the worker as one this machine starts.
			found = append(found, Worker{Name: a.Name, Addr: a.Addr, Devices: a.Devices, locked: a.Locked})
		}
	}
	slices.SortFunc(found, func(a, b Worker) int { return strings.Compare(a.Name, b.Name) })
	return found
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
	return findWorkers(conn, broadcastAddrs(), 2*time.Second)
}

func cmdFind() error {
	found := lanWorkers()
	if len(found) == 0 {
		fmt.Println("No workers answered. Start `llmpool worker -listen 0.0.0.0:50052` on each helper machine, on the same network as this one. A firewall on either machine can also hide them.")
		return nil
	}
	fmt.Println("Workers on this network, as lines for \"workers\" in llmpool.json:")
	for _, w := range found {
		fmt.Printf("  %s\n", workerEntry(w.Name, w.Addr, w.Devices, "", false))
		if w.locked {
			fmt.Println("    asks for a secret: paste the line that worker printed instead")
		}
	}
	return nil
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
		go func() {
			conn := c
			if open != nil {
				s, err := open(c)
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
