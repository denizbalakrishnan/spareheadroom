package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// quickRetries shortens the pauses between tries for one test.
func quickRetries(t *testing.T) {
	t.Helper()
	oldRetry, oldBusy := retryWait, busyWait
	retryWait, busyWait = 10*time.Millisecond, 10*time.Millisecond
	t.Cleanup(func() { retryWait, busyWait = oldRetry, oldBusy })
}

// testFile is made-up content standing in for a model file.
func testFile(n int) ([]byte, string) {
	data := make([]byte, n)
	for i := range data {
		data[i] = byte(i*7 + i/251)
	}
	sum := sha256.Sum256(data)
	return data, hex.EncodeToString(sum[:])
}

// ranges records the Range header of each request a test server gets.
type ranges struct {
	mu   sync.Mutex
	seen []string
}

func (r *ranges) add(v string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.seen = append(r.seen, v)
	return len(r.seen)
}

func (r *ranges) list() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.seen...)
}

func serveContent(w http.ResponseWriter, r *http.Request, data []byte) {
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(data))
}

func TestCatalogue(t *testing.T) {
	hex64 := regexp.MustCompile(`^[0-9a-f]{64}$`)
	hex40 := regexp.MustCompile(`^[0-9a-f]{40}$`)
	name := regexp.MustCompile(`^[a-z0-9][a-z0-9.-]*$`)
	seen := map[string]bool{}
	for _, m := range catalogue {
		switch {
		case !name.MatchString(m.Name) || seen[m.Name]:
			t.Errorf("%q: names must be unique, lower case, without spaces", m.Name)
		case !hex64.MatchString(m.SHA256):
			t.Errorf("%s: SHA-256 %q", m.Name, m.SHA256)
		case !hex40.MatchString(m.Revision):
			t.Errorf("%s: the address must name a commit, not %q", m.Name, m.Revision)
		case m.Size < 1e8 || !strings.HasSuffix(m.File, ".gguf") || strings.Count(m.Repo, "/") != 1:
			t.Errorf("%s: file %q of %d bytes in %q", m.Name, m.File, m.Size, m.Repo)
		case m.Licence == "" || !strings.HasPrefix(m.LicenceURL, "https://") || m.About == "":
			t.Errorf("%s: licence %q at %q, about %q", m.Name, m.Licence, m.LicenceURL, m.About)
		case m.Run != "" && !strings.Contains(m.Run, "BASELINES.md, 2026-"):
			t.Errorf("%s: a file run on the test machines must cite BASELINES.md and a date: %q", m.Name, m.Run)
		}
		seen[m.Name] = true
	}
	if n := len(catalogue); n < 5 || n > 8 {
		t.Errorf("%d entries; the plan is 5 to 8", n)
	}
}

func TestListModels(t *testing.T) {
	var out bytes.Buffer
	listModels(&out, -1, "")
	text := out.String()
	t.Logf("listing with no pool to ask:\n%s", text)
	for _, m := range catalogue {
		if !strings.Contains(text, m.Name) || !strings.Contains(text, "licence "+m.Licence) {
			t.Errorf("listing lacks %s or its licence", m.Name)
		}
	}
	if !strings.Contains(text, "Not run on my machines.") || !strings.Contains(text, "Which file fits") || strings.Contains(text, "By size, fits") {
		t.Errorf("with no pool, the listing gives the rule in words and compares nothing:\n%s", text)
	}

	out.Reset()
	listModels(&out, 14e9, "")
	text = out.String()
	if !strings.Contains(text, "Larger than the pool's free graphics memory by 2.1 GB") || // 16.06 GB file
		!strings.Contains(text, "By size, fits in the pool's free graphics memory.") ||
		!strings.Contains(text, "`sphr plan` gives the real split") || strings.Contains(text, "Which file fits") {
		t.Errorf("listing against 14 GB of room:\n%s", text)
	}
}

