package main

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// llama-server answers anyone who can reach it. When other machines can,
// start gives it an API key in a file in the state folder, so the key is
// never on a command line, which other users can read, nor in start's output,
// which ends up in logs.

const keyLen = 32 // bytes; 64 hex characters

func keyPath() string { return filepath.Join(stateDir(), "api-key") }

// reachable reports whether machines other than this one can connect to
// listen. An empty host or 0.0.0.0 means every address of this machine.
func reachable(listen string) bool {
	host, _, _ := net.SplitHostPort(listen)
	if strings.EqualFold(host, "localhost") {
		return false
	}
	ip := net.ParseIP(host)
	return ip == nil || !ip.IsLoopback()
}

// ownKey reports whether server_args already give llama-server a key.
func ownKey(args []string) bool {
	return slices.ContainsFunc(args, func(a string) bool {
		name, _, _ := strings.Cut(a, "=")
		return name == "--api-key" || name == "--api-key-file"
	})
}

// needsKey reports whether start gives llama-server spareheadroom's key file:
// "api_key" true or false decides; absent, a reachable "listen" does. With
// the relay, "listen" is the relay's address, and llama-server behind it
// still checks the key the relay passes on.
func (c *Config) needsKey() bool {
	if ownKey(c.ServerArgs) {
		return false
	}
	if c.APIKey != nil {
		return *c.APIKey
	}
	return reachable(c.Listen)
}

// keyLines is what start says about the key. It says nothing when the pool
// gets no key and only this machine can connect, or when server_args set a
// key: then nothing changed.
func keyLines(cfg *Config) []string {
	switch {
	case ownKey(cfg.ServerArgs):
		return nil
	case !cfg.needsKey() && reachable(cfg.Listen):
		return []string{fmt.Sprintf("No API key (\"api_key\" is false): every machine that can reach %s can use this pool.", cfg.Listen)}
	case !cfg.needsKey():
		return nil
	}
	why := fmt.Sprintf("The pool listens on %s, which other machines can reach, so it asks for an API key.", cfg.Listen)
	if !reachable(cfg.Listen) {
		why = "\"api_key\" is true, so the pool asks for an API key."
	}
	return []string{why, fmt.Sprintf("The key is in %s; `sphr status -show-key` prints it.", keyPath())}
}

// makeKey makes the key file the first time and keeps it after that, so
// clients set up once keep working from one start to the next.
func makeKey(path string) error {
	_, err := readKey(path)
	if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	key := make([]byte, keyLen)
	if _, err := rand.Read(key); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return createFile(path, []byte(hex.EncodeToString(key)+"\n"))
}

func readKey(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	key := strings.TrimSpace(string(data))
	if b, err := hex.DecodeString(key); err != nil || len(b) != keyLen {
		return "", fmt.Errorf("%s does not hold an API key made by spareheadroom. Delete it and `sphr start` makes a new one; every client then needs the new key", path)
	}
	return key, nil
}

// apiKey is the key bench sends to the pool and status -show-key prints, or
// "" when spareheadroom gave the pool none.
func (s *State) apiKey() (string, error) {
	if s.KeyFile == "" {
		return "", nil
	}
	key, err := readKey(s.KeyFile)
	if errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("the pool asks for the API key in %s, and that file is gone. Run `sphr stop` and `sphr start` to make a new one; every client then needs the new key", s.KeyFile)
	}
	return key, err
}

// authorize adds the key, if there is one, to a request to the pool.
func authorize(req *http.Request, key string) {
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
}
