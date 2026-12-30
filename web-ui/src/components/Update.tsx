import { useEffect, useRef, useState } from 'preact/hooks';
import { movedUrl } from '../moved';
import { Change, checkUpdate, closeUpdate, install, fullVer, Phase, startDownload, subscribeUpdate, UpdateInfo, UpdateState } from '../update';
import { Working } from './Working';

const WORKING: Phase[] = ['checking', 'downloading', 'backup', 'installing', 'restarting'];

export function useUpdate(): UpdateState {
  const [s, set] = useState<UpdateState>(null as any);
  useEffect(() => subscribeUpdate(set), []);
  return s;
}

/** O que muda para esta pessoa: a versão nova e, se ela pulou alguma, também as que perdeu. */
export function News({ info }: { info: UpdateInfo }) {
  if (info.missed.length < 2) return <ChangeList items={info.changes} />;
  return (
    <div class="news" tabIndex={0} role="group" aria-label="Novidades de cada versão">
      <p class="dim">{`Você vai receber de uma vez o que saiu em ${info.missed.length} versões:`}</p>
      {info.missed.map((r) => (
        <section key={r.revision}>
          <h3 data-raw>{r.revision}</h3>
          <ChangeList items={r.changes} />
        </section>
      ))}
    </div>
  );
}

export function ChangeList({ items }: { items: Change[] }) {
  const lang = document.documentElement.lang;
  const say = (c: Change) => (lang === 'en' && c.en) || (lang === 'es' && c.es) || c.text;
  return (
    <ul class="chg-list">
      {items.map((c, i) => <li key={i}><b>{c.kind}:</b> {say(c)}</li>)}
    </ul>
  );
}

/** Aviso que aparece em todas as páginas. */
export function UpdateBanner() {
  const u = useUpdate();
  const [hidden, setHidden] = useState('');
  if (!u?.info.available || hidden === u.info.latest || u.phase !== 'closed') return null;
  return (
    <div class="update-banner fresh" role="status">
      <svg class="upd-ico" viewBox="0 0 24 24" width="24" height="24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M12 4v11m0 0 4.500-4.500M12 15l-4.500-4.500M5 20h14" /></svg>
      <div class="upd-text">
        <strong>Nova atualização {fullVer(u.info.latestRev, u.info.latest)}</strong>
        <News info={u.info} />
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
  const steps = u.kind === 'reboot' ? STEPS.slice(2) : u.kind === 'rollback' ? STEPS.slice(1) : STEPS;
  const title: Record<Phase, string> = {
    closed: '', checking: 'Procurando atualização', none: 'Seu hotspot está atualizado', found: `Nova atualização ${fullVer(u.info.latestRev, u.info.latest)}`, offline: 'Não deu para procurar agora',
    downloading: `Baixando a atualização ${fullVer(u.info.latestRev, u.info.latest)}`, ready: 'Download concluído: 100%',
    backup: 'Instalando a atualização', installing: u.kind === 'rollback' ? 'Reinstalando a versão anterior' : 'Instalando a atualização',
    restarting: 'O hotspot está reiniciando', done: 'Tudo pronto', error: 'Não deu certo', setup: 'O hotspot está reiniciando',
  };
  return (
    <dialog ref={ref} class="pny-dialog upd" aria-labelledby="upd-title" onCancel={(e) => { e.preventDefault(); if (!locked && phase !== 'done') closeUpdate(); }}>
      <div class="working-head">{WORKING.includes(phase) && <Working icon={phase === 'downloading' ? 'download' : 'update'} />}<h1 id="upd-title">{title[phase]}</h1></div>
      {locked && <p class="upd-warn" role="alert">Não feche nem saia desta tela, e não tire o hotspot da tomada.</p>}

      {phase === 'checking' && (
        <>
          <div class="prog-track"><div class="prog-bar indet" /></div>
          <p role="status">Aguarde, estou vendo se existe uma versão nova.</p>
        </>
      )}
      {phase === 'none' && (
        <>
          <p role="status">Não há atualização nova. Você já usa a última versão ({fullVer(u.info.currentRev, u.info.current) || '—'}).</p>
          <div class="btn-row end"><button type="button" class="btn primary" autoFocus onClick={closeUpdate}>Sair</button></div>
        </>
      )}
      {phase === 'found' && (
        <>
          <News info={u.info} />
          <div class="btn-row end">
            <button type="button" class="btn" onClick={closeUpdate}>Sair</button>
            {u.info.staged
              ? <button type="button" class="btn primary" onClick={install}>Instalar agora</button>
              : <button type="button" class="btn primary" onClick={startDownload}>Baixar</button>}
          </div>
        </>
      )}
      {phase === 'offline' && (
        <>
          <p role="status">Confira se o hotspot está com internet e tente de novo.</p>
          <div class="btn-row end"><button type="button" class="btn primary" autoFocus onClick={closeUpdate}>Sair</button></div>
        </>
      )}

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
      {phase === 'restarting' && <p>O hotspot vai ficar fora do ar por 1 a 3 minutos, e a telinha dele pode apagar ou mostrar offline. É normal. Este aviso some sozinho quando ele voltar.</p>}
      {phase === 'done' && (
        <>
          <p>{u.kind === 'rollback' ? 'A versão anterior foi reinstalada.' : u.kind === 'reboot' ? 'O hotspot voltou.' : 'O hotspot foi atualizado.'} Pode continuar usando normalmente.</p>
          {u.moved && <p>O roteador deu outro endereço para ele. O painel vai abrir em <b>{movedUrl()}</b></p>}
        </>
      )}
      {phase === 'setup' && (
        <>
          <p>Ele volta como novo, com a rede Wi-Fi própria. Daqui a uns 3 minutos, conecte seu aparelho na rede <b>PU2PNY-V2</b> e abra <b>http://10.43.0.1</b></p>
          <div class="btn-row end"><button type="button" class="btn" onClick={closeUpdate}>Entendi</button></div>
        </>
      )}
      {phase === 'error' && (
        <>
          <p>{u.error}</p>
          {u.kind !== 'reboot' && <p>O que aconteceu ficou registrado. Para enviar ao suporte, vá em Expert e toque em Gerar relatório.</p>}
          <div class="btn-row end">
            <button type="button" class="btn" onClick={() => { closeUpdate(); checkUpdate(true); }}>Fechar</button>
            {u.kind === 'update' && <button type="button" class="btn primary" onClick={startDownload}>Tentar de novo</button>}
          </div>
        </>
      )}
    </dialog>
  );
}
