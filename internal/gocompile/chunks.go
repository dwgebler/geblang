package gocompile

import (
	"encoding/binary"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"geblang/internal/bytecode"
)

// ReadChunks decodes every bytecode file below folder, which may be a bytecode cache.
func ReadChunks(folder string) ([]bytecode.Chunk, error) {
	var chunks []bytecode.Chunk
	err := filepath.WalkDir(folder, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || filepath.Ext(path) != ".gbc" {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		// A cache file adds a checksum after the bytecode, whose header holds its length.
		if len(data) >= 15 {
			data = data[:min(uint64(len(data)), binary.BigEndian.Uint64(data[7:]))]
		}
		chunk, err := bytecode.Decode(data)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		chunks = append(chunks, chunk)
		return nil
	})
	return chunks, err
}
