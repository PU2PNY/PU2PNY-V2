#!/usr/bin/env python3
"""Build a PU2PNY-V2 software-block OTA package (-update.tar.gz).

Produces an archive the transactional update-manager can apply:
  manifest.json            schema 1, version, from_compatible, files[], restart/health units
  payload/<target...>      one file per declared target (absolute path minus leading /)

The package carries ONLY software-block files (panel, API/backend binary, configs,
scripts, gateway binaries) under the manager's allowlist. It never ships kernel,
base rootfs or modem firmware: those still require a full image reflash.

Usage:
  build-ota-package.py --stage STAGEDIR --version VER --from-compatible V[,V...] \
      [--restart UNIT[,UNIT...]] [--health UNIT[,UNIT...]] --out OUTDIR

STAGEDIR mirrors the target root, e.g. STAGEDIR/usr/local/bin/2pnyd ->
installs at /usr/local/bin/2pnyd. Every staged file's target must sit under one
of ALLOWED_ROOTS or the build fails fast (same allowlist the manager enforces).
"""
from __future__ import annotations

import argparse
import hashlib
import json
import os
import stat
import sys
import tarfile
import time
from pathlib import Path

SCHEMA = 1
# Must stay identical to the update-manager's ALLOWED_ROOTS.
ALLOWED_ROOTS = (
    "/usr/local/bin/",
    "/usr/local/sbin/",
    "/usr/local/lib/",
    "/usr/share/2pny/",
    "/etc/systemd/system/",
    "/etc/NetworkManager/dispatcher.d/",
    "/etc/2pny/",
)
VERSION_RE_OK = lambda v: bool(v) and 3 <= len(v) <= 64 and all(
    c.isalnum() or c in "._-" for c in v
)


def sha256_file(path: Path) -> str:
    h = hashlib.sha256()
    with path.open("rb") as fh:
        for chunk in iter(lambda: fh.read(1024 * 1024), b""):
            h.update(chunk)
    return h.hexdigest()


def allowed_target(target: str) -> bool:
    if not target.startswith("/") or ".." in Path(target).parts:
        return False
    return any(target.startswith(p) for p in ALLOWED_ROOTS)


def collect(stage: Path) -> list[dict]:
    files: list[dict] = []
    for path in sorted(stage.rglob("*")):
        if path.is_symlink():
            raise SystemExit(f"symlink not allowed in payload: {path}")
        if not path.is_file():
            continue
        target = "/" + str(path.relative_to(stage))
        if not allowed_target(target):
            raise SystemExit(f"target outside allowlist: {target}")
        mode = stat.S_IMODE(path.stat().st_mode)
        files.append({
            "path": target,
            "sha256": sha256_file(path),
            "mode": format(mode, "o"),
            "size": path.stat().st_size,
        })
    if not files:
        raise SystemExit("no files found under stage dir")
    return files


def main() -> int:
    ap = argparse.ArgumentParser(description="Build PU2PNY-V2 OTA software package")
    ap.add_argument("--stage", required=True, type=Path)
    ap.add_argument("--version", required=True)
    ap.add_argument("--from-compatible", required=True,
                    help="comma-separated versions this package may upgrade from")
    ap.add_argument("--restart", default="2pnyd.service",
                    help="comma-separated units to restart after apply")
    ap.add_argument("--health", default="2pnyd.service",
                    help="comma-separated units that must stay active")
    ap.add_argument("--out", required=True, type=Path)
    args = ap.parse_args()

    if not VERSION_RE_OK(args.version):
        raise SystemExit("invalid --version")
    stage = args.stage.resolve()
    if not stage.is_dir():
        raise SystemExit("stage dir not found")
    from_compatible = [v.strip() for v in args.from_compatible.split(",") if v.strip()]
    if not from_compatible:
        raise SystemExit("--from-compatible is empty")
    restart_units = [u.strip() for u in args.restart.split(",") if u.strip()]
    health_units = [u.strip() for u in args.health.split(",") if u.strip()]

    files = collect(stage)
    manifest = {
        "schema": SCHEMA,
        "version": args.version,
        "from_compatible": from_compatible,
        "built_at": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()),
        "files": files,
        "restart_units": restart_units,
        "health_units": health_units,
    }

    args.out.mkdir(parents=True, exist_ok=True)
    pkg = args.out / f"pu2pny-{args.version}-update.tar.gz"
    manifest_bytes = (json.dumps(manifest, ensure_ascii=False, indent=2, sort_keys=True) + "\n").encode("utf-8")

    with tarfile.open(pkg, "w:gz") as tf:
        info = tarfile.TarInfo("manifest.json")
        info.size = len(manifest_bytes)
        info.mode = 0o644
        info.mtime = int(time.time())
        import io
        tf.addfile(info, io.BytesIO(manifest_bytes))
        for item in files:
            src = stage / item["path"].lstrip("/")
            arc = "payload/" + item["path"].lstrip("/")
            ti = tf.gettarinfo(str(src), arcname=arc)
            ti.uid = ti.gid = 0
            ti.uname = ti.gname = ""
            with src.open("rb") as fh:
                tf.addfile(ti, fh)

    pkg_sha = sha256_file(pkg)
    (args.out / (pkg.name + ".sha256")).write_text(f"{pkg_sha}  {pkg.name}\n", encoding="utf-8")
    print(json.dumps({
        "ok": True,
        "package": str(pkg),
        "package_sha256": pkg_sha,
        "version": args.version,
        "from_compatible": from_compatible,
        "files": len(files),
        "bytes": pkg.stat().st_size,
    }, ensure_ascii=False, indent=2))
    return 0


if __name__ == "__main__":
    sys.exit(main())
