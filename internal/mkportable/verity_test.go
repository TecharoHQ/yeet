package mkportable

import (
	"crypto/sha256"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/TecharoHQ/yeet/internal"
	"github.com/TecharoHQ/yeet/internal/pkgmeta"
	"github.com/TecharoHQ/yeet/internal/verity"
	"github.com/TecharoHQ/yeet/internal/verity/veritytest"
	"github.com/Xe/erofs"
)

func TestVerityBuilders(t *testing.T) {
	old := *internal.PackageDestDir
	defer func() { *internal.PackageDestDir = old }()
	dest := t.TempDir()
	*internal.PackageDestDir = dest
	t.Setenv("YEET_VERITY_CERT", "")
	p := pkgmeta.Package{Name: "yeetprobe", Goarch: runtime.GOARCH, Version: "1.0.0", Verity: true, Build: func(pkgmeta.BuildInput) {}}
	if _, err := Sysext(p); err == nil {
		t.Fatal("silent downgrade")
	}
	veritytest.Identity(t)
	cert, err := verity.Certificate()
	if err != nil {
		t.Fatal(err)
	}
	bundle := os.Getenv("YEET_M4B_OUTPUT")
	if bundle != "" {
		if err := os.MkdirAll(bundle, 0755); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(os.Getenv("YEET_VERITY_CERT"))
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(bundle, "yeetprobe.crt"), b, 0644); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		class, marker string
		build         func(pkgmeta.Package) (string, error)
	}{
		{"confext", "etc/yeetprobe", Confext}, {"sysext", "usr/share/yeetprobe", Sysext}, {"portable", "usr/share/yeetprobe", Portable},
	} {
		t.Run(tc.class, func(t *testing.T) {
			p.Build = func(b pkgmeta.BuildInput) {
				write := func(name string, data []byte) {
					path := filepath.Join(b.Output, name)
					if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(path, data, 0644); err != nil {
						t.Fatal(err)
					}
				}
				write(tc.marker, []byte("yeet-verity-ok\n"))
				var payload []byte
				for i := range 1024 {
					h := sha256.Sum256([]byte(fmt.Sprint(i)))
					payload = append(payload, h[:]...)
				}
				write(tc.marker+".data", payload)
				if tc.class == "portable" && bundle != "" {
					write("usr/lib/systemd/system/yeetprobe.service", []byte("[Unit]\nDescription=Yeet integrity probe\n[Service]\nType=oneshot\nRemainAfterExit=yes\nExecStart=/usr/bin/yeetprobe\n"))
					if err := os.MkdirAll(b.Bin, 0755); err != nil {
						t.Fatal(err)
					}
					if out, err := exec.Command("go", "build", "-trimpath", "-buildvcs=false", "-o", filepath.Join(b.Bin, "yeetprobe"), "./testdata/portable").CombinedOutput(); err != nil {
						t.Fatalf("%v: %s", err, out)
					}
				}
			}
			path, err := tc.build(p)
			if err != nil {
				t.Fatal(err)
			}
			m, err := verity.VerifyFile(path, cert)
			if err != nil {
				t.Fatal(err)
			}
			if m.Class != tc.class {
				t.Fatal(m)
			}
			if _, err = tc.build(p); err != nil {
				t.Fatal(err)
			}
			again, err := verity.VerifyFile(path, cert)
			if err != nil || again != m {
				t.Fatalf("different builds %v: %+v %+v", err, m, again)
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
			if b, err := fs.ReadFile(image, tc.marker); err != nil || string(b) != "yeet-verity-ok\n" {
				t.Fatalf("%v: %q", err, b)
			}
			if bundle != "" {
				saveFixture(t, bundle, tc.class, path)
				if tc.class == "sysext" {
					veritytest.Identity(t)
					certBytes, err := os.ReadFile(os.Getenv("YEET_VERITY_CERT"))
					if err != nil {
						t.Fatal(err)
					}
					if err = os.WriteFile(filepath.Join(bundle, "untrusted.crt"), certBytes, 0644); err != nil {
						t.Fatal(err)
					}
					*internal.PackageDestDir = t.TempDir()
					defer func() { *internal.PackageDestDir = dest }()
					bad, err := tc.build(p)
					if err != nil {
						t.Fatal(err)
					}
					saveFixture(t, bundle, "untrusted", bad)
				}
			}
		})
	}
}

func saveFixture(t *testing.T, bundle, class, path string) {
	t.Helper()
	dir := filepath.Join(bundle, class)
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{"", verity.Suffix} {
		b, err := os.ReadFile(path + suffix)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(dir, "yeetprobe.raw"+suffix), b, 0644); err != nil {
			t.Fatal(err)
		}
	}
}
