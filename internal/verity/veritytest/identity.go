// Package veritytest creates disposable signing identities for tests.
package veritytest

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func Identity(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	cert := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Yeet disposable test certificate"}, NotBefore: now.Add(-time.Hour), NotAfter: now.AddDate(1, 0, 0), KeyUsage: x509.KeyUsageDigitalSignature}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	for env, b := range map[string]*pem.Block{"YEET_VERITY_CERT": {Type: "CERTIFICATE", Bytes: der}, "YEET_VERITY_KEY": {Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}} {
		path := filepath.Join(dir, env)
		if err := os.WriteFile(path, pem.EncodeToMemory(b), 0600); err != nil {
			t.Fatal(err)
		}
		t.Setenv(env, path)
	}
}
