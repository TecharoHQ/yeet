// Package sysupdate builds signed systemd-sysupdate channels and bootstrap confexts.
package sysupdate

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/TecharoHQ/yeet/internal/mkportable"
	"github.com/TecharoHQ/yeet/internal/pkgmeta"
)

type BuildOptions struct {
	Component          string `json:"component"`
	Version            string `json:"version"`
	Goarch             string `json:"goarch"`
	Image              string `json:"image"`
	Type               string `json:"type,omitempty"`
	BaseURL            string `json:"baseURL"`
	OutputDir          string `json:"outputDir"`
	SigningFingerprint string `json:"signingFingerprint"`
}

type Release struct {
	ChannelDir  string `json:"channelDir"`
	ConfextPath string `json:"confextPath"`
	Component   string `json:"component"`
	Goarch      string `json:"goarch"`
	BaseURL     string `json:"baseURL"`
}

// Build creates a signed channel without publishing or activating the image.
func Build(ctx context.Context, o BuildOptions) (Release, error) {
	if o.Type != "" && o.Type != "sysext" {
		return Release{}, fmt.Errorf("unsupported sysupdate type %q: omit type for staging only or use %q", o.Type, "sysext")
	}
	if err := validateChannel(o.Component, o.Goarch, o.BaseURL); err != nil {
		return Release{}, err
	}
	if err := validateVersion(o.Version); err != nil {
		return Release{}, err
	}
	if _, err := normalizeFingerprint(o.SigningFingerprint); err != nil {
		return Release{}, err
	}
	if o.OutputDir == "" || o.Image == "" {
		return Release{}, fmt.Errorf("outputDir and image are required")
	}
	output, err := filepath.Abs(o.OutputDir)
	if err != nil {
		return Release{}, err
	}
	r := Release{ChannelDir: filepath.Join(output, o.Component, o.Goarch), ConfextPath: filepath.Join(output, "bootstrap", o.Component, o.Goarch, o.Component+"-updates.raw"), Component: o.Component, Goarch: o.Goarch, BaseURL: strings.TrimRight(o.BaseURL, "/")}
	if err := os.MkdirAll(r.ChannelDir, 0755); err != nil {
		return Release{}, err
	}
	lockPath := filepath.Join(r.ChannelDir, ".sysupdate.lock")
	lock, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return Release{}, fmt.Errorf("lock channel (another build or publish may be running): %w", err)
	}
	lock.Close()
	defer os.Remove(lockPath)
	pending, err := os.ReadDir(r.ChannelDir)
	if err != nil {
		return Release{}, err
	}
	for _, entry := range pending {
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), ".publish-") {
			continue
		}
		_, err := os.Stat(filepath.Join(r.ChannelDir, entry.Name(), "transaction.json"))
		if err == nil {
			return Release{}, fmt.Errorf("pending publication; retry sysupdate.publish before building again")
		}
		if !os.IsNotExist(err) {
			return Release{}, err
		}
	}
	stage, err := os.MkdirTemp(output, ".sysupdate-build-")
	if err != nil {
		return Release{}, err
	}
	defer os.RemoveAll(stage)
	name := o.Component + "_" + o.Version + "_" + o.Goarch + ".raw"
	image := filepath.Join(stage, name)
	if err := copyImage(o.Image, image); err != nil {
		return Release{}, err
	}
	digest, err := hashFile(image)
	if err != nil {
		return Release{}, err
	}
	entries, err := localManifest(r.ChannelDir, o.Component, o.Goarch)
	if err != nil {
		return Release{}, err
	}
	if old, exists := entries[name]; exists && old != digest {
		return Release{}, fmt.Errorf("immutable image %s already exists with different bytes", name)
	}
	entries[name] = digest
	manifest := filepath.Join(stage, "SHA256SUMS")
	signature := manifest + ".gpg"
	if err := os.WriteFile(manifest, renderManifest(entries), 0644); err != nil {
		return Release{}, err
	}
	publicKey, err := exportPublicKey(ctx, o.SigningFingerprint)
	if err != nil {
		return Release{}, err
	}
	// Build the confext before prompting for a signing key.
	confext, err := mkportable.ConfextTo(pkgmeta.Package{Name: o.Component + "-updates", Version: o.Version, Goarch: o.Goarch, Platform: "linux", Build: func(bi pkgmeta.BuildInput) {
		path := filepath.Join(bi.Output, "etc", "sysupdate."+o.Component+".d", "10-image.transfer")
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			panic(err)
		}
		if err := os.WriteFile(path, []byte(transfer(o.Component, o.Goarch, r.BaseURL)), 0644); err != nil {
			panic(err)
		}
		keyPath := filepath.Join(bi.Output, "etc", "yeet", "keys", o.Component+".gpg")
		if err := os.MkdirAll(filepath.Dir(keyPath), 0755); err != nil {
			panic(err)
		}
		if err := os.WriteFile(keyPath, publicKey, 0644); err != nil {
			panic(err)
		}
		timerDir := filepath.Join(bi.Output, "etc", "systemd", "system", "timers.target.wants")
		if err := os.MkdirAll(timerDir, 0755); err != nil {
			panic(err)
		}
		// The host supplies this template; the link is dangling in the build tree.
		if err := os.Symlink("/usr/lib/systemd/system/yeet-sysupdate@.timer", filepath.Join(timerDir, "yeet-sysupdate@"+o.Component+".timer")); err != nil {
			panic(err)
		}
		initialUpdatePath := filepath.Join(bi.Output, "etc", "systemd", "system", "yeet-sysupdate@"+o.Component+".timer.d", "initial-update.conf")
		if err := os.MkdirAll(filepath.Dir(initialUpdatePath), 0755); err != nil {
			panic(err)
		}
		if err := os.WriteFile(initialUpdatePath, []byte("[Timer]\nOnActiveSec=1s\nRandomizedDelaySec=0\n"), 0644); err != nil {
			panic(err)
		}
		if o.Type == "sysext" {
			activationPath := filepath.Join(bi.Output, "etc", "systemd", "system", "yeet-sysupdate@"+o.Component+".service.d", "activation.conf")
			if err := os.MkdirAll(filepath.Dir(activationPath), 0755); err != nil {
				panic(err)
			}
			// Do not ignore helper failures: activation is part of the update job.
			if err := os.WriteFile(activationPath, []byte("[Service]\nExecStartPost=/usr/lib/yeet/activate-sysext %i\n"), 0644); err != nil {
				panic(err)
			}
			servicePath := filepath.Join(bi.Output, "etc", "systemd", "system", "systemd-sysext.service.d", "99-"+o.Component+".conf")
			if err := os.MkdirAll(filepath.Dir(servicePath), 0755); err != nil {
				panic(err)
			}
			serviceStart := fmt.Sprintf("[Service]\nExecStartPost=/usr/bin/systemctl --no-block start %s.service\n", o.Component)
			if err := os.WriteFile(servicePath, []byte(serviceStart), 0644); err != nil {
				panic(err)
			}
		}
	}}, filepath.Join(stage, "confext"))
	if err != nil {
		return Release{}, fmt.Errorf("build bootstrap confext: %w", err)
	}
	if _, err := hashFile(confext); err != nil {
		return Release{}, fmt.Errorf("bootstrap image: %w", err)
	}
	if err := sign(ctx, o.SigningFingerprint, manifest, signature); err != nil {
		return Release{}, err
	}
	if err := verify(ctx, o.SigningFingerprint, manifest, signature); err != nil {
		return Release{}, err
	}
	files := []installFile{{image, filepath.Join(r.ChannelDir, name)}, {confext, r.ConfextPath}, {signature, filepath.Join(r.ChannelDir, "SHA256SUMS.gpg")}, {manifest, filepath.Join(r.ChannelDir, "SHA256SUMS")}}
	if err := installFiles(stage, files); err != nil {
		return Release{}, err
	}
	return r, nil
}

