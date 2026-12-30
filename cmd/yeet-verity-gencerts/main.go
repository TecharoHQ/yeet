// Command yeet-verity-gencerts creates a self-signed image signing identity.
package main

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"
)

func main() {
	name := flag.String("name", "Yeet verity signing", "certificate common name")
	flag.Usage = func() {
		fmt.Fprintf(flag.CommandLine.Output(), "Usage: yeet-verity-gencerts [-name NAME] NEW_DIRECTORY\n")
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() != 1 || *name == "" {
		flag.Usage()
		os.Exit(2)
	}
	dir := flag.Arg(0)
	der, err := generate(dir, *name)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("YEET_VERITY_CERT=%s\nYEET_VERITY_KEY=%s\nCertificate SHA-256: %x\n", filepath.Join(dir, "verity.crt"), filepath.Join(dir, "verity.key"), sha256.Sum256(der))
}

func generate(dir, name string) ([]byte, error) {
	if err := os.Mkdir(dir, 0700); err != nil {
		return nil, err
	}
	key, err := rsa.GenerateKey(rand.Reader, 3072)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	cert := &x509.Certificate{
		Subject:               pkix.Name{CommonName: name},
		NotBefore:             now.Add(-5 * time.Minute),
		NotAfter:              now.AddDate(5, 0, 0),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
	if err != nil {
		return nil, err
	}
	for _, file := range []struct {
		name string
		data []byte
		mode os.FileMode
	}{
		{"verity.crt", pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0644},
		{"verity.der", der, 0644},
		{"verity.key", pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}), 0600},
	} {
		if err := os.WriteFile(filepath.Join(dir, file.name), file.data, file.mode); err != nil {
			return nil, err
		}
	}
	return der, nil
}
