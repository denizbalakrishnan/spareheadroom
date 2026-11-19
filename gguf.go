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
// Only the metadata at the start of the file is read, not the weights.
func blockCount(path string) (int, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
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
		return 0, fmt.Errorf("%s is not a GGUF model file", path)
	}
	for i := uint64(0); i < head.KVs; i++ {
		keyLen, err := readUint(r, 8)
		if err != nil {
			return 0, err
		}
		key := make([]byte, keyLen)
		if _, err := io.ReadFull(r, key); err != nil {
			return 0, err
		}
		typ, err := readUint(r, 4)
		if err != nil {
			return 0, err
		}
		if size, ok := ggufScalarSize[uint32(typ)]; ok && strings.HasSuffix(string(key), ".block_count") {
			n, err := readUint(r, size)
			return int(n), err
		}
		if err := skipGGUFValue(r, uint32(typ)); err != nil {
			return 0, err
		}
	}
	return 0, fmt.Errorf("%s has no block_count in its metadata", path)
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
