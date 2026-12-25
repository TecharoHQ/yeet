package main

import (
	"context"
	"strings"
	"testing"

	"github.com/TecharoHQ/yeet/internal/sysupdate"
	"github.com/dop251/goja"
)

func TestSysupdateBinding(t *testing.T) {
	vm := goja.New()
	vm.SetFieldNameMapper(goja.TagFieldNameMapper("json", true))
	registerSysupdate(context.Background(), vm)
	if _, err := vm.RunString(`if (typeof sysupdate.build !== "function" || typeof sysupdate.publish !== "function") throw "missing bindings";`); err != nil {
		t.Fatal(err)
	}
	if _, err := vm.RunString(`sysupdate.build({component: "../escape"})`); err == nil {
		t.Fatal("expected JavaScript build error")
	}
	if _, err := vm.RunString(`sysupdate.build({type: "portable"})`); err == nil || !strings.Contains(err.Error(), `unsupported sysupdate type "portable"`) {
		t.Fatalf("expected JavaScript type validation error, got %v", err)
	}
	var build sysupdate.BuildOptions
	vm.Set("inspectBuild", func(o sysupdate.BuildOptions) { build = o })
	if _, err := vm.RunString(`inspectBuild({component: "ingressd", type: "sysext", verity: true})`); err != nil {
		t.Fatal(err)
	}
	if !build.Verity || build.Component != "ingressd" || build.Type != "sysext" {
		t.Fatalf("build mapping: %+v", build)
	}
	var received sysupdate.PublishOptions
	vm.Set("inspectPublish", func(o sysupdate.PublishOptions) { received = o })
	vm.Set("release", sysupdate.Release{VerityImage: "ingressd_1.0.0_amd64.raw", ChannelDir: "out/channel", ConfextPath: "out/bootstrap.raw", Component: "ingressd", Goarch: "amd64", BaseURL: "https://example.org/stable"})
	if _, err := vm.RunString(`inspectPublish({...release, destination: "s3://bucket/stable", signingFingerprint: "fingerprint"})`); err != nil {
		t.Fatal(err)
	}
	if received.VerityImage != "ingressd_1.0.0_amd64.raw" || received.Component != "ingressd" || received.ChannelDir != "out/channel" || received.BaseURL != "https://example.org/stable" || received.Destination != "s3://bucket/stable" || received.SigningFingerprint != "fingerprint" {
		t.Fatalf("mapping: %+v", received)
	}
}
