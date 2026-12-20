package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// TestMain lets the test program stand in for a llama.cpp program that never
// answers: run with SPHR_TEST_HANG set, it only waits until it is ended.
// With SPHR_TEST_SERVER set it is fakeServer.
func TestMain(m *testing.M) {
	if says := os.Getenv("SPHR_TEST_SERVER"); says != "" {
		os.Exit(fakeServer(says, os.Args[1:]))
	}
	if os.Getenv("SPHR_TEST_HANG") != "" {
		time.Sleep(time.Hour)
		os.Exit(1)
	}
	os.Exit(m.Run())
}

func TestRun(t *testing.T) {
	for _, c := range []struct {
		args        []string
		code        int
		stdout, err string // text each must contain
	}{
		{[]string{"help"}, 0, "sphr setup", ""},
		{[]string{"--help"}, 0, "Each command shows its options with -h.", ""},
		{[]string{"status", "-h"}, 0, "Usage of sphr status", ""},
		{[]string{"worker", "-h"}, 0, "none is forced. A program that does not close is reported and left running", ""},
		{[]string{"help"}, 0, "a program that does not close is reported and left running", ""},
		{nil, 2, "", "sphr setup"},
		{[]string{"nope"}, 2, "", `unknown command "nope"`},
		{[]string{"bench", "-x"}, 2, "", "flag provided but not defined: -x"},
		// Refused before the settings are read, so nothing starts.
		{[]string{"start", "my.json"}, 1, "", "to use that settings file, run sphr start -config my.json"},
		{[]string{"status", "extra"}, 1, "", `unexpected argument "extra"`},
		{[]string{"--version"}, 0, "(llama.cpp " + llamaBuild + ")", ""},
	} {
		var stdout, stderr bytes.Buffer
		code := run(c.args, &stdout, &stderr)
		if code != c.code || !strings.Contains(stdout.String(), c.stdout) || !strings.Contains(stderr.String(), c.err) || c.code != 0 && stdout.Len() > 0 {
			t.Errorf("run(%q) = %d\nstdout: %q\nstderr: %q\nwant %d, stdout with %q, stderr with %q",
				c.args, code, stdout.String(), stderr.String(), c.code, c.stdout, c.err)
		}
	}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"version"}, &stdout, &stderr); code != 0 || !strings.HasPrefix(stdout.String(), "sphr ") {
		t.Errorf("version = %d, %q; want 0 and a line starting \"sphr \"", code, stdout.String())
	}
}

// With no cache folder, a Mac or Linux refuses instead of using the temp
// folder; Windows keeps the temp folder, which is the account's own there.
func TestStateDirMissing(t *testing.T) {
	none := errors.New("$HOME is not defined")
	for _, c := range []struct {
		goos    string
		err     error
		want    string // "" for no refusal
		notWant string
	}{
		{"darwin", nil, "", ""},
		{"linux", nil, "", ""},
		{"windows", none, "", ""},
		{"darwin", none, "Set HOME to a folder", "XDG_CACHE_HOME"},
		{"linux", none, "Set HOME, or XDG_CACHE_HOME, to a folder", ""},
	} {
		err := stateDirMissing(c.goos, c.err)
		if c.want == "" {
			if err != nil {
				t.Errorf("stateDirMissing(%s, %v) = %v; want nil", c.goos, c.err, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), "secret, API key and llama.cpp") ||
			!strings.Contains(err.Error(), "found no home folder for this account") || c.notWant != "" && strings.Contains(err.Error(), c.notWant) {
			t.Errorf("stateDirMissing(%s, %v) = %v; want a refusal with %q", c.goos, c.err, err, c.want)
		}
	}
}

// The whole command line, where it applies: every command that needs the
// folder stops before it runs, and version and help still answer.
func TestRunWithoutHome(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows keeps the temp folder")
	}
	t.Setenv("HOME", "")
	t.Setenv("XDG_CACHE_HOME", "")
	// Commands that change nothing even when the check is missing.
	for _, args := range [][]string{{"status"}, {"worker", "-secret", "-llama", t.TempDir()}} {
		var stdout, stderr bytes.Buffer
		if code := run(args, &stdout, &stderr); code != 1 || !strings.Contains(stderr.String(), "found no home folder for this account") || stdout.Len() > 0 {
			t.Errorf("run(%q) with no home = %d\nstdout: %q\nstderr: %q\nwant 1 and the refusal", args, code, stdout.String(), stderr.String())
		}
	}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"version"}, &stdout, &stderr); code != 0 || !strings.HasPrefix(stdout.String(), "sphr ") || !strings.Contains(stdout.String(), "spareheadroom's folder could not be found") {
		t.Errorf("version with no home = %d, %q; want 0, the version and a word on the folder", code, stdout.String())
	}
	stdout.Reset()
	if code := run([]string{"help"}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "sphr setup") {
		t.Errorf("help with no home = %d, %q; want 0 and the usage", code, stdout.String())
	}
}

