#!/usr/bin/env python3
"""PU2PNY-V2 configuration backup / restore / factory-reset helper 0.3.0.

Operates on the PU2PNY data directory (/var/lib/2pny) the same way the other
privileged helpers do: the daemon shells to it. Commands:

  export <out.tar.gz> [--with-secrets]
      Pack the user configuration into a portable archive. Volatile/runtime
      files and (by default) secrets are excluded.
  import <in.tar.gz>
      Restore configuration from an archive, with strict member validation
      (no absolute paths, no "..", only known config trees).
  reset [--no-backup]
      Factory reset: first save a safety backup under <data>/backups, then wipe
      the configuration so the first-boot AP + wizard returns.

Paths honor PU2PNY_ROOT (default "/") so the whole thing is testable against a
throwaway root. Prints a single JSON object on stdout.
"""
from __future__ import annotations

import argparse
import json
import os
import sys
import tarfile
import time
from pathlib import Path

ARCHIVE_PREFIX = "2pny-config"
SCHEMA = 1

# Top-level entries under the data dir that are never backed up or restored:
# transactional/runtime state that must stay local to the device.
EXCLUDE_TOP = {"update-transactions", "staged", "backups", "mmdvm", "ota-backup", "qrz-photos", "hosts",
               "auth.json", "panel-mode", "panel-devices.json", "activity.log", "update-log.txt", "net-log.txt", "update-pending.json", "operators.json"}
# Secrets (Wi-Fi / QRZ passwords) are excluded unless explicitly requested.
SECRETS_TOP = "secrets"
# Volatile files regenerated at boot.
EXCLUDE_NAMES = {
    "hardware.json", "hardware-probe.json", "wifi-scan.json",
    "rf-apply-state.json", "live.json",
}


def data_dir() -> Path:
    root = Path(os.environ.get("PU2PNY_ROOT", "/")).resolve()
    return (root / "var/lib/2pny").resolve()


def is_excluded(rel: Path, with_secrets: bool) -> bool:
    parts = rel.parts
    if not parts:
        return True
    top = parts[0]
    if top in EXCLUDE_TOP:
        return True
    if top == SECRETS_TOP and not with_secrets:
        return True
    if rel.name in EXCLUDE_NAMES or rel.name.endswith(".part"):
        return True
    return False


def iter_config_files(base: Path, with_secrets: bool):
    for path in sorted(base.rglob("*")):
        if path.is_symlink() or not path.is_file():
            continue
        rel = path.relative_to(base)
        if is_excluded(rel, with_secrets):
            continue
        yield path, rel


def cmd_export(out: Path, with_secrets: bool) -> dict:
    base = data_dir()
    if not base.is_dir():
        raise SystemExit("data directory not found")
    out.parent.mkdir(parents=True, exist_ok=True)
    files = list(iter_config_files(base, with_secrets))
    meta = {
        "schema": SCHEMA,
        "created_at": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()),
        "with_secrets": with_secrets,
        "files": [str(rel) for _, rel in files],
    }
    tmp = out.with_name(out.name + ".part")
    with tarfile.open(tmp, "w:gz") as tf:
        meta_bytes = (json.dumps(meta, ensure_ascii=False, indent=2) + "\n").encode("utf-8")
        info = tarfile.TarInfo(ARCHIVE_PREFIX + "/meta.json")
        info.size = len(meta_bytes)
        info.mode = 0o600
        info.mtime = int(time.time())
        import io
        tf.addfile(info, io.BytesIO(meta_bytes))
        for path, rel in files:
            ti = tf.gettarinfo(str(path), arcname=f"{ARCHIVE_PREFIX}/{rel.as_posix()}")
            ti.uid = ti.gid = 0
            ti.uname = ti.gname = ""
            with path.open("rb") as fh:
                tf.addfile(ti, fh)
    os.replace(tmp, out)
    return {"ok": True, "archive": str(out), "files": len(files), "with_secrets": with_secrets}


