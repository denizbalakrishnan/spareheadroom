package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const testBuild = llamaBuild + " cuda"

// version and setup read the folder: what is there, and whether setup recorded its build.
func TestLlamaStatus(t *testing.T) {
	dir := t.TempDir()
	if _, ok := installedBuild(dir); ok {
		t.Error("an empty folder has no recorded build")
	}
	if got := llamaStatus(dir); !strings.HasSuffix(got, "not installed; run `llmpool setup`") {
		t.Errorf("empty folder: %q", got)
	}
	os.WriteFile(filepath.Join(dir, exeName("llama-server")), nil, 0o755)
	if got := llamaStatus(dir); !strings.Contains(got, "build not recorded") {
		t.Errorf("install without a record: %q", got)
	}
	os.WriteFile(filepath.Join(dir, buildFile), []byte("b12503 cuda\r\n"), 0o644)
	if got := llamaStatus(dir); !strings.HasSuffix(got, ": b12503 cuda") {
		t.Errorf("recorded install: %q", got)
	}
}

func zipOf(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for name, body := range files {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(body))
	}
	z.Close()
	return b.Bytes()
}

// tarOf wraps files in the "llama-<build>/" folder llama.cpp's own archives use.
func tarOf(t *testing.T, files, links map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	w := tar.NewWriter(gz)
	top := "llama-" + llamaBuild + "/"
	w.WriteHeader(&tar.Header{Name: top, Typeflag: tar.TypeDir, Mode: 0o755})
	for name, body := range files {
		w.WriteHeader(&tar.Header{Name: top + name, Typeflag: tar.TypeReg, Mode: 0o755, Size: int64(len(body))})
		w.Write([]byte(body))
	}
	for name, to := range links {
		w.WriteHeader(&tar.Header{Name: top + name, Typeflag: tar.TypeSymlink, Linkname: to})
	}
	w.Close()
	gz.Close()
	return b.Bytes()
}

// serve hosts the archives and returns the base URL and the assets naming them.
func serve(t *testing.T, archives map[string][]byte) (string, []asset) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if body, ok := archives[strings.TrimPrefix(r.URL.Path, "/")]; ok {
			w.Write(body)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	var assets []asset
	for name, body := range archives {
		sum := sha256.Sum256(body)
		assets = append(assets, asset{name, hex.EncodeToString(sum[:])})
	}
	return srv.URL, assets
}

func TestInstallFromZips(t *testing.T) {
	server := exeName("llama-server")
	url, assets := serve(t, map[string][]byte{
		"llama.zip":  zipOf(t, map[string]string{server: "server", "ggml-base.dll": "lib"}),
		"cudart.zip": zipOf(t, map[string]string{"cublas64_12.dll": "cuda"}),
	})
	dir := filepath.Join(t.TempDir(), "llama")

	if ok, err := installLlama(url, assets, dir, testBuild, false); err != nil || !ok {
		t.Fatalf("install = %v, %v; want true, nil", ok, err)
	}
	for _, name := range []string{server, "ggml-base.dll", "cublas64_12.dll"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("%s was not installed: %v", name, err)
		}
	}
	if _, err := os.Stat(dir + ".part"); err == nil {
		t.Error("the staging folder was left behind")
	}
	if label, ok := installedBuild(dir); !ok || label != testBuild {
		t.Errorf("installedBuild = %q, %v; want %q, true", label, ok, testBuild)
	}

	if ok, err := installLlama(url, assets, dir, testBuild, false); err != nil || ok {
		t.Errorf("second install = %v, %v; want false (already there), nil", ok, err)
	}
	if ok, err := installLlama(url, assets, dir, testBuild, true); err != nil || !ok {
		t.Errorf("forced install = %v, %v; want true, nil", ok, err)
	}
}

func TestInstallFromTar(t *testing.T) {
	links := map[string]string{"libllama.dylib": "libllama.1.dylib"}
	if runtime.GOOS == "windows" {
		links = nil // creating links needs extra rights on Windows, and no Windows archive has them
	}
	server := exeName("llama-server")
	url, assets := serve(t, map[string][]byte{
		"llama.tar.gz": tarOf(t, map[string]string{server: "server", "libllama.1.dylib": "lib"}, links),
	})
	dir := filepath.Join(t.TempDir(), "llama")

	if ok, err := installLlama(url, assets, dir, testBuild, false); err != nil || !ok {
		t.Fatalf("install = %v, %v; want true, nil", ok, err)
	}
	if _, err := os.Stat(filepath.Join(dir, server)); err != nil {
		t.Errorf("llama-server should sit directly in the folder: %v", err)
	}
	if label, ok := installedBuild(dir); !ok || label != testBuild {
		t.Errorf("installedBuild = %q, %v; want %q, true", label, ok, testBuild)
	}
	for name := range links {
		if body, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(body) != "lib" {
			t.Errorf("link %s = %q, %v; want it to reach the library", name, body, err)
		}
	}
}

