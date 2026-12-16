package main

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

// writeGGUF writes a GGUF file at path with the given text and whole-number
// metadata, and one tensor per entry of sizes, named by its key, its data
// following the table at llama.cpp's default 32-byte alignment.
func writeGGUF(t *testing.T, path string, text map[string]string, nums map[string]uint32, tensors []string, sizes []int) {
	t.Helper()
	var b bytes.Buffer
	le := func(v any) { binary.Write(&b, binary.LittleEndian, v) }
	str := func(s string) { le(uint64(len(s))); b.WriteString(s) }

	b.WriteString("GGUF")
	le(uint32(3))
	le(uint64(len(tensors)))
	le(uint64(len(text) + len(nums)))
	for k, v := range text {
		str(k)
		le(uint32(ggufString))
		str(v)
	}
	for k, v := range nums {
		str(k)
		le(uint32(4))
		le(v)
	}
	offset := uint64(0)
	for i, name := range tensors {
		str(name)
		le(uint32(1))            // dimensions
		le(uint64(sizes[i] / 4)) // elements
		le(uint32(0))            // F32
		le(offset)               // from the start of the data
		offset += uint64(sizes[i]+31) / 32 * 32
	}
	b.Write(make([]byte, (32-b.Len()%32)%32))
	for i := range tensors {
		b.Write(make([]byte, (sizes[i]+31)/32*32))
	}
	if err := os.WriteFile(path, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestMetaString(t *testing.T) {
	path := filepath.Join(t.TempDir(), "m.gguf")
	writeGGUF(t, path, map[string]string{"general.architecture": "qwen3", "general.basename": "Qwen3.8"},
		map[string]uint32{"qwen3.block_count": 4}, nil, nil)
	if s, ok, err := metaString(path, "general.basename"); err != nil || !ok || s != "Qwen3.8" {
		t.Errorf("basename = %q, %v, %v; want Qwen3.8", s, ok, err)
	}
	// A whole number is not text.
	if _, ok, err := metaString(path, ".block_count"); err != nil || ok {
		t.Errorf("block_count as text: ok = %v, err = %v; want false, nil", ok, err)
	}
	if n, err := blockCount(path); err != nil || n != 4 {
		t.Errorf("blockCount = %d, %v; want 4 after the text keys", n, err)
	}
	os.WriteFile(path, []byte("not a model"), 0o644)
	if _, _, err := metaString(path, "general.basename"); err == nil {
		t.Error("want an error for a file that is not GGUF")
	}
}

// Blocks differ in size, and the layers llama.cpp leaves on the processor are
// the first ones, so the spill is their sum and not an average of the file.
func TestBlockBytes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "m.gguf")
	writeGGUF(t, path, map[string]string{"general.architecture": "qwen3"}, map[string]uint32{"qwen3.block_count": 2},
		[]string{"token_embd.weight", "blk.0.attn_q.weight", "blk.0.ffn_down.weight", "blk.1.attn_q.weight", "blk.1.ffn_down.weight", "output.weight"},
		[]int{256, 64, 96, 64, 320, 128})
	blocks, err := blockBytes(path)
	if err != nil || len(blocks) != 2 || blocks[0] != 160 || blocks[1] != 384 {
		t.Fatalf("blockBytes = %v, %v; want [160 384]", blocks, err)
	}
	for _, c := range []struct {
		host int
		want int64
	}{{1, 160}, {2, 544}, {3, 544}} { // the third is the output layer, in no block
		if got, ok := spillBytes(path, c.host, 3); !ok || got != c.want {
			t.Errorf("spillBytes with %d layers on the processor = %d, %v; want %d", c.host, got, ok, c.want)
		}
	}

	// With no tensor table to read, every layer is taken as the same size.
	info, _ := os.Stat(path)
	data, _ := os.ReadFile(path)
	os.WriteFile(path, data[:len(data)-200], 0o644) // the last tensor now starts past the end
	if _, err := blockBytes(path); err == nil {
		t.Error("blockBytes of a cut-off file: want an error")
	}
	if got, ok := spillBytes(path, 1, 3); !ok || got != (info.Size()-200)/3 {
		t.Errorf("spillBytes of a cut-off file = %d, %v; want a third of the file", got, ok)
	}
}

