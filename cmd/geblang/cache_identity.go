package main

import (
	"bytes"
	"crypto/sha256"
	"debug/elf"
	"encoding/binary"
	"encoding/hex"
	"io"
	"os"
	"sync"
)

var (
	buildIdentityOnce  sync.Once
	buildIdentityValue string
)

// buildIdentity names the running binary for the bytecode cache: its Go build ID, else a hash of the executable.
func buildIdentity() string {
	buildIdentityOnce.Do(func() {
		path, err := os.Executable()
		if err != nil {
			return
		}
		id := goBuildID(path)
		if id == "" {
			id = executableHash(path)
		}
		if id != "" {
			sum := sha256.Sum256([]byte(id))
			buildIdentityValue = hex.EncodeToString(sum[:8])
		}
	})
	return buildIdentityValue
}

// goBuildID reads the linker's build ID, which changes whenever any compiled input changes; "" when absent.
func goBuildID(path string) string {
	if file, err := elf.Open(path); err == nil {
		defer file.Close()
		if section := file.Section(".note.go.buildid"); section != nil {
			if data, err := section.Data(); err == nil {
				return elfNoteGoBuildID(data, file.ByteOrder)
			}
		}
		return ""
	}
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	head := make([]byte, 64*1024)
	n, _ := io.ReadFull(f, head)
	return prefixedGoBuildID(head[:n])
}

func elfNoteGoBuildID(note []byte, order binary.ByteOrder) string {
	if len(note) < 16 {
		return ""
	}
	nameSize, descSize := order.Uint32(note[0:4]), order.Uint32(note[4:8])
	name := note[12:]
	if nameSize != 4 || len(name) < 4 || !bytes.Equal(name[:4], []byte("Go\x00\x00")) {
		return ""
	}
	desc := name[4:]
	if uint32(len(desc)) < descSize {
		return ""
	}
	return string(desc[:descSize])
}

// prefixedGoBuildID finds the build ID the Go linker writes at the start of the text segment on non-ELF targets.
func prefixedGoBuildID(head []byte) string {
	prefix := []byte("\xff Go build ID: \"")
	start := bytes.Index(head, prefix)
	if start < 0 {
		return ""
	}
	rest := head[start+len(prefix):]
	end := bytes.IndexByte(rest, '"')
	if end <= 0 {
		return ""
	}
	return string(rest[:end])
}

func executableHash(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, f); err != nil {
		return ""
	}
	return hex.EncodeToString(hash.Sum(nil))
}
