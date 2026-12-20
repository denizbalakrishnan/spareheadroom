package main

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Every machine in a pool must run the same llama.cpp build: a host and a
// worker on different RPC protocol versions refuse each other.
// b12774 is the build llama.cpp released as v1.1.0.
const llamaBuild = "b12774"

const llamaDownloads = "https://github.com/ggml-org/llama.cpp/releases/download/" + llamaBuild

type asset struct{ name, sha256 string }

// llamaAssets lists the release files that make up one install, by
// "os/arch/backend". Checksums are the ones llama.cpp published for b12774.
var llamaAssets = map[string][]asset{
	"windows/amd64/cuda": {
		{"llama-b12774-bin-win-cuda-12.4-x64.zip", "7c2f8e99f7ffe244e5cba92e6c2b65f1d04fbabe8d4eb304d3fa200778ccf8f3"},
		{"cudart-llama-bin-win-cuda-12.4-x64.zip", "8c79a9b226de4b3cacfd1f83d24f962d0773be79f1e7b75c6af4ded7e32ae1d6"},
	},
	"windows/amd64/vulkan": {{"llama-b12774-bin-win-vulkan-x64.zip", "d29a16265d26ef7598209caaf1a544cbfa6abe2858c24b0ce4ae6bff87a76f22"}},
	"windows/amd64/cpu":    {{"llama-b12774-bin-win-cpu-x64.zip", "44b70b20f3374eec3d16a002beceefef33cc3565678caeb3eea5f6cacba61836"}},
	"darwin/arm64/metal":   {{"llama-b12774-bin-macos-arm64.tar.gz", "70311c4751ed3221e63f47769327dd088d7400f76dcfb81c66ec843db165814d"}},
	"linux/amd64/cuda": {
		{"llama-b12774-bin-ubuntu-cuda-12.8-x64.tar.gz", "0b21de91989e04e7cca05a320b1c075046ce427b59256ba51038df61e52bd5fe"},
		{"cudart-llama-b12774-bin-ubuntu-cuda-12.8-x64.tar.gz", "b8fd3ce0bf1a3f437bcd2b2df81e635828d58f3c9f0606faddbe813d56589590"},
	},
	"linux/amd64/vulkan": {{"llama-b12774-bin-ubuntu-vulkan-x64.tar.gz", "75b7044df1232bd5bc78ffc753f14a5a44d9f3b5c67228b6103705c57084d02d"}},
	"linux/amd64/cpu":    {{"llama-b12774-bin-ubuntu-x64.tar.gz", "ab5837cca2317cfb7ecb5f85b550934e7355cd9df74cdde6e106581457034dbb"}},
}

func defaultLlamaDir() string { return filepath.Join(stateDir(), "llama") }

// buildFile records, in the llama.cpp folder, which build setup put there:
// a worker on another build offers the host no devices, with no reason given.
const buildFile = "sphr-build.txt"

// installedBuild returns the build and backend setup recorded in dir, such as "b12774 cuda".
func installedBuild(dir string) (string, bool) {
	data, err := os.ReadFile(filepath.Join(dir, buildFile))
	label := strings.TrimSpace(string(data))
	return label, err == nil && label != ""
}

// recordedBuild is the build alone, such as "b12774", that setup recorded in
// dir, or "" when none or something unexpected is recorded.
func recordedBuild(dir string) string {
	label, _ := installedBuild(dir)
	build, _, _ := strings.Cut(label, " ")
	if !validBuild(build) {
		return ""
	}
	return build
}

// llamaStatus is the `version` line about the llama.cpp in dir.
func llamaStatus(dir string) string {
	if checkLlama(dir, "llama-server", "") != nil {
		return fmt.Sprintf("llama.cpp in %s: not installed; run `sphr setup`", dir)
	}
	if label, ok := installedBuild(dir); ok {
		return fmt.Sprintf("llama.cpp in %s: %s", dir, label)
	}
	return fmt.Sprintf("llama.cpp in %s: build not recorded; `sphr setup -force` reinstalls %s and records it", dir, llamaBuild)
}

