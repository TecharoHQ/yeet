package main

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/dop251/goja"
)

func registerFileOps(vm *goja.Runtime) {
	file := vm.Get("file").ToObject(vm)
	parse, _ := goja.AssertFunction(vm.Get("JSON").ToObject(vm).Get("parse"))
	file.Set("read", readText)
	file.Set("readJSON", func(path string) (goja.Value, error) {
		text, err := readText(path)
		if err != nil {
			return nil, err
		}
		value, err := parse(goja.Undefined(), vm.ToValue(text))
		if err != nil {
			return nil, fmt.Errorf("parse %s: %w", path, err)
		}
		return value, nil
	})
	file.Set("write", func(path, contents string) error {
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			return err
		}
		return os.WriteFile(path, []byte(contents), 0644)
	})
	file.Set("touch", touchFile)
}

func readText(path string) (string, error) {
	data, err := os.ReadFile(path)
	return string(data), err
}

func touchFile(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	now := time.Now()
	return os.Chtimes(path, now, now)
}
