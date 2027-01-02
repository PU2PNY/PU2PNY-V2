import { useEffect, useRef, useState } from 'preact/hooks';
import { api, postJSON } from '../api';
import { Working } from './Working';

const READS = 3; // leituras de 1 segundo em cada teste
const pct = (v: number) => (v >= 100 ? 'não ouvia' : `${Number(v).toFixed(1)}%`);
export const openTune = () => window.dispatchEvent(new Event('pny-tune'));

const TITLE: Record<string, string> = {
  preparing: 'Solte o PTT e espere', talk: 'Aperte o PTT e fale', hearing: 'Continue falando', again: 'Foi curto demais', saving: 'Salvando e religando o rádio',
};
const WHY: Record<string, string> = {
  silent: 'O hotspot não ouviu o seu rádio. Confira se o rádio está na mesma frequência e no mesmo modo do hotspot (no DMR, também o Color Code e o slot) e tente de novo.',
  rejected: 'O hotspot ouviu o rádio, mas este indicativo ou ID não tem permissão. Confira o ID no rádio e quem pode usar o hotspot, em Protocolos.',
  lost: 'O hotspot parou de ouvir o rádio no meio do ajuste. Tente de novo e aperte o PTT a cada pedido.',
  radio: 'A placa MMDVM não ligou durante o teste. Espere um minuto e tente de novo.',
  save: 'Não foi possível salvar o ajuste.',
  cancelled: 'O ajuste foi cancelado.',
};

