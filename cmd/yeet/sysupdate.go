package main

import (
	"context"

	"github.com/TecharoHQ/yeet/internal/sysupdate"
	"github.com/dop251/goja"
)

func registerSysupdate(ctx context.Context, vm *goja.Runtime) {
	vm.Set("sysupdate", map[string]any{
		"build":   func(o sysupdate.BuildOptions) (sysupdate.Release, error) { return sysupdate.Build(ctx, o) },
		"publish": func(o sysupdate.PublishOptions) (sysupdate.Published, error) { return sysupdate.Publish(ctx, o) },
	})
}
