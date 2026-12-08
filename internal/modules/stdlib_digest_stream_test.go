package modules

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"testing"

	rootembed "geblang"
)

// readAllStdlibHash is the pre-1.50 digest; existing extracted caches are keyed by it.
func readAllStdlibHash(t *testing.T, source fs.FS) string {
	t.Helper()
	digest := sha256.New()
	err := fs.WalkDir(source, "stdlib", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		content, err := fs.ReadFile(source, p)
		if err != nil {
			return err
		}
		digest.Write([]byte(p))
		digest.Write([]byte{0})
		digest.Write(content)
		digest.Write([]byte{0})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(digest.Sum(nil))
}

func TestEmbeddedStdlibHashMatchesPreviousDigest(t *testing.T) {
	got, err := embeddedStdlibHash(rootembed.StdlibFS)
	if err != nil {
		t.Fatal(err)
	}
	if want := readAllStdlibHash(t, rootembed.StdlibFS); got != want {
		t.Fatalf("digest changed: got %s, want %s", got, want)
	}
}

func TestEmbeddedStdlibHashDoesNotCopyFiles(t *testing.T) {
	total := 0
	err := fs.WalkDir(rootembed.StdlibFS, "stdlib", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		info, err := d.Info()
		if err == nil {
			total += int(info.Size())
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	allocated := testing.Benchmark(func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			if _, err := embeddedStdlibHash(rootembed.StdlibFS); err != nil {
				b.Fatal(err)
			}
		}
	}).AllocedBytesPerOp()
	if allocated >= int64(total/4) {
		t.Fatalf("digest allocated %d bytes for %d bytes of stdlib", allocated, total)
	}
}