// Sizes print rounded once, half up, from the byte count. BASELINES.md calls
// the 16,845,511,648-byte file 16.85 GB; 16.9 would be that rounded again.
func TestListedSizes(t *testing.T) {
	var out bytes.Buffer
	listModels(&out, -1, "")
	for _, m := range catalogue {
		tenths := (m.Size + 5e7) / 1e8
		want := fmt.Sprintf("%-20s %s, %s, %d.%d GB,", m.Name, m.Model, m.Quant, tenths/10, tenths%10)
		if !strings.Contains(out.String(), "\n"+want) {
			t.Errorf("want the line %q in the listing", want)
		}
	}
	if !strings.Contains(out.String(), "Qwen3.6-35B-A3B, UD-Q3_K_XL, 16.8 GB,") {
		t.Error("the 16,845,511,648-byte file should print as 16.8 GB")
	}
}

func TestDeviceRoom(t *testing.T) {
	cfg := &Config{MarginMiB: map[string]int{"mac/MTL0": 2651}}
	devs := []Device{
		{Label: "CUDA0", FreeMiB: 3296},     // 1024 kept
		{Label: "mac/MTL0", FreeMiB: 12123}, // 2651 kept, as set
		{Label: "pc/CUDA0", FreeMiB: 512},   // less than the margin: counts nothing
	}
	if got, want := deviceRoom(cfg, devs), int64(3296-1024+12123-2651)<<20; got != want {
		t.Errorf("deviceRoom = %d, want %d", got, want)
	}
}

func TestRetryAfter(t *testing.T) {
	quickRetries(t)
	soon := time.Now().Add(90 * time.Second).UTC().Format(http.TimeFormat)
	for v, want := range map[string]time.Duration{
		"7": 7 * time.Second, " 0 ": 0, "": busyWait, "-3": busyWait, "soon": busyWait,
	} {
		if got := retryAfter(v); got != want {
			t.Errorf("retryAfter(%q) = %s, want %s", v, got, want)
		}
	}
	if got := retryAfter(soon); got < 80*time.Second || got > 91*time.Second {
		t.Errorf("retryAfter(%q) = %s, want about 90s", soon, got)
	}
}

// A connection cut part-way is asked for again from where it stopped.
func TestDownloadResumesAfterCut(t *testing.T) {
	quickRetries(t)
	data, sum := testFile(300_000)
	var got ranges
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got.add(r.Header.Get("Range")) == 1 {
			w.Header().Set("Content-Length", strconv.Itoa(len(data)))
			w.Write(data[:len(data)/2])
			w.(http.Flusher).Flush()
			panic(http.ErrAbortHandler) // ends the connection without finishing the body
		}
		serveContent(w, r, data)
	}))
	defer srv.Close()

	path := filepath.Join(t.TempDir(), "m.gguf")
	var out bytes.Buffer
	if err := download(context.Background(), &out, srv.URL+"/m.gguf", path, sum, int64(len(data)), decimalMB); err != nil {
		t.Fatalf("download: %v\n%s", err, out.String())
	}
	t.Logf("output:\n%s", out.String())
	if body, _ := os.ReadFile(path); !bytes.Equal(body, data) {
		t.Error("the file is not the one served")
	}
	if _, err := os.Stat(path + ".part"); err == nil {
		t.Error("the .part was left behind")
	}
	seen := got.list()
	var from int
	if len(seen) == 2 {
		fmt.Sscanf(seen[1], "bytes=%d-", &from)
	}
	if len(seen) != 2 || seen[0] != "" || from <= 0 || from > len(data)/2 {
		t.Errorf("requests' Range headers = %q; want none, then one from where the first stopped", seen)
	}
	if !strings.Contains(out.String(), "Continuing m.gguf") {
		t.Errorf("the output does not say it continued:\n%s", out.String())
	}
}

