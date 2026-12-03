package cmd

import (
	"os"
	"path/filepath"
	"testing"
)

func TestIsDirectoryWritablePreservesExistingFiles(t *testing.T) {
	for _, missing := range []bool{false, true} {
		dir := t.TempDir()
		existing := filepath.Join(dir, ".doppler_write_test")
		const contents = "existing file"
		if err := os.WriteFile(existing, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}

		target := dir
		if missing {
			target = filepath.Join(dir, "missing")
		}
		if !isDirectoryWritable(target) {
			t.Fatalf("expected %q to be writable", target)
		}
		got, err := os.ReadFile(existing)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != contents {
			t.Fatalf("existing file contains %q, want %q", got, contents)
		}
	}
}
