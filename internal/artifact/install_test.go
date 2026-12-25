package artifact

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRollback(t *testing.T) {
	dir := t.TempDir()
	stage := t.TempDir()
	dst := filepath.Join(dir, "manifest")
	src := filepath.Join(stage, "new")
	if err := os.WriteFile(dst, []byte("old"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(src, []byte("new"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := Install(stage, []File{{src, dst}, {filepath.Join(stage, "missing"), filepath.Join(dir, "image")}}); err == nil {
		t.Fatal("expected installation failure")
	}
	if b, err := os.ReadFile(dst); err != nil || string(b) != "old" {
		t.Fatalf("rollback: %q %v", b, err)
	}
}
