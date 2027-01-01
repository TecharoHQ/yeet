package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"

	"github.com/TecharoHQ/yeet/internal/userdb"
	"github.com/dop251/goja"
)

func registerUserDB(vm *goja.Runtime) func() {
	var dirs []string
	vm.Set("userdb", map[string]any{
		"build": func(input map[string]any) (string, error) {
			// Decode explicitly so JavaScript numbers cannot silently wrap or truncate.
			if input == nil {
				return "", fmt.Errorf("userdb.build needs an object")
			}
			raw, err := json.Marshal(input)
			if err != nil {
				return "", err
			}
			var config userdb.Config
			decoder := json.NewDecoder(bytes.NewReader(raw))
			decoder.DisallowUnknownFields()
			if err := decoder.Decode(&config); err != nil {
				return "", err
			}
			dir, err := userdb.Build(config)
			if err != nil {
				return "", err
			}
			dirs = append(dirs, dir)
			return dir, nil
		},
	})
	return func() {
		for _, dir := range dirs {
			os.RemoveAll(dir)
		}
	}
}
