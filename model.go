package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
)

// modelSite is where the catalogue's files come from. Nothing is asked of it
// for the list itself: the list is fixed in this program.
const modelSite = "https://huggingface.co"

// catalogueRead is the day every value below was read from the model site.
const catalogueRead = "2026-12-19"

// spareDisk is what a model download leaves free on the disk.
const spareDisk = 1 << 30

// catalogued is one model file `sphr model` can download. The address
// names the repository's commit, so it cannot quietly point at another file,
// and the file is checked against SHA256 all the same.
type catalogued struct {
	Name       string // typed after `sphr model`
	Model      string
	Quant      string
	Repo       string
	Revision   string
	File       string
	Size       int64 // bytes
	SHA256     string
	Licence    string
	LicenceURL string
	About      string
	Run        string // where BASELINES.md records the file as run, or ""
}

var catalogue = []catalogued{
	{
		Name: "qwen3.8-27b-q4", Model: "Qwen3.8-27B", Quant: "Q4_0",
		Repo: "unsloth/Qwen3.8-27B-GGUF", Revision: "4af51b3542f775b0a8e4b310bfb3f17e01c306c9",
		File: "Qwen3.8-27B-Q4_0.gguf", Size: 16056478688,
		SHA256:  "ede16c7b36e578ca87a8c70e011e4b4633a32c831c0ce76d0f474582384e671d",
		Licence: "Apache-2.0", LicenceURL: "https://huggingface.co/Qwen/Qwen3.8-27B/blob/main/LICENSE",
		About: "Dense, with a draft layer of its own. The README's pooled speeds are from this file.",
		Run:   "on my two test machines, pooled: BASELINES.md, 2026-11-21 to 2026-12-20",
	},
	{
		Name: "qwen3.8-27b-q3", Model: "Qwen3.8-27B", Quant: "UD-Q3_K_XL",
		Repo: "unsloth/Qwen3.8-27B-GGUF", Revision: "4af51b3542f775b0a8e4b310bfb3f17e01c306c9",
		File: "Qwen3.8-27B-UD-Q3_K_XL.gguf", Size: 13146393504,
		SHA256:  "7b20f0679da6f5c6ec7971e241630f44fe1e123e5c99bfea90c433268b355723",
		Licence: "Apache-2.0", LicenceURL: "https://huggingface.co/Qwen/Qwen3.8-27B/blob/main/LICENSE",
		About: "The same model, more compressed: faster on my pair, and its most likely next token differed from the Q4_0 file's about one time in seven.",
		Run:   "on my two test machines, pooled: BASELINES.md, 2026-11-21 to 2026-12-12",
	},
	{
		Name: "qwen3.6-35b-a3b-q3", Model: "Qwen3.6-35B-A3B", Quant: "UD-Q3_K_XL",
		Repo: "unsloth/Qwen3.6-35B-A3B-GGUF", Revision: "a483e9e6cbd595906af30beda3187c2663a1118c",
		File: "Qwen3.6-35B-A3B-UD-Q3_K_XL.gguf", Size: 16845511648,
		SHA256:  "a832b9689925f1bd335bbe985cdfb06c36bf2cf268f4f8f6eceafa3ceb515617",
		Licence: "Apache-2.0", LicenceURL: "https://huggingface.co/Qwen/Qwen3.6-35B-A3B/blob/main/LICENSE",
		About: "Mixture of experts: each token reads a small part of the model. On my pair it ran faster on the PC alone than pooled.",
		Run:   "on my PC alone and on my two test machines, pooled: BASELINES.md, 2026-11-29 and 2026-11-30",
	},
	{
		Name: "qwen3-1.7b-q4", Model: "Qwen3-1.7B", Quant: "Q4_0",
		Repo: "unsloth/Qwen3-1.7B-GGUF", Revision: "d7f544eead698dbd1f15126ef60b45a1e1933222",
		File: "Qwen3-1.7B-Q4_0.gguf", Size: 1056782912,
		SHA256:  "c876f159707a4e4f70e045106c69db15bfc935a4981706fd4f65c6e7ea1e81c5",
		Licence: "Apache-2.0", LicenceURL: "https://huggingface.co/Qwen/Qwen3-1.7B/blob/main/LICENSE",
		About: "A small model for checking that llama.cpp and spareheadroom work. Too small to need a pool.",
		Run:   "on my PC alone, never pooled across two machines: BASELINES.md, 2026-11-29 to 2026-12-16",
	},
	{
		Name: "gemma-4-12b-q4", Model: "Gemma 4 12B it, QAT", Quant: "Q4_0",
		Repo: "google/gemma-4-12B-it-qat-q4_0-gguf", Revision: "29d097773436b69ff9feafd636ab4cf873786537",
		File: "gemma-4-12b-it-qat-q4_0.gguf", Size: 6975879296,
		SHA256:  "93567e57a8fe10b23569b9d9ec38cd005deedf71e29477c421a4b83f418a538b",
		Licence: "Apache-2.0", LicenceURL: "https://ai.google.dev/gemma/docs/gemma_4_license",
		About: "Google's own file. By size, for one machine with 16 GB.",
	},
	{
		Name: "granite-4.2-8b-q4", Model: "Granite 4.2 8B", Quant: "Q4_K_M",
		Repo: "ibm-granite/granite-4.2-8b-GGUF", Revision: "40810e10af3567962da08f06a982d795f4238bd5",
		File: "granite-4.2-8b-Q4_K_M.gguf", Size: 5347917952,
		SHA256:  "16a9369d0805f80b7377d25d87f937a90c05dc04ad79173a52001e42c9aab311",
		Licence: "Apache-2.0", LicenceURL: "https://www.apache.org/licenses/LICENSE-2.0",
		About: "IBM's own file. By size, for one machine with 8 GB.",
	},
	{
		Name: "qwen3.8-27b-q8", Model: "Qwen3.8-27B", Quant: "Q8_0",
		Repo: "unsloth/Qwen3.8-27B-GGUF", Revision: "4af51b3542f775b0a8e4b310bfb3f17e01c306c9",
		File: "Qwen3.8-27B-Q8_0.gguf", Size: 29047086048,
		SHA256:  "a680f44a06920e5d689774823782006aa3acc8db95750323373b24139b67e348",
		Licence: "Apache-2.0", LicenceURL: "https://huggingface.co/Qwen/Qwen3.8-27B/blob/main/LICENSE",
		About: "The same 27B, less compressed than the files above. Larger than my two machines have free memory for.",
	},
}

