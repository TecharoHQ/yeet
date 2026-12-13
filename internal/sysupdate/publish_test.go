package sysupdate

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDestination(t *testing.T) {
	for _, input := range []string{"https://bucket/path", "s3:///path", "s3://bucket/a/../b", "s3://bucket/a?x=y", "s3://user@bucket/a", "s3://bucket/a%2fb"} {
		if _, _, err := parseDestination(input); err == nil {
			t.Errorf("accepted %q", input)
		}
	}
	bucket, prefix, err := parseDestination("s3://releases/stable/")
	if err != nil || bucket != "releases" || prefix != "stable" {
		t.Fatalf("%q %q %v", bucket, prefix, err)
	}
}

type memoryStore struct {
	objects map[string][]byte
	writes  []string
	fail    string
}

func (s *memoryStore) get(_ context.Context, key string) (io.ReadCloser, error) {
	b, ok := s.objects[key]
	if !ok {
		return nil, errObjectMissing
	}
	return io.NopCloser(strings.NewReader(string(b))), nil
}
func (s *memoryStore) put(_ context.Context, key string, r io.Reader, size int64, cache string, exclusive bool) error {
	if key == s.fail {
		return fmt.Errorf("injected upload failure")
	}
	if _, ok := s.objects[key]; ok && exclusive {
		return errObjectExists
	}
	b, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	s.objects[key] = b
	s.writes = append(s.writes, key)
	return nil
}
func (s *memoryStore) lock(_ context.Context, key, token string) (bool, error) {
	if string(s.objects[key]) == token {
		return false, nil
	}
	if len(s.objects[key]) > 0 {
		return false, fmt.Errorf("locked")
	}
	s.objects[key] = []byte(token)
	s.writes = append(s.writes, key)
	return true, nil
}
func (s *memoryStore) unlock(_ context.Context, key, token string) error {
	if len(s.objects[key]) > 0 && string(s.objects[key]) != token {
		return fmt.Errorf("wrong owner")
	}
	s.objects[key] = nil
	return nil
}

func TestImmutableUpload(t *testing.T) {
	s := &memoryStore{objects: map[string][]byte{}}
	file := filepath.Join(t.TempDir(), "image.raw")
	os.WriteFile(file, []byte("image"), 0600)
	sum := fmt.Sprintf("%x", sha256.Sum256([]byte("image")))
	if err := uploadImage(t.Context(), s, "image.raw", file, sum); err != nil {
		t.Fatal(err)
	}
	if err := uploadImage(t.Context(), s, "image.raw", file, sum); err != nil {
		t.Fatal(err)
	}
	if len(s.writes) != 1 {
		t.Fatal(s.writes)
	}
	s.objects["image.raw"] = []byte("different")
	if err := uploadImage(t.Context(), s, "image.raw", file, sum); err == nil {
		t.Fatal("overwrote immutable image")
	}
	os.WriteFile(file, []byte("changed locally"), 0600)
	if err := uploadImage(t.Context(), s, "new.raw", file, sum); err == nil {
		t.Fatal("uploaded changed local image")
	}
}

