package mkportable

import (
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"text/template"

	"github.com/Masterminds/semver/v3"
	"github.com/TecharoHQ/yeet"
	"github.com/TecharoHQ/yeet/internal"
	"github.com/TecharoHQ/yeet/internal/mktarball"
	"github.com/TecharoHQ/yeet/internal/pkgmeta"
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
	oldBuild := p.Build
	buildFunc := func(bi pkgmeta.BuildInput) {
		oldBuild(bi)

		if err := os.MkdirAll(filepath.Join(bi.Output, "etc", "extension-release.d"), 0755); err != nil {
			panic(err)
		}
		if err := os.WriteFile(filepath.Join(bi.Output, "etc", "extension-release.d", "extension-release."+p.Name), []byte(confextReleaseTemplate), 0644); err != nil {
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
	oldBuild := p.Build
	buildFunc := func(bi pkgmeta.BuildInput) {
		oldBuild(bi)

		os.MkdirAll(filepath.Join(bi.Output, "usr", "lib", "extension-release.d"), 0755)
		fout, err := os.Create(filepath.Join(bi.Output, "usr", "lib", "extension-release.d", "extension-release."+p.Name))
		if err != nil {
			panic(err) // caught by upstream
		}
		defer fout.Close()

		if err := fout.Chmod(0666); err != nil {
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
		os.WriteFile(filepath.Join(bi.Output, "usr", "lib", "os-release"), []byte(fmt.Sprintf("BUILD_ID=%s\nID=yeet-minimal\nPORTABLE_ID=%s\nPORTABLE_PRETTY_NAME=%s\nPRETTY_NAME=Yeet Minimal\n", yeet.Version, p.Name, p.Name)), 0444)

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

	os.MkdirAll(dest, 0755)
	os.WriteFile(filepath.Join(dest, ".gitignore"), []byte("*\n!.gitignore"), 0644)

	if p.Version == "" {
		p.Version = internal.GitVersion()
	}

	if _, err := semver.NewVersion(p.Version); err != nil {
		return "", fmt.Errorf("invalid version %q: %w", p.Version, err)
	}

	if p.Platform == "" {
		p.Platform = "linux"
	}

	dir, err := os.MkdirTemp("", "yeet-mkportable")
	if err != nil {
		return "", fmt.Errorf("mkportable: can't make temporary directory")
	}
	defer os.RemoveAll(dir)
	os.MkdirAll(dir, 0755)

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

	foutpath = filepath.Join(dest, fmt.Sprintf("%s_%s_%s_%s.raw", p.Name, p.Version, p.Goarch, method))
	fout, err := os.Create(foutpath)
	if err != nil {
		return "", err
	}
	defer fout.Close()

	// The EROFS checksum reads a complete first block, including for tiny
	// confexts whose metadata and inline files occupy less than one block.
	const blockBits = 12
	const blockSize = 1 << blockBits
	if err := fout.Truncate(blockSize); err != nil {
		return "", err
	}

	opts := []erofs.BuildOption{
		erofs.WithBlockSize(blockBits),
		erofs.WithEpoch(internal.SourceEpoch()),
		erofs.WithCompression(erofs.CompressionAutoLZ4),
	}

	b := erofs.NewBuilder(fout, opts...)
	dirFS := imageSourceFS{os.DirFS(dir).(fs.ReadLinkFS)}

	if err := b.AddFromFS(dirFS); err != nil {
		return "", err
	}

	if err := b.Build(); err != nil {
		return "", err
	}

	// The builder counts whole blocks in the superblock but can stop writing
	// after the last inline file. Readers need the entire metadata block.
	info, err := fout.Stat()
	if err != nil {
		return "", err
	}
	if rem := info.Size() % blockSize; rem != 0 {
		if err := fout.Truncate(info.Size() + blockSize - rem); err != nil {
			return "", err
		}
	}

	slog.Info("built package", "name", p.Name, "arch", p.Goarch, "version", p.Version, "path", fout.Name())

	return fout.Name(), err
}

// imageSourceFS preserves Linux symlink targets when building on Windows.
type imageSourceFS struct {
	fs.ReadLinkFS
}

func (f imageSourceFS) ReadLink(name string) (string, error) {
	target, err := f.ReadLinkFS.ReadLink(name)
	return filepath.ToSlash(target), err
}
