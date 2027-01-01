package main

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/Xe/erofs"
)

func TestMergeConfext(t *testing.T) {
	src, dest := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "private"), []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("private", filepath.Join(src, "alias")); err != nil {
		t.Fatal(err)
	}
	recipe := filepath.Join(t.TempDir(), "yeetfile.js")
	code := fmt.Sprintf(`confext.build({
        name:"merged",version:"1.0.0",goarch:"amd64",platform:"linux",
        imageModes: {"etc/userdb/tool": 0o755},
        build: ({out}) => file.merge(%q, out+"/etc/userdb"),
    });`, src)
	if err := os.WriteFile(filepath.Join(src, "tool"), nil, 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(recipe, []byte(code), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "run", ".", "--fname", recipe, "--package-dest-dir", dest)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s: %v", out, err)
	}
	f, err := os.Open(filepath.Join(dest, "merged_1.0.0_amd64_confext.raw"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	image, err := erofs.Open(f)
	if err != nil {
		t.Fatal(err)
	}
	if target, err := image.ReadLink("etc/userdb/alias"); err != nil || target != "private" {
		t.Fatalf("target=%q: %v", target, err)
	}
	modes := map[string]fs.FileMode{"tool": 0755}
	if runtime.GOOS != "windows" {
		modes["private"] = 0600
	}
	for name, mode := range modes {
		info, err := fs.Stat(image, "etc/userdb/"+name)
		if err != nil || info.Mode().Perm() != mode {
			t.Errorf("%s: expected %v, got %v, %v", name, mode, info, err)
		}
	}
}
