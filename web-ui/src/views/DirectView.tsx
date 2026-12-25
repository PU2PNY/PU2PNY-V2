import { useEffect, useState } from 'preact/hooks';
import { api, flagEmoji, fmtTime, postJSON, startOp } from '../api';

export function DirectView() {
  const [data, setData] = useState<any>({});
  const [peer, setPeer] = useState('');
  const [groupName, setGroupName] = useState('');
  const [groupSecret, setGroupSecret] = useState('');
  const [membersText, setMembersText] = useState('');

  async function load() {
    try { setData(await api('/api/direct')); } catch {}
  }

  useEffect(() => {
    load();
    const iv = window.setInterval(load, 3000);
    return () => clearInterval(iv);
  }, []);

  async function callDirect(targetPeer?: string, targetGroup?: string) {
    const p = (targetPeer ?? peer).trim().toUpperCase();
    const g = (targetGroup ?? '').trim();
    if (!p && !g) return;
    const op = startOp('Iniciando Direct P2P', `Conectando a ${p || g} (vínculo anterior salvo para retorno automático)...`);
    try {
      const r = await postJSON('/api/direct/call', { peer: p, group: g });
      op.done(r.message || 'Sessão Direct iniciada.');
      load();
    } catch (e: any) { op.error(e.message); }
  }

  async function hangup() {
    const op = startOp('Encerrando Direct', 'Restaurando protocolo e servidor anteriores...');
    try {
      const r = await postJSON('/api/direct/hangup', {});
      op.done(r.message || 'Direct encerrado.');
      load();
    } catch (e: any) { op.error(e.message); }
  }

  async function createGroup() {
    const name = groupName.trim();
    if (!name) return;
    const members = membersText.split(/[,\s]+/).map((s) => s.trim().toUpperCase()).filter(Boolean);
    const op = startOp('Salvando grupo Direct', `Registrando grupo privado ${name}...`);
    try {
      await postJSON('/api/direct/group', { action: 'create', name, secret: groupSecret, members });
      op.done(`Grupo ${name} salvo.`);
      setGroupName(''); setGroupSecret(''); setMembersText('');
      load();
    } catch (e: any) { op.error(e.message); }
  }

  async function deleteGroup(name: string) {
    if (!confirm(`Remover grupo "${name}"?`)) return;
    const op = startOp('Removendo grupo', `Apagando ${name}...`);
    try {
      await postJSON('/api/direct/group', { action: 'delete', name });
      op.done('Grupo removido.');
      load();
    } catch (e: any) { op.error(e.message); }
  }

  const speaker = data.active_speaker || null;
  const connected: any[] = Array.isArray(data.connected_peers) ? data.connected_peers : [];
  const groups: any[] = Array.isArray(data.groups) ? data.groups : [];
  const inSession = data.state && data.state !== 'idle';

  return (
    <>
      {/* Live Active Speaker + Connected Peers Presence */}
      <div class="grid-2">
        <section class="panel">
          <div class="panel-head">
            <h2>Quem está falando agora</h2>
            <span class={`chip mono ${speaker ? 'live-tx' : 'live-stby'}`}>
              <span class={`led ${speaker ? 'r' : 'm'}`} />
              {speaker ? `${speaker.direction || 'DIRECT'} · AO VIVO` : 'Silêncio'}
            </span>
          </div>
          {speaker ? (
            <div class="op-card">
              <div class="op-avatar" style="inline-size:68px;font-size:16px">
                {speaker.photo_url ? <img src={speaker.photo_url} alt={speaker.callsign} /> : <span>{speaker.callsign}</span>}
              </div>
              <div>
                <div class="op-call" style="font-size:20px">{speaker.callsign}</div>
                {speaker.name && <div style="font-weight:700">{speaker.name}</div>}
                <div class="op-meta">
                  <span class="chip mono">{speaker.mode || 'Direct'}</span>
                  {speaker.target && <span class="chip mono">{speaker.target}</span>}
                  <span class="chip mono">{fmtTime(speaker.started_at)}</span>
                </div>
              </div>
            </div>
          ) : (
            <div class="dim" style="padding:10px 0">
              Ninguém transmitindo no momento. {inSession ? `Sessão ativa com ${data.active_peer || data.active_group}.` : 'Inicie uma chamada Direct ou entre em um grupo privado.'}
            </div>
          )}
        </section>

        <section class="panel">
          <div class="panel-head">
            <h2>Quem está conectado ({connected.length})</h2>
            <span class="mono dim" style="font-size:11.5px">IP local: {data.local_ip || '—'}</span>
          </div>
          {connected.length === 0 ? (
            <div class="dim" style="padding:10px 0">Nenhuma estação conectada nesta sessão.</div>
          ) : (
            <div class="table-wrap">
              <table class="data">
                <thead><tr><th>Estação</th><th>Função</th><th>Estado</th><th>Ação</th></tr></thead>
                <tbody>
                  {connected.map((p, i) => (
                    <tr key={i}>
                      <td>
                        {p.photo_url && <img class="mini-av" src={p.photo_url} alt="" />}
                        <b class="mono">{p.callsign}</b>
                        {p.name ? <span class="dim"> · {p.name}</span> : null}
                        {p.country_code ? ` ${flagEmoji(p.country_code)}` : ''}
                      </td>
                      <td class="dim">{p.role === 'local' ? 'Este hotspot' : p.role === 'group' ? 'Grupo' : 'Par'}</td>
                      <td>
                        <span class={`chip mono ${p.talking ? 'live-tx' : p.status === 'connected' || p.status === 'online' ? 'live-rx' : ''}`}>
                          <span class={`led ${p.talking ? 'r' : p.status === 'connected' || p.status === 'online' ? 'g' : 'y'}`} />
                          {p.talking ? 'Falando' : p.status === 'online' ? 'Online' : p.status === 'connected' ? 'Conectado' : p.status === 'calling' ? 'Chamando' : 'Pronto'}
                        </span>
                      </td>
                      <td>
                        {p.role !== 'local' && (
                          <button type="button" class="btn sm" onClick={() => callDirect(p.callsign)}>Chamar</button>
                        )}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </section>
      </div>

      {/* Direct Call & Private Groups */}
      <div class="grid-2">
        <section class="panel">
          <div class="panel-head">
            <h2>Chamada Direct P2P</h2>
            <span class={`chip mono ${inSession ? 'live-rx' : 'live-stby'}`}>{inSession ? `${data.state}: ${data.active_peer || data.active_group}` : 'Livre'}</span>
          </div>
          <div class="field" style="margin-bottom:10px">
            <label>Indicativo ou endereço do par</label>
            <div class="inline-input">
              <input value={peer} onInput={(e: any) => setPeer(e.currentTarget.value.toUpperCase())} placeholder="Ex.: PU2XYZ ou 192.168.1.50" />
              <button type="button" class="btn primary" onClick={() => callDirect()}>Chamar</button>
              {inSession && <button type="button" class="btn danger" onClick={hangup}>Desligar</button>}
            </div>
          </div>
          <p class="dim" style="margin:0;font-size:11.5px">{data.cgnat_note}</p>
        </section>

        <section class="panel">
          <div class="panel-head"><h2>Grupos privados Direct ({groups.length})</h2></div>
          <div class="grid-2" style="margin-bottom:8px">
            <div class="field"><label>Nome do grupo</label><input value={groupName} onInput={(e: any) => setGroupName(e.currentTarget.value)} placeholder="Ex.: Clube SP" /></div>
            <div class="field"><label>Segredo / Chave</label><input type="password" value={groupSecret} onInput={(e: any) => setGroupSecret(e.currentTarget.value)} placeholder="Opcional" /></div>
          </div>
          <div class="field" style="margin-bottom:8px">
            <label>Participantes (indicativos separados por vírgula)</label>
            <input value={membersText} onInput={(e: any) => setMembersText(e.currentTarget.value.toUpperCase())} placeholder="PU2PNY, PY2AAA, PU2BBB" />
          </div>
          <button type="button" class="btn primary sm" onClick={createGroup}>Salvar grupo</button>

          {groups.length > 0 && (
            <div class="table-wrap" style="margin-top:10px">
              <table class="data">
                <thead><tr><th>Grupo</th><th>Membros</th><th>Ações</th></tr></thead>
                <tbody>
                  {groups.map((g, i) => (
                    <tr key={i}>
                      <td><b>{g.name}</b></td>
                      <td class="mono dim">{(g.members || []).join(', ') || '—'}</td>
                      <td>
                        <div class="btn-row">
                          <button type="button" class="btn sm good" onClick={() => callDirect('', g.name)}>Entrar</button>
                          <button type="button" class="btn sm danger" onClick={() => deleteGroup(g.name)}>Excluir</button>
                        </div>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </section>
      </div>
    </>
  );
}
