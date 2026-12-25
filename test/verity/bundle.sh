#!/usr/bin/env bash
# Run at the repository root. The destination must be new.
set -euo pipefail
out=$(realpath -m "${1:?specify a new directory}")
mkdir "$out"
export YEET_M4B_OUTPUT="$out"
export YEET_REQUIRE_VERITYSETUP=1
CGO_ENABLED=0 go test -count=1 ./internal/verity ./internal/mkportable -run '^Test(Veritysetup|VerityBuilders|Image)$'
cp test/verity/{activate.sh,check.py,manifest.schema.json} doc/verity.md "$out/"
cd "$out"
for class in confext portable sysext; do
  /usr/bin/python3 check.py "$class/yeetprobe.raw" yeetprobe.crt
done
/usr/bin/python3 check.py untrusted/yeetprobe.raw untrusted.crt
sha256sum {sysext,confext,portable,untrusted}/yeetprobe.raw{,.manifest.json} \
  yeetprobe.crt untrusted.crt activate.sh check.py manifest.schema.json verity.md > SHA256SUMS
sha256sum -c SHA256SUMS
