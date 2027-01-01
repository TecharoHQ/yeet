# Yeetfile API

Yeet uses [goja](https://pkg.go.dev/github.com/dop251/goja#section-readme) to execute JavaScript. As such, it does not have access to NPM or other external JavaScript libraries. Use file.read or file.readJSON to read local data. JavaScript module imports are unavailable. These are not planned for inclusion into yeet. If functionality is required, it should be added to yeet itself.

To make it useful, yeet exposes a bunch of helper objects full of tools. These tools fall in a few categories, each has its own section.

## `$`

`$` lets you construct shell commands using [tagged templates](https://developer.mozilla.org/en-US/docs/Web/JavaScript/Reference/Template_literals). This lets you build whatever shell commands you want by mixing Go and JavaScript values freely.

Example:

```js
$`CGO_ENABLED=0 GOARCH=amd64 GOOS=linux go build -s -w -extldflags "-static" -X "within.website/x.Version=${git.tag()}"`;
```

## `calver`

Both helpers return a UTC version string in the format `vYYYY.MM.DD.HHMM`.
They discard seconds and fractional seconds without rounding.
Two releases in the same minute have the same version.

### `calver.now`

Call `calver.now()` once per release. Reuse the result for all architectures.

```js
const version = calver.now();
```

### `calver.at`

Use `calver.at(timestamp)` to reproduce a version from a known build time.
Supply an RFC3339 timestamp with `Z` or a numeric offset.
Invalid timestamps throw an exception.

```js
calver.at("2026-12-31T18:42:59.999Z"); // "v2026.12.31.1842"
calver.at("2026-12-31T23:30:00-05:00"); // "v2027.01.01.0430"
```

## `deb`

Helpers for building Debian packages.

### `deb.build`

Builds a Debian package with a descriptor object. See the native packages section for more information. The important part of this is your `build` function. The `build` function is what will turn your package source code into an executable in `out` somehow.

The resulting Debian package path will be returned as a string.

Usage:

`deb.build(package);`

```js
["amd64", "arm64"].forEach((goarch) =>
  deb.build({
    name: "yeet",
    description: "Yeet out actions with maximum haste!",
    homepage: "https://techaro.lol",
    license: "MIT",
    goarch,

    build: ({ bin }) => {
      go.build("-o", `${bin}/yeet`, "./cmd/yeet");
    },
  }),
);
```

## `confext`

Helpers for building systemd configuration extension images.

### `confext.build`

Builds a systemd configuration extension image with a descriptor object. The configuration extension format allows you to extend systemd configuration files on a system without modifying the base files.

The resulting configuration extension image path will be returned as a string.

Usage:

`confext.build(package);`

To target a specific OS, pass `extensionRelease: {id: "hydaelyn", level: "1", scope: "system"}`.
Yeet writes the release file. Leave the release directory empty in the callback.

For more information about configuration extensions, see the [systemd-sysext documentation](https://www.freedesktop.org/software/systemd/man/latest/systemd-sysext.html).

## `portable`

Helpers for building systemd portable service images.

### `portable.build`

Builds a systemd portable service image with a descriptor object. Portable services are a systemd feature that allows applications to be bundled with all their dependencies and deployed across multiple systemd systems.

The resulting portable service image path will be returned as a string.

Usage:

`portable.build(package);`

For more information about portable services, see the [systemd portable services documentation](https://systemd.io/PORTABLE_SERVICES/).

## `sysext`

Helpers for building systemd system extension images.

### `sysext.build`

For sysext, confext and portable images, set `imageModes` to override
regular file permissions in the image independently of host permissions.
Use slash-separated paths relative to the image root, for example
`imageModes: { "usr/libexec/example": 0o755 }`.

Builds a systemd system extension image with a descriptor object. System extensions allow you to extend the system tree (`/usr`) with additional files without modifying the base system image.

The resulting system extension image path will be returned as a string.

Usage:

`sysext.build(package);`

For more information about system extensions, see the [systemd-sysext documentation](https://www.freedesktop.org/software/systemd/man/latest/systemd-sysext.html).

## Signed GPT disks

Set `verity: true` on `sysext.build`, `confext.build`, or `portable.build` to
build a signed GPT disk. Each builder returns the path to the disk.
See [signed GPT images](verity.md) for the credentials and publication gate.

## `sysupdate`

Build signed update channels for portable services, sysexts, and confexts. Publish
those channels to Tigris through its S3 API. Each component has its own channel.
By default, the operator controls payload activation after each download.
The optional `type: "sysext"` or `type: "confext"` enables activation through the host's helper.

See the [sysupdate guide](sysupdate.md) for signing, trusted bootstrap installation,
publication recovery, and node acceptance tests.

### `sysupdate.build`

Build a local channel and a bootstrap confext from an existing image:

```js
const image = portable.build(ingressdPackage);

if (image) {
  const release = sysupdate.build({
    component: "ingressd",
    version: ingressdPackage.version,
    goarch: ingressdPackage.goarch,
    image,
    baseURL: "https://updates.example.org/stable",
    outputDir: "dist/sysupdate",
    signingFingerprint: yeet.getenv("RELEASE_SIGNING_FINGERPRINT"),
  });

  sysupdate.publish({
    ...release,
    destination: "s3://release-bucket/stable",
    signingFingerprint: yeet.getenv("RELEASE_SIGNING_FINGERPRINT"),
  });
}
```

`image` can also be the path from `sysext.build` or `confext.build`. The empty-path
guard handles image builds that the `--filter` expression skips.

All input fields except `type` and `verity` are required:

| Field                | Meaning                                                                                      |
| :------------------- | :------------------------------------------------------------------------------------------- |
| `component`          | Named sysupdate component, such as `ingressd`.                                               |
| `version`            | Package version used in the channel filename.                                                |
| `goarch`             | Go architecture used in the channel path and filename.                                       |
| `verity`             | Set to `true` for signed GPT images and a signed GPT bootstrap. Defaults to `false`.         |
| `image`              | Existing image path. Yeet preserves its bytes.                                               |
| `type`               | Optional. Use `"sysext"` or `"confext"` for activation. Omit for staging only.               |
| `required`           | Include the ensure instance in the host's yeet-required.target. Requires an activation type. |
| `extensionRelease`   | Bootstrap compatibility metadata. Use the same object as in confext.build.                   |
| `baseURL`            | Public HTTPS root for channels, without the component or architecture.                       |
| `outputDir`          | Local root for the channel and bootstrap outputs.                                            |
| `signingFingerprint` | Full fingerprint of the signing key or signing subkey in GnuPG.                              |

Unsupported nonempty `type` values cause an error. An empty string retains
staging-only behavior. `type: "sysext"` requires Hydaelyn or [Yeet base](sysupdate.md#install-yeet-base) to supply
`/usr/lib/yeet/activate-sysext`. The bootstrap adds an instance-specific service
drop-in with `ExecStartPost=/usr/lib/yeet/activate-sysext %i`. A helper failure
fails the update service. A second drop-in at
`/etc/systemd/system/systemd-sysext.service.d/99-<component>.conf` queues
`systemctl --no-block start <component>.service` after the sysext service starts.
See [automatic sysext activation](sysupdate.md#automatic-sysext-activation)
for the bootstrap contents and installation procedure.

Component names must match `[A-Za-z0-9][A-Za-z0-9.-]*`. The complete
`yeet-sysupdate@<component>.service` name must not exceed 255 bytes.

The result contains `channelDir`, `confextPath`, `component`, `goarch`, and `baseURL`.
Signed GPT releases also set `verityImage`. Pass the entire result to `publish`.
The example produces this layout:

```text
dist/sysupdate/
  ingressd/amd64/
    ingressd_1.31.0_amd64.raw
    SHA256SUMS
    SHA256SUMS.gpg
  bootstrap/ingressd/amd64/
    ingressd-updates.raw
```

The bootstrap includes the transfer configuration and a binary public keyring at
`/etc/yeet/keys/<component>.gpg`. Yeet exports the public certificate for
`signingFingerprint`, including its signing subkey when applicable. No separate
key file argument or private-key export is needed. Yeet base binds this keyring privately for each update. Deliver the bootstrap through a
trusted process; its bundled key does not authenticate the bootstrap itself.

Installing the trusted bootstrap opts the host into hourly staging. Each
bootstrap includes this absolute symlink, with the literal component name:

```text
/etc/systemd/system/timers.target.wants/yeet-sysupdate@<component>.timer -> /usr/lib/systemd/system/yeet-sysupdate@.timer
```

The host must supply `yeet-sysupdate@.timer` and `yeet-sysupdate@.service`.
Hydaelyn applies the links after confext activation through
`hydaelyn-yeet-timers.service`. Provisioning selects bootstrap images to install,
without a separate fleet list. The bootstrap contains no unit templates or
service enablement links. This applies to every sysupdate payload type and does
not change generic `confext.build` images.

Existing bootstraps need rebuilding and trusted redistribution. Publishing a new
payload alone cannot change an installed bootstrap. Retire old fleet-owned timer
links when migrating. See the [migration procedure](sysupdate.md#migrate-existing-bootstraps).

The bootstrap adds `yeet-sysupdate@<component>.timer.d/initial-update.conf` in the
same systemd directory, with `OnActiveSec=1s` and `RandomizedDelaySec=0`.
This schedules an update after each timer activation and preserves the template's
hourly schedule. Randomized delay is disabled for all firings of this timer.

Yeet retains canonical images already in the local channel directory. It signs a
sorted SHA-256 manifest that includes those images. A different image with the
same canonical filename causes an error. The input filename does not need to
match the channel filename. Build refuses to replace outputs while a publication
transaction is pending. Resume that transaction with `sysupdate.publish` alone.

### `sysupdate.publish`

Publish a build result to an S3 destination:

```js
const published = sysupdate.publish({
  ...release,
  destination: "s3://release-bucket/stable",
  signingFingerprint: yeet.getenv("RELEASE_SIGNING_FINGERPRINT"),
});
```

The result contains `channelURL` and `bootstrapURL`. The public `baseURL` must map
to the bucket and prefix in `destination`. Yeet does not configure bucket access
or custom domains.

Publish reads and verifies the existing remote manifest before it merges local
versions. It retains all advertised versions, including releases absent from the
local directory. Publish signs the merged manifest, so a YubiKey can request a
PIN or touch during this call. Existing version filenames are immutable.

The publisher uses the AWS SDK credential chain. The default endpoint is
`https://t3.storage.dev`, and the default region is `auto`. `AWS_ENDPOINT_URL_S3`
overrides `AWS_ENDPOINT_URL`, which overrides the default endpoint. Credentials
can come from `AWS_ACCESS_KEY_ID` and `AWS_SECRET_ACCESS_KEY`.

Yeet uploads images before the signature and manifest. It serializes channel
writers with a remote lock. It retains local recovery files after an interrupted
publication. Retry `sysupdate.publish` alone with the same arguments to resume the
saved signed pair. Do not rerun the full build-and-publish recipe while the
transaction is pending. The local images and bootstrap must remain unchanged.
See the [recovery procedure](sysupdate.md#recover-an-interrupted-publication) before
you change any lock or recovery file.

## `docker`

Aliases for `docker` commands.

### `docker.build`

An alias for the `docker build` command. Builds a docker image in the current working directory's Dockerfile.

Usage:

`docker.build(tag);`

```js
docker.build("ghcr.io/xe/site/bin");
docker.push("ghcr.io/xe/site/bin");
```

### `docker.push`

Pushes a docker image to a registry. Analogous to `docker push` in the CLI.

Usage:

`docker.push(tag);`

```js
docker.build("ghcr.io/xe/site/bin");
docker.push("ghcr.io/xe/site/bin");
```

## `file`

### `file.glob`

Returns an array of file paths matching a glob pattern relative to the current working directory. Supports standard glob wildcards (`*`, `?`, `[...]`) and `**` for recursive directory matching.

Usage:

`file.glob(pattern);`

```js
const goFiles = file.glob("**/*.go");
const configs = file.glob("*.json");
const srcOnly = file.glob("src/**/*.ts");
```

### `file.read`

`file.read(path)` returns the file contents as a string, including trailing newlines.

### `file.readJSON`

`file.readJSON(path)` reads a file and parses it with JavaScript's `JSON.parse`.
Invalid JSON raises an exception.

```js
const fleet = file.readJSON("fleet.json");
const key = file.read("alice.pub").trim();
```

### `file.write`

`file.write(path, contents)` creates missing parent directories and writes a string.
It replaces any existing contents and adds no newline.

### `file.touch`

`file.touch(path)` creates missing parent directories and an empty file.
If the file exists, it updates the timestamps and preserves the contents.

```js
file.write(`${out}/etc/example.conf`, "enabled=true\n");
file.touch(`${out}/etc/example/ready`);
```

### `file.install`

Copies from a file from one place to another whilst preserving the file mode, analogous to `install -d` on Linux. Automatically creates directories in the `dest` path if they don't exist already.

Usage:

`file.install(src, dest);`

```js
file.install("LICENSE", `${doc}/LICENSE`);
```

### `file.merge`

`file.merge(src, dest)` copies the contents of a directory into a separate
directory. It creates missing directories and merges existing directories.

```js
file.merge("./configuration", `${out}/etc`);
```

Yeet resolves symbolic links in the path you pass as `dest`. It copies source
links without following them. It preserves regular file
permissions where the host supports them. Use `imageModes` to specify Linux
permissions on other hosts.

The merge fails on file collisions, special files, overlapping trees, or
attempts to traverse a symbolic link inside the destination tree. An error can leave a partial copy.
Use a fresh build directory for each package.

### `file.symlink`

`file.symlink(target, name)` creates parent directories and a symbolic link
at `name`. The target can be a Linux path that only exists in the image.
The build host must allow symlink creation.

## `git`

Helpers for the Git version control system.

### `git.repoRoot`

Returns the repository root as a string.

`git.repoRoot();`

```js
const repoRoot = git.repoRoot();

file.copy(`${repoRoot}/LICENSE`, `${doc}/LICENSE`);
```

### `git.tag`

Returns the output of `git describe --tags`. Useful for getting the "current version" of the repo, where the current version will likely be different forward in time than it is backwards in time.

Usage:

`git.tag();`

```js
const version = git.tag();
```

## `gitea`

Helpers for integrating with Gitea servers.

### `gitea.uploadPackage`

Uploads a binary package to Gitea, silently failing if the package is not a `.deb` or `.rpm` file. Gitea configuration is done with flags or the configuration file.

Usage:

`gitea.uploadPackage(owner, distro, component, fname)`

```js
gitea.uploadPackage(
  "Techaro",
  "yeet",
  "unstable",
  "./var/yeet-0.0.8.x86_64.rpm",
);
```

## `go`

Helpers for the Go programming language.

### `go.build`

Runs `go build` in the current working directory with any extra arguments passed in. This is useful for building and installing Go programs in an RPM build context.

Usage:

`go.build(args);`

```js
go.build("-o", `${out}/usr/bin/`);
```

### `go.install`

Runs `go install`. Not useful for cross-compilation.

Usage:

`go.install();`

```js
go.install();
```

## `log`

Logging functions.

### `log.println`

Prints log data to standard output.

Usage:

`log.println(...);`

```js
log.println(`built package ${pkgPath}`);
```

## `rpm`

Helpers for building RPM packages and docker images out of a constellation of RPM packages.

### `rpm.build`

Builds an RPM package with a descriptor object. See the RPM packages section for more information. The important part of this is your `build` function. The `build` function is what will turn your package source code into an executable in `out` somehow. Everything in `out` corresponds 1:1 with paths in the resulting RPM.

The resulting RPM path will be returned as a string.

Usage:

`rpm.build(package);`

```js
["amd64", "arm64"].forEach((goarch) =>
  rpm.build({
    name: "yeet",
    description: "Yeet out actions with maximum haste!",
    homepage: "https://techaro.lol",
    license: "MIT",
    goarch,

    build: ({ bin }) => {
      go.build("-o", `${bin}/yeet`, "./cmd/yeet");
    },
  }),
);
```

## `userdb`

### `userdb.build`

Create a directory of systemd user and group records. The return value is its
absolute path. Reuse this directory in multiple builds during the same Yeet
invocation. Yeet removes it when the script finishes.

```js
const records = userdb.build({
  accounts: [
    {
      name: "alice",
      uid: 1000,
      homeDirectory: "/home/alice",
      shell: "/bin/bash",
      sshAuthorizedKeys: [alicePublicKey],
      groups: ["ops", "systemd-journal"],
    },
  ],
  groups: [{ name: "ops", gid: 2000, members: ["alice"] }],
});
```

Each account requires a name and UID. Yeet creates a private group with the
same name. Its GID defaults to the UID. To use a shared primary group, set
`privateGroup: false` and specify `gid`. Each explicit group requires a name
and GID. Only the `regular` disposition is supported.

Use account `groups` or group `members` to specify memberships. References
can include names supplied by the host. Repeated memberships generate one
record. Duplicate names or IDs within the same namespace cause a build error.

Install the directory contents under `/etc/userdb` in a confext. Preserve
the relative numeric symlinks, public records (0644), and SSH key records
(`*.user-privileged`, 0600). The build host must support symbolic links,
Unix permissions and colons in filenames. Supply one OpenSSH public key per
array entry, without options or line breaks. A trailing comment is optional.
Supply any rules for creating home directories separately.

## `yeet`

This contains various "other" functions that don't have a good place to put them.

### `yeet.cwd`

The current working directory. This is a constant value and is not updated at runtime.

Usage:

```js
log.println(yeet.cwd);
```

### `yeet.dateTag`

A constant string representing the time that yeet was started in UTC. It is formatted in terms of `YYYYmmDDhhMM`. This is not updated at runtime. You can use it for a "unique" value per invocation of yeet (assuming you aren't a time traveler).

Usage:

```js
docker.build(`ghcr.io/xe/site/bin:${git.tag()}-${yeet.dateTag}`);
```

### `yeet.getenv`

Gets an environment variable and returns it as a string, optionally returning an empty string if the variable is not found.

Usage:

`yeet.getenv(name);`

```js
const someValue = yeet.getenv("SOME_VALUE");
```

### `yeet.run` / `yeet.runcmd`

Runs an arbitrary command and returns any output as a string.

Usage:

`yeet.run(cmd, arg1, arg2, ...);`

```js
yeet.run(
  "protoc",
  "--proto-path=.",
  `--proto-path=${git.repoRoot()}/proto`,
  "foo.proto",
);
```

### `yeet.setenv`

Sets an environment variable for the process yeet is running in and all children.

Usage:

`yeet.setenv(key, val);`

```js
yeet.setenv("GOOS", "linux");
```

### `yeet.goos` / `yeet.goarch`

The GOOS/GOARCH value that yeet was built for. This typically corresponds with the OS and CPU architecture that yeet is running on.

## Building native packages

When using the `deb.build`, `rpm.build`, or `tarball.build` functions, you can create native packages from arbitrary yeet expressions. This allows you to cross-compile native packages from a macOS or other Linux system. As an example, here is how the yeet packages are built:

```js
["amd64", "arm64"].forEach((goarch) =>
  [deb, rpm, tarball].forEach((method) =>
    method.build({
      name: "yeet",
      description: "Yeet out scripts with maximum haste!",
      homepage: "https://techaro.lol",
      license: "MIT",
      goarch,

      build: ({ bin }) => {
        go.build("-o", `${bin}/yeet`, "./cmd/yeet");
      },
    }),
  ),
);
```

### Build settings

The following settings are supported:

| Name            | Example                                    | Description                                                                                                                                                                                                                    |
| :-------------- | :----------------------------------------- | :----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `name`          | `xeiaso.net-yeet`                          | The name of the package. This should be unique across the system.                                                                                                                                                              |
| `version`       | `1.0.0`                                    | The version of the package, if not set then it will be inferred from the git version.                                                                                                                                          |
| `description`   | `Yeet out scripts with haste!`             | The human-readable description of the package.                                                                                                                                                                                 |
| `homepage`      | `https://xeiaso.net`                       | The URL for the homepage of the package.                                                                                                                                                                                       |
| `group`         | `Network`                                  | If set, the RPM group that this package belongs to.                                                                                                                                                                            |
| `license`       | `MIT`                                      | The license that the contents of this package is under.                                                                                                                                                                        |
| `goarch`        | `amd64` / `arm64`                          | The GOARCH value corresponding to the architecture that the RPM is being built for. If you want to build a `noarch` package, put `any` here.                                                                                   |
| `replaces`      | `["foo", "bar"]`                           | Any packages that this package conflicts with or replaces.                                                                                                                                                                     |
| `depends`       | `["foo", "bar"]`                           | Any packages that this package depends on (such as C libraries for CGo code).                                                                                                                                                  |
| `emptyDirs`     | `["/var/lib/yeet"]`                        | Any empty directories that should be created when the package is installed.                                                                                                                                                    |
| `configFiles`   | `{"./.env.example": "/var/lib/yeet/.env"}` | Any configuration files that should be copied over on install, but managed by administrators after installation.                                                                                                               |
| `documentation` | `{"./README.md": "README.md"}`             | Any documentation files that should be copied to the `doc` folder of a tarball or be put in `/usr/share/doc` in an OS package. Try to include enough documentation that users can troubleshoot the program completely offline. |
| `files`         | `{}`                                       | Any other static files that should be copied in-place to a path in the target filesystem.                                                                                                                                      |

Packages MUST define a `build` function and tarball packages MAY define a `mkFilename` function.

### `build` function

Every package definition MUST contain a `build` function that describes how to build the software. The build function takes one argument and returns nothing. If the build fails, throw an Exception with `throw`.

The signature of `build` roughly follows this TypeScript type:

```ts
interface BuildInput {
  // output folder, usually the package root
  out: string;
  // binary folder, ${out}/bin for tarballs or ${out}/usr/bin for OS packages
  bin: string;
  // documentation folder, ${out}/doc for tarballs or ${out}/usr/share/${pkg.name}/doc for OS packages
  doc: string;
  // configuration folder, ${out}/run for tarballs or ${out}/etc/${pkg.name} for OS packages
  etc: string;
  // systemd unit folder, ${out}/run for tarballs or ${out}/usr/lib/systemd/system for OS packages
  systemd: string;
}

function build({...}: BuildInput) => {
  // ...
};
```

### `mkFilename` function

When building a tarball, you MAY define a `mkFilename` function to customize the generated filename. If no `mkFilename` function is specified, the filename defaults to:

```js
const mkFilename = ({name, version, platform, goarch}) =
  `${name}-${version}-${platform}-${goarch}`;
```

For example, to reduce the filename to the name and the version:

```js
tarball.build({
  // ...
  mkFilename: ({ name, version }) => `${name}-${version}`,
  // ...
});
```

### Filtering builds

To build only some of the packages in a yeetfile, pass a [CEL](https://cel.dev) expression with the `--filter` flag. A package is built only when the expression is true for it:

```text
yeet --filter 'goos == "linux" && method == "deb" && goarch == "amd64"'
```

The expression can use these string variables:

| Name     | Value                                                                                                           |
| :------- | :-------------------------------------------------------------------------------------------------------------- |
| `method` | The name of the build method: `apk`, `confext`, `deb`, `portable`, `rpm`, `sysext`, or `tarball`.               |
| `goos`   | The `platform` of the package. If the package does not set `platform`, the value is `linux`.                    |
| `goarch` | The `goarch` of the package. If the package does not set `goarch`, the value is the GOARCH of the host machine. |

The expression MUST evaluate to a boolean. If the expression is not valid, yeet exits with an error before it runs the yeetfile.

When the filter does not match a package, the `build` method of the build method object returns an empty string and the `build` function of the package does not run. Other code in the yeetfile still runs, so make sure code that uses the returned path can handle an empty string.