// A .part from an earlier run is continued, not downloaded again.
func TestDownloadContinuesPart(t *testing.T) {
	data, sum := testFile(200_000)
	var got ranges
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.add(r.Header.Get("Range"))
		serveContent(w, r, data)
	}))
	defer srv.Close()

	path := filepath.Join(t.TempDir(), "m.gguf")
	os.WriteFile(path+".part", data[:150_000], 0o644)
	var out bytes.Buffer
	if err := download(context.Background(), &out, srv.URL+"/m.gguf", path, sum, int64(len(data)), decimalMB); err != nil {
		t.Fatal(err)
	}
	if body, _ := os.ReadFile(path); !bytes.Equal(body, data) {
		t.Error("the file is not the one served")
	}
	if seen := got.list(); len(seen) != 1 || seen[0] != "bytes=150000-" {
		t.Errorf("Range headers = %q; want only bytes=150000-", seen)
	}

	// A .part that already holds the whole file needs no request at all.
	os.Remove(path)
	os.WriteFile(path+".part", data, 0o644)
	if err := download(context.Background(), &out, srv.URL+"/m.gguf", path, sum, int64(len(data)), decimalMB); err != nil {
		t.Fatal(err)
	}
	if seen := got.list(); len(seen) != 1 {
		t.Errorf("a finished .part was fetched again: %q", seen)
	}
}

// A server that ignores the range sends the whole file, which replaces the .part.
func TestDownloadServerWithoutRanges(t *testing.T) {
	data, sum := testFile(100_000)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(data)
	}))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "m.gguf")
	os.WriteFile(path+".part", []byte("not the start of this file"), 0o644)
	var out bytes.Buffer
	if err := download(context.Background(), &out, srv.URL+"/m.gguf", path, sum, int64(len(data)), decimalMB); err != nil {
		t.Fatal(err)
	}
	if body, _ := os.ReadFile(path); !bytes.Equal(body, data) {
		t.Error("the file is not the one served")
	}
	if !strings.Contains(out.String(), "downloaded again from the start") {
		t.Errorf("output:\n%s", out.String())
	}
}

func TestDownloadWrongChecksum(t *testing.T) {
	data, _ := testFile(50_000)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { serveContent(w, r, data) }))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "m.gguf")
	err := download(context.Background(), &bytes.Buffer{}, srv.URL+"/m.gguf", path, strings.Repeat("0", 64), int64(len(data)), decimalMB)
	if err == nil || !strings.Contains(err.Error(), "does not match its published checksum, so it was deleted") {
		t.Errorf("want the checksum error, got %v", err)
	}
	for _, p := range []string{path, path + ".part"} {
		if _, err := os.Stat(p); err == nil {
			t.Errorf("%s was kept after a failed checksum", filepath.Base(p))
		}
	}
}

func TestDownloadWaitsOn429(t *testing.T) {
	quickRetries(t)
	data, sum := testFile(20_000)
	var got ranges
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got.add(r.Header.Get("Range")) == 1 {
			w.Header().Set("Retry-After", "1")
			http.Error(w, "slow down", http.StatusTooManyRequests)
			return
		}
		serveContent(w, r, data)
	}))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "m.gguf")
	var out bytes.Buffer
	start := time.Now()
	if err := download(context.Background(), &out, srv.URL+"/m.gguf", path, sum, int64(len(data)), decimalMB); err != nil {
		t.Fatal(err)
	}
	t.Logf("output:\n%s", out.String())
	if waited := time.Since(start); waited < time.Second {
		t.Errorf("asked again after %s; the server asked for 1s", waited)
	}
	if !strings.Contains(out.String(), "429 Too Many Requests and asks for a pause; waiting 1s") {
		t.Errorf("output does not say it waits:\n%s", out.String())
	}
	if n := len(got.list()); n != 2 {
		t.Errorf("%d requests; want 2", n)
	}
}

// cancelAt cancels a download once its progress reaches a given line.
type cancelAt struct {
	bytes.Buffer
	line   string
	cancel func()
}

func (c *cancelAt) Write(b []byte) (int, error) {
	if strings.Contains(string(b), c.line) {
		c.cancel()
	}
	return c.Buffer.Write(b)
}

