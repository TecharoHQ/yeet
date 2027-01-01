// Package filemerge combines directory trees for Yeet package builds.
package filemerge

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// Merge copies the contents of src into dst without replacing existing files.
// It resolves the destination root and preserves symlinks within the source tree.
func Merge(src, dst string) error {
	if src == "" || dst == "" {
		return errors.New("file.merge requires source and destination directories")
	}
	src, err := filepath.Abs(src)
	if err != nil {
		return err
	}
	dst, err = filepath.Abs(dst)
	if err != nil {
		return err
	}
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("file.merge: %q is not a directory", src)
	}
	src, err = filepath.EvalSymlinks(src)
	if err != nil {
		return err
	}
	dst, err = resolveDestination(dst)
	if err != nil {
		return err
	}
	if contains(src, dst) || contains(dst, src) {
		return fmt.Errorf("file.merge: overlapping directories %q and %q", src, dst)
	}
	if err := os.MkdirAll(dst, 0755); err != nil {
		return err
	}
	root, err := os.OpenRoot(dst)
	if err != nil {
		return err
	}
	defer root.Close()

	return fs.WalkDir(os.DirFS(src), ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || path == "." {
			return err
		}
		name, err := filepath.Localize(path)
		if err != nil {
			return err
		}
		source := filepath.Join(src, name)
		switch entry.Type() {
		case fs.ModeDir:
			err := root.Mkdir(name, 0755)
			if !errors.Is(err, fs.ErrExist) {
				return err
			}
			info, err := root.Lstat(name)
			if err != nil {
				return err
			}
			if !info.IsDir() {
				return fmt.Errorf("file.merge: expected directory at %q", name)
			}
			return nil
		case fs.ModeSymlink:
			target, err := os.Readlink(source)
			if err != nil {
				return err
			}
			return root.Symlink(target, name)
		case 0:
			return copyFile(root, source, name)
		default:
			return fmt.Errorf("file.merge: unsupported file type %v at %q", entry.Type(), source)
		}
	})
}

func contains(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	return err == nil && filepath.IsLocal(rel)
}

// Resolve existing ancestors before checking overlap. Creating the missing
// directories first could modify the source through an alias.
func resolveDestination(path string) (string, error) {
	_, err := os.Lstat(path)
	if err == nil {
		return filepath.EvalSymlinks(path)
	}
	parent := filepath.Dir(path)
	if !errors.Is(err, fs.ErrNotExist) || parent == path {
		return "", err
	}
	resolved, err := resolveDestination(parent)
	if err != nil {
		return "", err
	}
	return filepath.Join(resolved, filepath.Base(path)), nil
}

func copyFile(root *os.Root, source, name string) error {
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	if _, err = io.Copy(out, in); err == nil {
		err = out.Chmod(info.Mode().Perm())
	}
	return errors.Join(err, out.Close())
}
