# Fix permissions in Yeet images

The EROFS builder copies the staging directory's mode. MkdirTemp creates a
private directory and MkdirAll leaves its mode unchanged. That gives the
image root mode 0700. The sysext builder also sets its release file to 0666.

## Implementation

Keep the temporary workspace private. Stage each image in a child directory
with mode 0755. Explicitly set both extension release files to 0644 and
portable os-release to 0444 so a restrictive umask cannot change those
modes. Preserve package file permissions and symlink targets.

## Acceptance

Inspect bare EROFS and verified GPT images for all three builders. Check
root and release modes, executable and private payload files, and run the
permission tests under umask 077 on Unix. Run npm test. Rebuild the signed
base sysext with the existing test identity and verify the new root hash,
certificate fingerprint and image permissions before distribution.
