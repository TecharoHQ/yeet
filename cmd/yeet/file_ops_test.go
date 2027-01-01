package main

import (
	"testing"

	"github.com/dop251/goja"
)

func TestFileOps(t *testing.T) {
	t.Chdir(t.TempDir())
	vm := goja.New()
	vm.Set("file", map[string]any{})
	registerFileOps(vm)
	if _, err := vm.RunString(`
		file.touch("a/b/empty");
		if (file.read("a/b/empty") !== "") throw "expected empty file";
		const path = "c/d/config.json";
		const text = '{"accounts":[{"uid":20000}],"optional":null}\n';
		file.write(path, text);
		file.touch(path);
		if (file.read(path) !== text) throw "changed contents";
		const config = file.readJSON(path);
		if (config.optional !== null || config.accounts.map(u => u.uid)[0] !== 20000) throw "bad JSON";
		file.write(path, "bad");
		if (file.read(path) !== "bad") throw "expected truncated file";
	`); err != nil {
		t.Fatal(err)
	}
	for _, script := range []string{`file.read("missing")`, `file.readJSON("c/d/config.json")`, `file.touch("a/b/empty/child")`, `file.write("a/b/empty/child","text")`} {
		if _, err := vm.RunString(script); err == nil {
			t.Errorf("expected error from %s", script)
		}
	}
}
