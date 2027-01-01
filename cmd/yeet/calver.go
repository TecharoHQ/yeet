package main

import (
	"fmt"
	"regexp"
	"time"

	"github.com/dop251/goja"
)

func registerCalver(vm *goja.Runtime) {
	vm.Set("calver", map[string]any{
		"now": func() string { return calendarVersion(time.Now()) },
		"at":  calverAt,
	})
}

func calendarVersion(t time.Time) string {
	return t.UTC().Format("v2006.01.02.1504")
}

// time.Parse also accepts single-digit hours, comma fractions and offsets
// with a 24th hour or 60th minute. Require the RFC3339 form here.
var calverTimestamp = regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(\.\d+)?(Z|[+-]([01]\d|2[0-3]):[0-5]\d)$`)

func calverAt(timestamp string) (string, error) {
	t, err := time.Parse(time.RFC3339, timestamp)
	if err != nil || !calverTimestamp.MatchString(timestamp) {
		return "", fmt.Errorf("calver.at: expected an RFC3339 timestamp with a timezone")
	}
	if year := t.UTC().Year(); year < 1 || year > 9999 {
		return "", fmt.Errorf("calver.at: UTC year outside 0001-9999")
	}
	return calendarVersion(t), nil
}
