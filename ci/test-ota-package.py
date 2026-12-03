#!/usr/bin/env python3
"""SW test: OTA software-block package + transactional apply/rollback.

Builds a package with ci/build-ota-package.py, then drives the proven
update-manager through preflight -> prepare -> activate -> rollback against a
throwaway fake root (PU2PNY_ROOT), asserting the active tree changes on apply
and is fully restored on rollback. Runs entirely in software: no CI image, no
hardware, no systemctl (manager skips service actions when root != '/').
"""
from __future__ import annotations

import json
import os
import subprocess
import sys
import tempfile
from pathlib import Path

REPO = Path(__file__).resolve().parents[1]
PACKER = REPO / "ci" / "build-ota-package.py"
MANAGER = REPO / "src" / "2pny-update-manager-0.3.31.112.py"
CUR = "5.12.002"
NEW = "5.12.003-ota-test"


def run(argv, **kw):
    return subprocess.run(argv, check=True, text=True, capture_output=True, **kw)


def main() -> int:
    assert PACKER.is_file(), "packer missing"
    assert MANAGER.is_file(), "manager missing"
    with tempfile.TemporaryDirectory() as td:
        base = Path(td)
        root = base / "root"
        stage = base / "stage"
        out = base / "out"
        (root / "etc/2pny").mkdir(parents=True)
        (root / "usr/share/2pny").mkdir(parents=True)
        (stage / "usr/share/2pny").mkdir(parents=True)
        (stage / "etc/2pny").mkdir(parents=True)
        (root / "etc/2pny/version").write_text(CUR + "\n")
        panel = root / "usr/share/2pny/panel-511.js"
        panel.write_text("OLD\n")
        (stage / "usr/share/2pny/panel-511.js").write_text("NEW\n")
        newfile = root / "etc/2pny/ota-test.conf"
        (stage / "etc/2pny/ota-test.conf").write_text("ota=test\n")

        pk = run([sys.executable, str(PACKER), "--stage", str(stage), "--version", NEW,
                  "--from-compatible", CUR, "--out", str(out)])
        info = json.loads(pk.stdout)
        pkg, sha = info["package"], info["package_sha256"]

        env = dict(os.environ, PU2PNY_ROOT=str(root))
        run([sys.executable, str(MANAGER), "preflight", pkg, sha, NEW], env=env)
        prep = run([sys.executable, str(MANAGER), "prepare", pkg, sha, NEW], env=env)
        txid = json.loads(prep.stdout)["transaction_id"]
        run([sys.executable, str(MANAGER), "activate", txid], env=env)

        assert (root / "etc/2pny/version").read_text().strip() == NEW, "version not bumped"
        assert panel.read_text() == "NEW\n", "panel not updated"
        assert newfile.is_file(), "new file not installed"

        run([sys.executable, str(MANAGER), "rollback", txid], env=env)
        assert (root / "etc/2pny/version").read_text().strip() == CUR, "version not restored"
        assert panel.read_text() == "OLD\n", "panel not restored"
        assert not newfile.exists(), "created file not removed on rollback"

    print("PASS: OTA package build + transactional apply/rollback verified in software")
    return 0


if __name__ == "__main__":
    sys.exit(main())
