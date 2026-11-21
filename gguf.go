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

// blockCount reads the number of transformer blocks from a GGUF model file.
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
	f, err := os.Open(path)
	if err != nil {
		return 0, false, err
	}
	defer f.Close()
	r := bufio.NewReaderSize(f, 1<<20)

	var head struct {
		Magic   [4]byte
		Version uint32
		Tensors uint64
		KVs     uint64
	}
	if err := binary.Read(r, binary.LittleEndian, &head); err != nil || string(head.Magic[:]) != "GGUF" {
		return 0, false, fmt.Errorf("%s is not a GGUF model file", path)
	}
	for i := uint64(0); i < head.KVs; i++ {
		keyLen, err := readUint(r, 8)
		if err != nil {
			return 0, false, err
		}
		key := make([]byte, keyLen)
		if _, err := io.ReadFull(r, key); err != nil {
			return 0, false, err
		}
		typ, err := readUint(r, 4)
		if err != nil {
			return 0, false, err
		}
		if size, ok := ggufScalarSize[uint32(typ)]; ok && strings.HasSuffix(string(key), suffix) {
			n, err := readUint(r, size)
			return n, err == nil, err
		}
		if err := skipGGUFValue(r, uint32(typ)); err != nil {
			return 0, false, err
		}
	}
	return 0, false, nil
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
