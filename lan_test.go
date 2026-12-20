package main

import (
	"io"
	"net"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestFindWorkers(t *testing.T) {
	listen := func() *net.UDPConn {
		conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { conn.Close() })
		return conn
	}
	mac, other, locked, rogue := listen(), listen(), listen(), listen()
	go answerProbes(mac, workerEntry("mac", "0.0.0.0:50052", []string{"MTL0"}, "", false, ""), nil, localMemory, noHeld)
	// An answer is data from the network. It must not be able to mark itself
	// as a worker the host starts on its own machine.
	go answerProbes(other, `{"name":"pc","addr":"10.0.0.7:50052","devices":["CUDA0"],"local":true,"threads":9}`, nil, localMemory, noHeld)
	// Nor can it hand over a secret: it can only say that one is needed.
	go answerProbes(locked, `{"name":"locked","addr":"127.0.0.1:50052","devices":["MTL0"],"locked":true,"secret":"00112233445566778899aabbccddeeff"}`, nil, localMemory, noHeld)
	go answerProbes(rogue, "{\"name\":\"x\\r\\u001b[2Kmac\",\"addr\":\"0.0.0.0:50052\",\"devices\":[\"MTL0\"]}", nil, localMemory, noHeld)

	var dests []*net.UDPAddr
	for _, c := range []*net.UDPConn{mac, mac, other, locked, rogue} {
		dests = append(dests, c.LocalAddr().(*net.UDPAddr))
	}
	got, ignored := findWorkers(listen(), dests, 300*time.Millisecond)
	// Every answer came from 127.0.0.1. One claiming another address is listed
	// where it came from, with what it claimed, so it is never offered at either.
	want := []Worker{
		{Name: "locked", Addr: "127.0.0.1:50052", Devices: []string{"MTL0"}, locked: true},
		{Name: "mac", Addr: "127.0.0.1:50052", Devices: []string{"MTL0"}},
		{Name: "pc", Addr: "127.0.0.1:50052", Devices: []string{"CUDA0"}, claimed: "10.0.0.7:50052"},
	}
	if !reflect.DeepEqual(got, want) || ignored != 1 {
		t.Errorf("findWorkers = %+v, %d ignored\nwant %+v, 1 ignored", got, ignored, want)
	}
}

// One lost question must not hide a worker: it is asked a second time.
func TestFindWorkersAsksAgain(t *testing.T) {
	deaf, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer deaf.Close()
	go func() {
		buf := make([]byte, 64)
		for asked := 0; ; asked++ {
			_, from, err := deaf.ReadFromUDP(buf)
			if err != nil {
				return
			}
			if asked > 0 {
				deaf.WriteToUDP([]byte(workerEntry("mac", "0.0.0.0:50052", []string{"MTL0"}, "", false, "")), from)
			}
		}
	}()
	asker, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer asker.Close()
	got, _ := findWorkers(asker, []*net.UDPAddr{deaf.LocalAddr().(*net.UDPAddr)}, 600*time.Millisecond)
	if len(got) != 1 || got[0].Name != "mac" {
		t.Errorf("findWorkers with the first question lost = %+v; want the worker, found on the second", got)
	}
}

