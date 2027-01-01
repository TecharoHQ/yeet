package mkportable

import (
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"text/template"
	"time"

	"github.com/Masterminds/semver/v3"
	"github.com/TecharoHQ/yeet"
	"github.com/TecharoHQ/yeet/internal"
	"github.com/TecharoHQ/yeet/internal/mktarball"
	"github.com/TecharoHQ/yeet/internal/pkgmeta"
	"github.com/TecharoHQ/yeet/internal/verity"
	"github.com/Xe/erofs"
)

const confextReleaseTemplate = `ID=_any
VERSION_ID=_any
EXTENSION_RELOAD_MANAGER=1
`

const sysextReleaseTemplate = `ID=_any
VERSION_ID=_any
EXTENSION_RELOAD_MANAGER=1
ARCHITECTURE={{.Arch}}
`

func Confext(p pkgmeta.Package) (foutpath string, err error) {
	return ConfextTo(p, *internal.PackageDestDir)
}

// ConfextTo builds a confext in dest without changing the global package destination.
func ConfextTo(p pkgmeta.Package, dest string) (foutpath string, err error) {
	metadata := confextReleaseTemplate
	if r := p.ExtensionRelease; r != nil {
		valid := regexp.MustCompile("^[a-zA-Z0-9_.-]+$")
		if !valid.MatchString(r.ID) || !valid.MatchString(r.Level) || (r.Scope != "system" && r.Scope != "initrd" && r.Scope != "portable") {
			return "", fmt.Errorf("invalid confext extensionRelease")
		}
		metadata = fmt.Sprintf("ID=%s\nCONFEXT_LEVEL=%s\nCONFEXT_SCOPE=%s\nEXTENSION_RELOAD_MANAGER=1\n", r.ID, r.Level, r.Scope)
	}
	oldBuild := p.Build
	buildFunc := func(bi pkgmeta.BuildInput) {
		oldBuild(bi)

		if err := os.MkdirAll(filepath.Join(bi.Output, "etc", "extension-release.d"), 0755); err != nil {
			panic(err)
		}
		release := filepath.Join(bi.Output, "etc", "extension-release.d", "extension-release."+p.Name)
		if p.ExtensionRelease != nil {
			entries, err := os.ReadDir(filepath.Dir(release))
			if err != nil {
				panic(err)
			}
			for _, entry := range entries {
				if strings.HasPrefix(entry.Name(), "extension-release.") {
					panic(fmt.Errorf("extensionRelease conflicts with %q", entry.Name()))
				}
			}
		}
		if err := os.WriteFile(release, []byte(metadata), 0644); err != nil {
			panic(err)
		}
		if err := os.Chmod(release, 0644); err != nil {
			panic(err)
		}
	}

	p.Build = buildFunc

	return buildTo(p, "confext", dest)
}

// Maps GOARCH (key) to Systemd Architecture (value)
var goToSystemd = map[string]string{
	"amd64":    "x86-64",
	"386":      "x86",
	"arm":      "arm",
	"arm64":    "arm64",
	"loong64":  "loongarch64",
	"mips64":   "mips64",
	"mips64le": "mips64-le",
	"ppc64":    "ppc64",
	"ppc64le":  "ppc64-le",
	"riscv64":  "riscv64",
	"s390x":    "s390x",
}

func Sysext(p pkgmeta.Package) (foutpath string, err error) {
	if p.Goarch == "" && p.Verity {
		p.Goarch = runtime.GOARCH
	}
	oldBuild := p.Build
	buildFunc := func(bi pkgmeta.BuildInput) {
		oldBuild(bi)

		os.MkdirAll(filepath.Join(bi.Output, "usr", "lib", "extension-release.d"), 0755)
		fout, err := os.Create(filepath.Join(bi.Output, "usr", "lib", "extension-release.d", "extension-release."+p.Name))
		if err != nil {
			panic(err) // caught by upstream
		}
		defer fout.Close()

		if err := fout.Chmod(0644); err != nil {
			panic(err) // caught by upstream
		}

		t := template.Must(template.New("extension-release").Parse(sysextReleaseTemplate))
		if err := t.Execute(fout, map[string]string{
			"Arch": goToSystemd[p.Goarch],
		}); err != nil {
			panic(err) // caught by upstream
		}

		for _, d := range p.EmptyDirs {
			if err := os.MkdirAll(filepath.Join(bi.Output, d), 0755); err != nil {
				panic(err)
			}
		}

		for src, dst := range p.ConfigFiles {
			if err := mktarball.Copy(src, filepath.Join(bi.Output, dst)); err != nil {
				panic(err)
			}
		}

		for src, dst := range p.Documentation {
			if err := mktarball.Copy(src, filepath.Join(bi.Doc, dst)); err != nil {
				panic(err)
			}
		}

		for src, dst := range p.Files {
			if err := mktarball.Copy(src, filepath.Join(bi.Output, dst)); err != nil {
				panic(err)
			}
		}
	}

	p.Build = buildFunc

	return build(p, "sysext")
}

