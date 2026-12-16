package main

import (
	"bytes"
	"os"
	"strings"
	"testing"
	"time"
)

// TestMain lets the test program stand in for a llama.cpp program that never
// answers: run with LLMPOOL_TEST_HANG set, it only waits until it is ended.
// With LLMPOOL_TEST_SERVER set it is fakeServer.
func TestMain(m *testing.M) {
	if says := os.Getenv("LLMPOOL_TEST_SERVER"); says != "" {
		os.Exit(fakeServer(says, os.Args[1:]))
	}
	if os.Getenv("LLMPOOL_TEST_HANG") != "" {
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
		{[]string{"help"}, 0, "llmpool setup", ""},
		{[]string{"--help"}, 0, "Each command shows its options with -h.", ""},
		{[]string{"status", "-h"}, 0, "Usage of llmpool status", ""},
		{[]string{"worker", "-h"}, 0, "none is forced. A program that does not close is reported and left running", ""},
		{[]string{"help"}, 0, "a program that does not close is reported and left running", ""},
		{nil, 2, "", "llmpool setup"},
		{[]string{"nope"}, 2, "", `unknown command "nope"`},
		{[]string{"bench", "-x"}, 2, "", "flag provided but not defined: -x"},
		// Refused before the settings are read, so nothing starts.
		{[]string{"start", "my.json"}, 1, "", "to use that settings file, run llmpool start -config my.json"},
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
	if code := run([]string{"version"}, &stdout, &stderr); code != 0 || !strings.HasPrefix(stdout.String(), "llmpool ") {
		t.Errorf("version = %d, %q; want 0 and a line starting \"llmpool \"", code, stdout.String())
	}
}
