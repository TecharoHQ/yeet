package sysupdate

import (
	"io/fs"
	"os"
	"testing"

	"github.com/TecharoHQ/yeet/internal/pkgmeta"
	"github.com/Xe/erofs"
)

func TestRequiredConfext(t *testing.T) {
	o := buildOptions(t, testSigningKey(t))
	o.Version = "v2026.12.31.1842"
	input := o.Image[:len(o.Image)-len("1.31.0_amd64.raw")] + o.Version + "_amd64_confext.raw"
	if err := os.Rename(o.Image, input); err != nil {
		t.Fatal(err)
	}
	o.Image = input
	o.Type = "confext"
	o.Required = true
	o.ExtensionRelease = &pkgmeta.ExtensionRelease{ID: "hydaelyn", Level: "1", Scope: "system"}
	r, e := Build(t.Context(), o)
	if e != nil {
		t.Fatal(e)
	}
	f, e := os.Open(r.ConfextPath)
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	img, e := erofs.Open(f)
	if e != nil {
		t.Fatal(e)
	}
	for name, want := range map[string]string{
		"etc/extension-release.d/extension-release.ingressd-updates":           "ID=hydaelyn\nCONFEXT_LEVEL=1\nCONFEXT_SCOPE=system\nEXTENSION_RELOAD_MANAGER=1\n",
		"etc/systemd/system/yeet-sysupdate@ingressd.service.d/activation.conf": "[Service]\nExecStartPost=/usr/lib/yeet/activate-confext %i\n",
	} {
		v, e := fs.ReadFile(img, name)
		if e != nil || string(v) != want {
			t.Errorf("%s: %q %v", name, v, e)
		}
	}
	if _, e := fs.ReadDir(img, "etc/systemd/system/yeet-required.target.requires"); e != nil {
		t.Fatal(e)
	}
}