func Portable(p pkgmeta.Package) (foutpath string, err error) {
	oldBuild := p.Build
	buildFunc := func(bi pkgmeta.BuildInput) {
		oldBuild(bi)

		os.MkdirAll(filepath.Join(bi.Output, "usr", "lib"), 0755)
		release := filepath.Join(bi.Output, "usr", "lib", "os-release")
		if err := os.WriteFile(release, []byte(fmt.Sprintf("BUILD_ID=%s\nID=yeet-minimal\nPORTABLE_ID=%s\nPORTABLE_PRETTY_NAME=%s\nPRETTY_NAME=Yeet Minimal\n", yeet.Version, p.Name, p.Name)), 0444); err != nil {
			panic(err)
		}
		if err := os.Chmod(release, 0444); err != nil {
			panic(err)
		}

		os.MkdirAll(filepath.Join(bi.Output, "etc"), 0755)
		os.WriteFile(filepath.Join(bi.Output, "etc", "resolv.conf"), nil, 0444)
		os.WriteFile(filepath.Join(bi.Output, "etc", "machine-id"), nil, 0444)
		os.MkdirAll(filepath.Join(bi.Output, "etc"), 0755)
		os.MkdirAll(filepath.Join(bi.Output, "proc"), 0755)
		os.MkdirAll(filepath.Join(bi.Output, "sys"), 0755)
		os.MkdirAll(filepath.Join(bi.Output, "dev"), 0755)
		os.MkdirAll(filepath.Join(bi.Output, "run"), 0755)
		os.MkdirAll(filepath.Join(bi.Output, "tmp"), 0755)
		os.MkdirAll(filepath.Join(bi.Output, "var", "tmp"), 0755)

		for _, d := range p.EmptyDirs {
			if err := os.MkdirAll(filepath.Join(bi.Output, d), 0755); err != nil {
				panic(err)
			}
		}

		for src, dst := range p.ConfigFiles {
			if err := mktarball.Copy(src, filepath.Join(bi.Output, dst)); err != nil {
				panic(err)
			}
		}

		for src, dst := range p.Documentation {
			if err := mktarball.Copy(src, filepath.Join(bi.Doc, dst)); err != nil {
				panic(err)
			}
		}

		for src, dst := range p.Files {
			if err := mktarball.Copy(src, filepath.Join(bi.Output, dst)); err != nil {
				panic(err)
			}
		}
	}

	p.Build = buildFunc

	return build(p, "portable")
}

func build(p pkgmeta.Package, method string) (foutpath string, err error) {
	return buildTo(p, method, *internal.PackageDestDir)
}

