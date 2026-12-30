import { useEffect, useRef, useState } from 'preact/hooks';
import { postJSON } from '../api';
import { StationTable } from '../components/StationTable';
import { Lang, tr } from '../i18n';

const size = (b: number) => (b < 1024 * 1024 ? `${Math.max(1, Math.round(b / 1024))} KB` : `${(b / 1024 / 1024).toFixed(1)} MB`);

function ClearDialog({ onClose, onDone }: { onClose: () => void; onDone: () => void }) {
  const ref = useRef<HTMLDialogElement>(null);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState('');
  useEffect(() => { ref.current?.showModal(); }, []);
  async function clear() {
    setBusy(true); setErr('');
    try { await postJSON('/api/history/clear', {}); onDone(); }
    catch (e: any) { setErr(e.message); setBusy(false); }
  }
  return (
    <dialog ref={ref} class="pny-dialog" aria-labelledby="hist-title" onCancel={(e) => { e.preventDefault(); if (!busy) onClose(); }}>
      <h1 id="hist-title">Excluir todo o histórico?</h1>
      <p>Todas as transmissões guardadas serão apagadas e não dá para recuperar. A página Ao Vivo continua mostrando as últimas 24 horas.</p>
      {err && <div class="pw-err" role="alert">{err}</div>}
      <div class="btn-row end">
        <button type="button" class="btn" disabled={busy} autoFocus onClick={onClose}>Cancelar</button>
        <button type="button" class="btn danger" disabled={busy} onClick={clear}>{busy ? 'Excluindo...' : 'Excluir tudo'}</button>
      </div>
    </dialog>
  );
}

export function HistoryView({ lang, dash, live }: { lang: Lang; dash?: any; live: { active: any; history: any[] } }) {
  const [ask, setAsk] = useState(false);
  const [version, setVersion] = useState(0);
  return (
    <>
      <StationTable
        scope="all"
        title={tr(lang, 'history')}
        live={live}
        dash={dash}
        version={version}
        note={(l) => (l.bytes > 0 ? `${size(l.bytes)} no cartão` : '')}
        actions={(l) => <button type="button" class="btn danger" disabled={!l.counts?.ALL} onClick={() => setAsk(true)}>Excluir histórico</button>}
      />
      {ask && <ClearDialog onClose={() => setAsk(false)} onDone={() => { setAsk(false); setVersion((v) => v + 1); }} />}
    </>
  );
}
