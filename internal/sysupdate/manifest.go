package sysupdate

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/Masterminds/semver/v3"
)

var componentField = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.-]*$`)
var architectureField = regexp.MustCompile(`^[a-z0-9]+$`)
var versionField = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.+-]*$`)

func validateChannel(component, arch, baseURL string) error {
	if !componentField.MatchString(component) {
		return fmt.Errorf("invalid component %q", component)
	}
	if len("yeet-sysupdate@"+component+".service") > 255 {
		return fmt.Errorf("component %q produces a systemd service name longer than 255 bytes", component)
	}
	if !architectureField.MatchString(arch) {
		return fmt.Errorf("invalid architecture %q", arch)
	}
	u, err := url.Parse(baseURL)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.ContainsAny(baseURL, "\"'\\#") || strings.ContainsFunc(baseURL, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return fmt.Errorf("baseURL must be an absolute HTTPS URL without credentials, query, fragment, or whitespace")
	}
	return nil
}

func validateVersion(version string) error {
	if !versionField.MatchString(version) {
		return fmt.Errorf("invalid version field %q", version)
	}
	_, calendarErr := time.Parse("v2006.01.02.1504", version)
	if _, err := semver.NewVersion(version); err != nil && calendarErr != nil {
		return fmt.Errorf("invalid version %q: %w", version, err)
	}
	return nil
}

func imageVersion(name, component, arch string) (string, error) {
	prefix, suffix := component+"_", "_"+arch+".raw"
	if !strings.HasPrefix(name, prefix) || !strings.HasSuffix(name, suffix) {
		return "", fmt.Errorf("invalid channel image %q", name)
	}
	version := strings.TrimSuffix(strings.TrimPrefix(name, prefix), suffix)
	return version, validateVersion(version)
}

func hashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return "", err
	}
	if !st.Mode().IsRegular() {
		return "", fmt.Errorf("not a regular image: %s", path)
	}
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func localManifest(dir, component, arch string) (map[string]string, error) {
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, err
	}
	result := map[string]string{}
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".raw") {
			continue
		}
		if _, err := imageVersion(name, component, arch); err != nil {
			return nil, err
		}
		if entry.Type()&os.ModeSymlink != 0 || entry.IsDir() {
			return nil, fmt.Errorf("channel image must be a regular file: %s", name)
		}
		digest, err := hashFile(filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		result[name] = digest
	}
	return result, nil
}

func renderManifest(entries map[string]string) []byte {
	names := make([]string, 0, len(entries))
	for name := range entries {
		names = append(names, name)
	}
	sort.Strings(names)
	var b strings.Builder
	for _, name := range names {
		fmt.Fprintf(&b, "%s *%s\n", entries[name], name)
	}
	return []byte(b.String())
}

func readManifest(data []byte, component, arch string) (map[string]string, error) {
	result := map[string]string{}
	if len(data) == 0 || data[len(data)-1] != '\n' {
		return nil, fmt.Errorf("manifest must contain newline-terminated checksum lines")
	}
	for _, line := range strings.Split(strings.TrimSuffix(string(data), "\n"), "\n") {
		if len(line) < 67 || line[64:66] != " *" {
			return nil, fmt.Errorf("invalid binary checksum line")
		}
		hash, name := line[:64], line[66:]
		decoded, err := hex.DecodeString(hash)
		if err != nil || len(decoded) != sha256.Size || strings.ToLower(hash) != hash {
			return nil, fmt.Errorf("invalid SHA-256 digest")
		}
		if _, err := imageVersion(strings.TrimSuffix(name, releaseSuffix), component, arch); err != nil {
			return nil, err
		}
		if _, exists := result[name]; exists {
			return nil, fmt.Errorf("duplicate manifest image %q", name)
		}
		result[name] = hash
	}
	return result, nil
}
