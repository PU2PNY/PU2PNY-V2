#!/usr/bin/env python3
"""Build architecture-isolated OTA update bundle (tar.gz + manifest.json) for PU2PNY-V2 Orange Pi."""
from __future__ import annotations

import argparse
import hashlib
import io
import json
import os
import re
import tarfile
from pathlib import Path

from ota_history import history

ROOT = Path(__file__).resolve().parents[1]
ALLOWED_ROOTS = ("/www/", "/usr/local/bin/", "/usr/local/sbin/", "/etc/pu2pny/", "/etc/init.d/")
EXEC_ROOTS = ("/usr/local/bin/", "/usr/local/sbin/", "/etc/init.d/")
NOTES = ROOT / "ota-notas.json"
# Same radio programs that the Raspberry update carries (native build of this architecture)
RADIO = ("MMDVM-Host", "DMRGateway", "NextionDriver-pu2pny")
KINDS = ("Novo", "Corrigido", "Melhorado")


def load_notes() -> tuple[str, list[dict]]:
    data = json.loads(NOTES.read_text(encoding="utf-8"))
    title = data["titulo"].strip()
    changes = [{"kind": c["tipo"], "text": c["texto"].strip(), "en": c["en"].strip(), "es": c["es"].strip()} for c in data["mudancas"]]
    assert 0 < len(title) <= 90, "titulo: 1 a 90 letras"
    assert changes, "liste pelo menos uma mudança em ota-notas.json"
    for c in changes:
        assert c["kind"] in KINDS, f"tipo deve ser um de {KINDS}"
        assert all(0 < len(c[k]) <= 140 for k in ("text", "en", "es")), "texto, en e es: 1 a 140 letras"
    return title, changes


def revision() -> str:
    rev = json.loads(NOTES.read_text(encoding="utf-8"))["revisao"]
    assert re.fullmatch(r"R\d+", rev), "revisao: R e o número, como R25"
    return rev


def allowed(target: str) -> bool:
    return any(target.startswith(r) for r in ALLOWED_ROOTS)


def collect(overlay: Path, version: str, channel: str) -> dict[str, tuple[bytes, int]]:
    files: dict[str, tuple[bytes, int]] = {}
    for p in sorted(overlay.rglob("*")):
        if p.is_symlink() or not p.is_file() or p.name.startswith("."):
            continue
        target = "/" + p.relative_to(overlay).as_posix()
        if not allowed(target):
            continue
        # Never overwrite per-board /etc/pu2pny/board marker during arch-wide OTA
        if target == "/etc/pu2pny/board":
            continue
        data = p.read_bytes()
        is_exec = os.access(p, os.X_OK) or target.startswith(EXEC_ROOTS)
        mode = 0o755 if is_exec else 0o644
        files[target] = (data, mode)
    files["/etc/pu2pny/version"] = ((version + "\n").encode(), 0o644)
    files["/etc/pu2pny/ota-channel"] = ((channel + "\n").encode(), 0o644)
    return files


def collect_radio(radio: Path, arch: str) -> dict[str, tuple[bytes, int]]:
    elf_class, machine = {"armv7": (1, 40), "arm64": (2, 183)}[arch]
    out: dict[str, tuple[bytes, int]] = {}
    for name in RADIO:
        data = (radio / name).read_bytes()
        assert data[:4] == b"\x7fELF", f"{name} is not an ELF binary"
        assert (data[4], int.from_bytes(data[18:20], "little")) == (elf_class, machine), f"{name}: wrong architecture for {arch}"
        out["/usr/local/bin/" + name] = (data, 0o755)
    return out


def main() -> None:
    ap = argparse.ArgumentParser()
    ap.add_argument("--overlay", type=Path, required=True)
    ap.add_argument("--version", required=True)
    ap.add_argument("--arch", required=True, choices=("armv7", "arm64"))
    ap.add_argument("--radio", type=Path, required=True, help="folder with the native radio programs")
    ap.add_argument("--out", type=Path, required=True)
    args = ap.parse_args()

    title, changes = load_notes()
    channel = f"v2-orangepi-{args.arch}-ota"
    base_url = f"https://github.com/PU2PNY/PU2PNY-V2/releases/download/{channel}/"
    package_name = f"pu2pny-v2-orangepi-{args.arch}-{args.version}.tar.gz"

    files = collect(args.overlay.resolve(), args.version, channel)
    files.update(collect_radio(args.radio.resolve(), args.arch))
    assert "/usr/local/bin/pu2pnyd" in files, "pu2pnyd missing from Orange Pi OTA overlay"
    assert "/www/index.html" in files, "web UI missing from Orange Pi OTA overlay"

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
    pkg = args.out / package_name
    pkg.write_bytes(blob)
    sha = hashlib.sha256(blob).hexdigest()

    manifest = {
        "schema": 1,
        "version": args.version,
        "revision": revision(),
        "arch": args.arch,
        "kind": "Atualização",
        "package": base_url + package_name,
        "sha256": sha,
        "notes": title,
        "changes": changes,
        "history": history("orangepi", revision(), changes),
    }
    (args.out / "manifest.json").write_text(json.dumps(manifest, ensure_ascii=False, indent=2), encoding="utf-8")
    print(f"ORANGEPI_OTA_BUNDLE_OK arch={args.arch} channel={channel} files={len(files)} bytes={len(blob)} sha256={sha}")


if __name__ == "__main__":
    main()
