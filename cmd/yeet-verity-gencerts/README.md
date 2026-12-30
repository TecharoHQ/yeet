# yeet-verity-gencerts

Generate a self-signed X.509 certificate and RSA-3072 key for Yeet's
dm-verity images. The certificate is valid for five years. Use a separate
OpenPGP key for sysupdate channel manifests.

## Generate a signing identity

Run once on the signing machine from the repository root. Choose a new
directory outside the checkout and build output. Its parent must exist.

```sh
signer="$HOME/yeet-verity-2026"
go run ./cmd/yeet-verity-gencerts -name "Yeet image signing 2026" "$signer"
```

The command refuses existing directories. Omit `-name` to use the common
name `Yeet verity signing`. Save the printed SHA-256 fingerprint for
authenticating the public certificate on target machines.

| File         | Use                                                                 |
| ------------ | ------------------------------------------------------------------- |
| `verity.key` | Unencrypted PKCS#1 PEM private key. Keep it on the signing machine. |
| `verity.crt` | PEM public certificate for Yeet and verification tools.             |
| `verity.der` | Same public certificate in binary DER format for host provisioning. |

On Unix the directory is private (0700) and the key is owner-only (0600).
Back up the key securely. Distribute only the public files.

## Build the base sysext

From a tagged checkout, set these variables in each signing session.

```sh
export YEET_VERITY_CERT="$signer/verity.crt"
export YEET_VERITY_KEY="$signer/verity.key"
go run ./cmd/yeet --fname base/yeetfile.js
```

The recipe builds amd64 and arm64 disks in `var/verity/`. Keep each disk
with its adjacent manifest and select the pair for the target host.
Other recipes use the same variables with `verity: true`.

## Provision and rotate

Check the DER digest against the fingerprint received through a trusted
channel. The PEM file has different bytes.

```sh
openssl dgst -sha256 verity.der
```

Generating a certificate does not enroll it. Follow the target's systemd
and kernel trust procedures, then run the [signed image checks](../../doc/verity.md)
and [base lifecycle tests](../../doc/sysupdate.md#install-yeet-base).

Before expiry, generate a replacement in a new directory. Provision its
public certificate alongside the old one before switching the signing
variables. Test an update and rollback before retiring trust in the old key.
