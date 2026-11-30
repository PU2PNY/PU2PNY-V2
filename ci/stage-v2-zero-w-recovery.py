#!/usr/bin/env python3
"""Stage board-level Wi-Fi recovery and the offline boot report."""
import argparse
from pathlib import Path
import re
import shutil

SCRIPTS = (
    "2pny-network-core", "2pny-network-switch", "2pny-wifi-profiles",
    "2pny-wifi-apply", "2pny-ap-control",
)
LEGACY_WIFI = re.compile(r'test -d "(\$[a-zA-Z_][a-zA-Z_0-9]*)/wireless"')
UNITS = "etc/systemd/system"


def stage(root):
    root = root.resolve()
    if root == Path("/") or not (root / "usr/local/sbin/2pny-network-core").is_file():
        raise ValueError("Expected a PU2PNY-V2 staging or image root")
    for name in SCRIPTS:
        path = root / "usr/local/sbin" / name
        if path.is_file():
            source = path.read_text()
            if "/phy80211" not in source:
                updated = LEGACY_WIFI.sub(
                    r'{ test -d "\1/phy80211" || test -d "\1/wireless"; }', source
                )
                if name == "2pny-network-core" and updated == source:
                    raise ValueError("Review Wi-Fi discovery in 2pny-network-core")
                path.write_text(updated)
    wifi_apply = root / "usr/local/sbin/2pny-wifi-apply"
    if wifi_apply.is_file():
        source = wifi_apply.read_text()
        source = source.replace('AP_CANDIDATES = ("PU2PNY-OS",', 'AP_CANDIDATES = ("PU2PNY-V2", "PU2PNY-OS",', 1)
        compile(source, str(wifi_apply), "exec")
        wifi_apply.write_text(source)

    firmware = root / "usr/lib/firmware/brcm"
    model_nvram = firmware / "brcmfmac43430-sdio.raspberrypi,model-zero-w.txt"
    shutil.copyfile(model_nvram, firmware / "brcmfmac43430-sdio.txt")

    module = root / "etc/modules-load.d/2pny-zero-w-wifi.conf"
    module.parent.mkdir(parents=True, exist_ok=True)
    module.write_text("brcmfmac\n")
    runtime = Path(__file__).resolve().parents[1] / "runtime/v2/zero-w"
    report = root / "usr/local/sbin/2pny-zero-w-boot-report"
    shutil.copyfile(runtime / report.name, report)
    report.chmod(0o755)
    units = root / UNITS
    for name in ("2pny-zero-w-boot-report.service", "2pny-zero-w-boot-report.timer"):
        shutil.copyfile(runtime / name, units / name)
    timers = units / "timers.target.wants"
    timers.mkdir(exist_ok=True)
    for name in ("2pny-zero-w-boot-report.timer", "2pny-hourly-voice.timer"):
        if (units / name).is_file() and not (timers / name).is_symlink():
            (timers / name).symlink_to(Path("..") / name)


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("root", type=Path)
    stage(parser.parse_args().root)
