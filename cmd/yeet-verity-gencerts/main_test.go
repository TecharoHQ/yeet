package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/TecharoHQ/yeet/internal/verity"
)

func TestGenerate(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "identity")
	if _, err := generate(dir, "test signer"); err != nil {
		t.Fatal(err)
	}
	if _, err := generate(dir, "replacement"); !errors.Is(err, os.ErrExist) {
		t.Fatalf("existing directory: %v", err)
	}
	key := filepath.Join(dir, "verity.key")
	t.Setenv("YEET_VERITY_KEY", key)
	t.Setenv("YEET_VERITY_CERT", filepath.Join(dir, "verity.crt"))
	id, err := verity.LoadIdentity()
	if err != nil {
		t.Fatal(err)
	}
	cert := id.Certificate
	der, err := os.ReadFile(filepath.Join(dir, "verity.der"))
	if err != nil || !bytes.Equal(der, cert.Raw) || cert.Subject.CommonName != "test signer" || cert.IsCA {
		t.Fatalf("unexpected certificate: %v", err)
	}
	if err := cert.CheckSignature(cert.SignatureAlgorithm, cert.RawTBSCertificate, cert.Signature); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		for _, path := range []string{dir, key} {
			info, err := os.Stat(path)
			if err != nil || info.Mode().Perm()&0077 != 0 {
				t.Fatalf("expected private permissions for %s: %v", path, err)
			}
		}
	}
}
