#!/usr/bin/env python3
"""Build OTA update bundle (tar.gz + manifest.json) for PU2PNY-V2.

The text shown to operators comes from ota-notas.json: plain language, no technical terms.
Each version has its own package file, so an update already on someone's screen stays valid
after a newer one is published.
"""
import argparse
import hashlib
import io
import json
import os
import re
import tarfile
from pathlib import Path

from ota_history import check_previous, history

ROOT = Path(__file__).resolve().parents[1]
ALLOWED_ROOTS = ("/www/", "/usr/local/bin/", "/usr/local/sbin/", "/etc/pu2pny/", "/etc/init.d/")
EXEC_ROOTS = ("/usr/local/bin/", "/usr/local/sbin/", "/etc/init.d/")
BASE_URL = "https://github.com/PU2PNY/PU2PNY-V2/releases/download/v2-universal-ota/"
NOTES = ROOT / "ota-notas.json"
KINDS = ("Novo", "Corrigido", "Melhorado")


def load_notes(previous: Path | None, version: str) -> tuple[str, list[dict]]:
    data = json.loads(NOTES.read_text(encoding="utf-8"))
    title = data["titulo"].strip()
    changes = [{"kind": c["tipo"], "text": c["texto"].strip(), "en": c["en"].strip(), "es": c["es"].strip()} for c in data["mudancas"]]
    assert 0 < len(title) <= 90, "titulo: 1 a 90 letras"
    assert changes, "liste pelo menos uma mudança em ota-notas.json"
    for c in changes:
        assert c["kind"] in KINDS, f"tipo deve ser um de {KINDS}"
        assert all(0 < len(c[k]) <= 140 for k in ("text", "en", "es")), "texto, en e es: 1 a 140 letras"
    if previous and previous.is_file():
        old = json.loads(previous.read_text(encoding="utf-8"))
        check_previous(old, data["revisao"])
        assert old.get("version") == version or old.get("changes") != changes, \
            "ota-notas.json ainda descreve a atualização anterior; escreva o que mudou agora"
    return title, changes


def revision() -> str:
    rev = json.loads(NOTES.read_text(encoding="utf-8"))["revisao"]
    assert re.fullmatch(r"R\d+", rev), "revisao: R e o número, como R21"
    return rev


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
    ap.add_argument("--previous", type=Path, help="manifest.json publicado hoje")
    args = ap.parse_args()
    title, changes = load_notes(args.previous, args.version)
    package_name = f"pu2pny-v2-{args.version}.tar.gz"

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
    pkg = args.out / package_name
    pkg.write_bytes(blob)
    sha = hashlib.sha256(blob).hexdigest()

    manifest = {
        "schema": 1,
        "version": args.version,
        "revision": revision(),
        "kind": "Atualização",
        "package": BASE_URL + package_name,
        "sha256": sha,
        "notes": title,
        "changes": changes,
        "history": history("raspberry", revision(), changes),
    }
    (args.out / "manifest.json").write_text(json.dumps(manifest, ensure_ascii=False, indent=2), encoding="utf-8")
    print(f"OTA_BUNDLE_OK files={len(files)} bytes={len(blob)} sha256={sha}")


if __name__ == "__main__":
    main()
