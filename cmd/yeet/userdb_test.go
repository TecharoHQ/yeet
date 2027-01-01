package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Xe/erofs"
	"github.com/dop251/goja"
)

// Ed25519 public test vector from RFC 8032, section 7.1.
const publicFixture = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAINdamAGCsQq31Uv+08lkBzoO4XLz2qYjJa8CGmj3B1Ea alice@example"

func TestUserDB(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("systemd membership filenames contain colons")
	}
	vm := goja.New()
	cleanup := registerUserDB(vm)
	defer cleanup()
	value, err := vm.RunString(`userdb.build({
 accounts:[
 {name:"alice",uid:1000,homeDirectory:"/home/alice",shell:"/bin/bash",sshAuthorizedKeys:["` + publicFixture + `"],groups:["wheel","ops"]},
 {name:"bob",uid:1001,privateGroup:false,gid:2000}
 ],
 groups:[{name:"ops",gid:2000,members:["alice","external"]}]
 })`)
	if err != nil {
		t.Fatal(err)
	}
	dir := value.String()
	if !filepath.IsAbs(dir) {
		t.Fatal(dir)
	}
	db := os.DirFS(dir)
	checkUserDB(t, db)
	for range 2 {
		f, err := os.CreateTemp(t.TempDir(), "userdb-*.raw")
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		b := erofs.NewBuilder(f)
		if err := b.AddFromFS(db); err != nil {
			t.Fatal(err)
		}
		if err := b.Build(); err != nil {
			t.Fatal(err)
		}
		image, err := erofs.Open(f)
		if err != nil {
			t.Fatal(err)
		}
		checkUserDB(t, image)
	}
	cleanup()
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("cleanup failed: %v", err)
	}
}

func checkUserDB(t *testing.T, db fs.FS) {
	t.Helper()
	records := map[string]string{
		"alice.user":             `{"disposition":"regular","gid":1000,"homeDirectory":"/home/alice","shell":"/bin/bash","uid":1000,"userName":"alice"}`,
		"bob.user":               `{"disposition":"regular","gid":2000,"uid":1001,"userName":"bob"}`,
		"alice.group":            `{"disposition":"regular","gid":1000,"groupName":"alice"}`,
		"ops.group":              `{"disposition":"regular","gid":2000,"groupName":"ops"}`,
		"alice.user-privileged":  `{"privileged":{"sshAuthorizedKeys":["` + publicFixture + `"]}}`,
		"alice:alice.membership": "{}", "alice:wheel.membership": "{}", "alice:ops.membership": "{}", "external:ops.membership": "{}",
	}
	links := map[string]string{"1000.user": "alice.user", "1001.user": "bob.user", "1000.group": "alice.group", "2000.group": "ops.group", "1000.user-privileged": "alice.user-privileged"}
	entries, err := fs.ReadDir(db, ".")
	if err != nil || len(entries) != len(records)+len(links) {
		t.Fatalf("entries: %v %v", entries, err)
	}
	for file, want := range records {
		data, err := fs.ReadFile(db, file)
		if err != nil || string(data) != want+"\n" {
			t.Errorf("%s = %s (%v)", file, data, err)
		}
		mode := fs.FileMode(0644)
		if file == "alice.user-privileged" {
			mode = 0600
		}
		info, err := fs.Stat(db, file)
		if err != nil || info.Mode().Perm() != mode {
			t.Errorf("%s permissions: %v %v", file, info, err)
		}
	}
	for link, want := range links {
		target, err := fs.ReadLink(db, link)
		if err != nil || target != want {
			t.Errorf("%s -> %s (%v)", link, target, err)
		}
	}
}

func TestUserDBInvalid(t *testing.T) {
	vm := goja.New()
	defer registerUserDB(vm)()
	for _, input := range []string{
		`{accounts:[{name:"x"}]}`,
		`{accounts:[{name:"../x",uid:42}]}`,
		`{accounts:[{name:"x",uid:-1}]}`,
		`{accounts:[{name:"x",uid:1.5}]}`,
		`{accounts:[{name:"x",uid:4294967296}]}`,
		`{accounts:[{name:"x",uid:65535}]}`,
		`{accounts:[{name:"x",uid:42,privateGroup:false}]}`,
		`{accounts:[{name:"x",uid:42,groups:["../foo"]}]}`,
		`{accounts:[{name:"x",uid:42},{name:"y",uid:42}]}`,
		`{accounts:[{name:"x",uid:42},{name:"x",uid:43}]}`,
		`{accounts:[{name:"x",uid:42}],groups:[{name:"x",gid:43}]}`,
		`{accounts:[{name:"x",uid:42}],groups:[{name:"z",gid:42}]}`,
		`{groups:[{name:"x",gid:42,members:["a:b"]}]}`,
		`{accounts:[{name:"x",uid:42,password:"x"}]}`,
	} {
		if _, err := vm.RunString("userdb.build(" + input + ")"); err == nil {
			t.Errorf("accepted %s", input)
		}
	}
}

func TestUserDBInvalidKeys(t *testing.T) {
	vm := goja.New()
	defer registerUserDB(vm)()
	for _, line := range []string{
		"", "not a key", "ssh-ed25519 AAAA", "restrict " + publicFixture, `command="foo bar" ` + publicFixture,
		publicFixture + "\n" + publicFixture, "# ignored\n" + publicFixture, publicFixture + "\rgarbage",
		publicFixture + "\x00",
		strings.Replace(publicFixture, "ssh-ed25519", "ssh-rsa", 1),
	} {
		if err := vm.Set("line", line); err != nil {
			t.Fatal(err)
		}
		_, err := vm.RunString(`userdb.build({accounts:[{name:"alice",uid:1000,sshAuthorizedKeys:[line]}]})`)
		if err == nil || !strings.Contains(err.Error(), "sshAuthorizedKeys[0]") {
			t.Errorf("key %q: %v", line, err)
		}
	}
}
