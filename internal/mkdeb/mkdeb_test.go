package mkdeb

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/TecharoHQ/yeet/internal/gpgtest"
	"github.com/TecharoHQ/yeet/internal/pkgmeta"
	"github.com/TecharoHQ/yeet/internal/yeet"
	"github.com/TecharoHQ/yeet/internal/yeettest"
	"pault.ag/go/debian/deb"
)

func TestBuild(t *testing.T) {
	keyFname := filepath.Join(t.TempDir(), "foo.gpg")
	keyID, err := gpgtest.MakeKey(t.Context(), keyFname)
	if err != nil {
		t.Fatal(err)
	}

	fname := yeettest.BuildHello(t, Build, yeettest.BuildHelloInput{
		Version:  "1.0.0",
		KeyFname: keyFname,
		KeyID:    keyID,
		Fatal:    true,

		GOOS:   "linux",
		GOARCH: "amd64",
	})
	debFile, close, err := deb.LoadFile(fname)
	if err != nil {
		t.Fatalf("failed to load deb file: %v", err)
	}
	defer close()

	if debFile.Control.Version.Empty() {
		t.Error("version is empty")
	}
}

func TestBuildConffiles(t *testing.T) {
	fname := yeettest.BuildCustomHello(t, Build, yeettest.BuildHelloInput{
		Version: "1.0.0",
		Fatal:   true,

		GOOS:   "linux",
		GOARCH: "amd64",
	}, func(bi pkgmeta.BuildInput) {
		err := errors.Join(
			os.MkdirAll(bi.Etc, 0755),
			os.WriteFile(filepath.Join(bi.Etc, "default.env"), []byte("HELLO=world\n"), 0644),
		)
		if err != nil {
			t.Errorf("failed to build test package: %s", err)
		}
	})

	debFile, close, err := deb.LoadFile(fname)
	if err != nil {
		t.Fatalf("failed to load deb file: %v", err)
	}
	defer close()

	conffiles := readControlMember(t, debFile, "conffiles")

	want := "/etc/hello/default.env\n"
	if conffiles != want {
		t.Errorf("wrong conffiles: want %q, got %q", want, conffiles)
	}
}

// readControlMember returns the contents of a file in the control archive
// of a deb package, or an empty string if that file does not exist.
func readControlMember(t *testing.T, debFile *deb.Deb, name string) string {
	t.Helper()

	for _, member := range debFile.ArContent {
		if !strings.HasPrefix(member.Name, "control.") {
			continue
		}

		// deb.LoadFile already read this member to parse the control file
		if _, err := member.Data.Seek(0, io.SeekStart); err != nil {
			t.Fatalf("failed to rewind control archive: %v", err)
		}

		archive, closer, err := member.Tarfile()
		if err != nil {
			t.Fatalf("failed to open control archive: %v", err)
		}
		defer closer.Close()

		for {
			hdr, err := archive.Next()
			if errors.Is(err, io.EOF) {
				return ""
			}
			if err != nil {
				t.Fatalf("failed to read control archive: %v", err)
			}

			if filepath.Clean(hdr.Name) != name {
				continue
			}

			data, err := io.ReadAll(archive)
			if err != nil {
				t.Fatalf("failed to read %s: %v", name, err)
			}

			return string(data)
		}
	}

	t.Fatal("deb file has no control archive")
	return ""
}

func TestBuildError(t *testing.T) {
	yeettest.BuildHello(t, Build, yeettest.BuildHelloInput{
		Version: ".0.0",
		Fatal:   false,
	})
}

func TestEndToEndInstall(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("test only runs on linux")
	}
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skipf("docker not installed: %v", err)
	}

	os := "linux"
	for _, cpu := range yeettest.Arches {
		if cpu == "riscv64" {
			t.Skip("linux/riscv64 is not supported by this test")
		}

		platform := fmt.Sprintf("%s/%s", os, cpu)
		t.Run(platform, func(t *testing.T) {
			fname := yeettest.BuildHello(t, Build, yeettest.BuildHelloInput{
				Version: "1.0.0",
				Fatal:   true,
				GOOS:    os,
				GOARCH:  cpu,
			})
			pkgName := filepath.Base(fname)

			t.Log(filepath.Base(fname), t.Name())

			yeettest.RunScript(t, t.Context(), "docker", "pull", "--platform", platform, "debian:bookworm")

			containerID, err := yeet.Output(t.Context(), "docker", "run", "-dit", "--platform", platform, "debian:bookworm", "sleep", "inf")
			if err != nil {
				t.Fatal(err)
			}

			containerID = strings.TrimSpace(containerID)
			t.Cleanup(func() {
				yeettest.RunScript(t, context.Background(), "docker", "rm", "-f", containerID)
			})

			yeettest.RunScript(t, t.Context(), "docker", "cp", fname, fmt.Sprintf("%s:/tmp/%s", containerID, pkgName))
			yeettest.RunScript(t, t.Context(), "docker", "exec", "-t", containerID, "dpkg", "-i", fmt.Sprintf("/tmp/%[1]s", pkgName))
			yeettest.RunScript(t, t.Context(), "docker", "exec", "-t", containerID, "/usr/bin/yeet-hello")
		})
	}
}