func TestSmallerSibling(t *testing.T) {
	dir := t.TempDir()
	model := func(name, base string, blocks uint32, size int) string {
		path := filepath.Join(dir, name)
		writeGGUF(t, path, map[string]string{"general.architecture": "qwen3", "general.basename": base},
			map[string]uint32{"qwen3.block_count": blocks}, []string{"blk.0.w"}, []int{size})
		return path
	}
	q4 := model("Qwen-Q4_0.gguf", "Qwen3.8", 64, 4096)
	if name, _, ok := smallerSibling(q4); ok {
		t.Errorf("alone in its folder: got %q", name)
	}
	model("Qwen-Q8_0.gguf", "Qwen3.8", 64, 8192) // larger
	model("Other-Q2.gguf", "Llama", 64, 1024)    // another model
	model("Draft-Q2.gguf", "Qwen3.8", 2, 1024)   // another layer count
	model("Qwen-Q2_K.gguf", "Qwen3.8", 64, 1024) // smaller
	model("Qwen-Q3_K.gguf", "Qwen3.8", 64, 2048) // smaller, and closer to the model
	if name, sure, ok := smallerSibling(q4); !ok || !sure || name != "Qwen-Q3_K.gguf" {
		t.Errorf("smallerSibling = %q, %v, %v; want Qwen-Q3_K.gguf, sure", name, sure, ok)
	}
	// From the smallest file there is nothing smaller.
	if name, _, ok := smallerSibling(filepath.Join(dir, "Qwen-Q2_K.gguf")); ok {
		t.Errorf("from the smallest: got %q", name)
	}
	// The first part of a split file holds only some of the model.
	part := filepath.Join(dir, "Qwen-Q4_0-00001-of-00002.gguf")
	writeGGUF(t, part, map[string]string{"general.architecture": "qwen3", "general.basename": "Qwen3.8"},
		map[string]uint32{"qwen3.block_count": 64, "split.count": 2}, []string{"blk.0.w"}, []int{3000})
	if name, _, _ := smallerSibling(q4); name != "Qwen-Q3_K.gguf" {
		t.Errorf("with a split part beside it: got %q; want Qwen-Q3_K.gguf", name)
	}

	// Copies from two uploaders name the model differently. Architecture, layer
	// count and size label still agree, which is enough to suggest, not to assert.
	other := t.TempDir()
	labelled := func(name, base, label, tune string, size int) string {
		path := filepath.Join(other, name)
		meta := map[string]string{"general.architecture": "qwen3", "general.basename": base, "general.size_label": label}
		if tune != "" {
			meta["general.finetune"] = tune
		}
		writeGGUF(t, path, meta, map[string]uint32{"qwen3.block_count": 64}, []string{"blk.0.w"}, []int{size})
		return path
	}
	big := labelled("A-Q4_K_M.gguf", "Org_Model", "27B", "", 4096)
	labelled("B-Q2.gguf", "Model-27B", "9B", "", 1024)       // another size
	labelled("C-Q2.gguf", "Model-27B", "27B", "Coder", 1536) // a fine-tune
	if name, _, ok := smallerSibling(big); ok {
		t.Errorf("another size and a fine-tune: got %q", name)
	}
	labelled("D-Q3.gguf", "Model-27B", "27B", "", 2048)
	if name, sure, ok := smallerSibling(big); !ok || sure || name != "D-Q3.gguf" {
		t.Errorf("under another name: got %q, sure %v, ok %v; want D-Q3.gguf, not sure", name, sure, ok)
	}
	labelled("E-Q2.gguf", "Org_Model", "27B", "", 1024) // the same name wins over a larger file under another
	if name, sure, _ := smallerSibling(big); !sure || name != "E-Q2.gguf" {
		t.Errorf("a file of the same name beside one under another: got %q, sure %v; want E-Q2.gguf, sure", name, sure)
	}

	// The same name with another fine-tune or size label is another model, as a
	// base model is beside its instruct one.
	other = t.TempDir()
	instruct := labelled("Model-Instruct-Q4.gguf", "Model", "27B", "Instruct", 4096)
	labelled("Model-Base-Q2.gguf", "Model", "27B", "", 1024)
	labelled("Model-Small-Q2.gguf", "Model", "9B", "Instruct", 1024)
	if name, _, ok := smallerSibling(instruct); ok {
		t.Errorf("beside the base model and a smaller size: got %q; want nothing", name)
	}
	// A download cut short agrees in its metadata, but cannot be loaded.
	labelled("Model-Instruct-Q2.gguf", "Model", "27B", "Instruct", 1024)
	partial := filepath.Join(other, "Model-Instruct-Q3.gguf")
	writeGGUF(t, partial, map[string]string{"general.architecture": "qwen3", "general.basename": "Model", "general.size_label": "27B", "general.finetune": "Instruct"},
		map[string]uint32{"qwen3.block_count": 64}, []string{"blk.0.w", "blk.1.w"}, []int{2048, 1024})
	data, _ := os.ReadFile(partial)
	os.WriteFile(partial, data[:len(data)-1100], 0o644) // the second tensor now starts past the end
	if _, err := blockCount(partial); err != nil {
		t.Fatalf("the partial file's metadata should still read: %v", err)
	}
	if name, sure, _ := smallerSibling(instruct); !sure || name != "Model-Instruct-Q2.gguf" {
		t.Errorf("beside a partial download: got %q, sure %v; want Model-Instruct-Q2.gguf, sure", name, sure)
	}
}