/** Ajuste automático do BER: a pessoa fala, o hotspot testa, escolhe o melhor e salva. */
export function TuneDialog({ onOpen, refresh }: { onOpen: (v: boolean) => void; refresh: () => void }) {
  const ref = useRef<HTMLDialogElement>(null);
  const [open, setOpen] = useState(false);
  const [intro, setIntro] = useState(true);
  const [err, setErr] = useState('');
  const [busy, setBusy] = useState(false);
  const [s, setS] = useState<any>({});

  useEffect(() => {
    const go = () => {
      setErr(''); setIntro(true); setS({}); setOpen(true);
      // já em andamento (outra aba, ou a página foi recarregada): mostra o que está acontecendo
      api('/api/rf/ber-auto').then((r: any) => { if (r.tune?.active) { setS(r.tune); setIntro(false); } }).catch(() => {});
    };
    window.addEventListener('pny-tune', go);
    return () => window.removeEventListener('pny-tune', go);
  }, []);
  useEffect(() => {
    onOpen(open);
    const el = ref.current;
    if (open && el && !el.open) el.showModal();
    if (!open && el?.open) el.close();
  }, [open]);

  const running = open && !intro && Boolean(s.active);
  useEffect(() => {
    if (!running) return;
    let on = true, t = 0;
    const look = () => api('/api/rf/ber-auto').then((r: any) => { if (on) { setS(r.tune || {}); setErr(''); if (!r.tune?.active) refresh(); } })
      .catch(() => { if (on) setErr('Sem contato com o hotspot. Tentando de novo...'); })
      .finally(() => { if (on) t = window.setTimeout(look, 600); });
    t = window.setTimeout(look, 300);
    return () => { on = false; clearTimeout(t); };
  }, [running]);

  const act = async (action: string) => {
    setErr(''); setBusy(true);
    try {
      const r = await postJSON('/api/rf/ber-auto', { action }, 20000);
      if (action === 'tune_undo') { setOpen(false); refresh(); return; }
      setS(r.tune || {}); setIntro(false);
    } catch (e: any) { setErr(e.message); } finally { setBusy(false); }
  };
  const close = () => setOpen(false);

  const ok = s.phase === 'done';
  const silent = Number(s.after) >= 100;
  const talking = s.phase === 'talk' || s.phase === 'hearing' || s.phase === 'again';
  const level = Number(s.after) < 1 ? 'ok' : Number(s.after) <= 3 ? 'warn' : 'err';
  return (
    <dialog ref={ref} class="pny-dialog tune" aria-labelledby="tune-title" onCancel={(e) => { e.preventDefault(); if (!running) close(); }}>
      {intro ? (
        <>
          <h1 id="tune-title">Ajuste automático do BER</h1>
          <p>O hotspot testa vários ajustes enquanto você fala e fica com o melhor. Leva cerca de 2 minutos.</p>
          <ol>
            <li>Fique de 2 a 5 metros do hotspot, com o rádio em potência baixa.</li>
            <li>Aperte o PTT e fale quando a janela pedir. Solte quando ela pedir.</li>
            <li>Isso se repete de 6 a 12 vezes. Fique no mesmo lugar até o fim.</li>
          </ol>
          <p class="dim">Durante o ajuste, sua voz não vai para o servidor e a tela do hotspot pode apagar.</p>
        </>
      ) : running ? (
        <div role="status">
          <div class={`tune-ask ${talking ? 'on' : ''}`}>
            <Working icon="radio" />
            <h1 id="tune-title">{TITLE[s.phase] || TITLE.preparing}</h1>
          </div>
          <div class="prog-track"><div class={`prog-bar ${talking ? '' : 'indet'}`} style={talking ? `width:${Math.round((100 * (s.reads || 0)) / READS)}%` : undefined} /></div>
          <p>{s.phase === 'again' ? 'Aperte de novo e fale por uns 5 segundos.'
            : talking ? 'Fale normalmente até a janela pedir para soltar.'
              : s.phase === 'saving' ? 'O hotspot está voltando ao servidor.' : 'O hotspot está preparando o próximo teste.'}</p>
          {s.wide && <p>Ainda não ouvi o seu rádio. Estou procurando em ajustes mais distantes: aperte o PTT a cada pedido.</p>}
          <p class="dim">{`Teste ${s.test || 1}`}</p>
        </div>
      ) : (
        <div role="status">
          <h1 id="tune-title">{!ok ? 'Nada foi alterado' : s.reason === 'improved' ? 'Ajuste salvo' : 'Seu ajuste já era o melhor'}</h1>
          {!ok && <p>{WHY[s.reason] || WHY.cancelled}</p>}
          {ok && !silent && (
            <div class="tune-result">
              {s.reason === 'improved' && <div><small>Antes</small><b>{pct(s.before)}</b></div>}
              <div><small>BER agora</small><b class={level}>{pct(s.after)}</b></div>
              <div><small>Ajuste</small><b>{`${s.to} Hz`}</b></div>
            </div>
          )}
          {ok && level === 'ok' && <p>Recepção ótima. O ajuste fica salvo, mesmo se você reiniciar, atualizar ou trocar de protocolo.</p>}
          {ok && level !== 'ok' && (
            <>
              <p>Este é o melhor ajuste possível agora, mas ainda há erros. O que costuma resolver:</p>
              <ol>
                <li>Afaste o rádio alguns metros do hotspot e use potência baixa.</li>
                <li>Confira se a antena está bem presa, no rádio e no hotspot.</li>
                <li>Troque a frequência: pode haver outra estação ou ruído nela.</li>
                <li>Faça o teste com outro rádio. Se ele ficar bom, o primeiro está fora de frequência.</li>
              </ol>
            </>
          )}
        </div>
      )}
      {err && <p class="err" role="alert">{err}</p>}
      <div class="btn-row end">
        {running ? <button type="button" class="btn sm" disabled={busy || s.phase === 'saving'} onClick={() => act('tune_cancel')}>Cancelar</button> : (
          <>
            {!intro && ok && s.can_undo && s.reason === 'improved' && <button type="button" class="btn sm" disabled={busy} onClick={() => act('tune_undo')}>Desfazer</button>}
            <button type="button" class="btn sm" onClick={close}>Fechar</button>
            {(intro || !ok || level !== 'ok') && <button type="button" class="btn sm primary" disabled={busy} onClick={() => act('tune_start')}>{intro ? 'Começar' : 'Tentar de novo'}</button>}
          </>
        )}
      </div>
    </dialog>
  );
}
