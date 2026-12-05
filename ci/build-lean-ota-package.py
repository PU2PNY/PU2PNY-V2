#!/usr/bin/env python3
"""Empacotador OTA da base lean PU2PNY-V2.

Reúne os arquivos atualizáveis por OTA (painel /www, binário do daemon,
scripts de /usr/local/sbin, serviços /etc/init.d e configs /etc/pu2pny) a
partir dos overlays Buildroot e gera:

  - pu2pny-lean-update.tar.gz  (tar.gz com tudo sob payload/<caminho-na-imagem>)
  - manifest.json              (schema 1: version, package URL, sha256, notes)

O daemon (ota.go) baixa o manifest.json do release rolante `lean-ota-pizerow`,
confere o SHA-256, faz backup, aplica e reinicia; rollback restaura o backup.

Só caminhos dentro da allowlist do daemon entram no pacote (default-deny):
  /www/ /usr/local/bin/ /usr/local/sbin/ /etc/pu2pny/ /etc/init.d/
"""
import argparse
import hashlib
import io
import json
import os
import sys
import tarfile

REPO = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))

# (overlay relativo ao repo, caminho na imagem). Stage3 sobrepõe Stage1 no mesmo alvo.
SOURCES = [
    ("buildroot/lean-stage1/rootfs-overlay/www", "/www"),
    ("buildroot/lean-stage3/rootfs-overlay/www", "/www"),
    ("buildroot/lean-stage1/rootfs-overlay/usr/local/bin", "/usr/local/bin"),
    ("buildroot/lean-stage3/rootfs-overlay/usr/local/bin", "/usr/local/bin"),
    ("buildroot/lean-stage1/rootfs-overlay/usr/local/sbin", "/usr/local/sbin"),
    ("buildroot/lean-stage3/rootfs-overlay/usr/local/sbin", "/usr/local/sbin"),
    ("buildroot/lean-stage1/rootfs-overlay/etc/init.d", "/etc/init.d"),
    ("buildroot/lean-stage3/rootfs-overlay/etc/init.d", "/etc/init.d"),
    ("buildroot/lean-stage1/rootfs-overlay/etc/pu2pny", "/etc/pu2pny"),
    ("buildroot/lean-stage3/rootfs-overlay/etc/pu2pny", "/etc/pu2pny"),
]

ALLOWED_ROOTS = ("/www/", "/usr/local/bin/", "/usr/local/sbin/", "/etc/pu2pny/", "/etc/init.d/")
# Caminhos onde o bit de execução importa (scripts/binários).
EXEC_ROOTS = ("/usr/local/bin/", "/usr/local/sbin/", "/etc/init.d/")

PACKAGE_NAME = "pu2pny-lean-update.tar.gz"
PACKAGE_URL = (
    "https://github.com/PU2PNY/PU2PNY-V2/releases/download/"
    "lean-ota-pizerow/" + PACKAGE_NAME
)


def allowed(target: str) -> bool:
    return any(target.startswith(r) for r in ALLOWED_ROOTS)


def collect(version: str):
    """Devolve dict target_na_imagem -> (bytes, mode)."""
    files = {}
    for sub, image_root in SOURCES:
        base = os.path.join(REPO, sub)
        if not os.path.isdir(base):
            continue
        for dirpath, _dirs, names in os.walk(base):
            for name in names:
                if name.startswith("."):  # pula .gitkeep e afins
                    continue
                src = os.path.join(dirpath, name)
                if os.path.islink(src) or not os.path.isfile(src):
                    continue
                rel = os.path.relpath(src, base)
                target = image_root.rstrip("/") + "/" + rel.replace(os.sep, "/")
                if not allowed(target):
                    continue
                with open(src, "rb") as fh:
                    data = fh.read()
                src_exec = os.access(src, os.X_OK)
                mode = 0o755 if (src_exec or target.startswith(EXEC_ROOTS)) else 0o644
                files[target] = (data, mode)  # stage3 sobrepõe stage1
    # grava a versão explicitamente (o daemon também escreve ao aplicar)
    files["/etc/pu2pny/version"] = ((version + "\n").encode(), 0o644)
    return files


def build(version: str, out_dir: str, notes: str) -> None:
    files = collect(version)
    if not files:
        print("ERRO: nenhum arquivo coletado para o pacote OTA", file=sys.stderr)
        sys.exit(1)

    os.makedirs(out_dir, exist_ok=True)
    pkg_path = os.path.join(out_dir, PACKAGE_NAME)

    # tar.gz determinístico (ordem estável, sem mtime/uid variáveis)
    raw = io.BytesIO()
    with tarfile.open(fileobj=raw, mode="w:gz", format=tarfile.GNU_FORMAT) as tar:
        for target in sorted(files):
            data, mode = files[target]
            ti = tarfile.TarInfo("payload" + target)  # payload/www/index.html, ...
            ti.size = len(data)
            ti.mode = mode
            ti.mtime = 0
            ti.uid = ti.gid = 0
            ti.uname = ti.gname = "root"
            tar.addfile(ti, io.BytesIO(data))
    blob = raw.getvalue()
    with open(pkg_path, "wb") as fh:
        fh.write(blob)

    sha = hashlib.sha256(blob).hexdigest()
    manifest = {
        "schema": 1,
        "version": version,
        "package": PACKAGE_URL,
        "sha256": sha,
        "notes": notes,
    }
    with open(os.path.join(out_dir, "manifest.json"), "w", encoding="utf-8") as fh:
        json.dump(manifest, fh, ensure_ascii=False, indent=2)

    print(f"pacote: {pkg_path} ({len(blob)} bytes)")
    print(f"sha256: {sha}")
    print(f"versão: {version} · {len(files)} arquivos")


def main() -> None:
    ap = argparse.ArgumentParser(description="Empacotador OTA lean PU2PNY-V2")
    ap.add_argument("--version", required=True, help="versão do pacote (ex.: short SHA)")
    ap.add_argument("--out", default="out", help="diretório de saída")
    ap.add_argument("--notes", default="", help="notas da atualização")
    args = ap.parse_args()
    build(args.version, args.out, args.notes)


if __name__ == "__main__":
    main()
