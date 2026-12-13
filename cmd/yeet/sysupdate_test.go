package main

import (
	"context"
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
	var received sysupdate.PublishOptions
	vm.Set("inspectPublish", func(o sysupdate.PublishOptions) { received = o })
	vm.Set("release", sysupdate.Release{ChannelDir: "out/channel", ConfextPath: "out/bootstrap.raw", Component: "ingressd", Goarch: "amd64", BaseURL: "https://example.org/stable"})
	if _, err := vm.RunString(`inspectPublish({...release, destination: "s3://bucket/stable", signingFingerprint: "fingerprint"})`); err != nil {
		t.Fatal(err)
	}
	if received.Component != "ingressd" || received.ChannelDir != "out/channel" || received.BaseURL != "https://example.org/stable" || received.Destination != "s3://bucket/stable" || received.SigningFingerprint != "fingerprint" {
		t.Fatalf("mapping: %+v", received)
	}
}
