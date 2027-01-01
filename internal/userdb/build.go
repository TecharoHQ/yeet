// Package userdb builds systemd user and group drop-in records.
package userdb

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/crypto/ssh"
)

type Account struct {
	Name         string   `json:"name"`
	UID          *uint32  `json:"uid"`
	GID          *uint32  `json:"gid"`
	PrivateGroup *bool    `json:"privateGroup"`
	Disposition  string   `json:"disposition"`
	Home         string   `json:"homeDirectory"`
	Shell        string   `json:"shell"`
	Keys         []string `json:"sshAuthorizedKeys"`
	Groups       []string `json:"groups"`
}

type Group struct {
	Name        string   `json:"name"`
	GID         *uint32  `json:"gid"`
	Disposition string   `json:"disposition"`
	Members     []string `json:"members"`
}

type Config struct {
	Accounts []Account `json:"accounts"`
	Groups   []Group   `json:"groups"`
}

var namePattern = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_-]{0,30}$`)

type tree struct {
	records map[string]map[string]any
	links   map[string]string
}

// Numeric links and named records must both be unique within each namespace.
func (t tree) identity(name string, id *uint32, disposition, kind string) error {
	if !namePattern.MatchString(name) || id == nil || *id == 65535 || *id == ^uint32(0) {
		return fmt.Errorf("invalid %s name or ID for %q", kind, name)
	}
	if disposition != "" && disposition != "regular" {
		return fmt.Errorf("unsupported disposition %q", disposition)
	}
	file := name + "." + kind
	link := strconv.FormatUint(uint64(*id), 10) + "." + kind
	if t.records[file] != nil || t.links[link] != "" {
		return fmt.Errorf("duplicate %s name or ID: %s (%d)", kind, name, *id)
	}
	t.links[link] = file
	t.records[file] = map[string]any{"disposition": "regular", kind + "Name": name}
	return nil
}

func (t tree) membership(user, group string) error {
	if !namePattern.MatchString(user) || !namePattern.MatchString(group) {
		return fmt.Errorf("invalid membership %q:%q", user, group)
	}
	t.records[user+":"+group+".membership"] = map[string]any{}
	return nil
}

func (t tree) group(g Group) error {
	if err := t.identity(g.Name, g.GID, g.Disposition, "group"); err != nil {
		return err
	}
	t.records[g.Name+".group"]["gid"] = *g.GID
	for _, u := range g.Members {
		if err := t.membership(u, g.Name); err != nil {
			return err
		}
	}
	return nil
}

func (t tree) account(a Account) error {
	if err := t.identity(a.Name, a.UID, a.Disposition, "user"); err != nil {
		return err
	}
	if a.PrivateGroup == nil || *a.PrivateGroup {
		if a.GID == nil {
			a.GID = a.UID
		}
		if err := t.group(Group{Name: a.Name, GID: a.GID, Members: []string{a.Name}}); err != nil {
			return err
		}
	} else if a.GID == nil || *a.GID == 65535 || *a.GID == ^uint32(0) {
		return fmt.Errorf("account %q needs a valid primary gid", a.Name)
	}
	r := t.records[a.Name+".user"]
	r["uid"], r["gid"] = *a.UID, *a.GID
	if a.Home != "" {
		r["homeDirectory"] = a.Home
	}
	if a.Shell != "" {
		r["shell"] = a.Shell
	}
	for i, line := range a.Keys {
		if !validKey(line) {
			return fmt.Errorf("account %q: sshAuthorizedKeys[%d] must be a single OpenSSH public key without options", a.Name, i)
		}
	}
	if len(a.Keys) > 0 {
		name := a.Name + ".user-privileged"
		t.records[name] = map[string]any{"privileged": map[string]any{"sshAuthorizedKeys": a.Keys}}
		t.links[strconv.FormatUint(uint64(*a.UID), 10)+".user-privileged"] = name
	}
	for _, g := range a.Groups {
		if err := t.membership(a.Name, g); err != nil {
			return err
		}
	}
	return nil
}

func validKey(line string) bool {
	if strings.ContainsAny(line, "\x00\r\n") {
		return false
	}
	key, _, options, _, err := ssh.ParseAuthorizedKey([]byte(line))
	if err != nil || len(options) != 0 {
		return false
	}
	// ParseAuthorizedKey reads the algorithm from the blob and skips the label.
	return strings.Fields(line)[0] == key.Type()
}

// Build validates the database before writing any records. The caller owns the
// returned private directory and must remove it after the last package build.
func Build(c Config) (string, error) {
	t := tree{records: make(map[string]map[string]any), links: make(map[string]string)}
	for _, g := range c.Groups {
		if err := t.group(g); err != nil {
			return "", err
		}
	}
	for _, a := range c.Accounts {
		if err := t.account(a); err != nil {
			return "", err
		}
	}
	base, err := filepath.Abs(os.TempDir())
	if err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp(base, "yeet-userdb-")
	if err != nil {
		return "", err
	}
	if err := t.write(dir); err != nil {
		os.RemoveAll(dir)
		return "", err
	}
	return dir, nil
}

func (t tree) write(dir string) error {
	for _, name := range slices.Sorted(maps.Keys(t.records)) {
		data, err := json.Marshal(t.records[name])
		if err != nil {
			return err
		}
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, append(data, '\n'), 0600); err != nil {
			return err
		}
		if _, privileged := t.records[name]["privileged"]; !privileged {
			if err := os.Chmod(path, 0644); err != nil {
				return err
			}
		}
	}
	for _, link := range slices.Sorted(maps.Keys(t.links)) {
		if err := os.Symlink(t.links[link], filepath.Join(dir, link)); err != nil {
			return err
		}
	}
	return nil
}
