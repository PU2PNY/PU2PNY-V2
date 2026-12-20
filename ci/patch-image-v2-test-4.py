#!/usr/bin/env python3
"""PU2PNY-V2 TEST-4 overlay: TEST-3 + OTA engine, config backup/reset and APRS position.

TEST build. NOT approved; nothing hardware-verified.

TEST-4 = every TEST-3 change (V2 panel, xombe codec opt-in/OFF, diagnostics, YSF
resilience ...) on the proven 5.12.002 base, plus the software already proven in CI:
  - /usr/local/sbin/2pny-update-manager 0.3.31.113  (OTA download %, install, rollback)
  - /usr/local/sbin/2pny-config-tool    0.3.0       (Expert: export / import / factory reset)
  - /usr/local/sbin/2pny-aprs           0.3.28      (APRS manual position beacon, opt-in)
  - panel/ (Expert + APRS screens) via the TEST-1 panel step
  - daemon (backend built by ci/prepare-v2-test-4-backend.py)
It does not touch RF scripts, MMDVMHost, DMRGateway, YSF/D-Star gateways, the hardware
probe or the Nextion/OLED display baseline.
"""
import importlib.util
import shutil
from pathlib import Path

REPO = Path(__file__).resolve().parents[1]
BACKUP = '.pre-v2t4'

HELPERS = (
    ('src/2pny-update-manager-0.3.31.113.py', 'usr/local/sbin/2pny-update-manager'),
    ('src/2pny-config-tool-0.3.0.py', 'usr/local/sbin/2pny-config-tool'),
    ('src/2pny-aprs-0.3.28.py', 'usr/local/sbin/2pny-aprs'),
)


def _load(rel, name):
    spec = importlib.util.spec_from_file_location(name, REPO / rel)
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


TEST3 = _load('ci/patch-image-v2-test-3.py', 'overlay_v2_t3')


def apply(root, board, backend, xombe_dir):
    root = Path(root).resolve()
    assert root != Path('/') and board == '32', 'V2 TEST-4 builds only board 32 (ARMv6)'
    changed = set(TEST3.apply(root, board, backend, xombe_dir))

    def put(relative, data, mode=None):
        path = root / relative
        assert not path.is_symlink(), relative
        if path.is_file():
            bak = path.with_name(path.name + BACKUP)
            if not bak.exists() and not bak.is_symlink():
                shutil.copy2(path, bak)
                changed.add(relative + BACKUP)
        assert not path.exists() or path.is_file(), relative
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_bytes(data.encode() if isinstance(data, str) else data)
        if mode is not None:
            path.chmod(mode)
        changed.add(relative)

    for src, dest in HELPERS:
        text = (REPO / src).read_text()
        assert text.startswith('#!'), src + ' must start with a shebang'
        compile(text, src, 'exec')
        put(dest, text, 0o755)

    put('etc/2pny/v2-build', 'PU2PNY-V2-TEST-4\n', 0o644)
    return changed
