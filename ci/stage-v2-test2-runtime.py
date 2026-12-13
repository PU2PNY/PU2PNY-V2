#!/usr/bin/env python3
"""Copy approved TEST-2 runtime from its read-only root filesystem."""
import argparse
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys

RUNTIME = (
    "usr/local/sbin/2pny-*", "usr/local/sbin/pu2pny-capability-scan",
    "usr/local/libexec/2pny-*", "usr/local/libexec/pu2pny/**/*",
    "usr/local/share/dstargateway.d/*",
    "usr/share/2pny/*", "usr/share/2pny/**/*",
    "var/lib/2pny/hosts/*",
    "etc/2pny/board-id", "etc/2pny/version",
    "etc/NetworkManager/conf.d/*2pny*.conf",
    "etc/NetworkManager/dispatcher.d/*2pny*",
    "etc/NetworkManager/dnsmasq-shared.d/2pny-captive.conf",
    "usr/share/fonts/truetype/dejavu/DejaVuSansMono-Bold.ttf",
    "etc/avahi/avahi-daemon.conf", "etc/avahi/services/2pny-http.service",
    "etc/mosquitto/conf.d/pu2pny-local.conf",
    "etc/udev/rules.d/*pu2pny*",
    "etc/modules-load.d/2pny-i2c.conf",
    "etc/systemd/system/2pny*", "etc/systemd/system/2pny*.service.d/*.conf",
    "etc/systemd/system/pu2pny-*", "etc/systemd/system/helix-voice*.service",
    "etc/systemd/journald.conf.d/*2pny.conf",
)
GATEWAYS = (
    "2pny-direct-core", "DMRGateway", "dstargateway", "YSFGateway",
    "DAPNETGateway", "P25Gateway", "NXDNGateway", "dgwvoicetransmit",
    "DMR2NXDN", "DMR2YSF", "YSF2DMR", "YSF2NXDN", "YSF2P25",
)
BOOT_UNITS = (
    "2pny-eventd.service", "2pny-network-manager.service",
    "2pny-network-core.service", "2pny-network-online.service",
    "2pny-mdns-alias.service", "2pny-mdns-guard.service",
    "2pny-wifi-retry-reconcile.service", "2pnyd.service",
    "2pny-hardware-manager.service", "2pny-hardware-detect.service",
    "2pny-mmdvmhost.service", "2pny-profile-autostart.service",
    "2pny-operational-restore.service", "2pny-operational-apply.path",
    "2pny-display-detect.path", "2pny-display-core.service",
    "2pny-display-reconcile.service", "2pny-display-apply-request.path",
)
# TEST-2 delegates AP/DHCP to its network core, not the default daemons.
MASKED_UNITS = (
    "hostapd.service", "dnsmasq.service", "NetworkManager-wait-online.service",
    "2pny-firstboot.service", "2pny-setup-watch.service",
)
REQUIRED = (
    "usr/share/2pny/wizard.html", "usr/share/2pny/protocols.html",
    "usr/share/2pny/radioid.html", "usr/share/2pny/rf-access.html",
    "usr/share/2pny/network/hostapd.template",
    "usr/share/2pny/network/dnsmasq-ap.template",
    "usr/local/sbin/2pny-network-core", "usr/local/sbin/2pny-wifi-profiles",
    "usr/local/libexec/pu2pny/2pny-network-manager",
    "etc/systemd/system/2pny-network-core.service",
    "etc/systemd/system/2pny-mmdvmhost.service",
)


