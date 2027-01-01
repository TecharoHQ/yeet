package main

import (
	"testing"
	"time"

	"github.com/dop251/goja"
)

func TestCalver(t *testing.T) {
	vm := goja.New()
	registerCalver(vm)
	for input, want := range map[string]string{
		"2026-12-31T18:42:00Z":          "v2026.12.31.1842",
		"2026-12-31T23:30:00-05:00":     "v2027.01.01.0430",
		"2024-03-01T00:15:59.999+01:00": "v2024.02.29.2315",
		"2026-02-01T00:05:59Z":          "v2026.02.01.0005",
	} {
		got, err := vm.RunString(`calver.at("` + input + `")`)
		if err != nil || got.String() != want {
			t.Errorf("calver.at(%q) = %v, %v, want %q", input, got, err, want)
		}
	}
	for _, input := range []string{
		"", "2025-02-29T00:00:00Z", "2026-12-31T18:42:00",
		"2026-12-31T18:42:00+24:00", "2026-12-31T18:42:00+00:60",
		"2026-12-31T8:42:00Z", "2026-12-31T08:42:00,123Z",
		"9999-12-31T23:30:00-05:00",
	} {
		if _, err := vm.RunString(`calver.at("` + input + `")`); err == nil {
			t.Errorf("calver.at(%q) succeeded", input)
		}
	}
	before := calendarVersion(time.Now())
	got, err := vm.RunString("calver.now()")
	after := calendarVersion(time.Now())
	if err != nil || (got.String() != before && got.String() != after) {
		t.Errorf("calver.now() = %v, %v, want %q or %q", got, err, before, after)
	}
}