func buildTo(p pkgmeta.Package, method, dest string) (foutpath string, err error) {
	defer func() {
		if r := recover(); r != nil {
			if recovered, ok := r.(error); ok {
				err = recovered
				slog.Error("mkportable: error while building", "err", err)
			} else {
				err = fmt.Errorf("%v", r)
				slog.Error("mkportable: error while building", "err", err)
			}
		}
	}()

	if p.Goarch == "" && p.Verity {
		p.Goarch = runtime.GOARCH
	}
	if p.Verity {
		dest = filepath.Join(dest, "verity")
	}
	if err := os.MkdirAll(dest, 0755); err != nil {
		return "", err
	}
	os.WriteFile(filepath.Join(dest, ".gitignore"), []byte("*\n!.gitignore"), 0644)

	if p.Version == "" {
		p.Version = internal.GitVersion()
	}

	_, calendarErr := time.Parse("v2006.01.02.1504", p.Version)
	if _, err := semver.NewVersion(p.Version); err != nil && calendarErr != nil {
		return "", fmt.Errorf("invalid version %q: %w", p.Version, err)
	}

	if p.Platform == "" {
		p.Platform = "linux"
	}

	foutpath = filepath.Join(dest, fmt.Sprintf("%s_%s_%s_%s.raw", p.Name, p.Version, p.Goarch, method))
	target := foutpath
	var opts verity.Options
	var stage string
	if p.Verity {
		opts.Metadata = verity.Metadata{Name: p.Name, Version: p.Version, Goarch: p.Goarch, Class: method}
		if err = opts.Metadata.Validate(); err != nil {
			return "", err
		}
		opts.Identity, err = verity.LoadIdentity()
		if err != nil {
			return "", err
		}
		stage, err = os.MkdirTemp(dest, ".verity-")
		if err != nil {
			return "", err
		}
		defer os.RemoveAll(stage)
		target = filepath.Join(stage, "filesystem")
	}
	workspace, err := os.MkdirTemp("", "yeet-mkportable")
	if err != nil {
		return "", fmt.Errorf("mkportable: can't make temporary directory: %w", err)
	}
	defer os.RemoveAll(workspace)
	// EROFS inherits the root mode. Keep the enclosing workspace private.
	dir := filepath.Join(workspace, "root")
	if err := os.Mkdir(dir, 0755); err != nil {
		return "", err
	}
	if err := os.Chmod(dir, 0755); err != nil {
		return "", err
	}

	cgoEnabled := os.Getenv("CGO_ENABLED")
	defer func() {
		os.Setenv("GOARCH", runtime.GOARCH)
		os.Setenv("GOOS", runtime.GOOS)
		os.Setenv("CGO_ENABLED", cgoEnabled)
	}()
	os.Setenv("GOARCH", p.Goarch)
	os.Setenv("GOOS", p.Platform)
	os.Setenv("CGO_ENABLED", "0")

	bi := pkgmeta.BuildInput{
		Output:  dir,
		Bin:     filepath.Join(dir, "usr", "bin"),
		Doc:     filepath.Join(dir, "usr", "share", "doc", p.Name),
		Etc:     filepath.Join(dir, "etc", p.Name),
		Man:     filepath.Join(dir, "usr", "share", "man"),
		Systemd: filepath.Join(dir, "usr", "lib", "systemd", "system"),
	}

	p.Build(bi)

	fout, err := os.Create(target)
	if err != nil {
		return "", err
	}
	defer fout.Close()

	fsOpts := []erofs.BuildOption{
		erofs.WithBlockSize(12),
		erofs.WithEpoch(internal.SourceEpoch()),
		erofs.WithCompression(erofs.CompressionAutoLZ4),
	}

	b := erofs.NewBuilder(fout, fsOpts...)
	dirFS := imageSourceFS{os.DirFS(dir).(fs.ReadLinkFS), p.ImageModes}

	if err := b.AddFromFS(dirFS); err != nil {
		return "", err
	}

	if err := b.Build(); err != nil {
		return "", err
	}

	if p.Verity {
		if _, err = fout.Seek(0, io.SeekStart); err != nil {
			return "", err
		}
		if err = verity.BuildFile(stage, foutpath, fout, opts); err != nil {
			return "", err
		}
	}
	slog.Info("built package", "name", p.Name, "arch", p.Goarch, "version", p.Version, "path", foutpath)
	return foutpath, nil
}

// imageSourceFS preserves Linux symlink targets when building on Windows.
type imageSourceFS struct {
	fs.ReadLinkFS
	modes map[string]fs.FileMode
}

type imageFileInfo struct {
	fs.FileInfo
	mode fs.FileMode
}

func (i imageFileInfo) Mode() fs.FileMode { return i.mode }

// Apply target permissions at serialization time even on hosts without Unix modes.
func (f imageSourceFS) ReadDir(dir string) ([]fs.DirEntry, error) {
	entries, err := fs.ReadDir(f.ReadLinkFS, dir)
	if err != nil || len(f.modes) == 0 {
		return entries, err
	}
	for i, entry := range entries {
		name := path.Join(dir, entry.Name())
		mode, ok := f.modes[name]
		if !ok {
			continue
		}
		if !entry.Type().IsRegular() || mode != mode.Perm() {
			return nil, fmt.Errorf("invalid image mode override for %q", name)
		}
		info, err := entry.Info()
		if err != nil {
			return nil, err
		}
		entries[i] = fs.FileInfoToDirEntry(imageFileInfo{info, mode})
	}
	return entries, nil
}

func (f imageSourceFS) ReadLink(name string) (string, error) {
	target, err := f.ReadLinkFS.ReadLink(name)
	return filepath.ToSlash(target), err
}
