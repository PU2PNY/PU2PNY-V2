import { useEffect, useRef, useState } from 'preact/hooks';
import { LOCAL_URL, openMoved } from '../moved';
import { Change, checkUpdate, closeUpdate, install, Phase, shortVer, startDownload, subscribeUpdate, UpdateState } from '../update';

export function useUpdate(): UpdateState {
  const [s, set] = useState<UpdateState>(null as any);
  useEffect(() => subscribeUpdate(set), []);
  return s;
}

export function ChangeList({ items }: { items: Change[] }) {
  return (
    <ul class="chg-list">
      {items.map((c, i) => <li key={i}><b>{c.kind}:</b> {c.text}</li>)}
    </ul>
  );
}

/** Aviso amarelo que aparece em todas as páginas. */
export function UpdateBanner() {
  const u = useUpdate();
  const [hidden, setHidden] = useState('');
  if (!u?.info.available || hidden === u.info.latest || u.phase !== 'closed') return null;
  return (
    <div class="update-banner blink" role="status">
      <div class="upd-text">
        <strong>Nova atualização {shortVer(u.info.latest)}</strong>
        <ChangeList items={u.info.changes} />
      </div>
      <div class="btn-row">
        {u.info.staged
          ? <button type="button" class="btn primary" onClick={install}>Instalar agora</button>
          : <button type="button" class="btn primary" onClick={startDownload}>Baixar</button>}
        <button type="button" class="btn" onClick={() => setHidden(u.info.latest)}>Agora não</button>
      </div>
    </div>
  );
}

const STEPS: { id: Phase; label: string }[] = [
  { id: 'backup', label: 'Criando a cópia de segurança' },
  { id: 'installing', label: 'Instalando' },
  { id: 'restarting', label: 'Reiniciando e aguardando o hotspot voltar' },
  { id: 'done', label: 'Pronto' },
];

export function UpdateDialog() {
  const u = useUpdate();
  const ref = useRef<HTMLDialogElement>(null);
  const phase = u?.phase || 'closed';
  const locked = ['downloading', 'backup', 'installing', 'restarting'].includes(phase);

  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    if (phase !== 'closed' && !el.open) el.showModal();
    if (phase === 'closed' && el.open) el.close();
  }, [phase]);

  if (!u) return null;
  const at = STEPS.findIndex((s) => s.id === phase);
  const steps = u.rollback ? STEPS.filter((s) => s.id !== 'backup') : STEPS;
  const title: Record<Phase, string> = {
    closed: '', downloading: `Baixando a atualização ${shortVer(u.info.latest)}`, ready: 'Download concluído: 100%',
    backup: 'Instalando a atualização', installing: u.rollback ? 'Reinstalando a versão anterior' : 'Instalando a atualização',
    restarting: 'O hotspot está reiniciando', done: 'Tudo pronto', error: 'Não deu certo',
  };
  return (
    <dialog ref={ref} class="pny-dialog upd" aria-labelledby="upd-title" onCancel={(e) => { e.preventDefault(); if (!locked && phase !== 'done') closeUpdate(); }}>
      <h1 id="upd-title">{title[phase]}</h1>
      {locked && <p class="upd-warn" role="alert">Não feche nem saia desta tela, e não tire o hotspot da tomada.</p>}

      {phase === 'downloading' && (
        <>
          <div class="prog-track"><div class="prog-bar" style={{ inlineSize: `${Math.max(3, u.pct)}%` }} /></div>
          <p class="mono">{Math.round(u.pct)}%</p>
        </>
      )}
      {phase === 'ready' && (
        <>
          <p>Deseja instalar agora? O hotspot vai reiniciar e fica fora do ar por 1 a 3 minutos.</p>
          <div class="btn-row end">
            <button type="button" class="btn" onClick={closeUpdate}>Instalar depois</button>
            <button type="button" class="btn primary" onClick={install}>Instalar agora</button>
          </div>
        </>
      )}
      {at >= 0 && (
        <ol class="upd-steps">
          {steps.map((s) => {
            const i = STEPS.indexOf(s);
            const cls = i < at || phase === 'done' ? 'ok' : i === at ? 'now' : '';
            return <li key={s.id} class={cls}>{s.label}</li>;
          })}
        </ol>
      )}
      {phase === 'restarting' && <p>Vai reiniciar sozinho. Se o Wi-Fi do seu aparelho cair, conecte de novo na mesma rede. Esta tela avisa quando terminar.</p>}
      {phase === 'done' && (
        <>
          <p>{u.rollback ? 'A versão anterior foi reinstalada.' : 'O hotspot foi atualizado.'} Pode continuar usando normalmente.</p>
          {u.moved && <p>O roteador deu outro endereço para ele. O botão abre o painel no lugar certo: <b>{LOCAL_URL}</b></p>}
          <div class="btn-row end"><button type="button" class="btn primary" onClick={() => (u.moved ? openMoved() : location.replace(`${location.pathname}?v=${Date.now()}`))}>Continuar</button></div>
        </>
      )}
      {phase === 'error' && (
        <>
          <p>{u.error}</p>
          <p>O que aconteceu ficou registrado. Para enviar ao suporte, vá em Expert e toque em Gerar relatório.</p>
          <div class="btn-row end">
            <button type="button" class="btn" onClick={() => { closeUpdate(); checkUpdate(true); }}>Fechar</button>
            {!u.rollback && <button type="button" class="btn primary" onClick={startDownload}>Tentar de novo</button>}
          </div>
        </>
      )}
    </dialog>
  );
}
