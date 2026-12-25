package verity

import (
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"os"
	"time"

	"github.com/smallstep/pkcs7"
)

type Identity struct {
	Certificate *x509.Certificate
	Signer      crypto.Signer
}

func readPEM(env string) (*pem.Block, error) {
	path := os.Getenv(env)
	if path == "" {
		return nil, fmt.Errorf("%s is required for verity", env)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	b, _ := pem.Decode(data)
	if b == nil {
		return nil, fmt.Errorf("invalid PEM in %s", env)
	}
	return b, nil
}

func Certificate() (*x509.Certificate, error) {
	b, err := readPEM("YEET_VERITY_CERT")
	if err != nil {
		return nil, err
	}
	cert, err := x509.ParseCertificate(b.Bytes)
	if err != nil {
		return nil, err
	}
	return cert, validateCert(cert)
}

func validateCert(c *x509.Certificate) error {
	now := time.Now()
	if c == nil || now.Before(c.NotBefore) || now.After(c.NotAfter) {
		return fmt.Errorf("missing or expired verity certificate or outside validity period")
	}
	pub, ok := c.PublicKey.(*rsa.PublicKey)
	if !ok || pub.N.BitLen() < 2048 || (c.KeyUsage != 0 && c.KeyUsage&x509.KeyUsageDigitalSignature == 0) {
		return fmt.Errorf("need RSA signing certificate with at least 2048 bits")
	}
	return nil
}

func LoadIdentity() (Identity, error) {
	cert, err := Certificate()
	if err != nil {
		return Identity{}, err
	}
	b, err := readPEM("YEET_VERITY_KEY")
	if err != nil {
		return Identity{}, err
	}
	var key any
	switch b.Type {
	case "RSA PRIVATE KEY":
		key, err = x509.ParsePKCS1PrivateKey(b.Bytes)
	case "PRIVATE KEY":
		key, err = x509.ParsePKCS8PrivateKey(b.Bytes)
	default:
		return Identity{}, fmt.Errorf("expected PKCS#1 or PKCS#8 private key")
	}
	if err != nil {
		return Identity{}, err
	}
	k, ok := key.(*rsa.PrivateKey)
	if !ok || !k.PublicKey.Equal(cert.PublicKey) {
		return Identity{}, fmt.Errorf("verity key does not match RSA certificate")
	}
	return Identity{cert, k}, nil
}

type signature struct {
	RootHash    string `json:"rootHash"`
	Signature   []byte `json:"signature"`
	Fingerprint string `json:"certificateFingerprint"`
}

func fingerprint(cert *x509.Certificate) string { return fmt.Sprintf("%x", sha256.Sum256(cert.Raw)) }

func (id Identity) sign(root string) ([]byte, error) {
	if err := validateCert(id.Certificate); err != nil {
		return nil, err
	}
	if id.Signer == nil || !id.Certificate.PublicKey.(*rsa.PublicKey).Equal(id.Signer.Public()) {
		return nil, fmt.Errorf("missing or mismatched verity signer")
	}
	sd, err := pkcs7.NewSignedData([]byte(root))
	if err != nil {
		return nil, err
	}
	sd.SetDigestAlgorithm(pkcs7.OIDDigestAlgorithmSHA256)
	sd.SetEncryptionAlgorithm(pkcs7.OIDEncryptionAlgorithmRSA)
	if err := sd.SignWithoutAttr(id.Certificate, id.Signer, pkcs7.SignerInfoConfig{}); err != nil {
		return nil, err
	}
	sd.Detach()
	return sd.Finish()
}

func (s signature) verify(cert *x509.Certificate) error {
	if err := validateCert(cert); err != nil {
		return err
	}
	p, err := pkcs7.Parse(s.Signature)
	if err != nil {
		return err
	}
	if len(p.Content) != 0 || !cert.Equal(p.GetOnlySigner()) || s.Fingerprint != fingerprint(cert) || !p.Signers[0].DigestAlgorithm.Algorithm.Equal(pkcs7.OIDDigestAlgorithmSHA256) {
		return fmt.Errorf("invalid or untrusted detached verity signature")
	}
	p.Content = []byte(s.RootHash)
	return p.Verify()
}
