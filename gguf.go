package main

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"strings"
)

// GGUF value types, from the GGUF specification.
const (
	ggufString = 8
	ggufArray  = 9
)

var ggufScalarSize = map[uint32]int{0: 1, 1: 1, 2: 2, 3: 2, 4: 4, 5: 4, 6: 4, 7: 1, 10: 8, 11: 8, 12: 8}

func blockCount(path string) (int, error) {
	n, ok, err := metaUint(path, ".block_count")
	if err == nil && !ok {
		err = fmt.Errorf("%s has no block_count in its metadata", path)
	}
	return int(n), err
}

// metaUint returns the first whole-number metadata value in a GGUF model file
// whose key ends in suffix, and whether there was one. Only the metadata at
// the start of the file is read, not the weights.
func metaUint(path, suffix string) (uint64, bool, error) {
	var n uint64
	found := false
	err := eachMeta(path, func(r *bufio.Reader, key string, typ uint32) (bool, error) {
		size, ok := ggufScalarSize[typ]
		if !ok || !strings.HasSuffix(key, suffix) {
			return false, nil
		}
		var err error
		n, err = readUint(r, size)
		found = err == nil
		return true, err
	})
	return n, found, err
}

// metaString is metaUint for a text value.
func metaString(path, suffix string) (string, bool, error) {
	var s string
	found := false
	err := eachMeta(path, func(r *bufio.Reader, key string, typ uint32) (bool, error) {
		if typ != ggufString || !strings.HasSuffix(key, suffix) {
			return false, nil
		}
		var err error
		s, err = readString(r)
		found = err == nil
		return true, err
	})
	return s, found, err
}

type ggufHead struct {
	Magic   [4]byte
	Version uint32
	Tensors uint64
	KVs     uint64
}

// openGGUF opens a GGUF model file and reads its header.
func openGGUF(path string) (*os.File, *bufio.Reader, ggufHead, error) {
	var head ggufHead
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, head, err
	}
	r := bufio.NewReaderSize(f, 1<<20)
	if err := binary.Read(r, binary.LittleEndian, &head); err != nil || string(head.Magic[:]) != "GGUF" {
		f.Close()
		return nil, nil, head, fmt.Errorf("%s is not a GGUF model file", path)
	}
	return f, r, head, nil
}

// eachMeta calls fn for each metadata key in a GGUF model file, with r at its
// value. fn either reads the value and returns true, which ends the walk, or
// reads nothing and returns false, and the value is skipped.
func eachMeta(path string, fn func(r *bufio.Reader, key string, typ uint32) (bool, error)) error {
	f, r, head, err := openGGUF(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return walkMeta(r, head.KVs, fn)
}

func walkMeta(r *bufio.Reader, kvs uint64, fn func(r *bufio.Reader, key string, typ uint32) (bool, error)) error {
	for i := uint64(0); i < kvs; i++ {
		key, err := readString(r)
		if err != nil {
			return err
		}
		typ, err := readUint(r, 4)
		if err != nil {
			return err
		}
		if done, err := fn(r, key, uint32(typ)); done || err != nil {
			return err
		}
		if err := skipGGUFValue(r, uint32(typ)); err != nil {
			return err
		}
	}
	return nil
}

// readString reads a GGUF string. A length no real key or name comes near
// means the file is damaged, and is refused before it is allocated.
func readString(r io.Reader) (string, error) {
	n, err := readUint(r, 8)
	if err != nil {
		return "", err
	}
	if n > 1<<20 {
		return "", fmt.Errorf("a GGUF string of %d bytes: the file is damaged", n)
	}
	b := make([]byte, n)
	_, err = io.ReadFull(r, b)
	return string(b), err
}

func readUint(r io.Reader, size int) (uint64, error) {
	var buf [8]byte
	if _, err := io.ReadFull(r, buf[:size]); err != nil {
		return 0, err
	}
	return binary.LittleEndian.Uint64(buf[:]), nil
}

func skipGGUFValue(r *bufio.Reader, typ uint32) error {
	skip := func(n uint64) error {
		_, err := io.CopyN(io.Discard, r, int64(n))
		return err
	}
	switch typ {
	case ggufString:
		n, err := readUint(r, 8)
		if err != nil {
			return err
		}
		return skip(n)
	case ggufArray:
		elem, err := readUint(r, 4)
		if err != nil {
			return err
		}
		count, err := readUint(r, 8)
		if err != nil {
			return err
		}
		if size, ok := ggufScalarSize[uint32(elem)]; ok {
			return skip(count * uint64(size))
		}
		for i := uint64(0); i < count; i++ {
			if err := skipGGUFValue(r, uint32(elem)); err != nil {
				return err
			}
		}
		return nil
	default:
		size, ok := ggufScalarSize[typ]
		if !ok {
			return fmt.Errorf("unknown GGUF value type %d", typ)
		}
		return skip(uint64(size))
	}
}
