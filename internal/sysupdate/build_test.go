package sysupdate

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Xe/erofs"
)

func testSigningKey(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("gpg"); err != nil {
		t.Skip("gpg unavailable")
	}
	// A relative home works with both native Windows GnuPG and Git for Windows
	// GnuPG, which interprets drive-letter home paths as relative Unix paths.
	home, err := os.MkdirTemp(".", ".gnupg-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(home); err != nil {
			t.Error(err)
		}
	})
	if err := os.Chmod(home, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GNUPGHOME", home)
	t.Cleanup(func() { _ = exec.Command("gpgconf", "--homedir", home, "--kill", "gpg-agent").Run() })
	cmd := exec.Command("gpg", "--batch", "--pinentry-mode", "loopback", "--passphrase", "", "--quick-generate-key", "Yeet Test <test@example.invalid>", "ed25519", "sign", "0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generate key: %s: %v", out, err)
	}
	out, err := exec.Command("gpg", "--batch", "--with-colons", "--list-secret-keys").Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Split(line, ":")
		if f[0] == "fpr" {
			return f[9]
		}
	}
	t.Fatal("missing fingerprint")
	return ""
}

func buildOptions(t *testing.T, key string) BuildOptions {
	t.Helper()
	dir := t.TempDir()
	input := filepath.Join(dir, "ingressd_1.31.0_amd64.raw")
	if err := os.WriteFile(input, []byte("opaque\x00image\xffbytes"), 0644); err != nil {
		t.Fatal(err)
	}
	return BuildOptions{Component: "ingressd", Version: "1.31.0", Goarch: "amd64", Image: input, BaseURL: "https://updates.example.org/stable", OutputDir: filepath.Join(dir, "out"), SigningFingerprint: key}
}

