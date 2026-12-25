package sysupdate

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TecharoHQ/yeet/internal/mkportable"
	"github.com/TecharoHQ/yeet/internal/pkgmeta"
	"github.com/TecharoHQ/yeet/internal/verity/veritytest"
)

func TestSignedGPTChannel(t *testing.T) {
	key := testSigningKey(t)
	veritytest.Identity(t)
	o := buildOptions(t, key)
	legacy, err := Build(t.Context(), o)
	if err != nil {
		t.Fatal(err)
	}
	oldBootstrap, err := hashFile(legacy.ConfextPath)
	if err != nil {
		t.Fatal(err)
	}
	input := o.Image
	o.Verity = true
	if _, err := Build(t.Context(), o); err == nil {
		t.Fatal("accepted unsigned input")
	}
	path, err := mkportable.ConfextTo(pkgmeta.Package{Name: o.Component, Version: o.Version, Goarch: o.Goarch, Verity: true, Build: func(pkgmeta.BuildInput) {}}, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	o.Image = path
	o.Verity = false
	if _, err = Build(t.Context(), o); err == nil {
		t.Fatal("accepted GPT in legacy channel")
	}
	o.Verity = true
	r, err := Build(t.Context(), o)
	if err != nil {
		t.Fatal(err)
	}
	s := &memoryStore{objects: map[string][]byte{}}
	p := PublishOptions{Release: r, Destination: "s3://bucket/stable", SigningFingerprint: key}
	public := func(_ context.Context, url string, want []byte) error {
		if string(s.objects[strings.TrimPrefix(url, "https://updates.example.org/")]) != string(want) {
			return fmt.Errorf("public mismatch")
		}
		return nil
	}

	if _, err = publish(t.Context(), p, s, public); err == nil || !strings.Contains(err.Error(), "missing target approval") {
		t.Fatalf("missing approval: %v", err)
	}
	for _, k := range s.writes {
		if !strings.HasSuffix(k, ".lock") {
			t.Fatal(k)
		}
	}
	raw := filepath.Join(r.ChannelDir, r.VerityImage)
	if err = sign(t.Context(), key, raw+releaseSuffix, raw+releaseSuffix+".gpg"); err != nil {
		t.Fatal(err)
	}
	boot, err := os.ReadFile(r.ConfextPath)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(r.ConfextPath, append(boot, 0), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err = publish(t.Context(), p, s, public); err == nil || !strings.Contains(err.Error(), "does not match disks") {
		t.Fatalf("wrong bootstrap: %v", err)
	}
	if err = os.WriteFile(r.ConfextPath, boot, 0644); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(r.ChannelDir, "ingressd_9.9.9_amd64.raw"), []byte("unexpected"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = publish(t.Context(), p, s, public); err != nil {
		t.Fatal(err)
	}
	remote := "stable/verity/ingressd/amd64/" + r.VerityImage
	for _, k := range []string{remote, remote + releaseSuffix, remote + releaseSuffix + ".gpg", "stable/verity/bootstrap/ingressd/amd64/ingressd-updates.raw"} {
		if len(s.objects[k]) == 0 {
			t.Fatal(k)
		}
	}
	if strings.Contains(string(s.objects["stable/verity/ingressd/amd64/SHA256SUMS"]), "9.9.9") {
		t.Fatal("unexpected local artifact signed")
	}
	if sum, err := hashFile(legacy.ConfextPath); err != nil || sum != oldBootstrap {
		t.Fatal("legacy bootstrap changed")
	}
	o.Image, o.Verity = input, false
	p.Release, err = Build(t.Context(), o)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = publish(t.Context(), p, s, public); err != nil {
		t.Fatal(err)
	}
}
