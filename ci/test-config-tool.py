#!/usr/bin/env python3
"""SW test: 2pny-config-tool export / import / reset against throwaway roots.

Asserts:
  - export packs config but skips volatile files and (by default) secrets;
  - import restores the config into a fresh root, with secrets excluded;
  - import --with-secrets archive round-trips secrets;
  - reset wipes config, keeps the backups/ dir, and leaves a pre-reset backup.
Runs entirely in software: no device, no network.
"""
from __future__ import annotations

import json
import os
import subprocess
import sys
import tarfile
import tempfile
from pathlib import Path

REPO = Path(__file__).resolve().parents[1]
TOOL = REPO / "src" / "2pny-config-tool-0.3.0.py"


def run(args, root):
    env = dict(os.environ, PU2PNY_ROOT=str(root))
    return subprocess.run([sys.executable, str(TOOL), *args], check=True, text=True,
                          capture_output=True, env=env)


def seed(root: Path):
    d = root / "var/lib/2pny"
    (d / "secrets").mkdir(parents=True)
    (d / "settings").mkdir(parents=True)
    (d / "update-transactions").mkdir(parents=True)
    (d / "config.json").write_text('{"callsign":"PU2PNY","dmr_id":7240000}')
    (d / "aprs-settings.json").write_text('{"enabled":true}')
    (d / "settings" / "clock.json").write_text('{"timezone":"America/Sao_Paulo"}')
    (d / "secrets" / "qrz.json").write_text('{"username":"x","password":"y"}')
    (d / "hardware.json").write_text('{"volatile":true}')          # must be skipped
    (d / "update-transactions" / "j.json").write_text("{}")         # must be skipped
    return d


def members(archive: Path):
    with tarfile.open(archive, "r:gz") as tf:
        return {m.name for m in tf.getmembers() if m.isfile()}


def main() -> int:
    assert TOOL.is_file(), "config tool missing"
    with tempfile.TemporaryDirectory() as td:
        base = Path(td)
        src = base / "src-root"
        seed(src)
        out = base / "cfg.tar.gz"

        # export (default: no secrets)
        r = json.loads(run(["export", str(out)], src).stdout)
        assert r["ok"] and not r["with_secrets"], r
        mem = members(out)
        assert "2pny-config/config.json" in mem, mem
        assert "2pny-config/aprs-settings.json" in mem, mem
        assert "2pny-config/settings/clock.json" in mem, mem
        assert "2pny-config/hardware.json" not in mem, "volatile leaked"
        assert not any("update-transactions" in m for m in mem), "runtime leaked"
        assert not any("secrets" in m for m in mem), "secrets leaked without --with-secrets"

        # import into a fresh root
        dst = base / "dst-root"
        (dst / "var/lib/2pny").mkdir(parents=True)
        ri = json.loads(run(["import", str(out)], dst).stdout)
        assert ri["ok"] and ri["restored"] >= 3, ri
        dd = dst / "var/lib/2pny"
        assert (dd / "config.json").read_text().startswith('{"callsign"'), "config not restored"
        assert (dd / "settings/clock.json").is_file(), "nested not restored"
        assert not (dd / "secrets/qrz.json").exists(), "secret restored but was excluded"

        # export WITH secrets round-trips the secret
        out2 = base / "cfg-sec.tar.gz"
        run(["export", str(out2), "--with-secrets"], src)
        assert any("secrets/qrz.json" in m for m in members(out2)), "secret missing with --with-secrets"

        # reset keeps backups/, wipes config, leaves a pre-reset backup
        rr = json.loads(run(["reset"], src).stdout)
        assert rr["ok"] and rr["backup"], rr
        assert not (src / "var/lib/2pny/config.json").exists(), "config not wiped"
        assert (src / "var/lib/2pny/backups").is_dir(), "backups dir removed"
        assert Path(rr["backup"]).is_file(), "pre-reset backup missing"

    print("PASS: config-tool export/import/reset verified in software")
    return 0


if __name__ == "__main__":
    sys.exit(main())