func TestBuildCopiesRetainsAndCreatesConfext(t *testing.T) {
	key := testSigningKey(t)
	o := buildOptions(t, key)
	r, err := Build(t.Context(), o)
	if err != nil {
		t.Fatal(err)
	}
	input, _ := os.ReadFile(o.Image)
	image, err := os.ReadFile(filepath.Join(r.ChannelDir, "ingressd_1.31.0_amd64.raw"))
	if err != nil || !bytes.Equal(input, image) {
		t.Fatalf("image bytes changed: %v", err)
	}
	if err := verify(t.Context(), key, filepath.Join(r.ChannelDir, "SHA256SUMS"), filepath.Join(r.ChannelDir, "SHA256SUMS.gpg")); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(r.ConfextPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	imageFS, err := erofs.Open(f)
	if err != nil {
		t.Fatal(err)
	}
	transfer, err := fs.ReadFile(imageFS, "etc/sysupdate.ingressd.d/10-image.transfer")
	if err != nil {
		t.Fatal(err)
	}
	want := "[Transfer]\nVerify=yes\n\n[Source]\nType=url-file\nPath=https://updates.example.org/stable/ingressd/amd64\nMatchPattern=ingressd_@v_amd64.raw\n\n[Target]\nType=regular-file\nPath=/var/lib/yeet/ingressd\nMatchPattern=ingressd_@v_amd64.raw\nCurrentSymlink=/var/lib/yeet/ingressd/current\nInstancesMax=2\nMode=0644\n"
	if string(transfer) != want {
		t.Fatalf("transfer:\n%s", transfer)
	}
	if _, err := fs.Stat(imageFS, "etc/extension-release.d/extension-release.ingressd-updates"); err != nil {
		t.Fatal(err)
	}
	// Windows cannot replace the bootstrap while this inspection handle is open.
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	o.Version = "1.32.0"
	o.Image = filepath.Join(filepath.Dir(o.Image), "ingressd_1.32.0_amd64_portable.raw")
	if err := os.WriteFile(o.Image, []byte("new image"), 0644); err != nil {
		t.Fatal(err)
	}
	r, err = Build(t.Context(), o)
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := os.ReadFile(filepath.Join(r.ChannelDir, "SHA256SUMS"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(manifest), " *ingressd_1.31.0_amd64.raw\n") || !strings.Contains(string(manifest), " *ingressd_1.32.0_amd64.raw\n") {
		t.Fatalf("retention: %s", manifest)
	}
	if bytes.Index(manifest, []byte("1.31.0")) > bytes.Index(manifest, []byte("1.32.0")) {
		t.Fatal("not sorted")
	}
	if err := os.WriteFile(o.Image, []byte("conflicting image"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := Build(t.Context(), o); err == nil {
		t.Fatal("accepted immutable conflict")
	}
	after, _ := os.ReadFile(filepath.Join(r.ChannelDir, "SHA256SUMS"))
	if !bytes.Equal(manifest, after) {
		t.Fatal("changed existing output on failure")
	}
	o.Version = "1.33.0"
	o.SigningFingerprint = strings.Repeat("A", 40)
	if _, err := Build(t.Context(), o); err == nil {
		t.Fatal("accepted missing key")
	}
	after, _ = os.ReadFile(filepath.Join(r.ChannelDir, "SHA256SUMS"))
	if !bytes.Equal(manifest, after) {
		t.Fatal("changed manifest on signing failure")
	}
}

func TestValidation(t *testing.T) {
	for _, bad := range []string{"", "..", "a/b", "a\\b", "a b", "a\nb", "a@v", "a%b", "a*b"} {
		t.Run(bad, func(t *testing.T) {
			if err := validateChannel(bad, "amd64", "https://example.org"); err == nil {
				t.Fatal("accepted component")
			}
		})
	}
	for _, bad := range []string{"http://example.org", "https://user:pass@example.org", "https://example.org?a=b", "https://example.org/#x", "https://example.org/\nfoo", "https://example.org/#", "https://example.org/\"", "https://example.org/\\", "https://example.org/\u00a0", "https://example.org/\u2003", "https://example.org/'"} {
		if err := validateChannel("ingressd", "amd64", bad); err == nil {
			t.Errorf("accepted URL %q", bad)
		}
	}
	if err := validateChannel("ingressd", "amd64", "https://example.org/stable%20releases"); err != nil {
		t.Fatal(err)
	}
}

func TestBuildBootstrapActivation(t *testing.T) {
	key := testSigningKey(t)
	publicKey, err := exportPublicKey(t.Context(), key)
	if err != nil {
		t.Fatal(err)
	}
	o := buildOptions(t, key)
	for _, tt := range []struct {
		name      string
		component string
		imageType string
	}{
		{name: "sysext", component: "ingressd", imageType: "sysext"},
		{name: "rebuild without type removes activation", component: "ingressd"},
		{name: "another instance", component: "other-component", imageType: "sysext"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			o.Component = tt.component
			o.Type = tt.imageType
			r, err := Build(t.Context(), o)
			if err != nil {
				t.Fatal(err)
			}
			f, err := os.Open(r.ConfextPath)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			imageFS, err := erofs.Open(f)
			if err != nil {
				t.Fatal(err)
			}
			activationPath := "etc/systemd/system/yeet-sysupdate@" + o.Component + ".service.d/activation.conf"
			activation, err := fs.ReadFile(imageFS, activationPath)
			if o.Type == "" {
				if !errors.Is(err, fs.ErrNotExist) {
					t.Fatalf("staging-only bootstrap has activation: %q, %v", activation, err)
				}
			} else if err != nil || string(activation) != "[Service]\nExecStartPost=/usr/lib/yeet/activate-sysext %i\n" {
				t.Fatalf("activation must propagate helper failures: %q, %v", activation, err)
			}
			servicePath := "etc/systemd/system/systemd-sysext.service.d/99-" + o.Component + ".conf"
			serviceStart, err := fs.ReadFile(imageFS, servicePath)
			wantServiceStart := "[Service]\nExecStartPost=/usr/bin/systemctl --no-block start " + o.Component + ".service\n"
			if o.Type == "" {
				if !errors.Is(err, fs.ErrNotExist) {
					t.Fatalf("staging-only bootstrap has service start: %q, %v", serviceStart, err)
				}
			} else if err != nil || string(serviceStart) != wantServiceStart {
				t.Fatalf("component service start: got %q, want %q, error %v", serviceStart, wantServiceStart, err)
			}
			transferData, err := fs.ReadFile(imageFS, "etc/sysupdate."+o.Component+".d/10-image.transfer")
			wantTransfer := fmt.Sprintf("[Transfer]\nVerify=yes\n\n[Source]\nType=url-file\nPath=https://updates.example.org/stable/%[1]s/amd64\nMatchPattern=%[1]s_@v_amd64.raw\n\n[Target]\nType=regular-file\nPath=/var/lib/yeet/%[1]s\nMatchPattern=%[1]s_@v_amd64.raw\nCurrentSymlink=/var/lib/yeet/%[1]s/current\nInstancesMax=2\nMode=0644\n", o.Component)
			if err != nil || string(transferData) != wantTransfer {
				t.Fatalf("transfer changed: %q, %v", transferData, err)
			}
			bundledKey, err := fs.ReadFile(imageFS, "etc/yeet/keys/"+o.Component+".gpg")
			if err != nil || !bytes.Equal(bundledKey, publicKey) {
				t.Fatalf("component signing key changed: %v", err)
			}
			timerPath := "etc/systemd/system/timers.target.wants/yeet-sysupdate@" + o.Component + ".timer"
			target, err := imageFS.ReadLink(timerPath)
			if err != nil || target != "/usr/lib/systemd/system/yeet-sysupdate@.timer" {
				t.Fatalf("timer enablement link: %q, %v", target, err)
			}
			initialUpdatePath := "etc/systemd/system/yeet-sysupdate@" + o.Component + ".timer.d/initial-update.conf"
			initialUpdate, err := fs.ReadFile(imageFS, initialUpdatePath)
			if err != nil || string(initialUpdate) != "[Timer]\nOnActiveSec=1s\nRandomizedDelaySec=0\n" {
				t.Fatalf("initial update timer drop-in: %q, %v", initialUpdate, err)
			}
			if _, err := fs.Stat(imageFS, "etc/systemd/system/yeet-sysupdate@.timer.d"); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("unexpected global timer drop-in: %v", err)
			}
			if _, err := fs.Stat(imageFS, "etc/systemd/system/yeet-sysupdate@.service.d"); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("unexpected global service drop-in: %v", err)
			}
		})
	}
}

func TestBuildRejectsUnsupportedType(t *testing.T) {
	for _, imageType := range []string{"portable", "confext", "SYSEXT", "unknown"} {
		t.Run(imageType, func(t *testing.T) {
			o := buildOptions(t, strings.Repeat("A", 40))
			o.Type = imageType
			_, err := Build(t.Context(), o)
			if err == nil || !strings.Contains(err.Error(), "unsupported sysupdate type "+fmt.Sprintf("%q", imageType)) || !strings.Contains(err.Error(), "sysext") {
				t.Fatalf("expected clear unsupported type error, got %v", err)
			}
			if _, err := os.Stat(o.OutputDir); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("invalid type created output: %v", err)
			}
		})
	}
}

