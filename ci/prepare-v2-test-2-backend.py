#!/usr/bin/env python3
"""PU2PNY-V2 TEST-2 backend: TEST-1 backend + the /api/system full-report action.

TEST build. NOT approved; nothing hardware-verified.

Adds a read-only diagnostic report so the owner can send logs to root-cause the
YSF-no-audio issue: POST /api/system {action:"full-report"} returns a downloadable
text report with the selected protocol, service states, and local UDP sockets.
Raw configuration and journal output are excluded.
"""
from pathlib import Path
import subprocess
import sys

repo = Path(__file__).resolve().parents[1]
out = Path(sys.argv[1]).resolve()
arch = sys.argv[2]
subprocess.run([sys.executable, str(repo / 'ci/prepare-v2-backend.py'), str(out), arch], check=True)
main = out / 'main.go'
source = main.read_text()

anchor = '\tcase "reboot":'
assert source.count(anchor) == 1, 'reboot case anchor not unique'
case = (
    '\tcase "full-report":\n'
    '\t\tw.Header().Set("Cache-Control", "no-store")\n'
    '\t\twriteJSON(w, 200, map[string]any{"ok": true, "report": buildFullReport(r.Context()), '
    '"generated": time.Now().UTC().Format(time.RFC3339)})\n'
    '\t\treturn\n'
)
source = source.replace(anchor, case + anchor, 1)
if sys.argv[3:] == ["--buildroot"]:
    # Match the board-level discovery used by the Zero W recovery scripts.
    for iface in ("name", "d"):
        legacy = f'fileExists(filepath.Join("/sys/class/net", {iface}, "wireless"))'
        modern = f'fileExists(filepath.Join("/sys/class/net", {iface}, "phy80211"))'
        assert source.count(legacy) == 1, f"review Wi-Fi detection for {iface}"
        source = source.replace(legacy, f"({modern} || {legacy})", 1)
    # The AP wizard saves the persistent profile before rebooting.
    keep_ap = '\t\tKeepAP bool `json:"keep_ap"`'
    assert source.count(keep_ap) == 1
    source = source.replace(keep_ap, keep_ap + '\n\t\tRestart bool `json:"restart"`', 1)
    connect_start = '\tsnap := connectivitySnapshot()\n\twriteNetworkConnectState("associating",'
    assert source.count(connect_start) == 1
    source = source.replace(connect_start,
        '\tif in.Restart { saveWiFiAndRestart(w, r, in.SSID, in.Password, in.BSSID); return }\n'
        + connect_start, 1)
    source = source.replace('"18", "/usr/local/sbin/2pny-network-switch", "scan-json"',
                            '"38", "/usr/local/sbin/2pny-network-switch", "scan-json"', 1)
    setup_route = '\thttp.HandleFunc("/healthz", healthzHandler)'
    assert source.count(setup_route) == 1
    source = source.replace(setup_route, setup_route +
                            '\n\thttp.HandleFunc("/api/setup/ready", setupReadyHandler)', 1)
    wifi_link_anchor = '\twifiIface, ssid, wifiSignal, wifiQuality, wifiRSSI := currentWiFiLink()'
    assert source.count(wifi_link_anchor) == 1
    source = source.replace(wifi_link_anchor, wifi_link_anchor +
                            '\n\tif wifiIface == "" { wifiIface, ssid, wifiSignal, wifiQuality, wifiRSSI = directWiFiLink(wifis) }', 1)
    basic_guard = 'func basicApplyHandler(w http.ResponseWriter, r *http.Request) {'
    assert source.count(basic_guard) == 1
    source = source.replace(basic_guard, basic_guard + """
	if r.Method == http.MethodPost && !fileExists(provisionedFile) &&
		!setupHasInternet(cachedConnectivitySnapshot()) {
		writeJSON(w, http.StatusConflict, map[string]any{"error": "Conecte o hotspot à internet antes de configurar o rádio."})
		return
	}
""", 1)
    for anchor, instrumentation in (
        ('func writeWiFiScanState(state, message string, networks any) {',
         '\n\tif state == "scanning" || state == "ready" || state == "error" { recordWiFiEvent("scan=" + state) }'),
        ('func writeNetworkConnectState(state, message, ssid string) {',
         '\n\trecordWiFiEvent("connect=" + state)'),
        ('\thttp.HandleFunc("/healthz", healthzHandler)',
         '\n\thttp.HandleFunc("/api/network/diagnostic", wifiDiagnosticsHandler)'),
    ):
        assert source.count(anchor) == 1, anchor
        source = source.replace(anchor, anchor + instrumentation, 1)
    update_handler = "func updateStatusHandler("
    assert source.count(update_handler) == 1, 'review the inherited update handler'
    source = source.replace(update_handler, "func legacyUpdateStatusHandler(", 1)
    for name in ("update.go", "update_test.go", "wifi-restart.go", "wifi-restart_test.go", "wifi-diagnostics.go"):
        (out / name).write_bytes((repo / "runtime/v2" / name).read_bytes())
elif sys.argv[3:]:
    raise SystemExit("Unknown V2 backend option")

main.write_text(source)

(out / 'web_v2report.go').write_bytes((repo / 'runtime/v2/full-report.go').read_bytes())
print("PREPARE_V2_TEST2_BACKEND_OK", arch)
