#!/usr/bin/env python3
"""Build OTA update bundle (tar.gz + manifest.json) for PU2PNY-V2 Universal."""
import argparse
import hashlib
import io
import json
import os
import tarfile
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
ALLOWED_ROOTS = ("/www/", "/usr/local/bin/", "/usr/local/sbin/", "/etc/pu2pny/", "/etc/init.d/")
EXEC_ROOTS = ("/usr/local/bin/", "/usr/local/sbin/", "/etc/init.d/")
PACKAGE_NAME = "pu2pny-v2-universal-update.tar.gz"
PACKAGE_URL = "https://github.com/PU2PNY/PU2PNY-V2/releases/download/v2-universal-ota/" + PACKAGE_NAME


def allowed(target: str) -> bool:
    return any(target.startswith(r) for r in ALLOWED_ROOTS)


def collect(overlay: Path, base_overlay: Path, version: str):
    files = {}
    for root in (base_overlay, overlay):
        if not root.is_dir():
            continue
        for p in sorted(root.rglob("*")):
            if p.is_symlink() or not p.is_file() or p.name.startswith("."):
                continue
            target = "/" + p.relative_to(root).as_posix()
            if not allowed(target):
                continue
            data = p.read_bytes()
            is_exec = os.access(p, os.X_OK) or target.startswith(EXEC_ROOTS)
            mode = 0o755 if is_exec else 0o644
            files[target] = (data, mode)
    files["/etc/pu2pny/version"] = ((version + "\n").encode(), 0o644)
    return files


def main() -> None:
    ap = argparse.ArgumentParser()
    ap.add_argument("--overlay", type=Path, required=True)
    ap.add_argument("--version", required=True)
    ap.add_argument("--out", type=Path, required=True)
    ap.add_argument("--notes", default="Atualização de software PU2PNY-V2 Universal.")
    args = ap.parse_args()

    base_overlay = ROOT / "buildroot/v2-universal/rootfs-overlay"
    files = collect(args.overlay.resolve(), base_overlay, args.version)
    assert files, "no files collected for OTA bundle"

    args.out.mkdir(parents=True, exist_ok=True)
    raw = io.BytesIO()
    with tarfile.open(fileobj=raw, mode="w:gz", format=tarfile.GNU_FORMAT) as tar:
        for target in sorted(files):
            data, mode = files[target]
            ti = tarfile.TarInfo("payload" + target)
            ti.size = len(data)
            ti.mode = mode
            ti.mtime = 0
            ti.uid = ti.gid = 0
            ti.uname = ti.gname = "root"
            tar.addfile(ti, io.BytesIO(data))
    blob = raw.getvalue()
    pkg = args.out / PACKAGE_NAME
    pkg.write_bytes(blob)
    sha = hashlib.sha256(blob).hexdigest()

    manifest = {
        "schema": 1,
        "version": args.version,
        "kind": "Atualização",
        "package": PACKAGE_URL,
        "sha256": sha,
        "notes": args.notes,
    }
    (args.out / "manifest.json").write_text(json.dumps(manifest, ensure_ascii=False, indent=2), encoding="utf-8")
    print(f"OTA_BUNDLE_OK files={len(files)} bytes={len(blob)} sha256={sha}")


if __name__ == "__main__":
    main()