func transfer(component, arch, baseURL string) string {
	source := strings.ReplaceAll(strings.TrimRight(baseURL, "/")+"/"+component+"/"+arch, "%", "%%")
	return fmt.Sprintf("[Transfer]\nVerify=yes\n\n[Source]\nType=url-file\nPath=%s\nMatchPattern=%s_@v_%s.raw\n\n[Target]\nType=regular-file\nPath=/var/lib/yeet/%s\nMatchPattern=%s_@v_%s.raw\nCurrentSymlink=/var/lib/yeet/%s/current\nInstancesMax=2\nMode=0644\n", source, component, arch, component, component, arch, component)
}

func copyImage(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	st, err := in.Stat()
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() {
		return fmt.Errorf("input must be a regular image: %s", src)
	}
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}

type installFile struct{ src, dst string }

// installFiles rolls back ordinary filesystem errors. Publication is separately
// serialized; this is not a crash-atomic transaction across the two directories.
func installFiles(stage string, files []installFile) (err error) {
	type previous struct {
		destination, backup string
		installed           bool
	}
	var changes []previous
	defer func() {
		if err == nil {
			return
		}
		for i := len(changes) - 1; i >= 0; i-- {
			change := changes[i]
			if change.installed {
				if e := os.Remove(change.destination); e != nil {
					err = fmt.Errorf("%w; rollback removal: %v", err, e)
				}
			}
			if change.backup != "" {
				if e := os.Rename(change.backup, change.destination); e != nil {
					err = fmt.Errorf("%w; rollback restore: %v", err, e)
				}
			}
		}
	}()
	for i, file := range files {
		if err = os.MkdirAll(filepath.Dir(file.dst), 0755); err != nil {
			return err
		}
		change := previous{destination: file.dst}
		if st, e := os.Lstat(file.dst); e == nil {
			if !st.Mode().IsRegular() {
				return fmt.Errorf("destination is not a regular file: %s", file.dst)
			}
			change.backup = filepath.Join(stage, fmt.Sprintf("backup-%d", i))
			if err = os.Rename(file.dst, change.backup); err != nil {
				return err
			}
		} else if !os.IsNotExist(e) {
			return e
		}
		changes = append(changes, change)
		if err = os.Rename(file.src, file.dst); err != nil {
			return err
		}
		changes[len(changes)-1].installed = true
	}
	return nil
}
