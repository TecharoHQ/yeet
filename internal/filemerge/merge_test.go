package filemerge

import (
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestMerge(t *testing.T) {
	src, dst := t.TempDir(), filepath.Join(t.TempDir(), "new", "tree")
	must(t, os.Mkdir(filepath.Join(src, "sub"), 0755))
	for _, mode := range []fs.FileMode{0600, 0755} {
		path := filepath.Join(src, "sub", mode.String())
		must(t, os.WriteFile(path, []byte("file"), 0600))
		must(t, os.Chmod(path, mode))
	}
	links := map[string]string{"absolute": "/usr/bin/bash", "relative": "../missing"}
	for name, target := range links {
		must(t, os.Symlink(target, filepath.Join(src, name)))
	}
	must(t, Merge(src, dst))
	extra := t.TempDir()
	must(t, os.Mkdir(filepath.Join(extra, "sub"), 0755))
	must(t, os.WriteFile(filepath.Join(extra, "sub", "extra"), nil, 0600))
	must(t, Merge(extra, dst))
	_, err := os.Stat(filepath.Join(dst, "sub", "extra"))
	must(t, err)
	for _, base := range []string{src, dst} {
		for _, mode := range []fs.FileMode{0600, 0755} {
			path := filepath.Join(base, "sub", mode.String())
			info, err := os.Stat(path)
			must(t, err)
			if runtime.GOOS != "windows" && info.Mode().Perm() != mode {
				t.Errorf("%s: %v", path, info.Mode())
			}
			data, err := os.ReadFile(path)
			must(t, err)
			if string(data) != "file" {
				t.Errorf("%s: %q", path, data)
			}
		}
		for name, target := range links {
			got, err := os.Readlink(filepath.Join(base, name))
			must(t, err)
			if filepath.ToSlash(got) != target {
				t.Errorf("%s: got %q want %q", name, got, target)
			}
		}
	}
}

func TestDestinationSymlink(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	alias := filepath.Join(t.TempDir(), "alias")
	must(t, os.Symlink(dst, alias))
	must(t, os.WriteFile(filepath.Join(src, "file"), []byte("ok"), 0600))
	for _, suffix := range []string{"", "missing/nested"} {
		must(t, Merge(src, filepath.Join(alias, suffix)))
		got, err := os.ReadFile(filepath.Join(dst, suffix, "file"))
		must(t, err)
		if string(got) != "ok" {
			t.Fatalf("got %q", got)
		}
	}
	// A missing child must not be created through a link back into the source.
	if err := Merge(dst, filepath.Join(alias, "new")); err == nil {
		t.Fatal("accepted alias into source")
	}
	if _, err := os.Stat(filepath.Join(dst, "new")); !os.IsNotExist(err) {
		t.Fatalf("source modified: %v", err)
	}
}

func TestRejectConflicts(t *testing.T) {
	src, dst, other := t.TempDir(), t.TempDir(), t.TempDir()
	must(t, os.Mkdir(filepath.Join(src, "sub"), 0755))
	file := filepath.Join(src, "sub", "contents")
	must(t, os.WriteFile(file, []byte("secret"), 0600))
	must(t, os.Symlink(other, filepath.Join(dst, "sub")))
	for _, tc := range []struct{ name, source, target string }{
		{"missing source", filepath.Join(src, "missing"), dst},
		{"file source", file, dst},
		{"overlap", src, filepath.Join(src, "new")},
		{"self", src, src},
		{"nested symlink", src, dst},
		{"root alias to source", other, filepath.Join(dst, "sub")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := Merge(tc.source, tc.target); err == nil {
				t.Fatal("merge succeeded")
			}
		})
	}
	entries, err := os.ReadDir(other)
	must(t, err)
	if len(entries) > 0 {
		t.Fatalf("wrote outside destination: %v", entries)
	}
	for _, name := range []string{"sub", "sub/contents"} {
		target := t.TempDir()
		collision := filepath.Join(target, name)
		must(t, os.MkdirAll(filepath.Dir(collision), 0755))
		must(t, os.WriteFile(collision, []byte("original"), 0600))
		if err := Merge(src, target); err == nil {
			t.Errorf("accepted collision at %s", name)
		}
		data, err := os.ReadFile(collision)
		must(t, err)
		if string(data) != "original" {
			t.Errorf("overwrote %s", name)
		}
	}
}

func TestRejectSocket(t *testing.T) {
	src := t.TempDir()
	sock, err := net.Listen("unix", filepath.Join(src, "socket"))
	if err != nil {
		t.Skip(err)
	}
	defer sock.Close()
	if err := Merge(src, t.TempDir()); err == nil {
		t.Fatal("accepted socket")
	}
}