// A crafted file in the model's folder cannot crash or fool the reader: an
// array of arrays as deep as it likes, or a length too large for io.CopyN,
// which would take a negative count as nothing to skip, is refused.
func TestSkipGGUFRefusesCrafted(t *testing.T) {
	le := func(b *bytes.Buffer, v any) { binary.Write(b, binary.LittleEndian, v) }
	file := func(value func(b *bytes.Buffer)) string {
		var b bytes.Buffer
		b.WriteString("GGUF")
		le(&b, uint32(3))
		le(&b, uint64(0))
		le(&b, uint64(2))
		le(&b, uint64(len("crafted")))
		b.WriteString("crafted")
		value(&b)
		// What a reader that skipped wrongly would find next.
		le(&b, uint64(len("x.block_count")))
		b.WriteString("x.block_count")
		le(&b, uint32(4))
		le(&b, uint32(7))
		path := filepath.Join(t.TempDir(), "m.gguf")
		if err := os.WriteFile(path, b.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	for name, value := range map[string]func(b *bytes.Buffer){
		"array of arrays": func(b *bytes.Buffer) {
			le(b, uint32(ggufArray))
			for range 1000 {
				le(b, uint32(ggufArray))
				le(b, uint64(1))
			}
		},
		"string of 2^63 bytes": func(b *bytes.Buffer) {
			le(b, uint32(ggufString))
			le(b, uint64(1<<63))
		},
		"string above 2^62 bytes": func(b *bytes.Buffer) {
			le(b, uint32(ggufString))
			le(b, uint64(1<<62+1))
		},
		"array whose size overflows": func(b *bytes.Buffer) {
			le(b, uint32(ggufArray))
			le(b, uint32(10)) // 8 bytes each
			le(b, uint64(1<<61+1))
		},
	} {
		if n, err := blockCount(file(value)); err == nil {
			t.Errorf("%s: blockCount = %d, nil; want the file refused", name, n)
		}
	}
	// A plain array of numbers is still skipped.
	path := file(func(b *bytes.Buffer) {
		le(b, uint32(ggufArray))
		le(b, uint32(4))
		le(b, uint64(2))
		le(b, uint32(1))
		le(b, uint32(2))
	})
	if n, err := blockCount(path); err != nil || n != 7 {
		t.Errorf("after an array of numbers, blockCount = %d, %v; want 7", n, err)
	}
}