// Ctrl+C keeps what has arrived in the .part, and the next run continues it.
func TestDownloadInterruptedThenContinued(t *testing.T) {
	data, sum := testFile(400_000)
	var got ranges
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got.add(r.Header.Get("Range")) == 1 {
			w.Header().Set("Content-Length", strconv.Itoa(len(data)))
			w.Write(data[:len(data)/2])
			w.(http.Flusher).Flush()
			select { // the rest never comes; the client gives up first
			case <-r.Context().Done():
			case <-time.After(10 * time.Second):
			}
			return
		}
		serveContent(w, r, data)
	}))
	defer srv.Close()

	path := filepath.Join(t.TempDir(), "m.gguf")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	out := &cancelAt{line: "50%", cancel: cancel}
	err := download(ctx, out, srv.URL+"/m.gguf", path, sum, int64(len(data)), decimalMB)
	t.Logf("interrupted run: %v\n%s", err, out.String())
	if err == nil || !strings.HasPrefix(err.Error(), "interrupted. The 0 MB downloaded so far are kept in ") || !strings.HasSuffix(err.Error(), "m.gguf.part, and the same command continues from there") {
		t.Fatalf("want the interrupted error naming the .part, got %v", err)
	}
	if info, err := os.Stat(path + ".part"); err != nil || info.Size() != int64(len(data)/2) {
		t.Fatalf("the .part should hold the half that arrived: %v", err)
	}

	var again bytes.Buffer
	if err := download(context.Background(), &again, srv.URL+"/m.gguf", path, sum, int64(len(data)), decimalMB); err != nil {
		t.Fatal(err)
	}
	if body, _ := os.ReadFile(path); !bytes.Equal(body, data) {
		t.Error("the file is not the one served")
	}
	if seen := got.list(); len(seen) != 2 || seen[1] != "bytes=200000-" {
		t.Errorf("Range headers = %q; want none, then bytes=200000-", seen)
	}
}

// sphr model's download line counts in the 10^6 bytes of its GB; sphr setup's
// keeps the 2^20 of its quoted sizes. 1056782912 bytes is the 1.1 GB file
// sphr model lists, which setup's unit printed as 1007 MB.
func TestInMB(t *testing.T) {
	for _, c := range []struct{ n, mb, want int64 }{
		{1056782912, decimalMB, 1056},
		{1056782912, mib, 1007},
		{16<<20 + 1, mib, 16},
		{999_999, decimalMB, 0},
		{-1, mib, -1},
		{-1, decimalMB, -1},
	} {
		if got := inMB(c.n, c.mb); got != c.want {
			t.Errorf("inMB(%d, %d) = %d; want %d", c.n, c.mb, got, c.want)
		}
	}
}

// The download line uses the unit it is given: 3,000,000 bytes are 3 MB of
// 10^6 and 2 MB of 2^20.
func TestDownloadSizeUnit(t *testing.T) {
	data, sum := testFile(3_000_000)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		serveContent(w, r, data)
	}))
	defer srv.Close()
	for _, c := range []struct {
		mb   int64
		want string
	}{
		{decimalMB, "Downloading m.gguf (3 MB)\n"},
		{mib, "Downloading m.gguf (2 MB)\n"},
	} {
		path := filepath.Join(t.TempDir(), "m.gguf")
		var out bytes.Buffer
		if err := download(context.Background(), &out, srv.URL+"/m.gguf", path, sum, int64(len(data)), c.mb); err != nil {
			t.Fatalf("download: %v\n%s", err, out.String())
		}
		if !strings.HasPrefix(out.String(), c.want) {
			t.Errorf("with %d bytes to the MB, the output starts %q; want %q", c.mb, out.String(), c.want)
		}
	}
}

func testEntry(data []byte, sum string) catalogued {
	return catalogued{
		Name: "tiny-q4", Model: "Tiny", Quant: "Q4_0",
		Repo: "maker/Tiny-GGUF", Revision: strings.Repeat("ab", 20), File: "tiny-Q4_0.gguf",
		Size: int64(len(data)), SHA256: sum,
		Licence: "Apache-2.0", LicenceURL: "https://example.invalid/LICENSE",
	}
}

