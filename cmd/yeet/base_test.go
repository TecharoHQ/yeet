package main

import (
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TecharoHQ/yeet/internal/verity"
	"github.com/Xe/erofs"
)

func TestBaseRecipe(t *testing.T) {
	dest := t.TempDir()
	run := func(filter string) error {
		cmd := exec.Command("go", "run", "./cmd/yeet", "--fname", "base/yeetfile.js", "--package-dest-dir", dest, "--filter", filter, "--force-git-version", "1.0.0")
		cmd.Dir = "../.."
		out, err := cmd.CombinedOutput()
		t.Logf("%s", out)
		return err
	}
	t.Setenv("YEET_VERITY_KEY", "")
	if err := run("false"); err != nil {
		t.Fatal(err)
	}
	if err := run("true"); err == nil {
		t.Fatal("unsigned build succeeded")
	}
	if paths, _ := filepath.Glob(filepath.Join(dest, "verity", "*.raw")); len(paths) != 0 {
		t.Fatal(paths)
	}
	identity := filepath.Join(t.TempDir(), "signer")
	gen := exec.Command("go", "run", "../yeet-verity-gencerts", identity)
	if out, err := gen.CombinedOutput(); err != nil {
		t.Fatalf("generate signing identity: %s: %v", out, err)
	}
	t.Setenv("YEET_VERITY_KEY", filepath.Join(identity, "verity.key"))
	t.Setenv("YEET_VERITY_CERT", filepath.Join(identity, "verity.crt"))
	if err := run(`goarch == "arm64"`); err != nil {
		t.Fatal(err)
	}
	if paths, err := filepath.Glob(filepath.Join(dest, "verity", "*.raw")); err != nil || len(paths) != 1 || filepath.Base(paths[0]) != "yeet-base_1.0.0_arm64_sysext.raw" {
		t.Fatalf("filtered images %v: %v", paths, err)
	}
	dest = t.TempDir()
	if err := run("true"); err != nil {
		t.Fatal(err)
	}
	for arch, systemdArch := range map[string]string{"amd64": "x86-64", "arm64": "arm64"} {
		t.Run(arch, func(t *testing.T) {
			checkBaseImage(t, dest, arch, systemdArch)
		})
	}
}

func checkBaseImage(t *testing.T, dest, arch, systemdArch string) {
	t.Helper()
	cert, err := verity.Certificate()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dest, "verity", "yeet-base_1.0.0_"+arch+"_sysext.raw")
	m, err := verity.VerifyFile(path, cert)
	if err != nil {
		t.Fatal(err)
	}
	if m.Goarch != arch {
		t.Fatalf("manifest architecture %q, want %q", m.Goarch, arch)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	part := m.Partitions[0]
	image, err := erofs.Open(io.NewSectionReader(f, part.Offset, part.Size))
	if err != nil {
		t.Fatal(err)
	}
	const release = "usr/lib/extension-release.d/extension-release.yeet-base"
	data, err := fs.ReadFile(image, release)
	if err != nil || !strings.Contains(string(data), "\nARCHITECTURE="+systemdArch+"\n") {
		t.Fatalf("release metadata %q: %v", data, err)
	}
	const link = "usr/lib/yeet/activate-sysext"
	want := map[string]bool{
		link:    true,
		release: true,
		"usr/lib/systemd/system/yeet-sysupdate@.service": true,
		"usr/lib/systemd/system/yeet-sysupdate@.timer":   true,
		"usr/libexec/techaro/yeet/update":                true,
		"usr/libexec/techaro/yeet/activate-sysext":       true,
	}
	err = fs.WalkDir(image, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if !want[name] {
			t.Errorf("unexpected %s", name)
		}
		delete(want, name)
		if name == link {
			target, err := image.ReadLink(name)
			if err != nil || target != "/usr/libexec/techaro/yeet/activate-sysext" {
				t.Errorf("compatibility link %q: %v", target, err)
			}
			return nil
		}
		if strings.HasPrefix(name, "usr/libexec/") {
			info, err := d.Info()
			if err != nil || info.Mode().Perm()&0111 != 0111 {
				t.Errorf("helper %s not executable: %v", name, err)
			}
		}
		if data, err := fs.ReadFile(image, name); err != nil || len(data) == 0 {
			t.Errorf("empty or unreadable %s: %v", name, err)
		}
		return nil
	})
	if err != nil || len(want) != 0 {
		t.Fatalf("missing %v: %v", want, err)
	}
}