def stage_first_access(target):
    wizard = target / "usr/share/2pny/wizard.html"
    page = wizard.read_text()
    changes = (
        ("candidates.unshift(location.origin)", "candidates.push(location.origin)"),
        ("let j=await r.json().catch(()=>({}));if(!r.ok)throw new Error(j.error||'Falha na operação');",
         "let j=await r.json().catch(()=>({}));if(!r.ok){let err=new Error(j.error||'Falha na operação');err.status=r.status;throw err}"),
        ("if(!ethernetAutoAdvanced&&!alreadyProvisioned&&c.internet&&c.ethernet&&\n"
         "     new URLSearchParams(location.search).get('step')!=='1'){",
         "if(!ethernetAutoAdvanced&&!alreadyProvisioned&&c.internet&&c.ethernet&&\n"
         "     c.default_interface===c.ethernet_interface&&\n"
         "     !new URLSearchParams(location.search).has('step')){"),
        ("location.replace(bases[i]+'/wizard?step=2')", "location.replace(bases[i]+'/')"),
        ("location.replace(base+(alreadyProvisioned?'/internet':'/wizard?step=2'))",
         "location.replace(base+'/')"),
        ("O PU2PNY validará associação e IP antes de concluir a troca. Esta tela procurará o novo endereço automaticamente.",
         "Preparando a troca para o Wi-Fi escolhido. Mantenha esta página aberta."),
        ("let box=q('wifiResult'),offlineShown=false,failed=false;",
         "let box=q('wifiResult'),offlineShown=false;"),
        ("while(true){\n    try{\n      let st=await getj('/api/network/connect/status');",
         "while(Date.now()<reconnectDeadline){\n    try{\n      let st=await getj('/api/network/connect/status');\n"
         "      if(st.ssid!==ssid){await new Promise(r=>setTimeout(r,400));continue}"),
        ("failed=true;localStorage.removeItem('pu2pny-pending-ssid');",
         "localStorage.removeItem('pu2pny-pending-ssid');"),
        ("for(let i=0;i<90;i++){if(await continueAfterReconnect())return;await new Promise(r=>setTimeout(r,400))}",
         "if(await continueAfterReconnect())return"),
        ("      if(await continueAfterReconnect())return\n    }\n    if(Date.now()",
         "      if(location.hostname==='10.43.0.1'&&await continueAfterReconnect())return\n    }\n    if(Date.now()"),
        ("<b>O PU2PNY está trocando de rede.</b><br>Aguardando ele reaparecer automaticamente...",
         "<b>O acesso pelo AP foi interrompido.</b><br>Conecte este aparelho ao mesmo Wi-Fi escolhido. "
         "O painel será aberto assim que o hotspot responder"),
        ("    if(Date.now()>reconnectDeadline&&!failed){\n"
         "      q('reconnectText').innerHTML='<b>A rede está demorando mais que o normal.</b><br>"
         "O PU2PNY continua sendo procurado automaticamente. Se a associação falhar, o AP PU2PNY-V2 será restaurado.';\n"
         "      reconnectDeadline=Date.now()+180000;\n    }\n"
         "    await new Promise(r=>setTimeout(r,400))\n  }",
         "    await new Promise(r=>setTimeout(r,400))\n  }\n"
         "  localStorage.removeItem('pu2pny-pending-ssid');\n"
         "  q('reconnectOverlay').hidden=true;\n  q('wifiConnect').disabled=false;\n"
         "  box.className='result error';\n"
         "  box.innerHTML='O painel ainda não respondeu. Na rede escolhida, abra "
         "<a href=\"http://pu2pny-v2.local/\">pu2pny-v2.local</a>. "
         "Se o hotspot voltar ao AP, reconecte-se e confira a senha.';"),
        ("q('keepap').checked=multi;", "q('keepap').checked=false;"),
        ("    watchWiFiConnection(ssid,accepted.eta_seconds)",
         "    q('wpass').value='';\n    watchWiFiConnection(ssid,accepted.eta_seconds)"),
        ("// WIZ-010: depois do primeiro Wi-Fi/uplink funcional, não repetir a tela de rede.\n"
         "    step(2);startHardware();",
         "// A conexão cabeada pode já ter iniciado a detecção durante a consulta.\n"
         "    if(!ethernetAutoAdvanced){step(2);startHardware();}"),
        ("    // During a one-radio AP -> client handoff the browser can lose the HTTP",
         "    if(e.status){\n      localStorage.removeItem('pu2pny-pending-ssid');\n"
         "      q('wifiConnect').disabled=false;\n      box.className='result error';\n"
         "      box.textContent=e.message;\n      return\n    }\n"
         "    // During a one-radio AP -> client handoff the browser can lose the HTTP"),
    )
    for before, after in changes:
        if page.count(before) != 1:
            raise ValueError(f"Review first-access wizard anchor: {before[:100]}")
        page = page.replace(before, after, 1)
    wizard.write_text(page)



