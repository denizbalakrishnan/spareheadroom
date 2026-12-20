package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// rpc-server has no password and does not encrypt. With a secret, spareheadroom puts
// a TLS 1.3 link between the host and the worker and lets only a host that
// knows the secret through.
const (
	secretLabel = "spareheadroom secret" // names the value both sides derive from the TLS session
	secretLen   = 16                     // bytes; 32 hex characters
)

// workerSecret returns the secret kept in path, or makes one the first time,
// so a restarted worker keeps the host's settings valid. A file that holds
// something else is not replaced: every host's entry would go stale unnoticed.
// made is true when the secret was made by this call.
func workerSecret(path string) (key []byte, made bool, err error) {
	for tries := 0; ; tries++ {
		data, err := os.ReadFile(path)
		if err == nil {
			// A worker starting at the same moment may have made the file and not yet written it.
			if len(data) == 0 && tries < 20 {
				time.Sleep(50 * time.Millisecond)
				continue
			}
			key, err := parseSecret(strings.TrimSpace(string(data)))
			if err != nil {
				return nil, false, fmt.Errorf("%s does not hold a worker secret. Start the worker with -new-secret to make a new one; every host then needs the worker's new line", path)
			}
			return key, false, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return nil, false, err
		}
		key = make([]byte, secretLen)
		if _, err := rand.Read(key); err != nil {
			return nil, false, err
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, false, err
		}
		err = createFile(path, []byte(hex.EncodeToString(key)))
		if errors.Is(err, os.ErrExist) {
			continue
		}
		return key, err == nil, err
	}
}

// createFile writes a new file that only its owner can read. It fails with
// os.ErrExist if path is already there, so two processes cannot both write it.
func createFile(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(path)
	}
	return err
}

// renewSecret makes a new secret in place of the one kept in path. It is
// written beside the old file and renamed over it, so if anything fails the
// old secret still works. With no file yet it is made as on a first start.
func renewSecret(path string) ([]byte, error) {
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		key, _, err := workerSecret(path)
		return key, err
	}
	key := make([]byte, secretLen)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	// CreateTemp makes a file only its owner can read, as createFile does.
	tmp, err := os.CreateTemp(filepath.Dir(path), "worker-secret-*.new")
	if err != nil {
		return nil, err
	}
	_, err = tmp.WriteString(hex.EncodeToString(key))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = renameRetry(tmp.Name(), path)
	}
	if err != nil {
		os.Remove(tmp.Name())
		return nil, err
	}
	return key, nil
}

// secretForWorker returns the key for `sphr worker`, nil without -secret,
// and whether to print it: only when it was just made, or when asked to.
// renew (-new-secret) makes a new one in place of the old, and implies -secret.
func secretForWorker(path string, secret, showSecret, renew bool) (key []byte, show bool, err error) {
	if renew {
		key, err := renewSecret(path)
		return key, true, err
	}
	if !secret {
		return nil, false, nil
	}
	key, made, err := workerSecret(path)
	return key, made || showSecret, err
}

func parseSecret(s string) ([]byte, error) {
	key, err := hex.DecodeString(s)
	if err != nil || len(key) != secretLen {
		return nil, errors.New("the secret should be the 32 characters the worker printed")
	}
	return key, nil
}

// newCert makes the worker's certificate. It is never checked (see dialSecure);
// TLS only needs one to exist.
func newCert() (tls.Certificate, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return tls.Certificate{}, err
	}
	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		NotBefore:    now.Add(-time.Hour),
		NotAfter:     now.AddDate(10, 0, 0),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, err
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, nil
}

// proof is what one side sends to show it knows the secret. It covers a value
// that exists only in this TLS session, so it cannot be replayed on another.
// The side is in it so that one side's proof is useless as the other's.
func proof(c *tls.Conn, key []byte, side string) ([]byte, error) {
	state := c.ConnectionState()
	ekm, err := state.ExportKeyingMaterial(secretLabel, nil, 32)
	if err != nil {
		return nil, err
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(side))
	mac.Write(ekm)
	return mac.Sum(nil), nil
}

func sendProof(c *tls.Conn, key []byte, side string) error {
	p, err := proof(c, key, side)
	if err != nil {
		return err
	}
	_, err = c.Write(p)
	return err
}

// checkProof reads the proof the other side sends as side ("host" or "worker").
func checkProof(c *tls.Conn, key []byte, side string) error {
	want, err := proof(c, key, side)
	if err != nil {
		return err
	}
	got := make([]byte, len(want))
	if _, err := io.ReadFull(c, got); err != nil {
		if side == "worker" {
			// A worker that rejects the proof just hangs up.
			return fmt.Errorf("the worker closed the link, most likely because \"secret\" in sphr.json is not the one it printed: %w", err)
		}
		return fmt.Errorf("it sent no proof of the secret: %w", err)
	}
	if !hmac.Equal(got, want) {
		if side == "worker" {
			return errors.New("the worker did not prove it knows the secret")
		}
		return errors.New("it did not know this worker's secret")
	}
	return nil
}

// secureServer returns what a worker's guard uses to take a connection: TLS,
// then the host's proof, then the worker's own, all within timeout.
func secureServer(key []byte, timeout time.Duration) (func(net.Conn) (net.Conn, error), error) {
	cert, err := newCert()
	if err != nil {
		return nil, err
	}
	cfg := &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS13}
	return func(c net.Conn) (net.Conn, error) {
		t := tls.Server(c, cfg)
		t.SetDeadline(time.Now().Add(timeout))
		if err := t.Handshake(); err != nil {
			return nil, err
		}
		if err := checkProof(t, key, "host"); err != nil {
			return nil, err
		}
		if err := sendProof(t, key, "worker"); err != nil {
			return nil, err
		}
		t.SetDeadline(time.Time{})
		return t, nil
	}, nil
}

// dialSecure connects to a worker started with -secret.
func dialSecure(addr string, key []byte) (net.Conn, error) {
	c, err := net.DialTimeout("tcp", addr, 10*time.Second)
	if err != nil {
		return nil, err
	}
	// The worker makes a new certificate at each start, so there is nothing to
	// check it against. Each side instead proves it knows the secret over this
	// very TLS session (the exporter value), which a machine in the middle cannot do.
	t := tls.Client(c, &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS13})
	t.SetDeadline(time.Now().Add(10 * time.Second))
	if err := t.Handshake(); err != nil {
		c.Close()
		// A wrong secret fails later, in checkProof. Here the worker either does
		// not speak TLS or closed the connection at once for being too busy.
		return nil, fmt.Errorf("the encrypted handshake failed; is the worker started with -secret? If it is, it may be busy with other connection attempts: try again in a few seconds. %w", err)
	}
	if err := sendProof(t, key, "host"); err != nil {
		c.Close()
		return nil, err
	}
	if err := checkProof(t, key, "worker"); err != nil {
		c.Close()
		return nil, err
	}
	t.SetDeadline(time.Time{})
	return t, nil
}

// serveTunnel passes each local connection to the worker over the encrypted
// link. llama.cpp connects to the local end as if it were the worker.
func serveTunnel(ln net.Listener, to string, key []byte) {
	for {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		go func() {
			w, err := dialSecure(to, key)
			if err != nil {
				fmt.Fprintf(os.Stderr, "worker at %s: %v\n", to, err)
				c.Close()
				return
			}
			pipe(c, w)
		}()
	}
}

func cmdTunnel(listen, to, secret string) error {
	key, err := parseSecret(secret)
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp", listen)
	if err != nil {
		return err
	}
	serveTunnel(ln, to, key)
	return nil
}