func TestManifestRejectsUnsafeOrDuplicateNames(t *testing.T) {
	hash := strings.Repeat("a", 64)
	for _, data := range []string{hash + " *../bad.raw\n", hash + " *ingressd_1.0.0_arm64.raw\n", hash + " *ingressd_1.0.0_amd64.raw\n" + hash + " *ingressd_1.0.0_amd64.raw\n", "nope *ingressd_1.0.0_amd64.raw\n"} {
		if _, err := readManifest([]byte(data), "ingressd", "amd64"); err == nil {
			t.Errorf("accepted %q", data)
		}
	}
}

func TestSigningFailurePreservesExitError(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	err := sign(context.Background(), strings.Repeat("A", 40), "missing", "out")
	var execErr *exec.Error
	if !errors.As(err, &execErr) {
		t.Fatalf("expected wrapped exec error: %v", err)
	}
}

func TestBuildValidationAndRollback(t *testing.T) {
	key := testSigningKey(t)
	for _, change := range []func(*BuildOptions){
		func(o *BuildOptions) { o.Version = "1.0.0/evil" },
		func(o *BuildOptions) { o.Version = "1.0.0\nevil" },
		func(o *BuildOptions) { o.Version = "not-semver" },
		func(o *BuildOptions) { o.Goarch = "../amd64" },
		func(o *BuildOptions) { o.SigningFingerprint = "test@example.invalid" },
		func(o *BuildOptions) { o.Image = "" },
	} {
		o := buildOptions(t, key)
		change(&o)
		if _, err := Build(t.Context(), o); err == nil {
			t.Fatalf("accepted invalid options: %+v", o)
		}
	}
	o := buildOptions(t, key)
	r, err := Build(t.Context(), o)
	if err != nil {
		t.Fatal(err)
	}
	oldManifest, _ := os.ReadFile(filepath.Join(r.ChannelDir, "SHA256SUMS"))
	if err := os.Remove(r.ConfextPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(r.ConfextPath, 0755); err != nil {
		t.Fatal(err)
	}
	o.Version = "1.32.0"
	if _, err := Build(t.Context(), o); err == nil {
		t.Fatal("accepted directory as bootstrap destination")
	}
	if _, err := os.Stat(filepath.Join(r.ChannelDir, "ingressd_1.32.0_amd64.raw")); !os.IsNotExist(err) {
		t.Fatalf("new image survived rollback: %v", err)
	}
	manifest, _ := os.ReadFile(filepath.Join(r.ChannelDir, "SHA256SUMS"))
	if !bytes.Equal(oldManifest, manifest) {
		t.Fatal("manifest changed after install failure")
	}
}

func TestSigningRejectsWrongKeyAndTampering(t *testing.T) {
	key := testSigningKey(t)
	dir := t.TempDir()
	manifest := filepath.Join(dir, "SHA256SUMS")
	signature := manifest + ".gpg"
	if err := os.WriteFile(manifest, []byte("signed bytes"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := sign(t.Context(), key, manifest, signature); err != nil {
		t.Fatal(err)
	}
	if err := verify(t.Context(), strings.Repeat("A", 40), manifest, signature); err == nil {
		t.Fatal("accepted unexpected signer")
	}
	if err := os.WriteFile(manifest, []byte("changed bytes"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := verify(t.Context(), key, manifest, signature); err == nil {
		t.Fatal("accepted modified manifest")
	}
}

func TestTransferEscapesSystemdSpecifiers(t *testing.T) {
	text := transfer("ingressd", "amd64", "https://example.org/stable%20releases")
	if !strings.Contains(text, "Path=https://example.org/stable%%20releases/ingressd/amd64\n") {
		t.Fatal(text)
	}
	if !strings.Contains(text, "MatchPattern=ingressd_@v_amd64.raw") {
		t.Fatal(text)
	}
}

func TestSigningIgnoresArmorAndTextmodeDefaults(t *testing.T) {
	key := testSigningKey(t)
	if err := os.WriteFile(filepath.Join(os.Getenv("GNUPGHOME"), "gpg.conf"), []byte("armor\ntextmode\n"), 0600); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	manifest := filepath.Join(dir, "SHA256SUMS")
	signature := manifest + ".gpg"
	if err := os.WriteFile(manifest, []byte("one\ntwo\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := sign(t.Context(), key, manifest, signature); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(signature)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.HasPrefix(data, []byte("-----BEGIN")) {
		t.Fatal("signature is armored")
	}
	if err := os.WriteFile(manifest, []byte("one\r\ntwo\r\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := verify(t.Context(), key, manifest, signature); err == nil {
		t.Fatal("signature did not cover exact bytes")
	}
}

func TestBuildRejectsPendingPublication(t *testing.T) {
	key := testSigningKey(t)
	o := buildOptions(t, key)
	r, err := Build(t.Context(), o)
	if err != nil {
		t.Fatal(err)
	}
	manifestPath := filepath.Join(r.ChannelDir, "SHA256SUMS")
	before, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	pending := filepath.Join(r.ChannelDir, ".publish-example")
	if err := os.Mkdir(pending, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pending, "transaction.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	o.Version = "1.32.0"
	if _, err := Build(t.Context(), o); err == nil || !strings.Contains(err.Error(), "pending publication") {
		t.Fatalf("expected pending publication error, got %v", err)
	}
	after, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("pending publication output changed")
	}
	if _, err := os.Stat(filepath.Join(r.ChannelDir, "ingressd_1.32.0_amd64.raw")); !os.IsNotExist(err) {
		t.Fatalf("new image created: %v", err)
	}
	if err := os.Remove(filepath.Join(pending, "transaction.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := Build(t.Context(), o); err != nil {
		t.Fatalf("empty transaction directory must not block build: %v", err)
	}
}

func TestComponentUnitNameLimit(t *testing.T) {
	for _, tt := range []struct {
		name      string
		component string
		valid     bool
	}{
		{"literal punctuation", "edge-proxy.2", true},
		{"uppercase", "Edge-Proxy.2", true},
		{"255 byte unit", strings.Repeat("a", 255-len("yeet-sysupdate@.service")), true},
		{"256 byte unit", strings.Repeat("a", 256-len("yeet-sysupdate@.service")), false},
		{"non ASCII", "é", false},
		{"leading hyphen", "-edge", false},
		{"leading period", ".edge", false},
		{"underscore", "edge_proxy", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			err := validateChannel(tt.component, "amd64", "https://example.org")
			if (err == nil) != tt.valid {
				t.Fatalf("valid=%v: %v", tt.valid, err)
			}
		})
	}
}

func TestBuildRejectsComponentBeforeCreatingArtifacts(t *testing.T) {
	for _, component := range []string{"", "../edge", "edge/proxy", "edge@proxy", "edge_proxy", "é", strings.Repeat("a", 256-len("yeet-sysupdate@.service"))} {
		t.Run(component, func(t *testing.T) {
			o := buildOptions(t, strings.Repeat("A", 40))
			o.Component = component
			if _, err := Build(t.Context(), o); err == nil || !strings.Contains(err.Error(), "component") {
				t.Fatalf("expected component validation error, got %v", err)
			}
			if _, err := os.Lstat(o.OutputDir); !os.IsNotExist(err) {
				t.Fatalf("validation created output artifacts: %v", err)
			}
		})
	}
}

func TestBootstrapTimerLink(t *testing.T) {
	if _, err := exec.LookPath("fsck.erofs"); err != nil {
		t.Skip("fsck.erofs unavailable")
	}
	key := testSigningKey(t)
	for _, payload := range []string{"portable", "sysext", "confext"} {
		t.Run(payload, func(t *testing.T) {
			o := buildOptions(t, key)
			o.Component = "edge-proxy.2"
			input := filepath.Join(filepath.Dir(o.Image), "edge-proxy.2_1.31.0_amd64_"+payload+".raw")
			if err := os.Rename(o.Image, input); err != nil {
				t.Fatal(err)
			}
			o.Image = input
			r, err := Build(t.Context(), o)
			if err != nil {
				t.Fatal(err)
			}
			before, err := os.ReadFile(r.ConfextPath)
			if err != nil {
				t.Fatal(err)
			}
			extracted := filepath.Join(t.TempDir(), "bootstrap")
			if out, err := exec.Command("fsck.erofs", "--extract="+extracted, r.ConfextPath).CombinedOutput(); err != nil {
				t.Fatalf("extract bootstrap: %s: %v", out, err)
			}
			const link = "etc/systemd/system/timers.target.wants/yeet-sysupdate@edge-proxy.2.timer"
			linkPath := filepath.Join(extracted, filepath.FromSlash(link))
			info, err := os.Lstat(linkPath)
			if err != nil {
				t.Fatal(err)
			}
			if info.Mode()&os.ModeSymlink == 0 {
				t.Fatalf("timer is not a symlink: %v", info.Mode())
			}
			target, err := os.Readlink(linkPath)
			if err != nil || target != "/usr/lib/systemd/system/yeet-sysupdate@.timer" {
				t.Fatalf("timer target %q: %v", target, err)
			}
			// Enumerate the entire artifact: exactly one timer link, the existing
			// metadata, transfer, key and timer drop-in; no service link or template.
			want := map[string]bool{
				link: false,
				"etc/systemd/system/yeet-sysupdate@edge-proxy.2.timer.d/initial-update.conf": false,
				"etc/extension-release.d/extension-release.edge-proxy.2-updates":             false,
				"etc/sysupdate.edge-proxy.2.d/10-image.transfer":                             false,
				"etc/yeet/keys/edge-proxy.2.gpg":                                             false,
			}
			if err := filepath.WalkDir(extracted, func(path string, entry fs.DirEntry, err error) error {
				if err != nil {
					return err
				}
				if entry.IsDir() {
					return nil
				}
				rel, err := filepath.Rel(extracted, path)
				if err != nil {
					return err
				}
				rel = filepath.ToSlash(rel)
				if _, ok := want[rel]; !ok {
					t.Errorf("unexpected bootstrap entry: %s", rel)
				} else {
					want[rel] = true
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			for path, found := range want {
				if !found {
					t.Errorf("missing bootstrap entry: %s", path)
				}
			}
			// A fresh output directory must produce the same bootstrap bytes.
			o.OutputDir = filepath.Join(t.TempDir(), "rebuilt")
			r, err = Build(t.Context(), o)
			if err != nil {
				t.Fatal(err)
			}
			after, err := os.ReadFile(r.ConfextPath)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(before, after) {
				t.Fatal("bootstrap is not reproducible")
			}
		})
	}
}