def stage_wifi_restart(target):
    wizard = target / "usr/share/2pny/wizard.html"
    page = wizard.read_text()
    changes = (
        ("function step(n){",
         "function setupOnline(c){return !!(c&&c.internet&&c.default_interface&&(c.wifi||c.ethernet))}\n"
         "function step(n){\n  if(n>1&&!alreadyProvisioned&&!setupOnline(lastConnectivity))n=1;"),
        ("  q('toHardware').disabled=false;\n  q('toHardware').textContent=c.internet?'Continuar para preparar hardware →':'Continuar sem internet →';",
         "  q('toHardware').disabled=!alreadyProvisioned&&!setupOnline(c);\n"
         "  q('toHardware').textContent=setupOnline(c)?'Continuar para preparar hardware →':'Aguardando internet';"),
        (">Continuar sem internet →</button>", ' disabled>Aguardando internet</button>'),
        ("  if(requested>=1&&requested<=3){",
         "  if(!alreadyProvisioned&&!setupOnline(lastConnectivity)){\n"
         "    step(1);await loadWiFiCountry();loadWifi();\n"
         "  }else if(requested>=1&&requested<=3){"),
        ("else if(lastConnectivity&&lastConnectivity.internet){",
         "else if(setupOnline(lastConnectivity)){"),
        ("q('toHardware').onclick=function(){step(2);startHardware()};",
         "q('toHardware').onclick=function(){if(!setupOnline(lastConnectivity))return;step(2);startHardware()};"),
        ("setTimeout(()=>ctl.abort(),900)", "setTimeout(()=>ctl.abort(),3500)"),
        ("await fetch(base+'/healthz?ts='+Date.now(),{mode:'no-cors',cache:'no-store',signal:ctl?ctl.signal:undefined});\n"
         "    if(t)clearTimeout(t);return true",
         "let readyURL=base+'/api/setup/ready'+(ssid?'?ssid='+encodeURIComponent(ssid):'');\n"
         "    let response=await fetch(readyURL,{cache:'no-store',signal:ctl?ctl.signal:undefined});\n"
         "    if(t)clearTimeout(t);return response.ok&&(await response.json()).ready===true"),
        ("async function reachable(base){", "async function reachable(base,ssid){"),
        ("async function continueAfterReconnect(){", "async function continueAfterReconnect(ssid){"),
        ("    if(await reachable(base)){", "    if(await reachable(base,ssid)){"),
        ("if(location.hostname==='10.43.0.1'&&await continueAfterReconnect())return",
         "if(await continueAfterReconnect(ssid))return"),
        ("        if(await continueAfterReconnect())return", "        if(await continueAfterReconnect(ssid))return"),
        ('let access=(n.resume_urls&&n.resume_urls.length?n.resume_urls[0]:"http://pu2pny-v2.local");box.innerHTML=',
         'let access=(n.resume_urls||[]).map(url=>esc(url)).join(" · ")||"http://pu2pny-v2.local";box.innerHTML='),
        ('+esc(access)+"</b>. O endereço 10.43.0.1', '+access+"</b>. O endereço 10.43.0.1'),
        ("if(st.ssid!==ssid){await new Promise(r=>setTimeout(r,400));continue}",
         "if(st.ssid!==ssid&&st.state!=='recovery_ap'){await new Promise(r=>setTimeout(r,400));continue}"),

        ('>Conectar Wi‑Fi</button>', '>Salvar Wi‑Fi e reiniciar</button>'),
        ("  q('wifiConnect').disabled=true;",
         "  if(!window.confirm('O hotspot vai salvar esta rede, desligar o AP e reiniciar. "
         "Depois, conecte este aparelho ao mesmo Wi-Fi para reabrir o painel.'))return;\n"
         "  q('wifiConnect').disabled=true;\n  showReconnect(ssid);"),
        ("keep_ap:q('keepap').checked", "keep_ap:false,restart:true"),
        ("Preparando a troca para o Wi-Fi escolhido. Mantenha esta página aberta.",
         "Salvando a rede. O AP será desligado durante o reinício do hotspot."),
        ("O acesso pelo AP foi interrompido.", "O hotspot está reiniciando e o AP foi desconectado."),
        ("      q('wifiConnect').disabled=false;\n      box.className='result error';\n"
         "      box.textContent=e.message;",
         "      q('wifiConnect').disabled=false;\n      q('reconnectOverlay').hidden=true;\n"
         "      box.className='result error';\n      box.textContent=e.message;"),
        ("if(st.state==='error')throw new Error(st.message||'Falha ao buscar redes');",
         "if(st.state==='error'){renderNetworks([]);hint.textContent=st.message||'Falha ao buscar redes';"
         "btn.disabled=false;btn.textContent='↻ Buscar redes';return}"),
        ("vs.version||'PU2PNY-V2'", "'V2 · Wi-Fi R9'"),
    )
    for before, after in changes:
        if page.count(before) != 1:
            raise ValueError(f"Review Wi-Fi restart wizard anchor: {before}")
        page = page.replace(before, after, 1)
    runtime = Path(__file__).resolve().parents[1] / "runtime/v2"
    trace = (runtime / "wifi-diagnostics.js").read_text()
    button = '<button class="btn" type="button" data-wifi-diagnostic>Baixar log da conexão</button>'
    for anchor in ('<div class="languagebox">', '<div class="reconnectbox">',
                   '<section id="step1">', '<section id="step2" class="hidden">',
                   '<section id="step3" class="hidden">', '<section id="step4" class="hidden">'):
        if page.count(anchor) != 1:
            raise ValueError(f"Review diagnostic button: {anchor}")
        page = page.replace(anchor, anchor + '\n' + button, 1)
    for anchor, event in (
        ('  if(n>1&&!alreadyProvisioned&&!setupOnline(lastConnectivity))n=1;', '"screen=" + n'),
        ("  let ov=q('reconnectOverlay');ov.hidden=false;", '"reconnect_overlay"'),
        ("    let v=sel.value;localStorage.setItem('pu2pny-language',v);", '"language_selected"'),
        ("  btn.disabled=true;btn.textContent='Buscando...';", '"scan_requested"'),
        ("      if(st.ssid!==ssid&&st.state!=='recovery_ap')", None),
        ("  q('wifiConnect').disabled=true;\n  showReconnect(ssid);", '"save_requested"'),
        ("      location.replace(base+'/');", None),
    ):
        if page.count(anchor) != 1:
            raise ValueError(f"Review wizard trace: {anchor}")
        if anchor == "      location.replace(base+'/');":
            page = page.replace(anchor, '      pu2pnyWiFiLog("wifi_ipv4_confirmed");\n' + anchor, 1)
        elif event is None:
            page = page.replace(anchor,
                '      if(["saving","restarting","connected","error","recovery_ap"].includes(st.state)) '
                'pu2pnyWiFiLog("connect=" + st.state);\n' + anchor, 1)
        else:
            page = page.replace(anchor, anchor + '\n    pu2pnyWiFiLog(' + event + ');', 1)
    main_script = '<script>\nconst q=id=>document.getElementById(id);'
    if page.count(main_script) != 1:
        raise ValueError("Review wizard diagnostic initialization")
    page = page.replace(main_script, '<script>\n' + trace + '\n</script>\n' + main_script, 1)
    connection_dropped = "      if(!offlineShown){q('reconnectText')"
    if page.count(connection_dropped) != 1:
        raise ValueError("Review browser handoff trace")
    page = page.replace(connection_dropped,
        '      if(!offlineShown)pu2pnyWiFiLog("hotspot_unreachable");\n' + connection_dropped, 1)
    light_styles = """
<style>
html[data-theme=light] .notice,html[data-theme=light] .info {color:#154468}
html[data-theme=light] .result.error {color:#9a2130}
html[data-theme=light] .result.success {color:#07543a}
</style>
"""
    if page.count("</head>") != 1:
        raise ValueError("Review wizard theme styles")
    wizard.write_text(page.replace("</head>", light_styles + "</head>", 1))

    daemon = target / "etc/systemd/system/2pnyd.service"
    unit = daemon.read_text()
    writable = "ReadWritePaths=/var/lib/2pny /run"
    if unit.count(writable) != 1:
        raise ValueError("Review writable paths for Wi-Fi persistence")
    daemon.write_text(unit.replace(writable,
        writable + " /etc/NetworkManager/system-connections", 1))

    network = target / "usr/local/sbin/2pny-network-core"
    script = network.read_text()
    pid = "  HOSTAPD_PID=$!\n"
    if script.count(pid) != 1:
        raise ValueError("Review hostapd PID handling")
    script = script.replace(pid,
        pid + '  printf "%s\\n" "$HOSTAPD_PID" >"$RUN/hostapd.pid"\n', 1)
    old_wlist = '    test -d "$p/wireless" || continue'
    if script.count(old_wlist) == 1:
        script = script.replace(old_wlist, '    test -d "$p/phy80211" || test -d "$p/wireless" || continue', 1)
    old_active = """active_wifi(){
  nmcli -t -f DEVICE,TYPE,STATE device status 2>/dev/null | awk -F: '$2=="wifi" && $3=="connected"{print $1;exit}'
}"""
    if script.count(old_active) == 1:
        script = script.replace(old_active, r"""active_wifi(){
  for _w in $(wifi_list); do
    if iw dev "$_w" link 2>/dev/null | grep -q 'Connected to' && has_global_v4 "$_w"; then
      printf '%s\n' "$_w"
      return 0
    fi
  done
  nmcli -t -f DEVICE,TYPE,STATE device status 2>/dev/null | awk -F: '$2=="wifi" && $3=="connected"{print $1;exit}'
}""", 1)
    connection = """if nmcli -t -f NAME connection show 2>/dev/null | grep -Fxq 'PU2PNY-WIFI'; then
  # Reassert"""
    if script.count(connection) != 1:
        raise ValueError("Review saved Wi-Fi boot loading")
    script = script.replace(connection, r"""note_wifi_boot(){
    printf '%s %s\n' "$(cut -d' ' -f1 /proc/uptime)" "$1" >>"$RUN/wifi-boot-events"
}
DIRECT_CONF="$STATE/wifi-direct.conf"
if test -r "$DIRECT_CONF"; then
  WIFI_BOOT_OK=0
  SAVED_SSID="$(cat "$STATE/wifi-direct.ssid" 2>/dev/null | head -1 || true)"
  SAVED_IF="$(wifi_list | head -1)"
  log "connecting directly via wpa_supplicant on $SAVED_IF (SSID=$SAVED_SSID)"
  nmcli device disconnect "$SAVED_IF" >/dev/null 2>&1 || true
  nmcli device set "$SAVED_IF" managed no >/dev/null 2>&1 || true
  systemctl stop wpa_supplicant.service >/dev/null 2>&1 || true
  rm -f "/run/wpa_supplicant/$SAVED_IF"
  rfkill unblock wifi >/dev/null 2>&1 || true
  REG="$(cat "$STATE/wifi-country" 2>/dev/null || echo BR)"; [[ "$REG" =~ ^[A-Z]{2}$ ]] || REG=BR
  iw reg set "$REG" >/dev/null 2>&1 || true
  ip link set "$SAVED_IF" down >/dev/null 2>&1 || true
  ip addr flush dev "$SAVED_IF" >/dev/null 2>&1 || true
  ip link set "$SAVED_IF" up >/dev/null 2>&1 || true
  iw dev "$SAVED_IF" set power_save off >/dev/null 2>&1 || true
  mkdir -p /run/wpa_supplicant "$RUN"
  WPA_PIDFILE="$RUN/wpa-direct.pid"
  DHCP_PID=""
  WPA_LINK=0
  WPA_STARTED=0
  note_wifi_boot profile_loaded
  printf "%s\n" starting >"$RUN/wifi-boot-stage"
  rm -f "$WPA_PIDFILE"
  if test -n "$SAVED_IF" && wpa_supplicant -B -P "$WPA_PIDFILE" -i "$SAVED_IF" \
      -c "$DIRECT_CONF" -D nl80211 >"$RUN/wpa-boot.log" 2>&1; then
    WPA_STARTED=1
    note_wifi_boot supplicant_started
    LAST_WPA_STATE=""
    for _ in $(seq 1 60); do
      WPA_STATE="$(wpa_cli -p /run/wpa_supplicant -i "$SAVED_IF" status 2>/dev/null |
        sed -n 's/^wpa_state=//p' | head -1)"
      if test "$WPA_STATE" != "$LAST_WPA_STATE"; then
        case "$WPA_STATE" in
          DISCONNECTED|INACTIVE|SCANNING|AUTHENTICATING|ASSOCIATING|ASSOCIATED|4WAY_HANDSHAKE|GROUP_HANDSHAKE|COMPLETED)
            note_wifi_boot "wpa_state=$WPA_STATE" ;;
        esac
        LAST_WPA_STATE="$WPA_STATE"
      fi
      if test "$WPA_STATE" = COMPLETED; then
        WPA_LINK=1
        note_wifi_boot authentication_confirmed
        break
      fi
      sleep 0.5
    done
  fi
  if test "$WPA_LINK" = 1; then
    cat >"$RUN/udhcpc.sh" <<'DHCEOF'
#!/bin/sh
case "$1" in
  deconfig)
    ip -4 addr flush dev "$interface" scope global 2>/dev/null || true
    ;;
  bound|renew)
    ip -4 addr replace "$ip/${mask:-24}" dev "$interface" || exit 1
    for r in $router; do
      ip -4 route replace default via "$r" dev "$interface" && break
    done
    if [ -n "$dns" ]; then
      if command -v resolvectl >/dev/null && resolvectl dns "$interface" $dns 2>/dev/null; then
        resolvectl domain "$interface" '~.' 2>/dev/null || true
      elif [ ! -L /etc/resolv.conf ]; then
        for d in $dns; do
          printf 'nameserver %s\n' "$d"
        done > /etc/resolv.conf
      fi
    fi
    ;;
esac
DHCEOF
    chmod 0755 "$RUN/udhcpc.sh"
    note_wifi_boot dhcp_started
    busybox udhcpc -f -n -i "$SAVED_IF" -t 10 -T 2 -s "$RUN/udhcpc.sh" >"$RUN/udhcpc-boot.log" 2>&1 &
    DHCP_PID=$!
    for _ in $(seq 1 50); do
      has_global_v4 "$SAVED_IF" && break
      alive "$DHCP_PID" || break
      sleep .5
    done
    if has_global_v4 "$SAVED_IF"; then
      WIFI_BOOT_OK=1
      note_wifi_boot ipv4_ready
      printf "%s\n" ipv4_ready >"$RUN/wifi-boot-stage"
      touch "$STATE/ap-disabled"
      rm -f "$STATE/ap-auto-disabled" "$STATE/wifi-pending"
      WIFI_IP="$(ip -4 -o addr show dev "$SAVED_IF" scope global 2>/dev/null | awk '{print $4}' | cut -d/ -f1 | head -1)"
      test -n "$WIFI_IP" && printf '%s\n' "$WIFI_IP" >"$STATE/uplink-ipv4"
      systemctl restart avahi-daemon.service >/dev/null 2>&1 || true
      /usr/local/sbin/2pny-mdns-guard >/dev/null 2>&1 || true
      write_connect_state connected "Wi-Fi conectado ($WIFI_IP). Continue a configuração." "$SAVED_SSID"
      log "direct wpa_supplicant connected on $SAVED_IF ip=$WIFI_IP"
    fi
  fi
  if test "${WIFI_BOOT_OK:-0}" != 1; then
    test -z "$DHCP_PID" || kill "$DHCP_PID" 2>/dev/null || true
    WPA_PID="$(readpid "$WPA_PIDFILE")"
    test -z "$WPA_PID" || kill "$WPA_PID" 2>/dev/null || true
    rm -f "$WPA_PIDFILE"
    rm -f "/run/wpa_supplicant/$SAVED_IF" "$STATE/ap-disabled" "$STATE/ap-auto-disabled"
    if test "$WPA_LINK" = 1; then
      printf "%s\n" dhcp_failed >"$RUN/wifi-boot-stage"
      note_wifi_boot dhcp_failed
      write_connect_state recovery_ap "Associou ao Wi-Fi, mas o roteador não entregou IP via DHCP. Reconecte ao AP." "$SAVED_SSID"
    elif test "$WPA_STARTED" != 1; then
      printf "%s\n" supplicant_failed >"$RUN/wifi-boot-stage"
      note_wifi_boot supplicant_failed
      write_connect_state recovery_ap "O serviço Wi-Fi não conseguiu iniciar a interface cliente. Reconecte ao AP para diagnóstico." "$SAVED_SSID"
    else
      printf "%s\n" authentication_failed >"$RUN/wifi-boot-stage"
      note_wifi_boot authentication_failed
      write_connect_state recovery_ap "Não foi possível autenticar no Wi-Fi salvo. Confira a senha e se a rede é 2.4 GHz." "$SAVED_SSID"
    fi
    log "direct wpa_supplicant failed (WPA_LINK=$WPA_LINK); falling back to AP"
  fi
fi
profile=/etc/NetworkManager/system-connections/PU2PNY-WIFI.nmconnection
if test -r "$profile"; then
  note_wifi_boot nm_profile_found
  if ! nmcli connection load "$profile" >/dev/null 2>&1; then
    note_wifi_boot nm_profile_load_failed
    write_connect_state recovery_ap "O NetworkManager não conseguiu carregar o perfil. Reconecte ao AP para revisar a rede." "$SAVED_SSID"
  fi
fi
if nmcli -t -f NAME connection show 2>/dev/null | grep -Fxq 'PU2PNY-WIFI'; then
  SAVED_SSID="$(nmcli --escape no -g 802-11-wireless.ssid connection show PU2PNY-WIFI 2>/dev/null | head -1)"
  # Reassert""", 1)
    activation = 'OUT="$(nmcli --wait 45 connection up PU2PNY-WIFI ifname "$SAVED_IF" 2>&1)"'
    if script.count(activation) != 1:
        raise ValueError("Review saved Wi-Fi activation timeout")
    script = script.replace(activation,
        'iw dev "$SAVED_IF" set power_save off >/dev/null 2>&1 || true\n    OUT="$(timeout -k 2 38 /usr/bin/nmcli --wait 32 connection up PU2PNY-WIFI ifname "$SAVED_IF" 2>&1)"', 1)
    sae_flip = '      2:wpa-psk) nmcli connection modify PU2PNY-WIFI 802-11-wireless-security.key-mgmt sae >/dev/null 2>&1 || true ;;'
    if sae_flip in script:
        script = script.replace(sae_flip,
            '      2:wpa-psk) iw dev "$SAVED_IF" set power_save off >/dev/null 2>&1 || true ;;', 1)
    probe = 'if test "$RC" = 0 && wifi_profile_link_ok "$CAND" "$SAVED_SSID"; then'
    if script.count(probe) != 1:
        raise ValueError("Review saved Wi-Fi association verification")
    script = script.replace(probe, 'if wifi_profile_link_ok "$CAND" "$SAVED_SSID"; then', 1)
    recovery = 'write_connect_state recovery_ap "Não foi possível entrar no Wi-Fi salvo. O perfil foi preservado e o AP PU2PNY-OS voltou para recuperação." "$SAVED_SSID"'
    if script.count(recovery) != 1:
        raise ValueError("Review boot recovery status")
    script = script.replace(recovery, """case "${OUT,,}" in
      *secrets*|*authentication*|*password*) summary="A autenticação do Wi-Fi não foi confirmada. Confira a senha e a segurança da rede." ;;
      *dhcp*|*"ip configuration"*) summary="O Wi-Fi não recebeu um endereço IPv4 do roteador." ;;
      *) summary="A associação ao Wi-Fi salvo não foi confirmada." ;;
    esac
    write_connect_state recovery_ap "$summary Reconecte ao AP para tentar novamente." "$SAVED_SSID" """.rstrip(), 1)
    marker = '\nwrite_status\nmaybe_maintenance\n'
    if script.count(marker) != 1:
        raise ValueError("Review initial network report checkpoint")
    script = script.replace(marker, '\nwrite_status\n'
        'systemctl start --no-block 2pny-zero-w-boot-report.service >/dev/null 2>&1 || true\n'
        'maybe_maintenance\n', 1)
    activity = 'log "trying saved Wi-Fi profile at boot (attempt $attempt)"'
    if script.count(activity) != 1:
        raise ValueError("Review NetworkManager attempt reporting")
    script = script.replace(activity, activity + '\n    note_wifi_boot "nm_attempt=$attempt"', 1)
    rc = '    RC=$?\n    set -e\n    CAND="$(active_wifi)"'
    if script.count(rc) != 1:
        raise ValueError("Review NetworkManager result reporting")
    script = script.replace(rc, rc + '\n    note_wifi_boot "nm_exit=$RC"', 1)
    script = script.replace('    if wifi_profile_link_ok "$CAND" "$SAVED_SSID"; then',
        '    if wifi_profile_link_ok "$CAND" "$SAVED_SSID"; then\n      note_wifi_boot nm_ipv4_ready', 1)
    network.write_text(script)

    switch = target / "usr/local/sbin/2pny-network-switch"
    script = switch.read_text()
    anchor = 'LOCK_WAIT=3; test "${1:-}" = connect && LOCK_WAIT=150'
    if script.count(anchor) != 1:
        raise ValueError("Review the Wi-Fi switch lock")
    script = script.replace(anchor, anchor + '\nif test "${1:-}" = stage; then LOCK_WAIT=45; fi', 1)
    start = script.index("stage_wifi(){")
    end = script.index("connect_wifi(){", start)
    staged = script[start:end]
    for failure in ("return 8;", "return 9;"):
        if staged.count(failure) != 1:
            raise ValueError("Review staged Wi-Fi rollback")
        staged = staged.replace(failure, "rollback_stage; " + failure)
    switch.write_text(script[:start] + staged + script[end:])

    utility = target / "usr/bin/timeout"
    utility.parent.mkdir(parents=True, exist_ok=True)
    shutil.copyfile(Path(__file__).resolve().parents[1] / "runtime/v2/zero-w/timeout", utility)
    utility.chmod(0o755)

    report = target / "usr/local/sbin/2pny-zero-w-boot-report"
    shutil.copyfile(Path(__file__).resolve().parents[1] / "runtime/v2/zero-w/2pny-zero-w-boot-report", report)
    report.chmod(0o755)

    restore = target / "etc/systemd/system/2pny-operational-restore.service"
    unit = restore.read_text()
    after = "After=NetworkManager.service network-online.target mosquitto.service"
    if unit.count(after) != 1:
        raise ValueError("Review operational restore dependencies")
    restore.write_text(unit.replace(after, after + " 2pny-network-core.service 2pny-profile-autostart.service", 1))

    operational = target / "usr/local/sbin/2pny-operational-apply"
    script = operational.read_text()
    saved = ' c=config();proto=str(c.get("protocol") or "").upper();unit=GATEWAYS.get(proto)'
    if script.count(saved) != 1:
        raise ValueError("Review the saved operational profile")
    script = script.replace(saved, ''' c=config()
 if a=="restore":
  try:
   hardware=json.loads((STATE/"hardware-probe.json").read_text())
   confirmed=hardware.get("mmdvm",{}).get("detected") is True
  except (OSError, ValueError, AttributeError):
   confirmed=False
  if not confirmed:
   result({"ok":False,"operational":False,"state":"pending","error":"MMDVM ainda não confirmada."});raise SystemExit(3)
  try:
   proven=json.loads((STATE/"last-active-profile.json").read_text())
   profile=proven.get("profile")
   prior=str(proven.get("protocol") or "").upper().replace("-","")
   if prior in GATEWAYS and isinstance(profile,dict):c={"protocol":prior}
  except (OSError, ValueError, AttributeError):
   pass
 proto=str(c.get("protocol") or "").upper();unit=GATEWAYS.get(proto)''', 1)
    compile(script, str(operational), "exec")
    operational.write_text(script)