func TestReadAnswer(t *testing.T) {
	from := &net.UDPAddr{IP: net.IPv4(192, 168, 1, 20), Port: 50051}
	for _, answer := range []string{
		`{"name":"x\r\u001b[2KAdd mac at 192.168.1.20 (MTL0)? [y/N] \u001b[8m","addr":"0.0.0.0:50052","devices":["MTL0"]}`,
		`{"name":"mac\u0007","addr":"0.0.0.0:50052","devices":["MTL0"]}`,
		`{"name":" mac","addr":"0.0.0.0:50052","devices":["MTL0"]}`,
		`{"name":"mäc","addr":"0.0.0.0:50052","devices":["MTL0"]}`,
		`{"name":"","addr":"0.0.0.0:50052","devices":["MTL0"]}`,
		`{"name":"` + strings.Repeat("a", 64) + `","addr":"0.0.0.0:50052","devices":["MTL0"]}`,
		`{"name":"mac","addr":"x:\r\u001b8 fake","devices":["MTL0"]}`,
		`{"name":"mac","addr":"0.0.0.0:http","devices":["MTL0"]}`,
		`{"name":"mac","addr":"0.0.0.0:0","devices":["MTL0"]}`,
		`{"name":"mac","addr":"0.0.0.0:99999","devices":["MTL0"]}`,
		`{"name":"mac","addr":"mac.local:50052","devices":["MTL0"]}`,
		`{"name":"mac","addr":"0.0.0.0:50052","devices":["MTL0\u001b[2K"]}`,
		`{"name":"mac","addr":"0.0.0.0:50052","devices":[]}`,
		`{"name":"mac","addr":"0.0.0.0:50052","devices":[` + strings.Repeat(`"CPU",`, 16) + `"CPU"]}`,
		`{"name":"mac","addr":"0.0.0.0:50052","devices":["MTL0"],"build":"b12774\u001b[2K"}`,
		`{"name":"mac","addr":"0.0.0.0:50052","devices":["MTL0"],"build":"b12774 cuda"}`,
		`{"name":"mac","addr":"0.0.0.0:50052","devices":["MTL0"],"build":"b123456789"}`,
		`{"name":"mac","addr":"0.0.0.0:50052","devices":["MTL0"],"build":"B12774"}`,
		`{"name":"mac","addr":"0.0.0.0:50052","devices":["MTL0"],"build":"b"}`,
		`{"name":"mac","addr":"0.0.0.0:50052","devices":["MTL0"],"build":"12774"}`,
		`{"name":"mac","addr":"0.0.0.0:50052","devices":["MTL0"],"build":12774}`,
		`not json`,
	} {
		if w, ok := readAnswer([]byte(answer), from); ok {
			t.Errorf("readAnswer(%q) = %+v; want it refused", answer, w)
		}
	}

	// Listening on every address, on its own address, or with no address
	// given, a worker is listed where its answer came from.
	for _, addr := range []string{"0.0.0.0:50052", "192.168.1.20:50052", ":50052"} {
		w, ok := readAnswer([]byte(workerEntry("Office-PC.lan_2", addr, []string{"CUDA0", "Vulkan1", "CPU"}, "", false, "")), from)
		if !ok || w.Addr != "192.168.1.20:50052" || w.claimed != "" {
			t.Errorf("answer naming %s = %+v, %v; want it at 192.168.1.20:50052", addr, w, ok)
		}
	}
	// Naming another address, it is listed with both and never at the one it names.
	w, ok := readAnswer([]byte(workerEntry("mac", "192.168.1.30:50052", []string{"MTL0"}, "", false, "")), from)
	if !ok || w.Addr != "192.168.1.20:50052" || w.claimed != "192.168.1.30:50052" {
		t.Errorf("answer naming another address = %+v, %v; want it from 192.168.1.20, claiming 192.168.1.30", w, ok)
	}
}

// One address cannot take more than its share of handshakes; another still gets in.
func TestHandshakeLimitPerAddress(t *testing.T) {
	l := &handshakeLimit{perIP: map[string]int{}}
	for range maxHandshakesPerIP {
		if !l.take("10.0.0.66") {
			t.Fatal("refused a handshake within the limit")
		}
	}
	if l.take("10.0.0.66") {
		t.Error("one address took more than its share")
	}
	if !l.take("10.0.0.5") {
		t.Error("a second address was refused")
	}
	l.give("10.0.0.66")
	if !l.take("10.0.0.66") {
		t.Error("a slot given back was not free again")
	}
	now := time.Now()
	if !l.shouldLog(now) || l.shouldLog(now.Add(30*time.Second)) || !l.shouldLog(now.Add(61*time.Second)) {
		t.Error("want at most one line a minute about refused connections")
	}
}

