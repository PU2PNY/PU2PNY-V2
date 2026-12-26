import { useEffect, useRef, useState } from 'preact/hooks';
import { api, postJSON, startOp } from '../api';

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

export function ExpertView() {
  // OTA state (EXCLUSIVELY in Expert!)
  const [ota, setOta] = useState<any>({});
  const [otaChecking, setOtaChecking] = useState(false);

  // Interactive Terminal state
  const [cwd, setCwd] = useState('/');
  const [cmdInput, setCmdInput] = useState('');
  const [termBusy, setTermBusy] = useState(false);
  const [termLines, setTermLines] = useState<{ kind: 'cmd' | 'out' | 'err'; text: string }[]>([
    { kind: 'out', text: 'PU2PNY-V2 Expert Shell · digite um comando Linux ou use os atalhos acima.' },
  ]);
  const [cmdHist, setCmdHist] = useState<string[]>([]);
  const [histIdx, setHistIdx] = useState(-1);
  const termOutRef = useRef<HTMLDivElement>(null);

  // QRZ XML optional credentials
  const [qrz, setQrz] = useState<{ configured: boolean; username: string }>({ configured: false, username: '' });
  const [qrzUser, setQrzUser] = useState('');
  const [qrzPass, setQrzPass] = useState('');

  // Diagnostics & SSH
  const [reportText, setReportText] = useState('');
  const [sshActive, setSshActive] = useState(false);
  const fileRef = useRef<HTMLInputElement>(null);

  async function loadOta(force = false) {
    setOtaChecking(true);
    try {
      const d = await api(`/api/update${force ? '?refresh=1' : ''}`, { timeoutMs: 18000 });
      setOta(d);
    } catch (e: any) {
      setOta({ check_error: e.message });
    }
    setOtaChecking(false);
  }

  async function loadQrz() {
    try {
      const d = await api('/api/expert/qrz');
      setQrz({ configured: !!d.configured, username: d.username || '' });
    } catch {}
  }

  useEffect(() => {
    loadOta(false);
    loadQrz();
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

  async function waitRebootAndReload(op: ReturnType<typeof startOp>, verTag: string) {
    op.step('Hotspot reiniciando com a nova versão... Aguardando voltar online para recarregar o painel.', 95);
    await new Promise((res) => setTimeout(res, 6000));
    for (let j = 0; j < 45; j++) {
      const ok = await api('/healthz', { timeoutMs: 2500 }).then((h) => !!h?.ok).catch(() => false);
      if (ok) {
        location.replace(`/expert?v=${encodeURIComponent(verTag || String(Date.now()))}`);
        return;
      }
      await new Promise((res) => setTimeout(res, 2000));
    }
    location.replace(`/expert?v=${Date.now()}`);
  }

  async function runOtaAction(action: 'download' | 'install-staged') {
    const rel = (ota.releases || [])[0] || {};
    const title = action === 'download' ? `Baixando atualização ${rel.version || ''}` : `Instalando atualização ${rel.version || ''}`;
    const op = startOp(title, action === 'download' ? 'Baixando pacote e validando SHA-256...' : 'Criando backup de rollback e aplicando atualização...');
    try {
      const r = await postJSON('/api/update', {
        action, url: rel.bundle_url, sha256: rel.bundle_sha256, version: rel.version,
      }, 10000);
      if (r.ok === false) throw new Error(r.error || 'Falha na atualização');
      const targetStates = action === 'download' ? ['downloaded'] : ['done'];
      for (let i = 0; i < 180; i++) {
        await new Promise((res) => setTimeout(res, 1000));
        const st = await api('/api/update').catch(() => null);
        if (!st) continue;
        const up = st.updater || {};
        op.step(up.message || up.state || 'Processando...', up.progress_percent != null ? Number(up.progress_percent) : undefined);
        if (targetStates.includes(up.state)) {
          setOta(st);
          if (action === 'install-staged') {
            await waitRebootAndReload(op, rel.version || '');
            return;
          }
          op.done(up.message || 'Concluído!', 2200);
          return;
        }
        if (up.state === 'error' || up.state === 'rolled_back') {
          op.error(up.message || 'Falha na atualização.');
          setOta(st);
          return;
        }
      }
      op.error('Tempo limite excedido aguardando atualização.');
    } catch (e: any) { op.error(e.message); }
  }

  async function rollbackOta(backup: string) {
    if (!confirm(`Restaurar o ponto de retorno ${backup}? O hotspot será reiniciado.`)) return;
    const op = startOp('Restaurando rollback', `Voltando para ${backup}...`);
    try {
      const r = await postJSON('/api/update', { action: 'rollback', backup });
      if (r.ok === false) throw new Error(r.error);
      await waitRebootAndReload(op, backup);
    } catch (e: any) { op.error(e.message); }
  }

  async function saveQrz() {
    const op = startOp('Salvando credenciais QRZ', 'Armazenando acesso QRZ XML...');
    try {
      const r = await postJSON('/api/expert/qrz', { username: qrzUser, password: qrzPass });
      op.done(r.message || 'Salvo.');
      setQrzPass('');
      loadQrz();
    } catch (e: any) { op.error(e.message); }
  }

  async function removeQrz() {
    const op = startOp('Removendo QRZ', 'Apagando credenciais...');
    try {
      await postJSON('/api/expert/qrz', { action: 'remove' });
      op.done('Credenciais removidas.');
      loadQrz();
    } catch (e: any) { op.error(e.message); }
  }

  async function generateReport() {
    const op = startOp('Gerando relatório completo', 'Coletando telemetria, rede, I2C, módulos e dmesg...');
    try {
      const r = await postJSON('/api/system', { action: 'full-report' }, 60000);
      setReportText(r.report || '');
      op.done('Relatório gerado.');
    } catch (e: any) { op.error(e.message); }
  }

  async function importBackup() {
    const file = fileRef.current?.files?.[0];
    if (!file) return;
    const op = startOp('Importando backup', 'Validando e restaurando arquivo .tar.gz...');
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
    const op = startOp(on ? 'Ativando SSH' : 'Desativando SSH', 'Configurando Dropbear porta 22...');
    try {
      const r = await postJSON('/api/system', { action: on ? 'ssh-on' : 'ssh-off' });
      setSshActive(!!r.ssh_active);
      op.done(r.message || 'Atualizado.');
    } catch (e: any) { op.error(e.message); }
  }

  const rel = (ota.releases || [])[0] || {};
  const up = ota.updater || {};
  const staged = up.staged && up.staged.verified && up.staged.version === rel.version;
  const backups: string[] = Array.isArray(up.backups) ? up.backups : [];

  return (
    <>
      {/* 1. Interactive Web Terminal */}
      <section class="panel">
        <div class="panel-head">
          <h2>Terminal Interativo (Shell Linux)</h2>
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
            <h2>Buscar atualizações</h2>
            <span class={`chip mono ${ota.available ? 'live-tx' : 'live-rx'}`}>
              {otaChecking ? 'Verificando...' : ota.available ? `Disponível: ${ota.latest}` : `Atualizado (${ota.current || '—'})`}
            </span>
          </div>
          {ota.check_error && (
            <div class="banner warn" style="margin-bottom:8px">
              Não foi possível consultar atualizações: <code class="mono">{ota.check_error}</code>. Verifique Internet/NTP e clique em <b>Buscar atualizações</b>.
            </div>
          )}
          <div class="kv-list" style="margin-bottom:10px">
            <div class="kv"><span>Versão instalada</span><b class="mono">{ota.current || '—'}</b></div>
            <div class="kv"><span>Última versão</span><b class="mono">{ota.latest || '—'}</b></div>
            <div class="kv"><span>Estado</span><b>{up.message || up.state || (ota.available ? 'Nova atualização pronta' : 'Sistema atualizado')}</b></div>
          </div>
          <div class="btn-row">
            <button type="button" class="btn" disabled={otaChecking} onClick={() => loadOta(true)}>↻ Buscar atualizações</button>
            {ota.available && !staged && (
              <button type="button" class="btn primary" onClick={() => runOtaAction('download')}>Atualizar ({rel.version})</button>
            )}
            {staged && (
              <button type="button" class="btn good" onClick={() => { if (confirm(`Instalar ${rel.version} validado por SHA-256? O hotspot será reiniciado.`)) runOtaAction('install-staged'); }}>
                Instalar {rel.version} agora
              </button>
            )}
          </div>
          {backups.length > 0 && (
            <div style="margin-top:10px;padding-top:8px;border-top:1px solid var(--border)">
              <div class="dim" style="font-size:11px;font-weight:700;margin-bottom:6px">PONTOS DE ROLLBACK ({backups.length})</div>
              {backups.slice(0, 4).map((b) => (
                <div key={b} class="kv">
                  <span class="mono">{b}</span>
                  <button type="button" class="btn sm danger" onClick={() => rollbackOta(b)}>Restaurar</button>
                </div>
              ))}
            </div>
          )}
        </section>

        {/* 3. Backup / Reset / SSH / Fotos QRZ */}
        <section class="panel">
          <div class="panel-head"><h2>Backup, Reset, SSH & Fotos</h2></div>
          <div class="btn-row" style="margin-bottom:10px">
            <a class="btn" href="/api/config/export">Exportar backup (.tar.gz)</a>
            <input type="file" ref={fileRef} accept=".tar.gz,.tgz" style="font-size:11.5px;max-inline-size:190px" />
            <button type="button" class="btn" onClick={importBackup}>Importar</button>
          </div>
          <div class="btn-row" style="margin-bottom:12px">
            <button type="button" class="btn" onClick={generateReport}>Gerar relatório</button>
            <a class="btn" href="/api/diagnostics/download">Baixar .txt</a>
            <button type="button" class="btn" onClick={() => toggleSsh(!sshActive)}>{sshActive ? 'Desativar SSH' : 'Ativar SSH (22)'}</button>
            <button type="button" class="btn danger" onClick={factoryReset}>Reset de fábrica</button>
          </div>

          <div style="padding-top:10px;border-top:1px solid var(--border)">
            <div class="dim" style="font-size:11px;font-weight:700;margin-bottom:6px">
              QRZ XML (FOTOS AUTOMÁTICAS DOS OPERADORES NO AO VIVO) · {qrz.configured ? `Ativo (${qrz.username})` : 'Não configurado'}
            </div>
            <div class="inline-input" style="margin-bottom:10px">
              <input value={qrzUser} onInput={(e: any) => setQrzUser(e.currentTarget.value)} placeholder="Usuário QRZ" />
              <input type="password" value={qrzPass} onInput={(e: any) => setQrzPass(e.currentTarget.value)} placeholder="Senha QRZ" />
              <button type="button" class="btn sm primary" onClick={saveQrz}>Salvar</button>
              {qrz.configured && <button type="button" class="btn sm danger" onClick={removeQrz}>Remover</button>}
            </div>
            <div class="dim" style="font-size:11px;font-weight:700;margin-bottom:6px">
              FOTO LOCAL DA ESTAÇÃO (JPG / PNG / WEBP)
            </div>
            <div class="btn-row">
              <input
                type="file"
                accept="image/jpeg,image/png,image/webp"
                style="font-size:11.5px;max-inline-size:210px"
                onChange={async (e: any) => {
                  const f = e.currentTarget.files?.[0];
                  if (!f) return;
                  const op = startOp('Enviando foto', 'Salvando foto local da estação...');
                  try {
                    const fd = new FormData();
                    fd.append('photo', f);
                    const res = await fetch('/api/operator/photo/upload', { method: 'POST', body: fd });
                    const j = await res.json().catch(() => ({}));
                    if (!res.ok) throw new Error(j.error || `HTTP ${res.status}`);
                    op.done(j.message || 'Foto salva!');
                  } catch (err: any) { op.error(err.message); }
                }}
              />
            </div>
          </div>
        </section>
      </div>

      {reportText && (
        <section class="panel">
          <div class="panel-head">
            <h2>Relatório de Diagnóstico Completo</h2>
            <button type="button" class="btn sm" onClick={() => setReportText('')}>Fechar</button>
          </div>
          <pre class="term-box term-out" style="margin:0;block-size:260px">{reportText}</pre>
        </section>
      )}
    </>
  );
}