def copy_runtime(baseline, target):
    baseline, target = baseline.resolve(), target.resolve()
    if baseline == Path("/") or target == Path("/") or baseline == target or baseline in target.parents:
        raise ValueError("Expected distinct TEST-2 and staging roots")
    if (baseline / "etc/2pny/v2-build").read_text().strip() != "PU2PNY-V2-TEST-2":
        raise ValueError("Expected an approved TEST-2 filesystem")
    for name in REQUIRED:
        if not (baseline / name).is_file():
            raise ValueError(f"TEST-2 is missing {name}")
    legacy_updater = "usr/local/sbin/2pny-update-manager"
    for pattern in RUNTIME:
        for source in sorted(baseline.glob(pattern)):
            name = source.relative_to(baseline)
            if name.as_posix() == legacy_updater or name.name.startswith(
                ("2pny-update-entrypoint-", "2pny-update-manager-")
            ):
                continue
            # Previous build snapshots and bytecode are not runtime inputs.
            if not source.is_file() or source.is_symlink() or any(
                ".pre-" in part or part.endswith((".bak", ".pyc")) or part == "__pycache__"
                for part in name.parts
            ):
                continue
            if not source.resolve().is_relative_to(baseline):
                raise ValueError(f"Source escapes TEST-2: {name}")
            dest = target / name
            dest.parent.mkdir(parents=True, exist_ok=True)
            shutil.copy2(source, dest)
    stage_first_access(target)
    stage_wifi_restart(target)

    # The first boot must offer an actual offline catalog, beyond built-in seeds.
    catalog = target / "usr/local/sbin/2pny-server-catalog"
    probe = """import json, runpy, sys
from pathlib import Path
catalog, hosts, protocol = sys.argv[1:]
module = runpy.run_path(catalog)
module['main'].__globals__['BASE'] = Path(hosts)
sys.argv = [catalog, protocol]
module['main']()
"""
    for protocol, seed_count in (("DMR", 2), ("DSTAR", 1), ("YSF", 1)):
        output = subprocess.check_output(
            [sys.executable, "-c", probe, str(catalog),
             str(target / "var/lib/2pny/hosts"), protocol],
            text=True,
        )
        if json.loads(output)["total"] <= seed_count:
            raise ValueError(f"Missing offline server catalog for {protocol}")

    for name in GATEWAYS:
        source = baseline / "usr/local/bin" / name
        if source.is_symlink() or not source.is_file():
            raise ValueError(f"Missing expected TEST-2 executable: {name}")
        header = subprocess.check_output(["readelf", "-hA", source], text=True)
        if not re.search(r"Machine:\s+ARM\s*$", header, re.MULTILINE):
            raise ValueError(f"Unexpected architecture: {name}")
        if name == "2pny-direct-core":
            build_info = subprocess.check_output(["go", "version", "-m", source], text=True)
            if not re.search(r"\bGOARM=6\b", build_info):
                raise ValueError(f"Unexpected Go ARM target: {name}")
        elif not re.search(r"Tag_CPU_arch:\s+v6(?:KZ?|T2)?\s*$", header, re.MULTILINE):
            raise ValueError(f"Executable does not target ARMv6: {name}")
        dest = target / "usr/local/bin" / name
        dest.parent.mkdir(parents=True, exist_ok=True)
        shutil.copy2(source, dest)


    # The original OLED/LCD code uses the SMBus class. Buildroot packages the
    # compatible Python implementation as smbus2; keep the I2C calls unchanged.
    for name in ("usr/local/sbin/2pny-display-core", "usr/local/libexec/pu2pny/i2c-505.py"):
        script = target / name
        code = script.read_text()
        if code.count("import smbus\n") != 1:
            raise ValueError(f"Expected one SMBus import in {name}")
        script.write_text(code.replace("import smbus\n", "import smbus2 as smbus\n"))

    unit_root = target / "etc/systemd/system"
    # Keep the MQTT listener on localhost, using the baseline config.
    mqtt = unit_root / "mosquitto.service.d/20-pu2pny.conf"
    mqtt.parent.mkdir(exist_ok=True)
    mqtt.write_text("[Service]\nExecStart=\n"
                    "ExecStart=/usr/sbin/mosquitto -c /etc/mosquitto/conf.d/pu2pny-local.conf\n")
    wants = unit_root / "multi-user.target.wants"
    wants.mkdir(exist_ok=True)
    for name in BOOT_UNITS:
        if not (unit_root / name).is_file():
            raise ValueError(f"Missing boot unit: {name}")
        (wants / name).symlink_to(Path("..") / name)
    for name in MASKED_UNITS:
        if not (baseline / "etc/systemd/system" / name).is_symlink():
            raise ValueError(f"Expected a masked TEST-2 unit: {name}")
        (unit_root / name).symlink_to("/dev/null")


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("baseline", type=Path)
    parser.add_argument("overlay", type=Path)
    args = parser.parse_args()
    copy_runtime(args.baseline, args.overlay)
    print("TEST2_RUNTIME_STAGED")
