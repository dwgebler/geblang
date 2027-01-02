// Command gocompile writes the Go form of every bytecode file below the given folders, to build a geblang that tests and measures the compiler. Run it in the Geblang source folder.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"geblang/internal/bytecode"
	"geblang/internal/gocompile"
)

func main() {
	output := flag.String("o", "", "the folder to write to, with an overlay.json for go build")
	flag.BoolVar(&gocompile.Everywhere, "everywhere", false, "enter compiled code at every position, which is slow but tests more")
	flag.Parse()
	if *output == "" {
		flag.Usage()
		os.Exit(2)
	}
	if err := run(*output, flag.Args()); err != nil {
		fmt.Fprintf(os.Stderr, "gocompile: %v\n", err)
		os.Exit(1)
	}
}

func run(output string, folders []string) error {
	var chunks []bytecode.Chunk
	for _, folder := range folders {
		found, err := gocompile.ReadChunks(folder)
		if err != nil {
			return err
		}
		chunks = append(chunks, found...)
	}
	program := gocompile.Generate("compiled", "geblang/internal/compiled", chunks)
	files, skipped := program.Files, program.Skipped
	size := 0
	replace := map[string]string{}
	for _, file := range files {
		size += len(file.Source)
		path := filepath.Join(output, filepath.FromSlash(file.Name))
		placed, err := filepath.Abs(filepath.Join("internal", "compiled", filepath.FromSlash(file.Name)))
		skipped = append(skipped, err, os.MkdirAll(filepath.Dir(path), 0o755), os.WriteFile(path, file.Source, 0o644))
		replace[placed], _ = filepath.Abs(path)
	}
	overlay, err := json.Marshal(map[string]any{"Replace": replace})
	skipped = append(skipped, err, os.WriteFile(filepath.Join(output, "overlay.json"), overlay, 0o644))
	fmt.Printf("%d bytecode files, %d Go files, %d bytes\n", len(chunks), len(files), size)
	return errors.Join(skipped...)
}