// fitRule is said in place of a comparison when there is no pool to ask.
const fitRule = `Which file fits: spareheadroom puts as much of a model as fits into the
free graphics memory of the host and its workers, and runs the rest from
the host's RAM, more slowly. On my pair, a 4 GB graphics card and a 16 GB
Mac, the 13.1 GB file left 0 to 8 of its 66 layers on the PC's processor
and the 16.1 GB file 9 to 21 (BASELINES.md, 2026-11-20 to 2026-12-14). Run
this where your sphr.json is to compare each file with your pool's free
memory.`

func gb(bytes int64) float64 { return float64(bytes) / 1e9 }

// cmdModel lists the catalogue, or downloads the entry called name into dir.
func cmdModel(name, dir, configPath string, out io.Writer) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if name == "" {
		room, note, err := poolRoom(ctx, configPath, out)
		if err != nil {
			return err
		}
		listModels(out, room, note)
		return nil
	}
	for _, m := range catalogue {
		if m.Name == name {
			return getModel(ctx, out, modelSite, m, dir, freeSpace)
		}
	}
	return fmt.Errorf("no model file is called %q; `sphr model` lists their names", name)
}

// poolRoom is the graphics memory the pool's devices have free, less what
// spareheadroom keeps spare on each, read as `plan` reads it, with nothing loaded.
// It is -1 when there is no pool to ask, with a note saying why if the
// settings file exists.
func poolRoom(ctx context.Context, path string, out io.Writer) (int64, string, error) {
	if _, err := os.Stat(path); err != nil {
		return -1, "", nil
	}
	cfg, err := loadConfig(path)
	if err != nil {
		return -1, fmt.Sprintf("The files are not compared with the pool: %v.", err), nil
	}
	if refuseIfRunning() != nil {
		return -1, "The files are not compared with the pool: it is running, and its model holds the memory. Run `sphr stop` first to compare them.", nil
	}
	fmt.Fprintf(out, "Asking the devices in %s how much memory they have free. Nothing is loaded.\n\n", path)
	st := &State{}
	err = reachWorkers(ctx, cfg, st)
	var devs []Device
	if err == nil {
		devs, err = listDevices(ctx, cfg)
	}
	if err == nil {
		cfg.useMemory(ctx, devs, readMemory)
	}
	stopAll(st)
	if ctx.Err() != nil {
		return -1, "", errors.New("interrupted; the workers and links this started are stopped again")
	}
	if err != nil {
		return -1, fmt.Sprintf("The files are not compared with the pool: %v.", err), nil
	}
	return deviceRoom(cfg, devs), "", nil
}

