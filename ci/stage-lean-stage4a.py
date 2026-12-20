#!/usr/bin/env python3
"""Package Stage 4A payload without taking ownership of the Stage 3 AP."""
import argparse
from pathlib import Path
import shutil

ROOT = Path(__file__).resolve().parents[1]
HELPERS = {
    "2pny-update-manager": "2pny-update-manager-0.3.31.113.py",
    "2pny-config-tool": "2pny-config-tool-0.3.0.py",
    "2pny-aprs": "2pny-aprs-0.3.28.py",
}


def stage(overlay: Path, daemon: Path):
    assert not overlay.exists(), "use a new overlay, never overwrite the baseline"
    assert daemon.is_file() and daemon.read_bytes()[:5] == b"\x7fELF\x01"

    def install(src, dest, mode):
        target = overlay / dest
        target.parent.mkdir(parents=True, exist_ok=True)
        shutil.copyfile(src, target)
        target.chmod(mode)

    install(daemon, "usr/local/bin/2pnyd", 0o755)
    for name, version in HELPERS.items():
        src = ROOT / "src" / version
        compile(src.read_bytes(), str(src), "exec")
        install(src, "usr/local/sbin/" + name, 0o755)

    # Stage separately. /www, the stage3 wizard, radio and AP remain untouched.
    # The full daemon uses /usr/share/2pny and a different state layout.
    for src in sorted((ROOT / "panel").iterdir()):
        if src.is_file():
            install(src, "usr/share/2pny/" + src.name, 0o644)

    marker = overlay / "etc/pu2pny/stage4a"
    marker.parent.mkdir(parents=True, exist_ok=True)
    marker.write_text("payload=installed\nactivation=disabled\nAP_owner=pu2pnyd-lean\n")
    print("STAGE4A_PAYLOAD_STAGED")


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("overlay", type=Path)
    parser.add_argument("daemon", type=Path)
    args = parser.parse_args()
    stage(args.overlay.resolve(), args.daemon.resolve())