// A second machine answering under a worker's name must not take its place,
// whichever answers first.
func TestFindWorkersKeepsSameName(t *testing.T) {
	var answerers []*net.UDPAddr
	for _, entry := range []string{
		workerEntry("mac", "0.0.0.0:50052", []string{"MTL0"}, "", false, ""),
		workerEntry("Mac", "127.0.0.1:50053", []string{"CUDA0"}, "", false, ""),
	} {
		conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { conn.Close() })
		go answerProbes(conn, entry, nil, localMemory, noHeld)
		answerers = append(answerers, conn.LocalAddr().(*net.UDPAddr))
	}
	asker, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer asker.Close()
	got, _ := findWorkers(asker, answerers, 300*time.Millisecond)
	if len(got) != 2 || got[0].Addr == got[1].Addr {
		t.Errorf("findWorkers = %+v; want both machines that answered as mac", got)
	}
	for _, w := range got {
		if w.Addr != "127.0.0.1:50052" && w.Addr != "127.0.0.1:50053" {
			t.Errorf("listed at %s; want the address the answer came from, with its port", w.Addr)
		}
	}
}

func TestPermitted(t *testing.T) {
	allowed, err := parseAllow("192.168.1.10, 192.168.1.11")
	if err != nil {
		t.Fatal(err)
	}
	for addr, want := range map[string]bool{
		"192.168.1.10:50000": true,
		"192.168.1.11:50000": true,
		"192.168.1.12:50000": false,
		"127.0.0.1:50000":    true,
	} {
		tcp, _ := net.ResolveTCPAddr("tcp", addr)
		if got := permitted(allowed, tcp); got != want {
			t.Errorf("permitted(%s) = %v; want %v", addr, got, want)
		}
	}
	other, _ := net.ResolveTCPAddr("tcp", "192.168.1.12:50000")
	if !permitted(nil, other) {
		t.Error("without -allow every address is permitted")
	}
	if _, err := parseAllow("my-pc"); err == nil {
		t.Error("parseAllow should refuse a name that is not an address")
	}
}

func TestGuardRelays(t *testing.T) {
	backend, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer backend.Close()
	go func() {
		c, err := backend.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		io.Copy(c, c)
	}()

	guard, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer guard.Close()
	go serveGuard(guard, backend.Addr().String(), []net.IP{net.ParseIP("192.168.1.10")}, nil)

	c, err := net.Dial("tcp", guard.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(5 * time.Second))
	c.Write([]byte("ping"))
	buf := make([]byte, 4)
	if _, err := io.ReadFull(c, buf); err != nil || string(buf) != "ping" {
		t.Errorf("through the guard: got %q, %v; want the backend's echo", buf, err)
	}
}

// An answer with a build says it; one without, from an older worker, is
// taken as before. Only a build other than this spareheadroom's gets a note.
func TestAnswerBuild(t *testing.T) {
	from := &net.UDPAddr{IP: net.IPv4(192, 168, 1, 20), Port: 50051}
	for _, c := range []struct {
		build, note string
	}{
		{"", ""},
		{llamaBuild, ""},
		{"b1", "runs llama.cpp b1, but this spareheadroom needs " + llamaBuild},
		{"b9999999", "`sphr setup -force` on that machine replaces it"},
	} {
		w, ok := readAnswer([]byte(workerEntry("mac", "0.0.0.0:50052", []string{"MTL0"}, "", false, c.build)), from)
		if !ok || w.build != c.build {
			t.Errorf("answer with build %q = %+v, %v; want it taken with that build", c.build, w, ok)
		}
		if note := buildNote(w); c.note == "" && note != "" || !strings.Contains(note, c.note) {
			t.Errorf("buildNote(%q) = %q; want %q", c.build, note, c.note)
		}
	}
	if got := workerEntry("mac", "192.168.1.20:50052", []string{"MTL0"}, "", false, ""); strings.Contains(got, "build") {
		t.Errorf("workerEntry without a build = %s; want no build field", got)
	}
}
