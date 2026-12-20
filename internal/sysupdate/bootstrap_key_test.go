package sysupdate

import (
	"bytes"
	"encoding/binary"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Xe/erofs"
)

func TestMultiBlockBootstrapSigningKey(t *testing.T) {
	o := buildOptions(t, testSigningKey(t))
	o.Type = "sysext"
	// Push the inline signing key into the second metadata block.
	o.BaseURL += "/" + strings.Repeat("a", 512)
	want, err := exportPublicKey(t.Context(), o.SigningFingerprint)
	if err != nil {
		t.Fatal(err)
	}
	release, err := Build(t.Context(), o)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(release.ConfextPath)
	if err != nil {
		t.Fatal(err)
	}
	// EROFS stores blkszbits and blocks_lo in the superblock at byte 1024.
	if len(raw) < 1024+40 {
		t.Fatalf("short EROFS superblock in %d-byte image", len(raw))
	}
	sb := raw[1024:]
	blockSize := int64(1) << sb[12]
	blocks := binary.LittleEndian.Uint32(sb[36:])
	size := int64(blocks) * blockSize
	if int64(len(raw)) != size {
		t.Errorf("bootstrap size = %d, superblock declares %d bytes", len(raw), size)
	}
	if blocks < 2 || int64(bytes.Index(raw, want)) < size-blockSize {
		t.Fatalf("fixture must contain the inline signing key in the last of multiple blocks")
	}

	t.Run("extract", func(t *testing.T) {
		if _, err := exec.LookPath("fsck.erofs"); err != nil {
			t.Skip("fsck.erofs unavailable")
		}
		tree := filepath.Join(t.TempDir(), "tree")
		if out, err := exec.Command("fsck.erofs", "--extract="+tree, release.ConfextPath).CombinedOutput(); err != nil {
			t.Fatalf("extract bootstrap: %s: %v", out, err)
		}
		got, err := os.ReadFile(filepath.Join(tree, "etc", "yeet", "keys", "ingressd.gpg"))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Error("extracted signing key differs from exported certificate")
		}
	})
}

func TestBootstrapContainsPublicSigningCertificate(t *testing.T) {
	for _, useSubkey := range []bool{false, true} {
		name := "primary"
		if useSubkey {
			name = "subkey"
		}
		t.Run(name, func(t *testing.T) {
			primary := testSigningKey(t)
			signer := primary
			if useSubkey {
				cmd := exec.Command("gpg", "--batch", "--pinentry-mode", "loopback", "--passphrase", "", "--quick-add-key", primary, "ed25519", "sign", "0")
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("add signing subkey: %s: %v", out, err)
				}
				out, err := exec.Command("gpg", "--batch", "--with-colons", "--with-subkey-fingerprint", "--list-keys", primary).Output()
				if err != nil {
					t.Fatal(err)
				}
				for _, line := range strings.Split(string(out), "\n") {
					fields := strings.Split(line, ":")
					if fields[0] == "fpr" && len(fields) > 9 {
						signer = fields[9]
					}
				}
				if signer == primary {
					t.Fatal("missing signing subkey")
				}
			}
			// Armor preference must not change the binary keyring format.
			if err := os.WriteFile(filepath.Join(os.Getenv("GNUPGHOME"), "gpg.conf"), []byte("armor\n"), 0600); err != nil {
				t.Fatal(err)
			}
			release, err := Build(t.Context(), buildOptions(t, signer))
			if err != nil {
				t.Fatal(err)
			}
			f, err := os.Open(release.ConfextPath)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			image, err := erofs.Open(f)
			if err != nil {
				t.Fatal(err)
			}
			const keyPath = "etc/yeet/keys/ingressd.gpg"
			key, err := fs.ReadFile(image, keyPath)
			if err != nil {
				t.Fatal(err)
			}
			info, err := fs.Stat(image, keyPath)
			if err != nil {
				t.Fatal(err)
			}
			// Windows reports writable files as 0666 rather than preserving
			// the POSIX mode passed to WriteFile.
			mode := info.Mode().Perm()
			if mode != 0644 && !(runtime.GOOS == "windows" && mode == 0666) {
				t.Fatalf("key permissions: %v", info.Mode())
			}
			if len(key) == 0 || bytes.Contains(key, []byte("-----BEGIN")) {
				t.Fatal("expected binary OpenPGP public certificate")
			}

			// Import only the bundled certificate into an independent, empty keyring.
			home, err := os.MkdirTemp(".", ".bootstrap-verifier-")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				_ = exec.Command("gpgconf", "--homedir", home, "--kill", "gpg-agent").Run()
				if err := os.RemoveAll(home); err != nil {
					t.Error(err)
				}
			})
			run := func(args ...string) []byte {
				t.Helper()
				cmd := exec.Command("gpg", append([]string{"--no-options", "--homedir", home, "--batch"}, args...)...)
				cmd.Stdin = bytes.NewReader(key)
				out, err := cmd.CombinedOutput()
				if err != nil {
					t.Fatalf("gpg %v: %s: %v", args, out, err)
				}
				return out
			}
			run("--import")
			secret := run("--with-colons", "--list-secret-keys")
			for _, line := range strings.Split(string(secret), "\n") {
				if strings.HasPrefix(line, "sec:") || strings.HasPrefix(line, "ssb:") {
					t.Fatal("bootstrap contains secret key material")
				}
			}
			public := run("--with-colons", "--with-subkey-fingerprint", "--list-keys")
			if !bytes.Contains(public, []byte(primary)) || !bytes.Contains(public, []byte(signer)) {
				t.Fatal("missing primary certificate or signing subkey")
			}
			run("--verify", filepath.ToSlash(filepath.Join(release.ChannelDir, "SHA256SUMS.gpg")), filepath.ToSlash(filepath.Join(release.ChannelDir, "SHA256SUMS")))
		})
	}
}
