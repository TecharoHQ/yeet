# Signed GPT images

Generate a signing pair with [yeet-verity-gencerts](../cmd/yeet-verity-gencerts/README.md) or use an existing identity.

Set `YEET_VERITY_CERT` to a PEM X.509 certificate and `YEET_VERITY_KEY` to
its unencrypted RSA private key file (PKCS#1 or PKCS#8, at least 2048 bits).
Keep the private key outside the checkout and the build output. Restrict access
to the build account. Yeet checks certificate validity and key agreement.

```js
const image = sysext.build({ ...pkg, verity: true });
if (image) {
  const release = sysupdate.build({
    component: pkg.name,
    version: pkg.version,
    goarch: pkg.goarch,
    type: "sysext",
    verity: true,
    image,
    baseURL: "https://updates.example.org/stable",
    outputDir: "dist/sysupdate",
    signingFingerprint: yeet.getenv("RELEASE_SIGNING_FINGERPRINT"),
  });
}
```

The same option works with `confext.build` and `portable.build`. Omit
`type` for staging only. Each builder writes the disk and
`<disk>.manifest.json` under the package destination's `verity/` directory.
The default remains bare EROFS. Use the same source epoch, file metadata,
architecture and build inputs for reproducible output.

## Format

Yeet pads the finalized Xe/erofs stream with zeros to a 4096-byte boundary.
Salt v1 is SHA-256 of the ASCII bytes `yeet-dm-verity-salt-v1`, one zero byte,
and the binary SHA-256 digest of the padded data. The verity partition starts
with a standard superblock. Format 1 uses SHA-256 and 4096-byte blocks.
The manifest counts tree blocks separately from the superblock.

The GPT uses 512-byte sectors. The root and verity partition UUIDs use the
first and last 16 bytes of the root hash in that order. The signature covers
the lowercase ASCII root hash without a newline. Yeet stores detached DER
PKCS#7 in the NUL-padded JSON signature partition. The certificate fingerprint
is SHA-256 of its DER bytes.

See the [kernel format](https://docs.kernel.org/admin-guide/device-mapper/verity.html),
[partition specification](https://uapi-group.org/specifications/specs/discoverable_partitions_specification/)
and [manifest schema](../test/verity/manifest.schema.json).
The generator needs no loop devices or C tools. In a CGO-disabled build,
containerd/go-dmverity v0.1.0 imported a Linux-only keyring package on Darwin
and Windows. Yeet implements the required format in `internal/verity`.

## M4b compatibility checks

Run `bash test/verity/bundle.sh var/m4b-new` on a Linux host of the target
architecture. CI also produces one bundle per Linux runner architecture.
The bundle includes three golden disks, an untrusted control, public test
certificates, manifests, checksums, a schema and VM checks. Each run creates
fresh test keys and discards the private keys. Compare roots and unsigned
partitions across runs. Compare complete disks only with the same identity.

1. Use a disposable Hydaelyn VM with EROFS, dm-verity, loop devices and
   `CONFIG_DM_VERITY_VERIFY_ROOTHASH_SIG`. Install the test tools
   (cryptsetup, gdisk, OpenSSL, Python 3 and jsonschema).
2. Verify the bundle source and run `sha256sum -c SHA256SUMS` inside it.
   Provision only `yeetprobe.crt` in the VM's systemd and kernel trust
   configuration. Use the kernel's built-in or supported secondary trusted
   keyring. Keep test certificates out of production.
3. As root in the VM, run `YEET_DISPOSABLE_VM=1 bash activate.sh .`.
   This changes the VM's active extensions and starts a test service.
   Require successful inspection, kernel signature checks, read errors for
   corrupted data and trees, rejection of damaged signatures and unknown
   signers, both extension merges and portable service startup.
4. Record the OS, kernel, systemd, architecture and results. Destroy the VM.
   Hydaelyn owns trust provisioning and IPE policy. User-space validation
   alone cannot establish the kernel's signed verity state.

## Release gate

Set `verity: true` on both the package and sysupdate builds. Yeet adds
`verity/` to the local output, public URL and S3 prefix. Use the original
destination such as `s3://release-bucket/stable` when publishing. Leave
the legacy channel and bootstrap available until hosts migrate.

The build returns `verityImage`, the image filename inside `channelDir`.
The adjacent `.release.json` contains two records from the image schema,
`image` and `bootstrap`. Each includes the complete disk hash.

1. Pass the exact image, bootstrap and release JSON to a target VM with the
   release certificate trusted. Set `IMAGE` to the channel image path and
   `BOOTSTRAP` to `confextPath`. Run the following check on that VM.

   ```sh
   python3 test/verity/check.py --kernel "$IMAGE" "$YEET_VERITY_CERT" --bootstrap "$BOOTSTRAP"
   ```

2. Activate the release and bootstrap under the target policy. Verify the
   expected files and service behavior. Require the M4b checks above for
   the same target. If any reader disagrees, stop and retain the old release.
3. Only after these checks pass, sign the exact tested JSON on a protected
   signing runner. Keep signing keys off the test VM. Use the full OpenPGP
   signing fingerprint configured for sysupdate.

   ```sh
   gpg --batch --no-armor --no-textmode --local-user "${RELEASE_SIGNING_FINGERPRINT}!" \
     --detach-sign --output "$IMAGE.release.json.gpg" "$IMAGE.release.json"
   ```

4. Pass the complete build result to [sysupdate.publish](api.md#sysupdatepublish).
   Yeet checks the detached approval and both disk hashes before uploading.
   It merges authenticated history and signs the final channel SHA256SUMS.
   The approval signature attests to the target checks. Restrict access to
   the signing job accordingly. Use a new version for changed disk pairs.
