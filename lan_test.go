package main

import (
	"io"
	"net"
	"reflect"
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
	mac, other, locked := listen(), listen(), listen()
	go answerProbes(mac, workerEntry("mac", "0.0.0.0:50052", []string{"MTL0"}, "", false), nil, localMemory)
	// An answer is data from the network. It must not be able to mark itself
	// as a worker the host starts on its own machine.
	go answerProbes(other, `{"name":"pc","addr":"10.0.0.7:50052","devices":["CUDA0"],"local":true,"threads":9}`, nil, localMemory)
	// Nor can it hand over a secret: it can only say that one is needed.
	go answerProbes(locked, `{"name":"locked","addr":"10.0.0.8:50052","devices":["MTL0"],"locked":true,"secret":"00112233445566778899aabbccddeeff"}`, nil, localMemory)

	macAddr, otherAddr, lockedAddr := mac.LocalAddr().(*net.UDPAddr), other.LocalAddr().(*net.UDPAddr), locked.LocalAddr().(*net.UDPAddr)
	got := findWorkers(listen(), []*net.UDPAddr{macAddr, macAddr, otherAddr, lockedAddr}, 300*time.Millisecond)
	want := []Worker{
		{Name: "locked", Addr: "10.0.0.8:50052", Devices: []string{"MTL0"}, locked: true},
		{Name: "mac", Addr: "127.0.0.1:50052", Devices: []string{"MTL0"}},
		{Name: "pc", Addr: "10.0.0.7:50052", Devices: []string{"CUDA0"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("findWorkers = %+v\nwant %+v", got, want)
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