def safe_member_rel(name: str) -> Path | None:
    """Return the data-dir-relative path for an archive member, or None to skip."""
    if not name.startswith(ARCHIVE_PREFIX + "/"):
        return None
    rel = name[len(ARCHIVE_PREFIX) + 1:]
    if rel in ("", "meta.json"):
        return None
    p = Path(rel)
    if p.is_absolute() or ".." in p.parts or "" in p.parts:
        return None
    return p


def cmd_import(archive: Path) -> dict:
    base = data_dir()
    base.mkdir(parents=True, exist_ok=True)
    if not archive.is_file():
        raise SystemExit("archive not found")
    restored: list[str] = []
    with tarfile.open(archive, "r:gz") as tf:
        for member in tf.getmembers():
            if member.isdir():
                continue
            if not member.isfile():
                raise SystemExit(f"unsupported member type: {member.name}")
            rel = safe_member_rel(member.name)
            if rel is None:
                continue
            # Apply the same exclusion policy on restore (with_secrets=True so a
            # secrets/ entry that made it into the archive is allowed back).
            if is_excluded(rel, with_secrets=True):
                continue
            handle = tf.extractfile(member)
            if handle is None:
                raise SystemExit(f"cannot read member: {member.name}")
            dst = base / rel
            dst.parent.mkdir(parents=True, exist_ok=True)
            tmp = dst.with_name(dst.name + ".part")
            with tmp.open("wb") as outfh:
                while True:
                    chunk = handle.read(1024 * 1024)
                    if not chunk:
                        break
                    outfh.write(chunk)
                outfh.flush()
                os.fsync(outfh.fileno())
            mode = 0o700 if rel.parts and rel.parts[0] == SECRETS_TOP else 0o600
            os.chmod(tmp, mode)
            os.replace(tmp, dst)
            restored.append(rel.as_posix())
    if not restored:
        raise SystemExit("archive contained no valid configuration")
    return {"ok": True, "restored": len(restored), "files": restored}


def cmd_reset(keep_backup: bool) -> dict:
    base = data_dir()
    backup_path = None
    if base.is_dir() and keep_backup:
        backups = base / "backups"
        backups.mkdir(parents=True, exist_ok=True)
        stamp = time.strftime("%Y%m%dT%H%M%SZ", time.gmtime())
        backup_path = backups / f"pre-reset-{stamp}.tar.gz"
        cmd_export(backup_path, with_secrets=True)
    removed: list[str] = []
    if base.is_dir():
        import shutil
        for entry in sorted(base.iterdir()):
            if entry.name == "backups":
                continue
            try:
                if entry.is_dir() and not entry.is_symlink():
                    shutil.rmtree(entry, ignore_errors=True)
                else:
                    entry.unlink()
                removed.append(entry.name)
            except OSError:
                pass
    return {"ok": True, "removed": removed, "backup": str(backup_path) if backup_path else None}


def main() -> int:
    ap = argparse.ArgumentParser(description="PU2PNY-V2 config backup/restore/reset")
    sub = ap.add_subparsers(dest="command", required=True)
    pe = sub.add_parser("export")
    pe.add_argument("out", type=Path)
    pe.add_argument("--with-secrets", action="store_true")
    pi = sub.add_parser("import")
    pi.add_argument("archive", type=Path)
    pr = sub.add_parser("reset")
    pr.add_argument("--no-backup", action="store_true")
    args = ap.parse_args()
    try:
        if args.command == "export":
            result = cmd_export(args.out, args.with_secrets)
        elif args.command == "import":
            result = cmd_import(args.archive)
        elif args.command == "reset":
            result = cmd_reset(keep_backup=not args.no_backup)
        else:
            raise SystemExit("unknown command")
    except SystemExit as exc:
        print(json.dumps({"ok": False, "error": str(exc)}, ensure_ascii=False), file=sys.stderr)
        return 2
    print(json.dumps(result, ensure_ascii=False))
    return 0


if __name__ == "__main__":
    sys.exit(main())
