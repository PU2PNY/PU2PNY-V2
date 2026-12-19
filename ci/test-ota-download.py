#!/usr/bin/env python3
"""SW test: panel-facing OTA engine (download -> install-staged -> status) in 0.3.31.113.

Drives the new update-manager commands against a throwaway fake root, with the
package served over a file:// URL (no network). Asserts:
  - download stages the package, verifies SHA-256, and status reports
    state=downloaded, progress_percent=100, staged.verified, staged.version;
  - install-staged applies via the proven transactional core (version bumped,
    payload installed) and status reports state=done with a backup listed;
  - delete-backup removes the restore point.
Runs entirely in software: no CI image, no hardware, no systemctl.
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
MANAGER = REPO / "src" / "2pny-update-manager-0.3.31.113.py"
CUR = "5.15.000"
NEW = "5.16.000-ota-test"


def run(argv, **kw):
    return subprocess.run(argv, check=True, text=True, capture_output=True, **kw)


def manager(args, env):
    return run([sys.executable, str(MANAGER), *args], env=env)


def main() -> int:
    assert PACKER.is_file(), "packer missing"
    assert MANAGER.is_file(), "manager 0.3.31.113 missing"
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
        panel = root / "usr/share/2pny/panel-516.js"
        panel.write_text("OLD\n")
        (stage / "usr/share/2pny/panel-516.js").write_text("NEW\n")
        (stage / "etc/2pny/ota-test.conf").write_text("ota=download\n")

        pk = run([sys.executable, str(PACKER), "--stage", str(stage), "--version", NEW,
                  "--from-compatible", CUR, "--out", str(out)])
        info = json.loads(pk.stdout)
        pkg, sha = Path(info["package"]), info["package_sha256"]
        url = "file://" + str(pkg.resolve())

        env = dict(os.environ, PU2PNY_ROOT=str(root))

        # 1) download
        manager(["download", url, sha, NEW], env=env)
        st = json.loads(manager(["status"], env=env).stdout)
        assert st.get("state") == "downloaded", f"state={st.get('state')}"
        assert st.get("progress_percent") == 100, f"progress={st.get('progress_percent')}"
        staged = st.get("staged") or {}
        assert staged.get("verified") is True and staged.get("version") == NEW, f"staged={staged}"

        # 2) install-staged (keep the backup)
        manager(["install-staged", sha, NEW, "1"], env=env)
        assert (root / "etc/2pny/version").read_text().strip() == NEW, "version not bumped"
        assert panel.read_text() == "NEW\n", "panel not updated"
        assert (root / "etc/2pny/ota-test.conf").is_file(), "new file not installed"
        st = json.loads(manager(["status"], env=env).stdout)
        assert st.get("state") == "done", f"state={st.get('state')}"
        backups = st.get("backups") or []
        assert len(backups) >= 1, f"no backup listed: {st}"

        # 3) delete-backup
        manager(["delete-backup", backups[0]], env=env)
        st = json.loads(manager(["status"], env=env).stdout)
        assert not (st.get("backups") or []), f"backup not removed: {st.get('backups')}"

    print("PASS: OTA download -> install-staged -> status -> delete-backup verified in software")
    return 0


if __name__ == "__main__":
    sys.exit(main())
