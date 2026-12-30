import { useEffect, useRef, useState } from 'preact/hooks';
import { api, closeOp, ensurePassword, postJSON, startOp } from '../api';
import { PowerPanel } from '../components/PowerPanel';
import { VoicePanel } from '../components/VoicePanel';
import { ChangeList, useUpdate } from '../components/Update';
import { checkUpdate, install, reboot, rollbackTo, searchUpdate, fullVer, startDownload } from '../update';

const QUICK_CMDS = [
  { label: 'Uptime & RAM', cmd: 'uptime && free -m' },
  { label: 'Ver meu IP', cmd: "ip -4 -o addr show scope global | awk '{sub(/\\/.*/, \"\", $4); print ($2 ~ /^wl/ ? \"Wi-Fi\" : \"Cabo\") \": \" $4}'" },
  { label: 'IP & Rotas', cmd: 'ip -4 addr && ip route' },
  { label: 'Wi-Fi Link', cmd: 'iw dev wlan0 link' },
  { label: 'I2C / OLED', cmd: 'i2cdetect -y 1' },
  { label: 'Processos', cmd: 'ps' },
  { label: 'Log MMDVM', cmd: 'tail -n 35 /var/log/mmdvmhost.log 2>/dev/null || echo "Sem log"' },
  { label: 'Log Display/GW', cmd: 'tail -n 25 /var/log/mmdvm-display.log /var/log/dmrgateway.log 2>/dev/null || echo "Sem log"' },
  { label: 'dmesg', cmd: 'dmesg | tail -n 30' },
  { label: 'Sync NTP', cmd: 'ntpd -nq -p 216.239.35.0 -p 162.159.200.1 && date -u' },
];

const backupDate = (b: string) => {
  const m = b.match(/^(\d{4})(\d\d)(\d\d)T(\d\d)(\d\d)/);
  return m ? new Date(Date.UTC(+m[1], +m[2] - 1, +m[3], +m[4], +m[5])).toLocaleString([], { dateStyle: 'short', timeStyle: 'short' }) : b;
};

