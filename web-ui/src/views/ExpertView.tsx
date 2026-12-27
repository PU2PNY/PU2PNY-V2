import { useEffect, useRef, useState } from 'preact/hooks';
import { postJSON, startOp } from '../api';
import { SecurityPanel } from '../components/Auth';
import { PowerPanel } from '../components/PowerPanel';
import { ChangeList, useUpdate } from '../components/Update';
import { checkUpdate, install, rollbackTo, shortVer, startDownload } from '../update';

const QUICK_CMDS = [
  { label: 'Uptime & RAM', cmd: 'uptime && free -m' },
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

  useEffect(() => { checkUpdate(true); }, []);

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

  async function importBackup() {
    const file = fileRef.current?.files?.[0];
    if (!file) return;
    const op = startOp('Importando backup', 'Conferindo e restaurando...');
    try {
      const fd = new FormData();
      fd.append('file', file);
      const res = await fetch('/api/config/import', { method: 'POST', body: fd });
      const j = await res.json().catch(() => ({}));
      if (!res.ok) throw new Error(j.error || `HTTP ${res.status}`);
      op.done(j.message || 'Backup importado.');
      if (j.reboot_required && confirm('Backup restaurado. Reiniciar agora?')) {
        postJSON('/api/system', { action: 'reboot' }).catch(() => {});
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
        postJSON('/api/system', { action: 'reboot' }).catch(() => {});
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
            <span class="dim mono" style="font-size:11px">versão {shortVer(info?.current) || '—'}</span>
          </div>
          {info?.checkError ? (
            <p class="warn" style="margin:0 0 10px">Não foi possível consultar agora. Confira a internet e tente de novo.</p>
          ) : info?.available ? (
            <>
              <strong>Atualização {shortVer(info.latest)}</strong>
              <ChangeList items={info.changes} />
            </>
          ) : (
            <p style="margin:0 0 10px">Seu hotspot está atualizado.</p>
          )}
          <div class="btn-row" style="margin-top:10px">
            {info?.available && (info.staged
              ? <button type="button" class="btn primary" onClick={install}>Instalar agora</button>
              : <button type="button" class="btn primary" onClick={startDownload}>Baixar</button>)}
            <button type="button" class="btn" onClick={() => checkUpdate(true)}>Verificar agora</button>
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
            <a class="btn" href="/api/config/export">Salvar cópia</a>
            <input type="file" ref={fileRef} accept=".tar.gz,.tgz" style="font-size:11.5px;max-inline-size:190px" />
            <button type="button" class="btn" onClick={importBackup}>Importar</button>
          </div>
          <div class="btn-row" style="margin-bottom:12px">
            <button type="button" class="btn" onClick={generateReport}>Gerar relatório</button>
            <a class="btn" href="/api/diagnostics/download">Baixar relatório</a>
            <button type="button" class="btn" onClick={() => toggleSsh(!sshActive)}>{sshActive ? 'Desativar SSH' : 'Ativar SSH (22)'}</button>
            <button type="button" class="btn danger" onClick={factoryReset}>Reset de fábrica</button>
          </div>
        </section>
      </div>

      <PowerPanel />

      <SecurityPanel />

      {reportText && (
        <section class="panel">
          <div class="panel-head">
            <h2>Relatório completo</h2>
            <button type="button" class="btn sm" onClick={() => setReportText('')}>Fechar</button>
          </div>
          <pre class="term-box term-out" style="margin:0;block-size:260px">{reportText}</pre>
        </section>
      )}
    </>
  );
}
