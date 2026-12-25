// Package artifact installs related release files together.
package artifact

import (
	"fmt"
	"os"
	"path/filepath"
)

type File struct{ Source, Destination string }

// Install rolls back ordinary filesystem errors. Publication is separately
// serialized; this is not a crash-atomic transaction across the two directories.
func Install(stage string, files []File) (err error) {
	type previous struct {
		destination, backup string
		installed           bool
	}
	var changes []previous
	defer func() {
		if err == nil {
			return
		}
		for i := len(changes) - 1; i >= 0; i-- {
			change := changes[i]
			if change.installed {
				if e := os.Remove(change.destination); e != nil {
					err = fmt.Errorf("%w; rollback removal: %v", err, e)
				}
			}
			if change.backup != "" {
				if e := os.Rename(change.backup, change.destination); e != nil {
					err = fmt.Errorf("%w; rollback restore: %v", err, e)
				}
			}
		}
	}()
	for i, file := range files {
		if err = os.MkdirAll(filepath.Dir(file.Destination), 0755); err != nil {
			return err
		}
		change := previous{destination: file.Destination}
		if st, e := os.Lstat(file.Destination); e == nil {
			if !st.Mode().IsRegular() {
				return fmt.Errorf("destination is not a regular file: %s", file.Destination)
			}
			change.backup = filepath.Join(stage, fmt.Sprintf("backup-%d", i))
			if err = os.Rename(file.Destination, change.backup); err != nil {
				return err
			}
		} else if !os.IsNotExist(e) {
			return e
		}
		changes = append(changes, change)
		if err = os.Rename(file.Source, file.Destination); err != nil {
			return err
		}
		changes[len(changes)-1].installed = true
	}
	return nil
}