func TestGetModel(t *testing.T) {
	data, sum := testFile(250_000)
	m := testEntry(data, sum)
	var got ranges
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.add(r.Header.Get("Range"))
		if r.URL.Path != "/maker/Tiny-GGUF/resolve/"+m.Revision+"/tiny-Q4_0.gguf" {
			http.NotFound(w, r)
			return
		}
		serveContent(w, r, data)
	}))
	defer srv.Close()
	plenty := func(string) (uint64, bool) { return 40e9, true }

	dir := filepath.Join(t.TempDir(), "models")
	var out bytes.Buffer
	if err := getModel(context.Background(), &out, srv.URL, m, dir, plenty); err != nil {
		t.Fatalf("getModel: %v\n%s", err, out.String())
	}
	t.Logf("output:\n%s", out.String())
	for _, want := range []string{
		"tiny-q4: Tiny, Q4_0",
		"file     tiny-Q4_0.gguf, 250000 bytes (0.0 GB)",
		"licence  Apache-2.0, https://example.invalid/LICENSE",
		"from     " + srv.URL + "/maker/Tiny-GGUF/resolve/" + m.Revision + "/tiny-Q4_0.gguf",
		"disk     40.0 GB free; this needs 1.1 GB, keeping 1 GB spare",
		"tiny-Q4_0.gguf matches its published checksum.\nNext: sphr init " + filepath.Join(dir, "tiny-Q4_0.gguf"),
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q", want)
		}
	}

	out.Reset()
	if err := getModel(context.Background(), &out, srv.URL, m, dir, plenty); err != nil || !strings.Contains(out.String(), "already there, so nothing was downloaded") {
		t.Errorf("second run: %v\n%s", err, out.String())
	}
	if n := len(got.list()); n != 1 {
		t.Errorf("%d requests for one file", n)
	}

	unknown := func(string) (uint64, bool) { return 0, false }
	other := filepath.Join(t.TempDir(), "with space")
	out.Reset()
	if err := getModel(context.Background(), &out, srv.URL, m, other, unknown); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "disk     not checked") || !strings.Contains(out.String(), `Next: sphr init "`) {
		t.Errorf("without a free-space reading, or with a space in the path:\n%s", out.String())
	}
}

// Nothing is fetched when the disk has no room for the file and the spare.
func TestGetModelRefusesFullDisk(t *testing.T) {
	data, sum := testFile(10_000)
	var got ranges
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.add(r.Header.Get("Range"))
		serveContent(w, r, data)
	}))
	defer srv.Close()
	dir := t.TempDir()
	full := func(string) (uint64, bool) { return spareDisk, true } // 10,000 bytes short
	err := getModel(context.Background(), &bytes.Buffer{}, srv.URL, testEntry(data, sum), dir, full)
	if err == nil || !strings.Contains(err.Error(), "GB free, and this download needs") {
		t.Errorf("want the free-space refusal, got %v", err)
	}
	if n := len(got.list()); n != 0 {
		t.Errorf("%d requests were made", n)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Errorf("the folder is not empty: %v", entries)
	}
}

func TestFreeSpace(t *testing.T) {
	switch runtime.GOOS {
	case "windows", "darwin", "linux":
	default:
		t.Skip("the check is skipped on this system")
	}
	if n, ok := freeSpace(t.TempDir()); !ok || n == 0 {
		t.Errorf("freeSpace = %d, %v; want some room", n, ok)
	}
	if _, ok := freeSpace(filepath.Join(t.TempDir(), "absent")); ok {
		t.Error("a folder that does not exist has no reading")
	}
}

func TestRunModel(t *testing.T) {
	noConfig := filepath.Join(t.TempDir(), "sphr.json")
	for _, c := range []struct {
		args        []string
		code        int
		stdout, err string
	}{
		{[]string{"model", "-config", noConfig}, 0, "qwen3.8-27b-q4", ""},
		{[]string{"model", "-config", noConfig, "no-such-model"}, 1, "", `no model file is called "no-such-model"`},
		{[]string{"model", "qwen3-1.7b-q4", "-dir", "x"}, 1, "", "options go before NAME"},
		{[]string{"help"}, 0, "sphr model  [-dir FOLDER] [-config sphr.json] [NAME]", ""},
	} {
		var stdout, stderr bytes.Buffer
		code := run(c.args, &stdout, &stderr)
		if code != c.code || !strings.Contains(stdout.String(), c.stdout) || !strings.Contains(stderr.String(), c.err) {
			t.Errorf("run(%q) = %d\nstdout: %q\nstderr: %q\nwant %d, stdout with %q, stderr with %q",
				c.args, code, stdout.String(), stderr.String(), c.code, c.stdout, c.err)
		}
	}
}
