# Handoff: generic Yeet update units for Hydaelyn

This document records the original staging-only handoff. For the current
integration, see [Hydaelyn's contract](https://github.com/Xe/hydaelyn/blob/main/docs/fleet/yeet.md)
and [automatic sysext activation](../sysupdate.md#automatic-sysext-activation).
The optional `type: "sysext"` now adds an instance-specific activation drop-in.
The generic service template remains responsible for staging.

## Task

Implement a reusable systemd service and timer in the Hydaelyn image. Each enabled
instance downloads and verifies one Yeet sysupdate component. Use the names
`yeet-sysupdate@.service` and `yeet-sysupdate@.timer` to avoid a generic `update@`
name that could collide with other update mechanisms.

Ship the templates in Hydaelyn. Keep component configuration and public keys in
Yeet's bootstrap confexts. Installing a trusted bootstrap opts the host into
hourly staging. Provisioning selects which bootstrap images to install. There is
no separate fleet list of timer instances. A transfer without a timer link stays
unscheduled.

The [bootstrap timer plan](yeet-bootstrap-timers.md) supersedes the previous
fleet selection instructions. Hydaelyn PR #4 supplies the templates and applies
the links after confext activation.

This handoff specifies the implementation; the units are not installed by Yeet.
The Hydaelyn checkout was not available during preparation. Locate its image
packaging, persistent configuration, and systemd test conventions before editing.

## Existing Yeet contract

The implementation is in [Yeet PR #105](https://github.com/TecharoHQ/yeet/pull/105).
Commit `a78d7a9` adds the public key to the bootstrap. See the
[operator guide](../sysupdate.md) and [API reference](../api.md#sysupdate).

For component `ingressd`, trusted provisioning installs:

```text
/var/lib/confexts/ingressd-updates.raw
```

After `systemd-confext refresh`, the image exposes:

```text
/etc/extension-release.d/extension-release.ingressd-updates
/etc/sysupdate.ingressd.d/10-image.transfer
/etc/yeet/keys/ingressd.gpg
/etc/systemd/system/timers.target.wants/yeet-sysupdate@ingressd.timer -> /usr/lib/systemd/system/yeet-sysupdate@.timer
```

The timer link targets the uninstantiated host template. Yeet preserves its
literal absolute target even though it is dangling in the isolated build tree.
The bootstrap contains exactly one timer link, no service link, and no templates.

The keyring is a binary OpenPGP public certificate. It includes the signing
subkey when applicable and contains no private key material. Nodes need no
YubiKey, signing PIN, private key, or Tigris credentials. They read the public
HTTPS channel.

The transfer already specifies signature verification, the source URL, and:

```ini
[Target]
Type=regular-file
Path=/var/lib/yeet/ingressd
MatchPattern=ingressd_@v_amd64.raw
CurrentSymlink=/var/lib/yeet/ingressd/current
InstancesMax=2
Mode=0644
```

Do not duplicate or override those transfer settings in the service. The same
service supports portable-service, sysext, and confext payloads because it only
stages images. Each distinct payload uses its own component name.

## Units to ship

Install these files with mode `0644` through Hydaelyn's existing image build.

`/usr/lib/systemd/system/yeet-sysupdate@.service`:

```ini
[Unit]
Description=Download verified Yeet updates for %i
Wants=network-online.target
Requires=systemd-confext.service
After=network-online.target systemd-confext.service
AssertFileNotEmpty=/etc/sysupdate.%i.d/10-image.transfer
AssertFileNotEmpty=/etc/yeet/keys/%i.gpg

[Service]
Type=oneshot
Environment=SYSTEMD_OPENPGP_KEYRING=/etc/yeet/keys/%i.gpg
StateDirectory=yeet/%i
StateDirectoryMode=0755
TimeoutStartSec=30min
ExecStart=/usr/lib/systemd/systemd-sysupdate --component=%i update
```

`/usr/lib/systemd/system/yeet-sysupdate@.timer`:

```ini
[Unit]
Description=Periodically download Yeet updates for %i

[Timer]
OnCalendar=hourly
RandomizedDelaySec=15m
Persistent=true
Unit=yeet-sysupdate@%i.service

[Install]
WantedBy=timers.target
```

Use the literal component name as `%i`, for example `ingressd`. Yeet accepts
ASCII component names matching `[A-Za-z0-9][A-Za-z0-9.-]*`. Do not use `%I`, which
unescapes the instance string and can change a hyphen into a path separator.
The complete `yeet-sysupdate@<component>.service` name must not exceed 255 bytes.

The service runs as root and creates `/var/lib/yeet/<component>` through
`StateDirectory`. It must run after confext activation. Keep the assertions:
missing bootstrap files must produce a failed start, not a successful skip.

Keep the service repeatable: do not set `RemainAfterExit=yes`. A failed download
or verification leaves the service failed and is retried at the next timer
activation. The 30-minute timeout bounds a stalled invocation. Use a fleet
drop-in to increase it for unusually large images or slow links.

The hourly timer adds up to 15 minutes of delay to distribute fleet traffic.
`Persistent=true` catches up after downtime. Concurrent starts of the same
service instance do not create parallel processes. Route manual updates through
this service too; avoid a second scheduler for the same component.

## Provisioning and boot integration

Keep the bootstrap as a confext. The base OS supplies the generic units under
`/usr/lib`; each bootstrap supplies its configuration under `/etc`.

Verify that Hydaelyn includes `systemd-confext`, `systemd-sysupdate`, the signature
verification helper, CA certificates, and support for EROFS confext images.
Confirm the executable path in `ExecStart` against the built image. Verify that
its systemd version honors `SYSTEMD_OPENPGP_KEYRING`; do not substitute a global
keyring or disable verification to accommodate an older version.

Authenticate each bootstrap independently before installation. With the host
templates and `hydaelyn-yeet-timers.service` installed, run:

```sh
doas install -D -m 0644 ingressd-updates.raw /var/lib/confexts/ingressd-updates.raw
doas systemd-confext refresh
doas systemctl start hydaelyn-yeet-timers.service
systemctl is-enabled yeet-sysupdate@ingressd.timer
systemctl is-active yeet-sysupdate@ingressd.timer

# Optional immediate download, without waiting for the timer.
doas systemctl start yeet-sysupdate@ingressd.service
```

The helper applies the bootstrap timer links after confext activation and at
boot. After bootstrap removal, refresh confexts and run the helper again. It must
stop timers whose bootstrap links disappeared and preserve timers with links.

Existing bootstraps need rebuilding and trusted redistribution to add the link.
Publishing a new payload alone cannot change an installed bootstrap. Retire old
fleet-owned timer links through the persistent configuration workflow.

Confext merges make `/etc` read-only by default. Do not run `systemctl enable`
against that merged tree. Do not unmerge all confexts as an automatic installation
step. The bootstrap link supplies persistent timer selection across reboot.

At boot, each timer must wait for confext activation and use its component's
transfer and public key. Keep Hydaelyn's existing OS-update units unchanged.
Do not repurpose the host-wide sysupdate timer for these components.

The keyring environment variable overrides the default import keyrings for this
invocation. Do not merge component keys into the global import keyring. Trusted
bootstrap delivery establishes trust in both the source URL and its public key.
The key inside a bootstrap cannot authenticate that bootstrap itself.

## Activation remains separate

Success means that a verified image is staged and `current` points to the
selected version. It does not mean that a running workload uses that image.

Do not attach portable services, restart workloads, refresh payload extensions,
or reboot from this generic service. Do not add an `ExecStartPost` activation
hook or use sysupdate's `--reboot` option.

Payload-specific deployment procedures own activation, health checks, rollout
windows, and rollback. The staging policy retains only two versions. Those
procedures must retain their active and rollback images independently of staging
cleanup, rather than leave a discovery symlink pointing at an old staged file.

This timer does not update the bootstrap itself. Signer, URL, or transfer-policy
changes still require a trusted configuration rollout.

## Validation and acceptance

Run static validation against the built Hydaelyn image, then use a disposable
Hydaelyn node and a dedicated HTTPS test channel. Record the image revision and
systemd version with the results.

```sh
systemd-analyze verify \
  /usr/lib/systemd/system/yeet-sysupdate@.service \
  /usr/lib/systemd/system/yeet-sysupdate@.timer

systemctl list-timers 'yeet-sysupdate@*'
systemctl status yeet-sysupdate@ingressd.service
journalctl -u yeet-sysupdate@ingressd.service
readlink -e /var/lib/yeet/ingressd/current
```

Test these scenarios:

1. **Initial update:** install a trusted bootstrap and start its service. Confirm
   that the target directory is created and the selected image matches its digest.
2. **Repeat update:** start the service again without publishing another version.
   Confirm that the installed version is reused and no workload restarts.
3. **New version:** publish a second signed image. Confirm that a timer invocation
   advances `current` and leaves activation to the operator.
4. **Key isolation:** configure two components with different keys. A release
   signed only by the other component's key must fail verification.
5. **Tampering:** change a newer image without updating its signed manifest.
   The update must fail and preserve the previous installed version and link.
6. **Missing bootstrap:** test a missing and an empty transfer file and keyring.
   Each case must fail visibly without updating the OS or another component.
7. **Network failure:** make the channel unavailable. Confirm journal diagnostics
   and recovery on a later timer invocation after connectivity returns.
8. **Reboot:** reboot with the timer enabled. Confirm persistent enablement,
   confext-before-update ordering, component discovery, and the bundled key path.
9. **Timer behavior:** verify the hourly schedule, randomized delay, and catch-up
   after downtime. Confirm that an active instance is not started twice.
10. **Retention:** stage at least three versions. Confirm that staging cleanup
    follows the transfer policy and does not remove separately deployed images.
11. **Bootstrap selection:** install a second trusted bootstrap, then move the
    first out of confext discovery. Refresh confexts and start the timer helper.
    Verify that only the second timer remains active.
12. **Unscheduled transfer:** install a transfer without a timer link. Verify that
    the helper does not schedule it.
13. **Scope:** confirm that no portable attachment, payload extension refresh,
    service restart, or reboot occurs after an update.

Do not claim these node checks passed based only on unit syntax checks. Report
unavailable node, HTTPS, or signature-verification tests as pending.

## Delivery

Implement this in the Hydaelyn repository, following its `AGENTS.md`. Include the
unit templates, integration for bootstrap timer links after confext activation,
tests, and operator instructions. Open a Hydaelyn PR describing the
staging-only behavior and the validation that actually ran. Yeet must emit the bootstrap timer link as specified in the
[bootstrap timer plan](yeet-bootstrap-timers.md). The channel API stays unchanged.

## References

- [systemd unit templates, ordering, and assertions](https://www.freedesktop.org/software/systemd/man/latest/systemd.unit.html)
- [Timer scheduling and persistence](https://www.freedesktop.org/software/systemd/man/latest/systemd.timer.html)
- [Service environment and state directories](https://www.freedesktop.org/software/systemd/man/latest/systemd.exec.html)
- [OpenPGP keyring override](https://systemd.io/ENVIRONMENT/)
- [Confext activation and read-only configuration mounts](https://www.freedesktop.org/software/systemd/man/latest/systemd-sysext.html)
