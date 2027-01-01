import { useEffect, useState } from 'preact/hooks';
import { api, postJSON } from '../api';

type TG = { talkgroup: number; slot: number };

/** Chave de API da BrandMeister: controla os TGs fixos do hotspot já conectado. */
export function BrandMeister({ server }: { server: string }) {
  const [d, setD] = useState<any>(null);
  const [key, setKey] = useState('');
  const [edit, setEdit] = useState(false);
  const [tg, setTg] = useState('');
  const [slot, setSlot] = useState(2);
  const [busy, setBusy] = useState(false);
  const [msg, setMsg] = useState<[string, string]>(['', '']);
  const load = () => api('/api/brandmeister', { timeoutMs: 20000 }).then(setD).catch(() => {});
  useEffect(() => { load(); }, [server]);

  async function send(body: any) {
    setBusy(true); setMsg(['', '']);
    try {
      const r = await postJSON('/api/brandmeister', body, 25000);
      setD(r); setMsg(['ok', r.message]);
      if (body.action === 'key') { setKey(''); setEdit(false); }
      if (body.action === 'add') setTg('');
    } catch (e: any) { setMsg(['err', e.message]); }
    setBusy(false);
  }
  if (!d) return null;
  const name = (x: TG) => (d.duplex ? `TG ${x.talkgroup} · Slot ${x.slot}` : `TG ${x.talkgroup}`);

  return (
    <section class="panel">
      <div class="panel-head">
        <h2>API da BrandMeister</h2>
        <span class={`chip ${d.key_set ? 'live-rx' : ''}`}>{d.key_set ? 'Chave salva' : 'Sem chave'}</span>
      </div>
      <p class="dim" style="margin:0 0 10px">A chave de API não é necessária para conectar: quem conecta é a senha Hotspot Security. A chave serve para escolher daqui os TGs fixos do seu hotspot.</p>

      {(!d.key_set || edit) && (
        <form onSubmit={(e: any) => { e.preventDefault(); if (key.trim()) send({ action: 'key', key }); }}>
          <ol class="bm-steps">
            <li>Entre em brandmeister.network e clique no seu indicativo.</li>
            <li>Abra Profile Settings e, em Security Settings, clique em API Keys.</li>
            <li>Clique em Add, dê um nome, confirme e copie a chave.</li>
            <li>Cole a chave aqui e salve.</li>
          </ol>
          <div class="field">
            <label for="bm-key">Chave de API</label>
            <div class="inline-input">
              <input id="bm-key" type="password" autocomplete="off" value={key} onInput={(e: any) => setKey(e.currentTarget.value)} />
              <button type="submit" class="btn primary" disabled={busy || !key.trim()}>Salvar chave</button>
            </div>
          </div>
        </form>
      )}
      {d.key_set && !edit && (
        <div class="btn-row">
          <button type="button" class="btn sm" onClick={() => setEdit(true)}>Trocar chave</button>
          <button type="button" class="btn sm danger" disabled={busy} onClick={() => { if (confirm('Apagar a chave de API da BrandMeister?')) send({ action: 'key', key: '' }); }}>Apagar chave</button>
        </div>
      )}

      {d.key_set && !d.device && <p class="dim" style="margin:10px 0 0">Para ver e mudar os TGs, ative a BrandMeister no DMR.</p>}
      {d.device && (
        <>
          <h3 class="cmd-title" style="margin-top:14px">TGs fixos</h3>
          <p class="dim" style="margin:0 0 8px">Um TG fixo fica sempre ligado: você ouve sem precisar chamar. Número do hotspot na BrandMeister: <b class="mono" data-raw>{d.device}</b></p>
          {d.warning && <p class="err" role="status">{d.warning}</p>}
          {!d.warning && d.static.length === 0 && <p class="dim" style="margin:0 0 8px">Nenhum TG fixo.</p>}
          <div class="kv-list">
            {d.static.map((x: TG) => (
              <div class="kv" key={`${x.slot}-${x.talkgroup}`}><b class="mono">{name(x)}</b>
                <button type="button" class="btn sm danger" disabled={busy || !d.key_set} onClick={() => send({ action: 'remove', tg: x.talkgroup, slot: x.slot })}>Retirar</button></div>
            ))}
          </div>
          {d.key_set && (
            <form class="field" style="margin-top:10px" onSubmit={(e: any) => { e.preventDefault(); if (Number(tg)) send({ action: 'add', tg: Number(tg), slot }); }}>
              <div class="inline-input" style="flex-wrap:wrap">
              <input value={tg} inputMode="numeric" maxLength={8} aria-label="Número do TG" placeholder="Número do TG (ex.: 724)" onInput={(e: any) => setTg(e.currentTarget.value.replace(/\D/g, ''))} />
              {d.duplex && <select aria-label="Slot" value={slot} onChange={(e: any) => setSlot(Number(e.currentTarget.value))}><option value={1}>Slot 1</option><option value={2}>Slot 2</option></select>}
              <button type="submit" class="btn primary" disabled={busy || !Number(tg)}>Fixar TG</button>
              </div>
            </form>
          )}
          {d.dynamic.length > 0 && <p class="dim" style="margin:10px 0 0">TGs temporários: <b class="mono">{d.dynamic.map(name).join(', ')}</b></p>}
          {d.key_set && (
            <div class="btn-row" style="margin-top:10px">
              {(d.duplex ? [1, 2] : [0]).map((n) => (
                <>
                  <button type="button" class="btn sm" disabled={busy} onClick={() => send({ action: 'drop-dynamic', slot: n })}>{n ? `Retirar temporários do Slot ${n}` : 'Retirar temporários'}</button>
                  <button type="button" class="btn sm" disabled={busy} onClick={() => send({ action: 'drop-call', slot: n })}>{n ? `Derrubar chamada do Slot ${n}` : 'Derrubar chamada'}</button>
                </>
              ))}
            </div>
          )}
        </>
      )}
      {msg[1] && <p class={msg[0]} role="status">{msg[1]}</p>}
    </section>
  );
}
