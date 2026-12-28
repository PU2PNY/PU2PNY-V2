#!/usr/bin/env python3
"""Stage the unified PU2PNY-V2 Universal rootfs overlay.

Combines:
  - Static ARMv6hf Go daemon (/usr/local/bin/pu2pnyd)
  - Unified V2 web panel (panel/* -> /www/) + fixed first-boot wizard.html
  - Verified Python helpers (2pny-config-tool, 2pny-aprs)
  - Broadcom Wi-Fi firmware (BCM43430 for Pi Zero W/Pi 3 + BCM43455 for Pi 3B+/Pi 4)
  - Offline starter host catalogs (/usr/local/share/pu2pny/hosts/)
  - Version stamp (/etc/pu2pny/version)
"""
import argparse
import json
import shutil
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]

HELPERS = {
    "2pny-config-tool": "src/2pny-config-tool-0.3.0.py",
    "2pny-aprs": "src/2pny-aprs-0.3.28.py",
}

OFFLINE_HOSTS = {
    "DMR_Hosts.txt": (
        "# PU2PNY-V2 offline starter DMR catalog\n"
        "BM_7242_Brazil\t7242\t7242.master.brandmeister.network\tpassw0rd\t62031\n"
        "BM_3102_United_States\t3102\t3102.master.brandmeister.network\tpassw0rd\t62031\n"
        "BM_3103_United_States\t3103\t3103.master.brandmeister.network\tpassw0rd\t62031\n"
        "BM_2681_Portugal\t2681\t2681.master.brandmeister.network\tpassw0rd\t62031\n"
        "BM_2141_Spain\t2141\t2141.master.brandmeister.network\tpassw0rd\t62031\n"
        "TGIF_Network\t31665\ttgif.network\tpassw0rd\t62031\n"
        "FreeDMR_Brasil\t724\tbr.freedmr.uk\tpassw0rd\t62031\n"
        "DMR+_IPSC2_Brazil\t7240\tipsc2.dmrbrasil.net\tPASSWORD\t55555\n"
    ),
    "XLXHosts.txt": (
        "# PU2PNY-V2 offline starter XLX catalog\n"
        "026;82.152.175.30;4003\n"
        "300;xlx300.ampr.org;4004\n"
    ),
    "DPlus_Hosts.txt": (
        "# PU2PNY-V2 offline starter DPlus catalog\n"
        "REF001\tref001.dstargateway.org\n"
        "REF018\tref018.dstargateway.org\n"
        "REF030\tref030.dstargateway.org\n"
    ),
    "DExtra_Hosts.txt": (
        "# PU2PNY-V2 offline starter DExtra catalog\n"
        "XRF002\txrf002.openquad.net\n"
    ),
    "DCS_Hosts.txt": (
        "# PU2PNY-V2 offline starter DCS catalog\n"
        "DCS001\tdcs001.xreflector.net\n"
        "DCS018\tdcs018.xreflector.net\n"
    ),
    "YSFHosts.txt": (
        "# PU2PNY-V2 offline starter YSF catalog\n"
        "72426;BR-XLX026;YSF XLX026 Brasil;82.152.175.30;42000;001\n"
        "72401;BR-YSF-BRASIL;YSF Brasil;ysfbrasil.ddns.net;42000;001\n"
        "21493;US-AmericaLink;AmericaLink YSF;americalink.ysfreflector.de;42000;001\n"
    ),
    "FCSHosts.txt": (
        "# PU2PNY-V2 offline starter FCS catalog\n"
        "FCS001\tfcs001.xreflector.net\n"
        "FCS002\tfcs002.xreflector.net\n"
    ),
    "P25Hosts.txt": (
        "# PU2PNY-V2 offline starter P25 catalog\n"
        "10200\tp25.reflector.ampr.org\t41000\n"
        "724\tp25.dmrbrasil.net\t41000\n"
    ),
    "NXDNHosts.txt": (
        "# PU2PNY-V2 offline starter NXDN catalog\n"
        "65000\tnxdn.reflector.ampr.org\t41400\n"
        "724\tnxdn.dmrbrasil.net\t41400\n"
    ),
    "M17Hosts.txt": (
        "# PU2PNY-V2 offline starter M17 catalog\n"
        "M17-M17\tref.m17.link\t17000\n"
        "M17-BRA\tm17-bra.m17.link\t17000\n"
    ),
}


def install_file(src: Path, dst: Path, mode: int) -> None:
    dst.parent.mkdir(parents=True, exist_ok=True)
    shutil.copyfile(src, dst)
    dst.chmod(mode)


def stage(overlay: Path, daemon: Path, version: str) -> None:
    if overlay.exists():
        shutil.rmtree(overlay)
    overlay.mkdir(parents=True, exist_ok=True)

    assert daemon.is_file() and daemon.read_bytes()[:5] == b"\x7fELF\x01", "daemon must be 32-bit ARM ELF"
    install_file(daemon, overlay / "usr/local/bin/pu2pnyd", 0o755)

    for name, rel in HELPERS.items():
        src = ROOT / rel
        compile(src.read_bytes(), str(src), "exec")
        install_file(src, overlay / "usr/local/sbin" / name, 0o755)

    # Stage compiled modern Preact + TypeScript + Vite SPA into /www/
    spa_dist = ROOT / "web-ui/dist"
    assert (spa_dist / "index.html").is_file(), "web-ui/dist/index.html missing — run 'cd web-ui && npm run build' first"
    for src in sorted(spa_dist.rglob("*")):
        if src.is_file():
            rel = src.relative_to(spa_dist)
            install_file(src, overlay / "www" / rel, 0o644)

    # Copy fixed first-boot wizard.html on top
    wiz = ROOT / "buildroot/v2-universal/rootfs-overlay/www/wizard.html"
    install_file(wiz, overlay / "www/wizard.html", 0o644)

    # Copy Broadcom Wi-Fi firmwares (43430 + 43455) so both Pi Zero W and Pi 4 Wi-Fi work out of the box
    brcm_src = ROOT / "buildroot/lean-stage1/rootfs-overlay/lib/firmware/brcm"
    for fw in sorted(brcm_src.iterdir()):
        if fw.is_file():
            install_file(fw, overlay / "lib/firmware/brcm" / fw.name, 0o644)

    # Offline starter host catalogs (always selectable without internet)
    hosts_dir = overlay / "usr/local/share/pu2pny/hosts"
    hosts_dir.mkdir(parents=True, exist_ok=True)
    for fname, content in OFFLINE_HOSTS.items():
        (hosts_dir / fname).write_text(content, encoding="utf-8")

    # Version stamp
    ver_file = overlay / "etc/pu2pny/version"
    ver_file.parent.mkdir(parents=True, exist_ok=True)
    ver_file.write_text(version.strip() + "\n", encoding="utf-8")

    rev = json.loads((ROOT / "ota-notas.json").read_text(encoding="utf-8"))["revisao"]
    (overlay / "etc/pu2pny/revision").write_text(rev + "\n", encoding="utf-8")

    print(f"V2_UNIVERSAL_OVERLAY_STAGED version={version}")


def main() -> None:
    ap = argparse.ArgumentParser()
    ap.add_argument("overlay", type=Path)
    ap.add_argument("daemon", type=Path)
    ap.add_argument("--version", required=True)
    args = ap.parse_args()
    stage(args.overlay.resolve(), args.daemon.resolve(), args.version)


if __name__ == "__main__":
    main()
