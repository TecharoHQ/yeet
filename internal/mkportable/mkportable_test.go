package mkportable

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/TecharoHQ/yeet/internal/gpgtest"
	"github.com/TecharoHQ/yeet/internal/pkgmeta"
	"github.com/TecharoHQ/yeet/internal/yeettest"
	"github.com/Xe/erofs"
)

func TestBuildError(t *testing.T) {
	const method = "test"

	myBuild := func(p pkgmeta.Package) (string, error) {
		return build(p, method)
	}

	yeettest.BuildHello(t, myBuild, yeettest.BuildHelloInput{
		Version: ".0.0",
		Fatal:   false,
	})
}

func TestAllMethods(t *testing.T) {
	keyFname := filepath.Join(t.TempDir(), "foo.gpg")
	keyID, err := gpgtest.MakeKey(t.Context(), keyFname)
	if err != nil {
		t.Fatal(err)
	}

	for _, tt := range []struct {
		name    string
		builder func(pkgmeta.Package) (string, error)
	}{
		{"confext", Confext},
		{"portable", Portable},
		{"sysext", Sysext},
	} {
		t.Run(tt.name, func(t *testing.T) {
			fname := yeettest.BuildHello(t, tt.builder, yeettest.BuildHelloInput{
				Version:  "1.0.0",
				KeyFname: keyFname,
				KeyID:    keyID,
				Fatal:    true,

				GOOS:   "linux",
				GOARCH: "amd64",
			})
			st, err := os.Stat(fname)
			if err != nil {
				t.Error(err)
			}
			t.Log(fname, st.Size(), "bytes")
			if st.Size() == 0 {
				t.Error(fname, "is zero bytes long")
			}
		})
	}
}

func TestConfextToPropagatesCallbackError(t *testing.T) {
	expected := errors.New("callback failed")
	_, err := ConfextTo(pkgmeta.Package{Name: "broken", Version: "1.0.0", Goarch: "amd64", Build: func(pkgmeta.BuildInput) { panic(expected) }}, t.TempDir())
	if !errors.Is(err, expected) {
		t.Fatalf("got %v, want callback error", err)
	}
}

func TestConfextToRejectsReleasePathFailure(t *testing.T) {
	_, err := ConfextTo(pkgmeta.Package{Name: "broken", Version: "1.0.0", Goarch: "amd64", Build: func(bi pkgmeta.BuildInput) {
		if err := os.MkdirAll(filepath.Join(bi.Output, "etc"), 0755); err != nil {
			panic(err)
		}
		if err := os.WriteFile(filepath.Join(bi.Output, "etc", "extension-release.d"), []byte("not a directory"), 0644); err != nil {
			panic(err)
		}
	}}, t.TempDir())
	if err == nil {
		t.Fatal("accepted confext without release file")
	}
}

func TestConfextSymlinkTargets(t *testing.T) {
	for _, tt := range []struct {
		name   string
		target string
	}{
		{name: "absolute", target: "/usr/lib/systemd/system/yeet-sysupdate@.timer"},
		{name: "relative", target: "../system/yeet-sysupdate@.timer"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			image, err := ConfextTo(pkgmeta.Package{Name: "links", Version: "1.0.0", Goarch: "amd64", Build: func(bi pkgmeta.BuildInput) {
				if err := os.MkdirAll(filepath.Join(bi.Output, "etc"), 0755); err != nil {
					panic(err)
				}
				if err := os.Symlink(tt.target, filepath.Join(bi.Output, "etc", "link")); err != nil {
					panic(err)
				}
			}}, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			f, err := os.Open(image)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			imageFS, err := erofs.Open(f)
			if err != nil {
				t.Fatal(err)
			}
			target, err := imageFS.ReadLink("etc/link")
			if err != nil || target != tt.target {
				t.Fatalf("symlink target = %q, want %q: %v", target, tt.target, err)
			}
		})
	}
}
