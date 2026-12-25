package sysupdate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/TecharoHQ/yeet/internal/verity"
)

// Only carry forward locally authenticated entries. An extra file in the
// output directory must never become a release just by being present.
func signedEntries(ctx context.Context, r Release, key, stage string) (map[string]string, error) {
	p := filepath.Join(r.ChannelDir, "SHA256SUMS")
	b, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		if _, e := os.Stat(p + ".gpg"); errors.Is(e, os.ErrNotExist) {
			return map[string]string{}, nil
		}
	}
	if err != nil {
		return nil, err
	}
	snapshot := filepath.Join(stage, "local.SHA256SUMS")
	if err = os.WriteFile(snapshot, b, 0600); err != nil {
		return nil, err
	}
	if err = verify(ctx, key, snapshot, p+".gpg"); err != nil {
		return nil, err
	}
	return readManifest(b, r.Component, r.Goarch)
}

func isGPT(path string) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	var b [8]byte
	_, err = f.ReadAt(b[:], 512)
	if err != nil && err != io.EOF {
		return false, err
	}
	return string(b[:]) == "EFI PART", nil
}

const releaseSuffix = ".release.json"

// One detached signature approves the exact pair tested on Hydaelyn.
type diskPair struct {
	Image     verity.Manifest `json:"image"`
	Bootstrap verity.Manifest `json:"bootstrap"`
}

func writePair(o BuildOptions, image, boot string) ([]byte, error) {
	cert, err := verity.Certificate()
	if err != nil {
		return nil, err
	}
	m, err := verity.VerifyFile(image, cert)
	if err != nil {
		return nil, err
	}
	if m.Name != o.Component || m.Goarch != o.Goarch || m.Version != o.Version || (o.Type != "" && m.Class != o.Type) || m.SaltPolicy != "v1" {
		return nil, fmt.Errorf("verity manifest does not match release")
	}
	b, err := verity.VerifyFile(boot, cert)
	if err != nil {
		return nil, err
	}
	return json.MarshalIndent(diskPair{m, b}, "", "  ")
}

func (r Release) selected() (map[string]string, error) {
	if r.VerityImage == "" {
		return localManifest(r.ChannelDir, r.Component, r.Goarch)
	}
	if _, err := imageVersion(r.VerityImage, r.Component, r.Goarch); err != nil {
		return nil, err
	}
	entries := map[string]string{}
	for _, name := range []string{r.VerityImage, r.VerityImage + releaseSuffix} {
		h, err := hashFile(filepath.Join(r.ChannelDir, name))
		if err != nil {
			return nil, err
		}
		entries[name] = h
	}
	return entries, nil
}

// The release job signs the pair only after target testing.
func prepareGate(ctx context.Context, o PublishOptions, dir string, tx *publication) error {
	boot := filepath.Join(dir, "bootstrap.raw")
	if o.VerityImage == "" {
		for name := range tx.Images {
			if ok, err := isGPT(filepath.Join(dir, name)); err != nil || ok {
				return fmt.Errorf("legacy publication requires a non-GPT image: %s", name)
			}
		}
		if ok, err := isGPT(boot); err != nil || ok {
			return fmt.Errorf("legacy publication requires a non-GPT bootstrap")
		}
		return nil
	}
	name := o.VerityImage + releaseSuffix
	p := filepath.Join(dir, name)
	if err := copySnapshot(filepath.Join(o.ChannelDir, name+".gpg"), p+".gpg"); err != nil {
		return fmt.Errorf("missing target approval: %w", err)
	}
	if err := verify(ctx, tx.Fingerprint, p, p+".gpg"); err != nil {
		return err
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return err
	}
	var pair diskPair
	if err = json.Unmarshal(b, &pair); err != nil {
		return err
	}
	if pair.Image.SHA256 != tx.Images[o.VerityImage] || pair.Bootstrap.SHA256 != tx.ConfextHash {
		return fmt.Errorf("target approval does not match disks")
	}
	tx.ApprovalHash, err = hashFile(p + ".gpg")
	return err
}