// -show-secret alone is refused with the command to type; with -secret or
// -new-secret it is not, and those starts go on to look for llama.cpp,
// which this empty folder does not hold.
func TestWorkerShowSecretNeedsSecret(t *testing.T) {
	useStateDir(t)
	llama := t.TempDir()
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"-show-secret", "-listen", "0.0.0.0:50052"}, "-show-secret needs -secret"},
		{[]string{"-secret", "-show-secret", "-listen", "0.0.0.0:50052"}, "llama.cpp was not found"},
		{[]string{"-new-secret", "-show-secret", "-listen", "0.0.0.0:50052"}, "llama.cpp was not found"},
		{[]string{"-new-secret", "-listen", "0.0.0.0:50052"}, "llama.cpp was not found"},
	} {
		var stdout, stderr bytes.Buffer
		args := append([]string{"worker", "-llama", llama}, c.args...)
		if code := run(args, &stdout, &stderr); code != 1 || !strings.Contains(stderr.String(), c.want) {
			t.Errorf("run(%q) = %d, %q; want 1 and %q", args, code, stderr.String(), c.want)
		}
	}
	var stdout, stderr bytes.Buffer
	run([]string{"worker", "-show-secret", "-listen", "0.0.0.0:50052", "-llama", llama}, &stdout, &stderr)
	if want := "\n  sphr " + quoteArgs([]string{"worker", "-listen=0.0.0.0:50052", "-llama=" + llama, "-secret", "-show-secret"}) + "\n"; !strings.HasSuffix(stderr.String(), want) {
		t.Errorf("refusal = %q; want it to end with %q", stderr.String(), want)
	}
}

// The project's old name must not come back into what people see or type.
func TestNoOldName(t *testing.T) {
	var help bytes.Buffer
	if code := run([]string{"init", "-h"}, &help, &help); code != 0 || !strings.Contains(help.String(), `"sphr.json"`) {
		t.Errorf("init -h = %d, %q; want 0 and the default sphr.json", code, help.String())
	}
	if got := filepath.Base(stateDir()); got != "spareheadroom" {
		t.Errorf("state folder = %q; want spareheadroom", got)
	}
	env, _ := tunnelArgs(Worker{Secret: "x"}, "127.0.0.1:1")
	if len(env) != 1 || !strings.HasPrefix(env[0], "SPHR_SECRET=") {
		t.Errorf("tunnel environment = %q; want SPHR_SECRET", env)
	}
	for what, text := range map[string]string{
		"usage text":          usage,
		"init's default file": help.String(),
		"state folder":        filepath.Base(stateDir()),
		"secret's variable":   strings.Join(env, " "),
	} {
		if strings.Contains(strings.ToLower(text), "llmpool") {
			t.Errorf("%s holds the old name: %q", what, text)
		}
	}
}
