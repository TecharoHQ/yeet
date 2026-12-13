package sysupdate

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

var fingerprintField = regexp.MustCompile(`^(?:[A-Fa-f0-9]{40}|[A-Fa-f0-9]{64})$`)

func normalizeFingerprint(fingerprint string) (string, error) {
	fingerprint = strings.TrimSuffix(fingerprint, "!")
	if !fingerprintField.MatchString(fingerprint) {
		return "", fmt.Errorf("signingFingerprint must be a full signing-key fingerprint")
	}
	return strings.ToUpper(fingerprint), nil
}

// sign delegates key access and PIN entry to GnuPG, including smartcard keys.
func sign(ctx context.Context, fingerprint, manifestPath, signaturePath string) error {
	fingerprint, err := normalizeFingerprint(fingerprint)
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, "gpg", "--batch", "--no-armor", "--no-textmode", "--local-user", fingerprint+"!", "--detach-sign", "--output", filepath.ToSlash(signaturePath), filepath.ToSlash(manifestPath))
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("sign manifest: %w", err)
	}
	return nil
}

// verify checks the actual signing key, rather than GnuPG's ownertrust database.
func verify(ctx context.Context, fingerprint, manifestPath, signaturePath string) error {
	fingerprint, err := normalizeFingerprint(fingerprint)
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, "gpg", "--batch", "--status-fd=1", "--verify", filepath.ToSlash(signaturePath), filepath.ToSlash(manifestPath))
	var status bytes.Buffer
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, &status, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("verify manifest: %w", err)
	}
	valid := 0
	for _, line := range strings.Split(status.String(), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 3 && fields[0] == "[GNUPG:]" && fields[1] == "VALIDSIG" {
			if fields[2] != fingerprint {
				return fmt.Errorf("manifest signed by unexpected key %s", fields[2])
			}
			valid++
		}
	}
	if valid != 1 {
		return fmt.Errorf("expected exactly one signature from %s", fingerprint)
	}
	return nil
}
