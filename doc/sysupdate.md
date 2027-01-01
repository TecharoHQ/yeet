# Signed sysupdate channels

A sysupdate channel contains immutable images and a signed SHA-256 manifest. A
small bootstrap confext installs the transfer instructions and signing public key
on each node. Installing a trusted bootstrap opts the host into hourly staging.
Later payload releases only need a channel publication.

Yeet supports images from `portable.build`, `sysext.build`, and `confext.build`.
Use a different component for each payload. The bootstrap confext is separate
from the payload. A confext payload still uses a separate bootstrap.

## Build and publish a channel

The [API reference](api.md#sysupdate) describes the build and publish arguments.
This example uses a package descriptor named `ingressdPackage`:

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

The `baseURL` must serve the contents of the destination prefix over HTTPS.
For this example, the channel URL is
`https://updates.example.org/stable/ingressd/amd64/`. The bootstrap URL is
`https://updates.example.org/stable/bootstrap/ingressd/amd64/ingressd-updates.raw`.
Configure public access and the custom domain outside Yeet.

Set the Tigris credentials in the environment or another AWS SDK credential
provider. The default endpoint is `https://t3.storage.dev`. The default region is
`auto`. `AWS_ENDPOINT_URL_S3` overrides `AWS_ENDPOINT_URL`, which overrides the
default endpoint.

```sh
export AWS_ACCESS_KEY_ID="your-tigris-access-key"
export AWS_SECRET_ACCESS_KEY="your-tigris-secret-key"
export AWS_REGION=auto
```

Do not commit credentials to the recipe or repository.

For version `1.31.0` and architecture `amd64`, the local output is:

```text
dist/sysupdate/
  ingressd/amd64/
    ingressd_1.31.0_amd64.raw
    SHA256SUMS
    SHA256SUMS.gpg
  bootstrap/ingressd/amd64/
    ingressd-updates.raw
```

Yeet copies the input image without changing its bytes. Both legacy filenames
and current filenames with a method suffix work. The manifest uses GNU binary
checksum lines: the hexadecimal SHA-256 digest, one space, an asterisk, and the
image basename. Lines use stable filename order.

Build retains local canonical images. Publish verifies and merges the remote
manifest, so a fresh checkout retains earlier releases. A different digest for
an existing filename causes an error. Neither operation prunes old versions.

## Use a GnuPG key or YubiKey

Yeet uses `gpg` and the existing GnuPG keyring. The signing operation uses separate
arguments equivalent to:

```sh
gpg --batch --no-armor --no-textmode \
    --local-user "$RELEASE_SIGNING_FINGERPRINT!" --detach-sign \
    --output SHA256SUMS.gpg SHA256SUMS
```

The binary signing flags override armor and text-mode preferences in GnuPG
configuration. The signature covers the exact manifest bytes.

The fingerprint selects the exact signing key. For a YubiKey, use the full
fingerprint of the signing subkey on the card. With `!`, a primary key fingerprint does
not select that subkey.

1. Install GnuPG, scdaemon, and a working pinentry program.
2. Import the public key and configure the card through the normal GnuPG procedure.
3. Insert the YubiKey.
4. Run these commands in the terminal that starts Yeet:

   ```sh
   export GPG_TTY="$(tty)"
   gpg --card-status
   gpg --list-secret-keys --with-subkey-fingerprint
   export RELEASE_SIGNING_FINGERPRINT="FULL_SIGNING_SUBKEY_FINGERPRINT"
   ```

5. Run Yeet.
6. When pinentry requests the PIN, enter it there.
7. When the YubiKey requests a touch, touch the card.

Yeet preserves `GNUPGHOME`, `GPG_TTY`, and the agent environment. It does not force
loopback pinentry, accept a PIN argument, export a private key, or change the
card touch policy. Both build and publish can request a signature. A resumed
publication reuses its saved signed pair.

A missing card, canceled prompt, or signing failure stops the operation. Software
keys use the same signing path. A CI job needs access to its configured signer
and any required pinentry interaction.

See the [GnuPG pinentry documentation](https://www.gnupg.org/documentation/manuals/gnupg/GPG-Esoteric-Options.html)
and [exact key selection documentation](https://www.gnupg.org/documentation/manuals/gnupg/Specify-a-User-ID.html).

## Bootstrap contents

The bootstrap image contains these files:

```text
etc/
  extension-release.d/extension-release.ingressd-updates
  sysupdate.ingressd.d/10-image.transfer
  systemd/system/timers.target.wants/yeet-sysupdate@ingressd.timer
  systemd/system/yeet-sysupdate@ingressd.timer.d/initial-update.conf
  yeet/keys/ingressd.gpg
```

The timer entry is an absolute symlink:

```text
/etc/systemd/system/timers.target.wants/yeet-sysupdate@ingressd.timer -> /usr/lib/systemd/system/yeet-sysupdate@.timer
```

The host supplies `yeet-sysupdate@.timer` and `yeet-sysupdate@.service` under
`/usr/lib/systemd/system`. The bootstrap contains exactly one timer link, no
service link, and no unit templates. The link remains dangling in the isolated
build tree. Yeet does not resolve it or run `systemctl` during the build.

The link uses the literal component name, including hyphens and periods.
Component names must match `[A-Za-z0-9][A-Za-z0-9.-]*`. The complete
`yeet-sysupdate@<component>.service` name must not exceed 255 bytes.
This bootstrap behavior applies to all payload types. Generic `confext.build`
images do not gain timer links.

Every bootstrap also includes an instance-specific `initial-update.conf`:

```ini
[Timer]
OnActiveSec=1s
RandomizedDelaySec=0
```

This schedules an update one second after each timer activation, including at
boot. The template's hourly schedule remains in effect. Randomized delay is
disabled for both the initial update and subsequent hourly updates. Systemd's
timer accuracy setting still applies. Without `type`, these updates only stage
the payload. With `type: "sysext"`, the activation helper runs after the update.

Yeet exports the public certificate for `signingFingerprint` from GnuPG into
`/etc/yeet/keys/ingressd.gpg`. The binary keyring includes the primary certificate
and selected signing subkey when applicable. It contains no private key material.
A missing public key stops the build before it installs any outputs.

The existing confext builder supplies the extension-release file. The transfer
uses the final HTTPS URL and leaves `@v` literal:

```ini
[Transfer]
Verify=yes

[Source]
Type=url-file
Path=https://updates.example.org/stable/ingressd/amd64
MatchPattern=ingressd_@v_amd64.raw

[Target]
Type=regular-file
Path=/var/lib/yeet/ingressd
MatchPattern=ingressd_@v_amd64.raw
CurrentSymlink=/var/lib/yeet/ingressd/current
InstancesMax=2
Mode=0644
```

The directory name gives sysupdate its component name. The target directory
stages images separately from activation. `InstancesMax=2` controls installed
images on the node. It does not limit channel retention.

## Install Yeet base

Use this experimental sysext on amd64 or arm64 hosts without native Yeet templates.
Installing it over Hydaelyn would shadow the native units. On the signing
runner, configure [the image signing identity](verity.md) and run
`go run ./cmd/yeet --fname base/yeetfile.js` from a tagged checkout.
The recipe builds separate amd64 and arm64 disks. For SteamOS alone append
`--filter 'goarch == "amd64"'`. Transfer the matching disk from
`var/verity/` and its adjacent `.manifest.json` through
an authenticated channel. Verify both against digests obtained independently
from the signing runner. Keep private keys off the target.

Provision the image certificate in systemd and kernel trust separately.
Require signed verity for both extension classes. The base grants no trust.
Keep component bootstraps as confexts. Existing Hydaelyn paths work unchanged.
The base supplies the native timer and links `/usr/lib/yeet/activate-sysext`
to `/usr/libexec/techaro/yeet/activate-sysext`. Reserve `yeet-base` for the base.
For signed components set `verity: true` on both builds and use
`type: "sysext"` on sysupdate for activation.
Follow the [release gate](verity.md#release-gate) for the exact pair.

### Disposable VM acceptance

Use an amd64 test VM matching SteamOS systemd 261.2. Record kernel, architecture
and systemd versions. Run [M4b](verity.md#m4b-compatibility-checks) first.
Stop if the host accepts unsigned extensions. Check for Bash, flock, GnuPG,
systemd-run, sysupdate, confext and sysext. Set BASE to the received disk,
YEET_VERITY_CERT to the trusted public certificate and BOOTSTRAP to the
authenticated Sakurajima bootstrap. Run as root in the VM.

```sh
python3 test/verity/check.py --kernel "$BASE" "$YEET_VERITY_CERT"
install -Dm644 "$BASE" /var/lib/extensions/yeet-base.raw
systemd-sysext refresh
systemctl daemon-reload
systemd-analyze verify yeet-sysupdate@sakurajima.service yeet-sysupdate@sakurajima.timer
systemctl list-timers --all 'yeet-sysupdate@*'
```

Expect no timers. Then subscribe to a test channel.

```sh
install -Dm644 "$BOOTSTRAP" /var/lib/confexts/sakurajima-updates.raw
systemd-confext refresh
systemctl daemon-reload
systemctl start yeet-sysupdate@sakurajima.timer
journalctl -fu yeet-sysupdate@sakurajima.service
```

The first job should start after one second. After it exits check
`readlink -e /var/lib/yeet/sakurajima/current`, `systemd-sysext list` and
`systemctl is-active sakurajima.service` from the host. Repeat with a newer
release. Confirm both yeet-base and the component remain merged after each refresh. Reboot and confirm hourly scheduling without manual intervention.
If boot precedes the merge, provision a host-side hook ordered after both extension merges before
boot that reloads units, starts only instances linked to the base timer in
`timers.target.wants` and stops stale instances. Block rollout until tested.

Each transfer privately overlays the existing administrator import-pubring.pgp
or, only when both administrator keyring names are absent, the vendor
`/usr/lib/systemd/import-pubring.pgp`. Missing targets and symlinks fail closed.
Exercise two independently signed channels, swapped and missing keys, a host
key trusting the wrong signer and a damaged download. Compare host keyring
hashes and the active disk before and after. Only the component key should
authorize a download. Force a merge failure with an incompatible extension
and verify restoration of the previous disk and merge.

To unsubscribe, stop the timer, wait for the service to finish, remove only
the component bootstrap, refresh confexts and reload units. Verify the timer
stays absent after reboot. Remove the base last by deleting `/var/lib/extensions/yeet-base.raw`, refreshing sysexts and reloading units. To retire the payload too,
stop the component service, remove its disk from `/var/lib/extensions`, run
`systemd-sysext refresh` and reload units.

## Install the bootstrap on a Hydaelyn node

Deliver the bootstrap through a trusted fleet process. Alternatively, verify a
separate detached signature with an independently trusted key before installation.
Yeet does not generate that bootstrap signature. The channel manifest signature
does not authenticate the bootstrap image.

The trusted bootstrap provisions both the update source and its public key.
The included key authenticates subsequent channel releases, not the bootstrap
itself. Downloading the bootstrap from that source alone does not establish trust.

The host must supply the timer and service templates before installation.
Hydaelyn also supplies `hydaelyn-yeet-timers.service` to apply the links after
confext activation and at boot. Provisioning selects which trusted bootstraps
to install. There is no separate fleet list of timer instances. A transfer
without a timer link stays unscheduled.

1. Obtain the trusted `ingressd-updates.raw` file.
2. Install the bootstrap:

   ```sh
   doas install -D -m 0644 ingressd-updates.raw /var/lib/confexts/ingressd-updates.raw
   doas systemd-confext refresh
   doas systemctl start hydaelyn-yeet-timers.service
   systemctl is-enabled yeet-sysupdate@ingressd.timer
   systemctl is-active yeet-sysupdate@ingressd.timer
   cat /etc/sysupdate.ingressd.d/10-image.transfer
   doas install -d /var/lib/yeet/ingressd
   ```

3. Verify the transfer contents and bundled key fingerprint against your trusted provisioning records.
4. List and download the channel images:

   ```sh
   doas env SYSTEMD_OPENPGP_KEYRING=/etc/yeet/keys/ingressd.gpg \
       /usr/lib/systemd/systemd-sysupdate --component=ingressd list
   doas systemctl start yeet-sysupdate@ingressd.service
   readlink -e /var/lib/yeet/ingressd/current
   ```

These commands require a systemd version that supports named components and
`SYSTEMD_OPENPGP_KEYRING`. Run the supplied commands during node acceptance to
verify compatibility with the installed systemd version. Do not rely on this variable on systemd 261.2. Use the private bind described above on Yeet base.
See the [systemd environment documentation](https://systemd.io/ENVIRONMENT/).

## Migrate existing bootstraps

Rebuild existing bootstraps to add the timer link. Authenticate and redistribute
them through the trusted provisioning process. Publishing a new payload alone
cannot change a bootstrap already installed on a node.

Retire old fleet-owned timer links through the persistent configuration workflow.
The bootstrap now owns timer selection. After bootstrap installation or removal,
refresh confexts and start `hydaelyn-yeet-timers.service` to apply the current links.
Do not run `systemctl enable` against the merged, read-only `/etc` tree.

## Activate the payload

Without `type`, a successful update only stages the image. The operator controls
activation and service restarts. Direct `systemd-sysupdate` commands always only
stage images. Automatic activation requires the matching Yeet update service.

| Payload          | Activation after download                                                                                                |
| :--------------- | :----------------------------------------------------------------------------------------------------------------------- |
| Portable service | Use the portable-service installation procedure with `portablectl`. Supply the service configuration before starting it. |
| Sysext           | Install the staged image under its stable discovery name in `/var/lib/extensions`, then run `systemd-sysext refresh`.    |
| Confext          | Install the staged image under its stable discovery name in `/var/lib/confexts`, then run `systemd-confext refresh`.     |

Use the same component and keyring for future downloads. A change to the URL,
transfer policy, or signer requires a trusted configuration update.

### Automatic sysext activation

For sysext payloads, set `type: "sysext"` in `sysupdate.build()`:

```js
const release = sysupdate.build({
  component: "ingressd",
  version: git.tag(),
  goarch,
  image: fname,
  type: "sysext",
  baseURL: "https://files.xeiaso.net/pkg/sysupdate/stable",
  outputDir: "var/sysupdate/",
  signingFingerprint,
});
```

This option requires Yeet base or a Hydaelyn release that contains
`/usr/lib/yeet/activate-sysext`. The helper owns atomic installation, merge
verification, rollback, and skipping unchanged images. Yeet generates the
configuration and does not implement activation or restart application services.
The component key remains separate from the global signing keyring.

For this example, the bootstrap adds
`/etc/systemd/system/yeet-sysupdate@ingressd.service.d/activation.conf`:

```ini
[Service]
ExecStartPost=/usr/lib/yeet/activate-sysext %i
```

The drop-in applies only to this service instance. Systemd runs the helper after
a successful update. The command has no failure-ignoring prefix, so a missing
helper or activation failure fails the update service.

The bootstrap also adds
`/etc/systemd/system/systemd-sysext.service.d/99-ingressd.conf`:

```ini
[Service]
ExecStartPost=/usr/bin/systemctl --no-block start ingressd.service
```

Both the drop-in filename and the service name use `component`. After
`systemd-sysext.service` starts successfully, this command queues a start of the
component service without waiting for it. It does not restart an already active
service. A later failure of the component service does not fail the update job.
This hook applies whenever `systemd-sysext.service` starts, including at boot.

The transfer, component key, timer enablement symlink, staging directory, `CurrentSymlink`, and
`InstancesMax=2` retention policy remain unchanged. Omitting `type` or setting it
to an empty string generates neither drop-in. Other values cause an error.

Deliver the rebuilt bootstrap through trusted provisioning. After installation,
refresh the confext and reload the timers through Hydaelyn's integration service:

```sh
doas systemd-confext refresh
doas systemctl start hydaelyn-yeet-timers.service
doas systemctl start yeet-sysupdate@ingressd.service
doas journalctl -u yeet-sysupdate@ingressd.service
```

See Hydaelyn's [Yeet integration contract](https://github.com/Xe/hydaelyn/blob/main/docs/fleet/yeet.md)
for bootstrap delivery and timer management. On a disposable Hydaelyn node,
verify successful activation, unchanged-image skipping, and failed-service status
after an activation failure. Bootstrap-content tests do not replace these node checks.

## Recover an interrupted publication

The publisher serializes channel writers with a persistent remote lock object.
The object is at `<prefix>/<component>/<goarch>/.sysupdate.lock`. A nonempty token
means that a writer holds the lock. An empty body means that the lock is free.

Yeet creates the initial lock with a conditional write. Later acquisition and
release use `If-Match` with the object ETag. Release writes an empty body and
never deletes the object. This prevents an SDK retry from clearing a later
writer's lock. Tigris supports the
[conditional writes](https://www.tigrisdata.com/features/) that this protocol requires.
All writers for that channel must use the same locking protocol.

The local channel directory also contains `.sysupdate.lock` during an operation.
Yeet creates this file exclusively and removes it on normal exit. A process crash
can leave the local file behind. Publication recovery files use a `.publish-<hash>`
directory inside the channel directory. Keep these files until publication succeeds.

Publication syncs recovery file contents before updating remote metadata. On
Windows, directory-entry durability is best effort because directory flushing
through Go's file handle is unsupported. Unix hosts also sync those directories.

Yeet uploads immutable images first, then the bootstrap. It uploads the signature
before the manifest and sets cache revalidation for both metadata files. It
verifies the public HTTPS metadata against the saved pair before it reports
success. The two metadata writes are not atomic. During an interrupted write,
clients can reject the mismatched pair until recovery completes.

1. If publication fails, retain the output directory and its recovery files.
2. Retry `sysupdate.publish` alone with the original arguments.
3. Do not rerun the full build-and-publish recipe while the transaction is pending.
4. If local images or the bootstrap changed, restore the original files before retrying.
5. If another writer holds the remote lock, wait for that writer to finish.
6. If a crashed process leaves a local lock, verify that the process has stopped.
7. Remove only that stale local lock, then retry the same publication.

Build refuses to change a channel with a pending publication. On resume, publish
verifies that the original local image set and bootstrap remain unchanged. It
reuses the saved signed pair instead of creating a new signature.

For the example channel, a separate recovery recipe contains only this call:

```js
sysupdate.publish({
  channelDir: "dist/sysupdate/ingressd/amd64",
  confextPath: "dist/sysupdate/bootstrap/ingressd/amd64/ingressd-updates.raw",
  component: "ingressd",
  goarch: "amd64",
  baseURL: "https://updates.example.org/stable",
  destination: "s3://release-bucket/stable",
  signingFingerprint: yeet.getenv("RELEASE_SIGNING_FINGERPRINT"),
});
```

Run this recipe from the original working directory with the original signer and
storage configuration.

Yeet never automatically steals a remote lock. The preferred recovery is to
restore the local transaction files and resume the original publication.

If those files are unavailable, stop all channel writers before manual recovery:

1. Recover a matching signed manifest and signature from the interrupted publication.
2. Publish that exact pair and verify the public files.
3. Read the current remote lock token and ETag.
4. Verify that the token belongs to the stopped writer.
5. Clear the lock with a conditional `PutObject`, an empty body, and `If-Match` set to that ETag.
6. If the condition fails, inspect the current owner before any further change.

Do not clear a live writer's lock or delete the remote lock object. An
unconditional write or delete can let concurrent publishers corrupt the metadata
pair.

## Acceptance tests

Use a disposable node and a dedicated test bucket. These procedures require real
systemd, HTTPS, and hardware where specified. Automated software-key and fake
network tests do not replace these checks.

### Local artifacts

1. Build a channel from a legacy portable filename without the method suffix.
2. Compare the canonical image with the input using `cmp`.
3. Repeat with an image from the current Yeet builder.
4. Inspect the bootstrap image with an EROFS reader or a read-only mount.
5. Verify the release, transfer, and public-key paths from the bootstrap contents section.
6. Verify that no extra package directory contains the transfer file.
7. Verify the channel signature using only the bundled public key.
8. Verify that the bundled key contains no secret key material.

### Bootstrap timer integration

These live-node checks remain separate from automated artifact tests.
Use a disposable Hydaelyn node with the templates and timer helper installed.
Record the host revision and systemd version with the results.

1. Authenticate the bootstrap independently before installation.
2. Install it through the procedure in this guide.
3. Verify that `yeet-sysupdate@ingressd.timer` is enabled and active.
4. Start `yeet-sysupdate@ingressd.service` against a signed HTTPS test channel.
5. Verify the staged image digest and `/var/lib/yeet/ingressd/current` target.
6. Reboot and verify that the timer returns.
7. Install a second trusted bootstrap, then move the first out of confext discovery.
8. Refresh confexts and start `hydaelyn-yeet-timers.service` again.
9. Verify that only the second timer remains active.
10. Verify that a transfer without a timer link stays unscheduled.
11. Verify that staging causes no workload activation or reboot.

### Tigris publication and retries

1. Publish one version to the dedicated test prefix.
2. Publish a newer version from a fresh local output directory.
3. Verify that the remote manifest advertises both versions.
4. Verify the signature with the expected public key.
5. Start two publishers for the same channel.
6. Verify that only one writer holds the lock.
7. Interrupt publication after the signature write and before the manifest write.
8. Resume with the original recovery files and arguments.
9. Verify that the public signature and manifest match the saved pair.
10. Verify cache revalidation headers on both metadata files.
11. Attempt to publish different bytes under an existing version filename.
12. Verify that publication fails without replacing the original image.

### Node download and trust failures

1. Install the trusted bootstrap through the procedure in this guide.
2. Refresh confexts and verify component discovery with `list`.
3. Run `update` against the channel with two signed versions.
4. Verify the selected version and the resolved `current` link.
5. Repeat `update` and verify that sysupdate reuses the installed version.
6. Record the installed image digest and the resolved `current` link.
7. In the test bucket, change one byte in a newer image without updating its manifest.
8. Run `update` and verify that it fails.
9. Verify that the installed image and `current` link remain unchanged.
10. Restore the image, then serve a manifest signed by another key.
11. Run `update` and verify that it fails without changing the installed version.
12. Restore the correctly signed channel.
13. Reboot the node and verify component discovery again.
14. Repeat the activation procedure for each payload format that the recipe supports.

### YubiKey signing

1. Build and publish with the exact fingerprint of the signing subkey on a YubiKey.
2. Verify that pinentry and the configured touch policy work.
3. Verify the resulting detached signatures with the expected public key.
4. Repeat with the card absent or with a canceled PIN prompt.
5. Verify that failure does not publish a new manifest.
6. Resume a saved publication and verify that it reuses the signed pair.

Record the node image, systemd version, Tigris test prefix, and YubiKey model with
the test results. Report unavailable node, Tigris, or hardware checks as pending.

### Required configuration extensions

Use `type: "confext"` to run the target host's
`/usr/lib/yeet/activate-confext %i` after a verified update. Set
`required: true` to add the ensure instance to `yeet-required.target`.
Install the target, ensure template and activation helper on the host first.
Omit both options for staging only.

Pass `extensionRelease: {id: "hydaelyn", level: "1", scope: "system"}`
to both `confext.build` and `sysupdate.build` to set compatibility metadata
for the payload and bootstrap. Both accept UTC versions like
`v2026.12.31.1842` as well as semantic versions.