export function ExpertView() {
  const upd = useUpdate();

  // Interactive Terminal state
  const [cwd, setCwd] = useState('/');
  const [cmdInput, setCmdInput] = useState('');
  const [termBusy, setTermBusy] = useState(false);
  const [termLines, setTermLines] = useState<{ kind: 'cmd' | 'out' | 'err'; text: string }[]>([
    { kind: 'out', text: 'Digite um comando ou use os atalhos acima.' },
  ]);
  const [cmdHist, setCmdHist] = useState<string[]>([]);
  const [histIdx, setHistIdx] = useState(-1);
  const termOutRef = useRef<HTMLDivElement>(null);

  // Diagnostics & SSH
  const [reportText, setReportText] = useState('');
  const [sshActive, setSshActive] = useState(false);
  const fileRef = useRef<HTMLInputElement>(null);

  const [ips, setIps] = useState<string[]>([]);
  const [netName, setNetName] = useState('');
  const loadIp = () => api('/api/dashboard').then((d) => {
    const c = d.connectivity || {};
    setIps(c.ipv4 || []); setNetName(c.wifi_ssid ? `Wi-Fi ${c.wifi_ssid}` : c.ethernet ? 'cabo de rede' : 'rede própria do hotspot');
  }).catch(() => {});

  useEffect(() => {
    checkUpdate(true); loadIp();
    api('/api/system').then((s) => setSshActive(!!s.ssh_active)).catch(() => {});
  }, []);

  useEffect(() => {
    if (termOutRef.current) termOutRef.current.scrollTop = termOutRef.current.scrollHeight;
  }, [termLines]);

  async function runTerm(rawCmd?: string) {
    const command = (rawCmd ?? cmdInput).trim();
    if (!command || termBusy) return;
    setCmdInput('');
    setCmdHist((h) => [command, ...h.slice(0, 49)]);
    setHistIdx(-1);
    setTermLines((l) => [...l, { kind: 'cmd', text: `root@pu2pny:${cwd}# ${command}` }]);
    setTermBusy(true);
    try {
      const r = await postJSON('/api/expert/terminal', { command, cwd }, 25000);
      if (r.cwd) setCwd(r.cwd);
      setTermLines((l) => [
        ...l,
        { kind: r.exit_code === 0 ? 'out' : 'err', text: (r.output || '(sem saída)') + (r.exit_code !== 0 ? `\n[exit ${r.exit_code} · ${r.elapsed_ms} ms]` : '') },
      ]);
    } catch (e: any) {
      setTermLines((l) => [...l, { kind: 'err', text: `Erro: ${e.message}` }]);
    }
    setTermBusy(false);
  }

  async function generateReport() {
    const op = startOp('Gerando relatório completo', 'Reunindo as informações do hotspot...');
    try {
      const r = await postJSON('/api/system', { action: 'full-report' }, 60000);
      setReportText(r.report || '');
      op.done('Relatório gerado.');
    } catch (e: any) { op.error(e.message); }
  }

  async function exportBackup() {
    if (await ensurePassword().catch(() => false)) location.href = '/api/config/export';
  }

  async function importBackup() {
    const file = fileRef.current?.files?.[0];
    if (!file || !(await ensurePassword().catch(() => false))) return;
    const op = startOp('Importando backup', 'Conferindo e restaurando...');
    try {
      const fd = new FormData();
      fd.append('file', file);
      const res = await fetch('/api/config/import', { method: 'POST', body: fd });
      const j = await res.json().catch(() => ({}));
      if (!res.ok) throw new Error(j.error || `HTTP ${res.status}`);
      op.done(j.message || 'Backup importado.');
      if (j.reboot_required && confirm('Backup restaurado. Reiniciar agora?')) {
        closeOp(); reboot();
      }
    } catch (e: any) { op.error(e.message); }
  }

  async function factoryReset() {
    if (!confirm('ATENÇÃO: Restaurar padrão de fábrica apaga Wi-Fi, indicativo e protocolos. Continuar?')) return;
    const op = startOp('Reset de fábrica', 'Limpando configurações para o padrão inicial...');
    try {
      const r = await postJSON('/api/system', { action: 'factory-reset' }, 30000);
      op.done(r.message || 'Reset concluído.');
      if (confirm('Reiniciar agora para voltar ao assistente inicial?')) {
        closeOp(); reboot();
      }
    } catch (e: any) { op.error(e.message); }
  }

  async function toggleSsh(on: boolean) {
    const op = startOp(on ? 'Ativando SSH' : 'Desativando SSH', 'Configurando acesso remoto na porta 22...');
    try {
      const r = await postJSON('/api/system', { action: on ? 'ssh-on' : 'ssh-off' });
      setSshActive(!!r.ssh_active);
      op.done(r.message || 'Atualizado.');
    } catch (e: any) { op.error(e.message); }
  }

  const info = upd?.info;
  const backups = info?.backups || [];

  return (
    <>
      {/* 1. Interactive Web Terminal */}
      <section class="panel">
        <div class="panel-head">
          <h2>Terminal</h2>
          <div class="btn-row">
            {QUICK_CMDS.map((q) => (
              <button key={q.label} type="button" class="btn sm" disabled={termBusy} onClick={() => runTerm(q.cmd)}>{q.label}</button>
            ))}
            <button type="button" class="btn sm danger" onClick={() => setTermLines([])}>Limpar</button>
          </div>
        </div>
        <div class="term-box">
          <div class="term-out" ref={termOutRef}>
            {termLines.map((ln, i) => (
              <div key={i} class={ln.kind === 'cmd' ? 'term-cmd' : ln.kind === 'err' ? 'term-err' : ''}>{ln.text}</div>
            ))}
          </div>
          <form class="term-in" onSubmit={(e) => { e.preventDefault(); runTerm(); }}>
            <span>root@pu2pny:{cwd}#</span>
            <input
              value={cmdInput}
              disabled={termBusy}
              onInput={(e: any) => setCmdInput(e.currentTarget.value)}
              onKeyDown={(e: any) => {
                if (e.key === 'ArrowUp' && cmdHist.length) {
                  e.preventDefault();
                  const nx = Math.min(cmdHist.length - 1, histIdx + 1);
                  setHistIdx(nx);
                  setCmdInput(cmdHist[nx]);
                } else if (e.key === 'ArrowDown') {
                  e.preventDefault();
                  const nx = histIdx - 1;
                  setHistIdx(nx);
                  setCmdInput(nx >= 0 ? cmdHist[nx] : '');
                }
              }}
              placeholder={termBusy ? 'Executando...' : 'Digite um comando (ex.: ls -la /etc/mmdvmhost, MMDVMCal, ip addr)...'}
              autoComplete="off"
              spellcheck={false}
            />
            <button type="submit" class="btn sm primary" disabled={termBusy}>Executar</button>
          </form>
        </div>
      </section>

      {/* 2. Buscar atualizações + Rollback (EXCLUSIVELY in Expert!) */}
      <div class="grid-2">
        <section class="panel">
          <div class="panel-head">
            <h2>Atualizações</h2>
          </div>
          <div class="kv-list" style="margin-bottom:10px">
            <div class="kv"><span>Versão instalada</span><b class="mono">{(info && fullVer(info.currentRev, info.current)) || '—'}</b></div>
            <div class="kv"><span>Última versão publicada</span><b class={`mono ${info?.available ? 'warn' : 'ok'}`}>{info?.checkError ? 'não consultada' : (info && fullVer(info.latestRev, info.latest)) || '—'}</b></div>
          </div>
          {info?.checkError ? (
            <p class="warn" style="margin:0 0 10px">Não foi possível consultar agora. Confira a internet e tente de novo.</p>
          ) : info?.available ? (
            <>
              <strong>O que muda</strong>
              <ChangeList items={info.changes} />
            </>
          ) : (
            <p style="margin:0 0 10px">Seu hotspot está atualizado.</p>
          )}
          <div class="btn-row" style="margin-top:10px">
            {info?.available && (info.staged
              ? <button type="button" class="btn primary" onClick={install}>Instalar agora</button>
              : <button type="button" class="btn primary" onClick={startDownload}>Baixar</button>)}
            <button type="button" class="btn" onClick={searchUpdate}>Verificar agora</button>
          </div>
          {backups.length > 0 && (
            <details class="fold" style="margin-top:12px">
              <summary>Ponto de restauração: reinstalar versão anterior</summary>
              <p class="dim">Use se algo parou de funcionar depois de uma atualização. O hotspot volta a ser como era na data escolhida.</p>
              {backups.slice(0, 4).map((b) => (
                <div key={b} class="kv">
                  <span>{backupDate(b)}</span>
                  <button type="button" class="btn sm" onClick={() => { if (confirm(`Reinstalar a versão de ${backupDate(b)}? O hotspot vai reiniciar.`)) rollbackTo(b); }}>Reinstalar</button>
                </div>
              ))}
            </details>
          )}
        </section>

        {/* 3. Backup / Reset / SSH */}
        <section class="panel">
          <div class="panel-head"><h2>Cópia das configurações e relatório</h2></div>
          <div class="btn-row" style="margin-bottom:10px">
            <button type="button" class="btn" onClick={exportBackup}>Salvar cópia</button>
            <input type="file" ref={fileRef} accept=".tar.gz,.tgz" style="font-size:11.5px;max-inline-size:190px" />
            <button type="button" class="btn" onClick={importBackup}>Importar</button>
          </div>
          <div class="btn-row" style="margin-bottom:12px">
            <button type="button" class="btn" onClick={generateReport}>Gerar relatório</button>
            <a class="btn" href="/api/diagnostics/download">Baixar relatório</a>
            <button type="button" class="btn danger" onClick={factoryReset}>Reset de fábrica</button>
          </div>
        </section>
      </div>

      <section class="panel">
        <div class="panel-head">
          <h2>Rede e acesso SSH</h2>
          <span class={`chip ${sshActive ? 'live-rx' : 'live-stby'}`}>{sshActive ? 'SSH ligado' : 'SSH desligado'}</span>
        </div>
        <div class="kv-list">
          <div class="kv"><span>IP do hotspot{netName ? ` (${netName})` : ''}</span><b class="mono ip-now">{ips.join(', ') || '—'}</b></div>
          {sshActive && ips[0] && <div class="kv"><span>Comando para entrar por SSH</span><b class="mono">ssh root@{ips[0]}</b></div>}
        </div>
        <div class="btn-row" style="margin-top:12px">
          <button type="button" class="btn" onClick={loadIp}>Atualizar IP</button>
          <button type="button" class="btn" onClick={() => toggleSsh(!sshActive)}>{sshActive ? 'Desativar SSH' : 'Ativar SSH (porta 22)'}</button>
        </div>
      </section>

      <VoicePanel />
      <PowerPanel />

      {reportText && (
        <section class="panel">
          <div class="panel-head">
            <h2>Relatório completo</h2>
            <button type="button" class="btn sm" onClick={() => setReportText('')}>Fechar</button>
          </div>
          <pre data-raw class="term-box term-out" style="margin:0;block-size:260px">{reportText}</pre>
        </section>
      )}
    </>
  );
}
