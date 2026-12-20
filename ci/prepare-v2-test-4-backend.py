#!/usr/bin/env python3
"""PU2PNY-V2 TEST-4 backend: TEST-2 backend + the daemon 0.3.28..0.3.30 features.

TEST build. NOT approved; nothing hardware-verified.

The 0.3.30 daemon source line (src/2pnyd-main-0.3.30.go) is a different chain from the
5.15 backend used by the proven image, so it is NOT swapped in wholesale (that would drop
5.x fixes). Instead only its delta over 0.3.27 is applied on top of the proven backend:
  - OTA catalog read from PU2PNY/PU2PNY-V2 releases;
  - /api/config/export, /api/config/import and system action factory-reset;
  - APRS manual position beacon fields.
Hunks that touch lines the 5.15 chain rewrote (version badge, reboot-case anchor) are
applied here by explicit anchors.
"""
from pathlib import Path
import subprocess
import sys

repo = Path(__file__).resolve().parents[1]
out = Path(sys.argv[1]).resolve()
arch = sys.argv[2]
subprocess.run([sys.executable, str(repo / 'ci/prepare-v2-test-2-backend.py'), str(out), arch], check=True)
main = out / 'main.go'
subprocess.run(['patch', '--no-backup-if-mismatch', '-p0', str(main), '-i',
                str(repo / 'ci/patches/v2-daemon-0.3.30-delta.patch')], check=True)
source = main.read_text()


def replace(old, new):
    global source
    assert source.count(old) == 1, old
    source = source.replace(old, new, 1)


# Version badge. The OTA compares the normalised release tag (pu2pny-v2-test-4 ->
# 2-test-4) with this string, so the panel does not claim an update for itself.
replace('appVersion            = "5.15.000"', 'appVersion            = "2-test-4"')

# factory-reset system action (from 0.3.30), placed before the full-report case.
anchor = '\tcase "full-report":\n'
case = (
    '\tcase "factory-reset":\n'
    '\t\tout, err := exec.Command("/usr/local/sbin/2pny-config-tool", "reset").CombinedOutput()\n'
    '\t\tif err != nil {\n'
    '\t\t\twriteJSON(w, 500, map[string]any{"error": "falha ao restaurar o padrão de fábrica", '
    '"detail": strings.TrimSpace(string(out))})\n'
    '\t\t\treturn\n'
    '\t\t}\n'
    '\t\twriteJSON(w, 200, map[string]any{"ok": true, "reboot_required": true, '
    '"message": "Configuração apagada. Reinicie o hotspot para voltar ao modo de configuração inicial."})\n'
    '\t\treturn\n'
)
replace(anchor, case + anchor)
main.write_text(source)
for needle in ('configExportHandler', 'configImportHandler', '"/api/config/export"',
               'position_enabled', 'PU2PNY/PU2PNY-V2/releases', 'case "factory-reset"'):
    assert needle in source, needle
print("PREPARE_V2_TEST4_BACKEND_OK", arch)