func deviceRoom(cfg *Config, devs []Device) int64 {
	var mib int64
	for _, d := range devs {
		mib += int64(max(0, d.FreeMiB-cfg.margin(d.Label)))
	}
	return mib << 20
}

// listModels prints the catalogue, each entry compared with room bytes of
// free graphics memory, or with none when room is below 0.
func listModels(out io.Writer, room int64, note string) {
	fmt.Fprintf(out, "Model files that `sphr model NAME` downloads. Each is fixed in this\nspareheadroom by its address, size and SHA-256, as Hugging Face showed them\non %s.\n\n", catalogueRead)
	for _, m := range catalogue {
		fmt.Fprintf(out, "%-20s %s, %s, %.1f GB, licence %s\n", m.Name, m.Model, m.Quant, gb(m.Size), m.Licence)
		fmt.Fprintf(out, "    %s\n", m.About)
		if m.Run != "" {
			fmt.Fprintf(out, "    Run %s.\n", m.Run)
		} else {
			fmt.Fprintln(out, "    Not run on my machines.")
		}
		switch {
		case room < 0:
		case m.Size <= room:
			fmt.Fprintln(out, "    By size, fits in the pool's free graphics memory.")
		default:
			fmt.Fprintf(out, "    Larger than the pool's free graphics memory by %.1f GB; at least that much would run from this machine's RAM.\n", gb(m.Size-room))
		}
		fmt.Fprintln(out)
	}
	if room >= 0 {
		fmt.Fprintf(out, "The pool has %.1f GB of graphics memory free after what spareheadroom\nkeeps spare. This compares file sizes only: the model needs working memory\non top, and `sphr plan` gives the real split once a file is here.\n", gb(room))
	} else {
		if note != "" {
			fmt.Fprintln(out, note)
		}
		fmt.Fprintln(out, fitRule)
	}
	fmt.Fprintln(out, "\nTo download one into this folder: sphr model NAME. Into another: sphr model -dir FOLDER NAME.")
}

// getModel downloads m from site into dir, after checking that the disk has
// room for it. free reads the room on a disk; it is freeSpace, or a stand-in in tests.
func getModel(ctx context.Context, out io.Writer, site string, m catalogued, dir string, free func(string) (uint64, bool)) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	path := filepath.Join(dir, m.File)
	url := site + "/" + m.Repo + "/resolve/" + m.Revision + "/" + m.File
	where, err := filepath.Abs(dir)
	if err != nil {
		where = dir
	}
	fmt.Fprintf(out, "%s: %s, %s\n", m.Name, m.Model, m.Quant)
	fmt.Fprintf(out, "  file     %s, %d bytes (%.1f GB)\n", m.File, m.Size, gb(m.Size))
	fmt.Fprintf(out, "  licence  %s, %s\n", m.Licence, m.LicenceURL)
	fmt.Fprintf(out, "  from     %s\n", url)
	fmt.Fprintf(out, "  into     %s\n", where)

	next := path
	if dir == "." {
		next = m.File
	}
	if strings.ContainsAny(next, " \t") {
		next = `"` + next + `"`
	}
	if info, err := os.Stat(path); err == nil {
		if info.Size() != m.Size {
			return fmt.Errorf("%s already holds another file called %s; move or rename it first", where, m.File)
		}
		fmt.Fprintf(out, "%s is already there, so nothing was downloaded.\nNext: sphr init %s\n", m.File, next)
		return nil
	}

	var part int64
	if info, err := os.Stat(path + ".part"); err == nil && info.Size() <= m.Size {
		part = info.Size()
	}
	need := m.Size - part + spareDisk
	if avail, ok := free(dir); !ok {
		fmt.Fprintln(out, "  disk     not checked: spareheadroom cannot read the free space on this system")
	} else if uint64(need) > avail {
		return fmt.Errorf("%s has %.1f GB free, and this download needs %.1f GB, keeping 1 GB spare. Make room, or choose another folder with -dir", where, gb(int64(avail)), gb(need))
	} else {
		fmt.Fprintf(out, "  disk     %.1f GB free; this needs %.1f GB, keeping 1 GB spare\n", gb(int64(avail)), gb(need))
	}
	if err := download(ctx, out, url, path, m.SHA256, m.Size, decimalMB); err != nil {
		return err
	}
	fmt.Fprintf(out, "%s matches its published checksum.\nNext: sphr init %s\n", m.File, next)
	return nil
}