// A link to "." or ".." would let a later entry through it land outside the folder.
func TestUntarRefusesDotLinks(t *testing.T) {
	for _, to := range []string{"..", ".", ""} {
		archive := filepath.Join(t.TempDir(), "llama.tar.gz")
		os.WriteFile(archive, tarOf(t, nil, map[string]string{"evil": to}), 0o644)
		if err := untar(archive, t.TempDir()); err == nil || !strings.Contains(err.Error(), "unsafe link") {
			t.Errorf("link to %q: want an unsafe link error, got %v", to, err)
		}
	}
}

func TestInstallRefusals(t *testing.T) {
	server := exeName("llama-server")
	good := zipOf(t, map[string]string{server: "server"})

	t.Run("wrong checksum", func(t *testing.T) {
		url, assets := serve(t, map[string][]byte{"llama.zip": good})
		assets[0].sha256 = strings.Repeat("0", 64)
		dir := filepath.Join(t.TempDir(), "llama")
		if _, err := installLlama(url, assets, dir, testBuild, false); err == nil || !strings.Contains(err.Error(), "checksum") {
			t.Errorf("want a checksum error, got %v", err)
		}
		if _, err := os.Stat(dir); err == nil {
			t.Error("nothing should be installed after a checksum failure")
		}
	})

	t.Run("path outside the folder", func(t *testing.T) {
		url, assets := serve(t, map[string][]byte{"llama.zip": zipOf(t, map[string]string{server: "server", "../escape.txt": "x"})})
		parent := t.TempDir()
		if _, err := installLlama(url, assets, filepath.Join(parent, "llama"), testBuild, false); err == nil {
			t.Error("want an error for an entry that points outside the folder")
		}
		if _, err := os.Stat(filepath.Join(parent, "escape.txt")); err == nil {
			t.Error("a file was written outside the install folder")
		}
	})

	t.Run("someone else's folder", func(t *testing.T) {
		url, assets := serve(t, map[string][]byte{"llama.zip": good})
		dir := t.TempDir()
		os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("mine"), 0o644)
		if _, err := installLlama(url, assets, dir, testBuild, true); err == nil {
			t.Error("a non-empty folder without llama.cpp must not be replaced, even with force")
		}
		if _, err := os.Stat(filepath.Join(dir, "notes.txt")); err != nil {
			t.Error("the existing file was removed")
		}
	})

	t.Run("install in use", func(t *testing.T) {
		if runtime.GOOS != "windows" {
			t.Skip("only Windows refuses to move a folder while a file in it is open")
		}
		url, assets := serve(t, map[string][]byte{"llama.zip": good})
		dir := filepath.Join(t.TempDir(), "llama")
		if _, err := installLlama(url, assets, dir, testBuild, false); err != nil {
			t.Fatal(err)
		}
		f, err := os.Open(filepath.Join(dir, server))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if _, err := installLlama(url, assets, dir, testBuild, true); err == nil || !strings.Contains(err.Error(), "in use") {
			t.Errorf("want an in-use error, got %v", err)
		}
		if _, err := os.Stat(filepath.Join(dir, server)); err != nil {
			t.Error("the working install was damaged")
		}
	})

	t.Run("archive without llama-server", func(t *testing.T) {
		url, assets := serve(t, map[string][]byte{"llama.zip": zipOf(t, map[string]string{"readme.txt": "x"})})
		if _, err := installLlama(url, assets, filepath.Join(t.TempDir(), "llama"), testBuild, false); err == nil {
			t.Error("want an error when llama-server is missing")
		}
	})
}

func TestWorkerEntry(t *testing.T) {
	const secret = "00112233445566778899aabbccddeeff"
	for _, c := range []struct {
		secret string
		locked bool
		want   string
	}{
		{"", false, `{"name":"mac","addr":"192.168.1.20:50052","devices":["MTL0"]}`},
		{secret, false, `{"name":"mac","addr":"192.168.1.20:50052","devices":["MTL0"],"secret":"` + secret + `"}`},
		{"", true, `{"name":"mac","addr":"192.168.1.20:50052","devices":["MTL0"],"locked":true}`},
	} {
		if got := workerEntry("mac", "192.168.1.20:50052", []string{"MTL0"}, c.secret, c.locked, ""); got != c.want {
			t.Errorf("workerEntry = %s, want %s", got, c.want)
		}
	}
}

// The worker sends only the build tag, and nothing when the record is missing or odd.
func TestRecordedBuild(t *testing.T) {
	dir := t.TempDir()
	for _, c := range []struct {
		record, want string
	}{
		{"", ""},
		{llamaBuild + " cuda\n", llamaBuild},
		{"b100 metal", "b100"},
		{"b100", "b100"},
		{"something else", ""},
		{"b12\u001b[2K cpu", ""},
	} {
		os.Remove(filepath.Join(dir, buildFile))
		if c.record != "" {
			os.WriteFile(filepath.Join(dir, buildFile), []byte(c.record), 0o644)
		}
		if got := recordedBuild(dir); got != c.want {
			t.Errorf("recordedBuild with %q recorded = %q; want %q", c.record, got, c.want)
		}
	}
}