func TestPublishMergeRetryAndLock(t *testing.T) {
	key := testSigningKey(t)
	o := buildOptions(t, key)
	r, err := Build(t.Context(), o)
	if err != nil {
		t.Fatal(err)
	}
	s := &memoryStore{objects: map[string][]byte{}}
	public := func(ctx context.Context, url string, want []byte) error {
		k := strings.TrimPrefix(url, "https://updates.example.org/")
		if string(s.objects[k]) != string(want) {
			return fmt.Errorf("public mismatch %s", url)
		}
		return nil
	}
	p := PublishOptions{Release: r, Destination: "s3://bucket/stable", SigningFingerprint: key}
	if _, err := publish(t.Context(), p, s, public); err != nil {
		t.Fatal(err)
	}
	oldManifest := string(s.objects["stable/ingressd/amd64/SHA256SUMS"])
	// A fresh local channel must retain the remote release.
	o2 := buildOptions(t, key)
	o2.Version = "1.32.0"
	os.WriteFile(o2.Image, []byte("second"), 0644)
	r2, err := Build(t.Context(), o2)
	if err != nil {
		t.Fatal(err)
	}
	p.Release = r2
	s.fail = "stable/ingressd/amd64/SHA256SUMS"
	if _, err := publish(t.Context(), p, s, public); err == nil {
		t.Fatal("expected interrupted metadata upload")
	}
	sig := string(s.objects["stable/ingressd/amd64/SHA256SUMS.gpg"])
	if string(s.objects["stable/ingressd/amd64/SHA256SUMS"]) != oldManifest {
		t.Fatal("changed manifest before injected failure")
	}
	// Another checkout cannot acquire the interrupted writer's lock.
	pOther := p
	pOther.Release = r
	if _, err := publish(t.Context(), pOther, s, public); err == nil {
		t.Fatal("concurrent publisher passed lock")
	}
	// Resume without GPG: the exact signed pair must already be persisted.
	s.fail = ""
	originalPath := os.Getenv("PATH")
	t.Setenv("PATH", t.TempDir())
	if _, err := publish(t.Context(), p, s, public); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", originalPath)
	if string(s.objects["stable/ingressd/amd64/SHA256SUMS.gpg"]) != sig {
		t.Fatal("resigned on retry")
	}
	manifest := string(s.objects["stable/ingressd/amd64/SHA256SUMS"])
	if !strings.Contains(manifest, "1.31.0") || !strings.Contains(manifest, "1.32.0") {
		t.Fatal(manifest)
	}
	if len(s.objects["stable/ingressd/amd64/.sysupdate.lock"]) != 0 {
		t.Fatal("lock not released")
	}
	imagePos, sigPos := -1, -1
	for i, k := range s.writes {
		if strings.HasSuffix(k, "ingressd_1.32.0_amd64.raw") {
			imagePos = i
		}
		if strings.HasSuffix(k, "SHA256SUMS.gpg") {
			sigPos = i
		}
	}
	if imagePos < 0 || sigPos <= imagePos {
		t.Fatal(s.writes)
	}
}

func TestPublishRejectsInvalidRemoteSignature(t *testing.T) {
	key := testSigningKey(t)
	o := buildOptions(t, key)
	r, err := Build(t.Context(), o)
	if err != nil {
		t.Fatal(err)
	}
	s := &memoryStore{objects: map[string][]byte{"stable/ingressd/amd64/SHA256SUMS": []byte("tampered"), "stable/ingressd/amd64/SHA256SUMS.gpg": []byte("invalid signature")}}
	_, err = publish(t.Context(), PublishOptions{Release: r, Destination: "s3://bucket/stable", SigningFingerprint: key}, s, func(context.Context, string, []byte) error { return nil })
	if err == nil {
		t.Fatal("accepted invalid remote signature")
	}
	for _, k := range s.writes {
		if !strings.HasSuffix(k, ".sysupdate.lock") {
			t.Fatalf("published before verification: %s", k)
		}
	}
}

func TestPublishRecoveryRejectsChangedLocalImages(t *testing.T) {
	key := testSigningKey(t)
	o := buildOptions(t, key)
	r, err := Build(t.Context(), o)
	if err != nil {
		t.Fatal(err)
	}
	s := &memoryStore{objects: map[string][]byte{}, fail: "stable/ingressd/amd64/SHA256SUMS"}
	p := PublishOptions{Release: r, Destination: "s3://bucket/stable", SigningFingerprint: key}
	check := func(context.Context, string, []byte) error { return nil }
	if _, err := publish(t.Context(), p, s, check); err == nil {
		t.Fatal("expected failure")
	}
	s.fail = ""
	os.WriteFile(filepath.Join(r.ChannelDir, "ingressd_1.32.0_amd64.raw"), []byte("new version"), 0644)
	if _, err := publish(t.Context(), p, s, check); err == nil || !strings.Contains(err.Error(), "local images changed") {
		t.Fatalf("expected changed-input error, got %v", err)
	}
}

func TestPublishPublicFailureRetainsPair(t *testing.T) {
	key := testSigningKey(t)
	o := buildOptions(t, key)
	r, err := Build(t.Context(), o)
	if err != nil {
		t.Fatal(err)
	}
	s := &memoryStore{objects: map[string][]byte{}}
	p := PublishOptions{Release: r, Destination: "s3://bucket/stable", SigningFingerprint: key}
	if _, err := publish(t.Context(), p, s, func(context.Context, string, []byte) error { return fmt.Errorf("stale CDN") }); err == nil {
		t.Fatal("accepted stale public metadata")
	}
	sig := string(s.objects["stable/ingressd/amd64/SHA256SUMS.gpg"])
	if len(s.objects["stable/ingressd/amd64/.sysupdate.lock"]) == 0 {
		t.Fatal("released failed publication")
	}
	if _, err := publish(t.Context(), p, s, func(context.Context, string, []byte) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if string(s.objects["stable/ingressd/amd64/SHA256SUMS.gpg"]) != sig {
		t.Fatal("changed signed pair")
	}
}
