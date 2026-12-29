#!/usr/bin/env python3
"""Stage the PU2PNY-V2 NanoPi rootfs overlay (ARMv7 or ARM64).

Copies shared PU2PNY-V2 configs, audio prompts, init/sbin scripts, compiled Preact SPA,
offline host catalogs, Python helpers, AP6212 Wi-Fi firmware (for NEO Air / NEO Plus2),
and the board-native static Go daemon — while explicitly excluding Raspberry Pi prebuilt
ARMv6 binaries.
"""
from __future__ import annotations

import argparse
import json
import shutil
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]

HELPERS = {
    "2pny-aprs": "src/2pny-aprs-0.3.28.py",
    "2pny-config-tool": "src/2pny-config-tool-0.3.0.py",
}

OFFLINE_HOSTS = {
    "DMR_Hosts.txt": (
        "# PU2PNY-V2 offline starter DMR catalog\n"
        "BM_7242_Brazil\t7242\t7242.master.brandmeister.network\tpassw0rd\t62031\n"
        "BM_7244_Brazil\t7244\t7244.master.brandmeister.network\tpassw0rd\t62031\n"
        "BM_3102_United_States\t3102\t3102.master.brandmeister.network\tpassw0rd\t62031\n"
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

BOARD_META = {
    "nanopi-neo": {
        "arch": "armv7",
        "ota_channel": "v2-nanopi-armv7-ota",
        "ap6212": False,
        "dt_compat": "friendlyarm,nanopi-neo",
    },
    "nanopi-neo-air": {
        "arch": "armv7",
        "ota_channel": "v2-nanopi-armv7-ota",
        "ap6212": True,
        "dt_compat": "friendlyarm,nanopi-neo-air",
    },
    "nanopi-neo2": {
        "arch": "arm64",
        "ota_channel": "v2-nanopi-arm64-ota",
        "ap6212": False,
        "dt_compat": "friendlyarm,nanopi-neo2",
    },
    "nanopi-neo-plus2": {
        "arch": "arm64",
        "ota_channel": "v2-nanopi-arm64-ota",
        "ap6212": True,
        "dt_compat": "friendlyarm,nanopi-neo-plus2",
    },
}


def install_file(src: Path, dst: Path, mode: int) -> None:
    dst.parent.mkdir(parents=True, exist_ok=True)
    shutil.copyfile(src, dst)
    dst.chmod(mode)


def verify_daemon_elf(daemon: Path, arch: str) -> None:
    hdr = daemon.read_bytes()[:20]
    assert hdr[:4] == b"\x7fELF", f"daemon is not an ELF binary: {daemon}"
    e_class = hdr[4]
    e_machine = int.from_bytes(hdr[18:20], "little")
    if arch == "armv7":
        assert e_class == 1 and e_machine == 40, f"expected 32-bit ARM ELF for armv7, got class={e_class} machine={e_machine}"
    elif arch == "arm64":
        assert e_class == 2 and e_machine == 183, f"expected 64-bit AArch64 ELF for arm64, got class={e_class} machine={e_machine}"
    else:
        raise AssertionError(f"unsupported arch: {arch}")


def stage(overlay: Path, daemon: Path, version: str, board: str, arch: str) -> None:
    if overlay.exists():
        shutil.rmtree(overlay)
    overlay.mkdir(parents=True, exist_ok=True)

    verify_daemon_elf(daemon, arch)
    meta = BOARD_META[board]

    # 1. Copy shared V2 rootfs-overlay EXCEPT prebuilt Raspberry Pi binaries in usr/local/bin/
    base_overlay = ROOT / "buildroot/v2-universal/rootfs-overlay"
    for src in sorted(base_overlay.rglob("*")):
        if not src.is_file():
            continue
        rel = src.relative_to(base_overlay)
        if rel.parts[:3] == ("usr", "local", "bin"):
            # Never overwrite NanoPi native Buildroot binaries with RPi ARMv6 prebuilts!
            continue
        mode = 0o755 if (rel.parts[:2] == ("etc", "init.d") or rel.parts[:3] == ("usr", "local", "sbin")) else 0o644
        install_file(src, overlay / rel, mode)

    # 2. Install static native Go daemon
    install_file(daemon, overlay / "usr/local/bin/pu2pnyd", 0o755)

    # 3. Install Python helpers (syntax-checked)
    for name, rel in HELPERS.items():
        src = ROOT / rel
        compile(src.read_bytes(), str(src), "exec")
        install_file(src, overlay / "usr/local/sbin" / name, 0o755)

    # 4. Stage compiled Preact + TypeScript + Vite SPA into /www/
    spa_dist = ROOT / "web-ui/dist"
    assert (spa_dist / "index.html").is_file(), "web-ui/dist/index.html missing — run 'cd web-ui && npm run build' first"
    for src in sorted(spa_dist.rglob("*")):
        if src.is_file():
            rel = src.relative_to(spa_dist)
            install_file(src, overlay / "www" / rel, 0o644)

    # Keep fixed first-boot wizard.html on top
    wiz = ROOT / "buildroot/v2-universal/rootfs-overlay/www/wizard.html"
    install_file(wiz, overlay / "www/wizard.html", 0o644)

    # 5. Offline starter host catalogs
    hosts_dir = overlay / "usr/local/share/pu2pny/hosts"
    hosts_dir.mkdir(parents=True, exist_ok=True)
    for fname, content in OFFLINE_HOSTS.items():
        (hosts_dir / fname).write_text(content, encoding="utf-8")

    # 6. Install AP6212 (BCM43430, 26 MHz xtal) Wi-Fi firmware for onboard-Wi-Fi NanoPi boards
    if meta["ap6212"]:
        fw_src = ROOT / "buildroot/v2-nanopi/firmware/brcm"
        fw_dst = overlay / "lib/firmware/brcm"
        for fname in ("brcmfmac43430-sdio.bin", "brcmfmac43430-sdio.clm_blob", "brcmfmac43430-sdio.txt"):
            src = fw_src / fname
            assert src.is_file(), f"AP6212 firmware missing: {src}"
            install_file(src, fw_dst / fname, 0o644)
        # Also provide board-compatible NVRAM name looked up first by Linux 6.6 brcmfmac
        dt_nvram = f"brcmfmac43430-sdio.{meta['dt_compat']}.txt"
        install_file(fw_src / "brcmfmac43430-sdio.txt", fw_dst / dt_nvram, 0o644)

    # 7. Board, version, revision, and architecture-safe OTA channel metadata
    etc_dir = overlay / "etc/pu2pny"
    etc_dir.mkdir(parents=True, exist_ok=True)
    (etc_dir / "version").write_text(version.strip() + "\n", encoding="utf-8")
    rev = json.loads((ROOT / "ota-notas.json").read_text(encoding="utf-8"))["revisao"]
    (etc_dir / "revision").write_text(rev + "\n", encoding="utf-8")
    (etc_dir / "board").write_text(board + "\n", encoding="utf-8")
    ota_channel = meta["ota_channel"]
    (etc_dir / "ota-channel").write_text(ota_channel + "\n", encoding="utf-8")

    print(f"V2_NANOPI_OVERLAY_STAGED board={board} arch={arch} ap6212={meta['ap6212']} ota={ota_channel} version={version}")


def main() -> None:
    ap = argparse.ArgumentParser()
    ap.add_argument("overlay", type=Path)
    ap.add_argument("daemon", type=Path)
    ap.add_argument("--version", required=True)
    ap.add_argument("--board", required=True, choices=sorted(BOARD_META))
    ap.add_argument("--arch", choices=("armv7", "arm64"))
    args = ap.parse_args()
    arch = args.arch or BOARD_META[args.board]["arch"]
    stage(args.overlay.resolve(), args.daemon.resolve(), args.version, args.board, arch)


if __name__ == "__main__":
    main()
