# Handoff for Yeet bootstrap timer enablement

Implement this on a branch containing [Yeet PR #105](https://github.com/TecharoHQ/yeet/pull/105).
This supersedes the fleet selection instructions in `doc/hydaelyn-sysupdate-handoff.md`.
[Hydaelyn PR #4](https://github.com/Xe/hydaelyn/pull/4) supplies the templates
and applies the links after confext activation. Yeet still needs to emit the link.

## Contract

Installing a trusted component bootstrap opts the host into hourly staging.
Provisioning chooses which images to install. There is no separate fleet list.
For `ingressd-updates.raw`, preserve the existing extension metadata, transfer
and binary OpenPGP public key. Add exactly one absolute symlink.

```text
/etc/systemd/system/timers.target.wants/yeet-sysupdate@ingressd.timer -> /usr/lib/systemd/system/yeet-sysupdate@.timer
```

The link name uses the literal component, including any hyphens and periods.
Its target is the uninstantiated template supplied by the host. A dangling
link inside the isolated build tree is expected. Never resolve it on the builder.
Do not ship the template, enable the service directly, or change payloads,
signing, retention, channel layout or the public API.

## Implementation

1. In `internal/sysupdate/build.go`, find the `mkportable.ConfextTo` callback
   in `Build` that writes `10-image.transfer` and `keyPath`. Add the link there
   for every payload type. Keep generic confext builds unchanged.
2. Validate the component before creating artifacts. Preserve the ASCII rule
   `[A-Za-z0-9][A-Za-z0-9.-]*` and reject names for which the complete
   `yeet-sysupdate@<component>.service` exceeds 255 bytes.
3. Under `bi.Output`, create `etc/systemd/system/timers.target.wants` with
   `os.MkdirAll` and mode 0755. Use `filepath.Join` for the destination and
   `os.Symlink` with the literal absolute target above. Propagate errors
   through the callback's existing error handling. Never run systemctl at build time.
4. Update `doc/sysupdate.md`, `doc/api.md` and the previous Hydaelyn handoff.
   Document the scheduling side effect and host template requirement. Existing
   bootstraps need rebuilding and trusted redistribution. Publishing a new
   payload alone cannot change a bootstrap. Retire any old fleet-owned links.

## Acceptance

Extend `internal/sysupdate/build_test.go` and reuse the signed fixture in
`internal/sysupdate/bootstrap_key_test.go` where appropriate. Extract the
actual EROFS bootstrap with `fsck.erofs --extract`. Use `os.Lstat` and
`os.Readlink` to check link type, exact target and instance spelling with
`edge-proxy.2`. Check for exactly one timer link, no service link and no
bundled template. Verify the existing transfer and key tests still pass.
Cover invalid and oversized names and reproducible output. Run
`go test ./internal/sysupdate` and `npm test`.

On a disposable Hydaelyn node with the templates installed, authenticate the
bootstrap independently before installing it. Run as root.

```sh
install -D -m 0644 ingressd-updates.raw /var/lib/confexts/ingressd-updates.raw
systemd-confext refresh
systemctl start hydaelyn-yeet-timers.service
systemctl is-enabled yeet-sysupdate@ingressd.timer
systemctl is-active yeet-sysupdate@ingressd.timer
systemctl start yeet-sysupdate@ingressd.service
readlink -e /var/lib/yeet/ingressd/current
```

Verify the staged digest against a signed HTTPS test channel. Reboot and
confirm the timer returns. Install a second bootstrap, then move the first
out of confext discovery and repeat the refresh and helper start. Only the
second timer should remain active. A transfer without a timer link must stay
unscheduled. Confirm no workload activation or reboot follows staging.
Record the host revision and separate live results from artifact checks.