func exeName(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

// checkLlama reports what to do when dir does not hold the given llama.cpp program.
func checkLlama(dir, program, otherwise string) error {
	if _, err := os.Stat(filepath.Join(dir, exeName(program))); err != nil {
		return fmt.Errorf("llama.cpp was not found in %s. Run `sphr setup`, or %s", dir, otherwise)
	}
	return nil
}

func defaultBackend() string {
	if runtime.GOOS == "darwin" {
		return "metal"
	}
	if _, err := exec.LookPath("nvidia-smi"); err == nil {
		return "cuda"
	}
	return "cpu"
}

func cmdSetup(dir, backend string, force bool) error {
	if force {
		if err := refuseIfRunning(); err != nil {
			return err
		}
	}
	chosen := backend != ""
	if !chosen {
		backend = defaultBackend()
	}
	platform := runtime.GOOS + "/" + runtime.GOARCH + "/"
	assets, ok := llamaAssets[platform+backend]
	if !ok {
		var have []string
		for key := range llamaAssets {
			if b, found := strings.CutPrefix(key, platform); found {
				have = append(have, b)
			}
		}
		sort.Strings(have)
		if len(have) == 0 {
			return fmt.Errorf("setup has no llama.cpp download for %s %s. Unpack release %s from https://github.com/ggml-org/llama.cpp/releases yourself and set \"llama_dir\"",
				runtime.GOOS, runtime.GOARCH, llamaBuild)
		}
		return fmt.Errorf("no %q backend for this machine; choose one of: %s", backend, strings.Join(have, ", "))
	}
	installed, err := installLlama(llamaDownloads, assets, dir, llamaBuild+" "+backend, force)
	if err != nil {
		return err
	}
	if !installed {
		label, recorded := installedBuild(dir)
		switch {
		case !recorded:
			fmt.Printf("%s already holds llama.cpp (its build was not recorded). `sphr setup -force` reinstalls %s and records it.\n", dir, llamaBuild)
		case strings.HasPrefix(label, llamaBuild+" "):
			fmt.Printf("%s already holds llama.cpp. Run `sphr setup -force` to replace it.\n", dir)
		default:
			fmt.Printf("%s holds llama.cpp %s, but this spareheadroom uses %s. Run `sphr setup -force` to replace it.\n", dir, label, llamaBuild)
		}
		return nil
	}
	fmt.Printf("llama.cpp %s (%s) is ready in %s\n", llamaBuild, backend, dir)
	if !chosen && backend == "cpu" {
		fmt.Println("No NVIDIA card was found, so this is the processor-only build. For an AMD or Intel graphics card, try `sphr setup -backend vulkan -force`.")
	}
	return nil
}

// installLlama downloads and unpacks assets into dir and records label there.
// It reports false when dir already holds llama.cpp and force is off.
func installLlama(baseURL string, assets []asset, dir, label string, force bool) (bool, error) {
	if _, err := os.Stat(filepath.Join(dir, exeName("llama-server"))); err == nil {
		if !force {
			return false, nil
		}
	} else if entries, _ := os.ReadDir(dir); len(entries) > 0 {
		return false, fmt.Errorf("%s is not empty and is not a llama.cpp folder; choose another with -dir", dir)
	}

	// Unpack beside dir and swap at the end, so a failed download leaves any
	// working install untouched.
	stage := dir + ".part"
	if err := os.RemoveAll(stage); err != nil {
		return false, err
	}
	if err := os.MkdirAll(stage, 0o755); err != nil {
		return false, err
	}
	defer os.RemoveAll(stage)

	for _, a := range assets {
		archive := filepath.Join(stage, a.name)
		if err := download(context.Background(), os.Stdout, baseURL+"/"+a.name, archive, a.sha256, -1, mib); err != nil {
			return false, err
		}
		if err := extract(archive, stage); err != nil {
			return false, fmt.Errorf("%s: %w", a.name, err)
		}
		os.Remove(archive)
	}
	if _, err := os.Stat(filepath.Join(stage, exeName("llama-server"))); err != nil {
		return false, errors.New("the download did not contain llama-server")
	}
	if err := os.WriteFile(filepath.Join(stage, buildFile), []byte(label+"\n"), 0o644); err != nil {
		return false, err
	}
	// The old install is moved aside, not deleted first: on Windows the move
	// fails while llama.cpp is running, and then nothing has been lost.
	old := dir + ".old"
	os.RemoveAll(old)
	if err := os.Rename(dir, old); err != nil && !errors.Is(err, os.ErrNotExist) {
		return false, fmt.Errorf("%s is in use. Stop the pool and any worker on this machine, then run setup again (%w)", dir, err)
	}
	if err := os.Rename(stage, dir); err != nil {
		os.Rename(old, dir)
		return false, err
	}
	os.RemoveAll(old)
	return true, nil
}

var (
	// retryWait is the pause after a lost connection, and busyWait the pause
	// after a 429 that names none. Tests shorten them.
	retryWait = 5 * time.Second
	busyWait  = time.Minute
)

// The units of the MB that download prints. sphr setup counts in units of
// 2^20, the unit of the sizes quoted for it (16 MB, 714 MB); sphr model counts
// in units of 10^6, as its GB are.
const (
	mib       int64 = 1 << 20
	decimalMB int64 = 1_000_000
)

// inMB gives n bytes in whole MB of mb bytes, rounded down. An unknown size,
// -1, stays -1, as it always printed.
func inMB(n, mb int64) int64 {
	if n < 0 {
		return -1
	}
	return n / mb
}

// download fetches url into path, through path+".part", and checks it against
// wantSHA. A .part left by an earlier try is continued with an HTTP range
// request, so a cut connection or Ctrl+C loses nothing; size, when known (-1
// when not), tells a finished .part from one to continue. A file that does not
// match is deleted: keeping a damaged copy of many GB on a small disk helps no one.
// mb is the number of bytes in the MB of the sizes it prints.
func download(ctx context.Context, out io.Writer, url, path, wantSHA string, size, mb int64) error {
	name := filepath.Base(path)
	part := path + ".part"
	f, err := os.OpenFile(part, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	sum := sha256.New()
	have, err := io.Copy(sum, f)
	if err != nil {
		return err
	}
	restart := func() error {
		have = 0
		sum.Reset()
		if err := f.Truncate(0); err != nil {
			return err
		}
		_, err := f.Seek(0, io.SeekStart)
		return err
	}
	if size >= 0 && have > size {
		if err := restart(); err != nil {
			return err
		}
	}
	kept := func(err error) error {
		if have == 0 {
			f.Close()
			os.Remove(part)
			return err
		}
		return fmt.Errorf("%w. The %d MB downloaded so far are kept in %s, and the same command continues from there", err, inMB(have, mb), part)
	}

	for tries := 0; size < 0 || have < size; {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return err
		}
		if have > 0 {
			req.Header.Set("Range", fmt.Sprintf("bytes=%d-", have))
		}
		before := have
		resp, err := http.DefaultClient.Do(req)
		wait := retryWait
		if err == nil {
			switch resp.StatusCode {
			case http.StatusOK, http.StatusPartialContent:
				err = receive(out, resp, f, sum, &have, mb, restart)
			case http.StatusTooManyRequests:
				wait = retryAfter(resp.Header.Get("Retry-After"))
				err = fmt.Errorf("%s: %s", url, resp.Status)
				fmt.Fprintf(out, "The server answered %s and asks for a pause; waiting %s before asking again.\n", resp.Status, wait)
			case http.StatusRequestedRangeNotSatisfiable:
				// The .part cannot be the start of this file.
				if err = restart(); err == nil {
					err = fmt.Errorf("%s: %s", url, resp.Status)
				}
			default:
				resp.Body.Close()
				return kept(fmt.Errorf("%s: %s", url, resp.Status))
			}
			resp.Body.Close()
		}
		if err == nil {
			break
		}
		if ctx.Err() != nil {
			return kept(errors.New("interrupted"))
		}
		if have > before {
			tries = 0
		}
		if tries++; tries == 10 {
			return kept(fmt.Errorf("%s: %w; tried 10 times", name, err))
		}
		select {
		case <-ctx.Done():
			return kept(errors.New("interrupted"))
		case <-time.After(wait):
		}
	}
	if got := hex.EncodeToString(sum.Sum(nil)); got != wantSHA {
		f.Close()
		os.Remove(part)
		return fmt.Errorf("%s does not match its published checksum, so it was deleted; the download was damaged or the file was altered", name)
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(part, path)
}

// receive writes one response's body to f after the have bytes already there.
// A server that sends the whole file instead starts the file over.
func receive(out io.Writer, resp *http.Response, f *os.File, sum hash.Hash, have *int64, mb int64, restart func() error) error {
	name := strings.TrimSuffix(filepath.Base(f.Name()), ".part")
	if *have > 0 && resp.StatusCode == http.StatusOK {
		fmt.Fprintf(out, "The server cannot continue %s part-way, so it is downloaded again from the start.\n", name)
		if err := restart(); err != nil {
			return err
		}
	}
	if resp.StatusCode == http.StatusPartialContent {
		var from int64 = -1
		fmt.Sscanf(resp.Header.Get("Content-Range"), "bytes %d-", &from)
		if from != *have {
			if err := restart(); err != nil {
				return err
			}
			return fmt.Errorf("%s: the server sent another part than the one asked for", name)
		}
	}
	total := int64(-1)
	if resp.ContentLength >= 0 {
		total = *have + resp.ContentLength
	}
	if *have > 0 {
		fmt.Fprintf(out, "Continuing %s from %d MB of %d MB\n", name, inMB(*have, mb), inMB(total, mb))
	} else {
		fmt.Fprintf(out, "Downloading %s (%d MB)\n", name, inMB(total, mb))
	}
	p := &progress{out: out, total: total, done: *have}
	if total > 0 {
		p.shown = *have * 10 / total
	}
	n, err := io.Copy(io.MultiWriter(f, sum, p), resp.Body)
	*have += n
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

// retryAfter reads a Retry-After header, in seconds or as a date.
func retryAfter(v string) time.Duration {
	if s, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && s >= 0 {
		return time.Duration(s) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil {
		return max(time.Until(t).Round(time.Second), 0)
	}
	return busyWait
}

// progress prints a line at each tenth of a download.
type progress struct {
	out                io.Writer
	total, done, shown int64
}

func (p *progress) Write(b []byte) (int, error) {
	p.done += int64(len(b))
	if p.total > 0 {
		if tenth := p.done * 10 / p.total; tenth > p.shown {
			p.shown = tenth
			fmt.Fprintf(p.out, "  %d%%\n", tenth*10)
		}
	}
	return len(b), nil
}

func extract(archive, dest string) error {
	if strings.HasSuffix(archive, ".zip") {
		return unzip(archive, dest)
	}
	return untar(archive, dest)
}

// target maps an archive entry to a path under dest. llama.cpp's macOS and
// Linux archives wrap everything in one "llama-<build>/" folder, which is
// dropped. An empty result means "skip this entry".
func target(dest, name string) (string, error) {
	name = strings.TrimPrefix(filepath.ToSlash(name), "llama-"+llamaBuild+"/")
	name = strings.TrimSuffix(name, "/")
	if name == "" {
		return "", nil
	}
	if !filepath.IsLocal(name) {
		return "", fmt.Errorf("unsafe path %q", name)
	}
	return filepath.Join(dest, name), nil
}

func writeFile(path string, r io.Reader, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, r); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func unzip(archive, dest string) error {
	z, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer z.Close()
	for _, e := range z.File {
		path, err := target(dest, e.Name)
		if err != nil {
			return err
		}
		if path == "" || e.FileInfo().IsDir() {
			continue
		}
		r, err := e.Open()
		if err != nil {
			return err
		}
		err = writeFile(path, r, 0o755)
		r.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func untar(archive, dest string) error {
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	for t := tar.NewReader(gz); ; {
		h, err := t.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		path, err := target(dest, h.Name)
		if err != nil {
			return err
		}
		if path == "" {
			continue
		}
		switch h.Typeflag {
		case tar.TypeReg:
			err = writeFile(path, t, h.FileInfo().Mode().Perm())
		case tar.TypeSymlink:
			// The libraries are versioned links such as libllama.dylib -> libllama.1.dylib.
			// "." and ".." pass the Base test, and a later entry through
			// such a link would land outside dest.
			if filepath.Base(h.Linkname) != h.Linkname || h.Linkname == "." || h.Linkname == ".." {
				return fmt.Errorf("unsafe link %q -> %q", h.Name, h.Linkname)
			}
			if err = os.MkdirAll(filepath.Dir(path), 0o755); err == nil {
				err = os.Symlink(h.Linkname, path)
			}
		}
		if err != nil {
			return err
		}
	}
}
