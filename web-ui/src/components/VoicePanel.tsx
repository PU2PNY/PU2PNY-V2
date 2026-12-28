import { useEffect, useState } from 'preact/hooks';
import { api, postJSON } from '../api';
import { radioBusyNow } from '../watch';

const NAMES: Record<string, string> = {
  pt_PT: 'Português', en_US: 'Inglês (EUA)', en_GB: 'Inglês (Reino Unido)', es_ES: 'Espanhol', fr_FR: 'Francês', de_DE: 'Alemão',
  it_IT: 'Italiano', pl_PL: 'Polonês', se_SE: 'Sueco', no_NO: 'Norueguês', dk_DK: 'Dinamarquês',
};

/** Avisos que o hotspot manda para o rádio: hora falada, indicativo em Morse e idioma da voz. */
export function VoicePanel() {
  const [v, setV] = useState<any>(null);
  const [busy, setBusy] = useState(false);
  const [msg, setMsg] = useState<[string, string]>(['', '']);

  useEffect(() => { api('/api/voice').then(setV).catch(() => {}); }, []);

  async function send(body: any, ok: string) {
    setBusy(true); setMsg(['', '']);
    try {
      const r = await postJSON('/api/voice', body, 30000);
      if (r.langs) setV(r);
      setMsg(['ok', r.message || ok]);
    } catch (e: any) { setMsg(['err', e.message]); }
    setBusy(false);
  }
  const restarts = (body: any) => { radioBusyNow(); send(body, 'Salvo. O rádio volta em alguns segundos.'); };

  return (
    <section class="panel">
      <div class="panel-head"><h2>Avisos no rádio</h2></div>
      <div class="voice-opts">
        <label class="voice-opt">
          <input type="checkbox" checked={!!v?.hour} disabled={!v || busy}
            onChange={(e: any) => { const on = e.currentTarget.checked; send({ hour: on }, on ? 'Hora falada ligada.' : 'Hora falada desligada.'); }} />
          <span><b>Falar a hora, de hora em hora</b><small>Só no D-Star, único modo com gravações oficiais da hora. Sai só no seu rádio, não vai para o refletor. Em espanhol, italiano, polonês, norueguês e dinamarquês, a hora sai em inglês.</small></span>
        </label>
        <label class="voice-opt">
          <input type="checkbox" checked={!!v?.morse} disabled={!v || busy} onChange={(e: any) => restarts({ morse: e.currentTarget.checked })} />
          <span><b>Indicativo em Morse, a cada 60 minutos</b><small>Em todos os modos. Mudar aqui reinicia só o rádio.</small></span>
        </label>
        <div class="field">
          <label for="voice-lang">Idioma da voz (conectado, desconectado e hora)</label>
          <select id="voice-lang" value={v?.lang || ''} disabled={!v || busy} onChange={(e: any) => restarts({ lang: e.currentTarget.value })}>
            <option value="">Igual ao painel</option>
            {(v?.langs || []).map((l: string) => <option key={l} value={l}>{NAMES[l] || l}</option>)}
          </select>
          <small class="dim">P25, NXDN e M17 não têm gravação em português e falam em inglês. O C4FM não tem avisos de voz.</small>
        </div>
      </div>
      <div class="btn-row" style="margin-top:12px">
        <button type="button" class="btn" disabled={!v?.hour_voice || busy} onClick={() => send({ action: 'test' }, 'Hora enviada para o rádio.')}>Ouvir a hora agora</button>
        {v && !v.hour_voice && <span class="dim">Disponível quando o D-Star estiver ativo.</span>}
      </div>
      {msg[1] && <p class={msg[0]} role="status">{msg[1]}</p>}
    </section>
  );
}
