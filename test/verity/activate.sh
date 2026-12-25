#!/usr/bin/env bash
# Run only inside a disposable Hydaelyn VM with the probe certificate trusted.
set -euo pipefail
[[ $EUID == 0 && ${YEET_DISPOSABLE_VM:-} == 1 ]]
bundle=$(realpath "${1:?specify fixture directory}")
here=$(dirname "$(realpath "$0")")
(cd "$bundle" && sha256sum -c SHA256SUMS)
# Check the unknown signer before systemd can reuse a trusted mapping.
if systemd-dissect --image-policy=root=signed "$bundle/untrusted/yeetprobe.raw"; then
  echo "accepted an untrusted signer" >&2
  exit 1
fi
for class in sysext confext portable; do
  python3 "$here/check.py" --kernel "$bundle/$class/yeetprobe.raw" "$bundle/yeetprobe.crt"
done
for class in sysext confext; do
  dir=/run/extensions
  marker=/usr/share/yeetprobe
  if [[ $class == confext ]]; then
    dir=/run/confexts
    marker=/etc/yeetprobe
  fi
  [[ ! -e $marker && ! -e $dir/yeetprobe.raw ]]
  install -Dm644 "$bundle/$class/yeetprobe.raw" "$dir/yeetprobe.raw"
  systemd-"$class" refresh
  grep -Fx yeet-verity-ok "$marker"
  rm "$dir/yeetprobe.raw"
  systemd-"$class" refresh
  [[ ! -e $marker ]]
done
portablectl attach "$bundle/portable/yeetprobe.raw"
systemctl start yeetprobe.service
systemctl is-active yeetprobe.service
systemctl stop yeetprobe.service
portablectl detach yeetprobe
