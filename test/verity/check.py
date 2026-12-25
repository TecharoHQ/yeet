#!/usr/bin/env python3
"""Independent checks for a Yeet disk. Use --kernel only on a disposable VM."""

import argparse
import base64
import errno
import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile

import jsonschema


def run(*args, **kwargs):
    return subprocess.run(args, check=True, **kwargs)


def digest(path):
    h = hashlib.sha256()
    with path.open("rb") as f:
        for buf in iter(lambda: f.read(1024 * 1024), b""):
            h.update(buf)
    return h.digest()


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def flip(path, offset):
    with path.open("r+b") as f:
        f.seek(offset)
        byte = f.read(1)[0]
        f.seek(offset)
        f.write(bytes([byte ^ 1]))


def kernel(raw, m, data, tree, sig, tmp):
    policy = "--image-policy=root=signed"
    run("systemd-dissect", policy, raw)
    name = f"yeet-verity-{os.getpid()}"
    # Use a new kernel mapping for each read. Never reuse cached good blocks.
    for damaged in (None, data, tree, sig):
        offset = 4096 if damaged == tree else 0
        if damaged == tree and m["hashBlocks"] == 0:
            continue
        if damaged == sig:
            offset = sig.stat().st_size - 1
        if damaged:
            flip(damaged, offset)
        result = subprocess.run(["veritysetup", "open", "--root-hash-signature", sig,
                                 data, name, tree, m["rootHash"]])
        if result.returncode:
            require(damaged == sig, "kernel rejected mapping before read")
            continue
        try:
            require(damaged != sig, "kernel accepted bad signature")
            with open("/dev/mapper/" + name, "rb", buffering=0) as dev:
                try:
                    buf = dev.read(4096)
                except OSError as error:
                    require(damaged and error.errno == errno.EIO, str(error))
                else:
                    require(not damaged and len(buf) == 4096, "expected EIO")
        finally:
            run("veritysetup", "close", name)
        if damaged:
            flip(damaged, offset)

    bad = tmp / "bad.raw"
    shutil.copyfile(raw, bad)
    flip(bad, m["partitions"][2]["offset"])
    result = subprocess.run(["systemd-dissect", policy, bad])
    require(result.returncode, "systemd accepted broken signature partition")


def check(raw, cert, privileged, tmp, m):
    schema = json.loads(Path(__file__).with_name("manifest.schema.json").read_bytes())
    jsonschema.validate(m, schema)
    require(digest(raw).hex() == m["sha256"], "disk hash mismatch")
    require(raw.stat().st_size == m["size"], "disk size mismatch")
    report = run("sgdisk", "-v", raw, stdout=subprocess.PIPE,
                 env={**os.environ, "LC_ALL": "C"}).stdout
    require(b"No problems found" in report, report.decode(errors="replace"))
    data, tree, sig = (tmp / name for name in ("data", "tree", "signature"))
    with raw.open("rb") as f:
        for part, path in zip(m["partitions"], (data, tree, sig)):
            f.seek(part["offset"])
            left = part["size"]
            with path.open("wb") as out:
                while left:
                    buf = f.read(min(left, 1024 * 1024))
                    require(buf, "truncated partition")
                    out.write(buf)
                    left -= len(buf)
    if m["saltPolicy"] == "v1":
        salt = hashlib.sha256(b"yeet-dm-verity-salt-v1\0" + digest(data)).hexdigest()
        require(salt == m["salt"], "wrong v1 salt")
    oracle = tmp / "oracle"
    run("veritysetup", "format", "--hash=sha256", "--format=1",
        "--data-block-size=4096", "--hash-block-size=4096",
        "--data-blocks", str(m["dataBlocks"]), "--uuid", m["superblockUUID"],
        "--salt", m["salt"], data, oracle)
    require(digest(oracle) == digest(tree), "tree or superblock mismatch")
    run("veritysetup", "verify", data, tree, m["rootHash"])
    record = json.loads(sig.read_bytes().rstrip(b"\0"))
    require(record["rootHash"] == m["rootHash"], "root mismatch")
    der = run("openssl", "x509", "-in", cert, "-outform", "DER",
              stdout=subprocess.PIPE).stdout
    require(hashlib.sha256(der).hexdigest() == record["certificateFingerprint"]
            == m["certificateFingerprint"], "unexpected signer")
    sig.write_bytes(base64.b64decode(record["signature"], validate=True))
    root = tmp / "root"
    root.write_bytes(m["rootHash"].encode("ascii"))
    run("openssl", "cms", "-verify", "-binary", "-inform", "DER", "-in", sig,
        "-content", root, "-nointern", "-certfile", cert, "-noverify", "-out", os.devnull)
    if privileged:
        kernel(raw, m, data, tree, sig, tmp)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("raw", type=Path)
    parser.add_argument("certificate", type=Path)
    parser.add_argument("--kernel", action="store_true")
    parser.add_argument("--bootstrap", type=Path,
                        help="check both sysupdate disks using the release manifest")
    args = parser.parse_args()
    if args.bootstrap:
        release = Path(str(args.raw) + ".release.json")
        pair = json.loads(release.read_bytes())
        disks = [(args.raw, pair["image"]), (args.bootstrap, pair["bootstrap"])]
    else:
        disks = [(args.raw, json.loads(Path(str(args.raw) + ".manifest.json").read_bytes()))]
    for raw, manifest in disks:
        with tempfile.TemporaryDirectory() as directory:
            check(raw, args.certificate, args.kernel, Path(directory), manifest)
