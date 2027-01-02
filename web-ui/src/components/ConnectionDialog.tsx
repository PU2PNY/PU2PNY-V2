import { useEffect, useRef, useState } from 'preact/hooks';
import { findMoved, movedUrl, openMoved } from '../moved';
import { subscribeOp } from '../api';
import { LINK_REASON, REFLECTOR_HELP, REFUSED_HELP, refused } from './LinkBar';
import { Working, useSlow } from './Working';

// Janela de conexão: abre no momento em que o hotspot perde a internet ou o servidor. Na volta
// mostra primeiro a internet, depois o servidor, e fecha sozinha. Só diz "conectado" com a
// confirmação do próprio servidor.
const STEP_MS = 1500; // tempo para ler cada passo, mesmo quando os dois chegam juntos
const QUIET = ['not_configured', 'radio_off', 'direct', 'restarting', 'no_internet', 'user']; // não é queda do servidor
export function ConnectionDialog({ busy: updating, hold, dash, down, refresh }: { busy: boolean; hold: boolean; dash: any; down: boolean; refresh: () => void }) {
  const ref = useRef<HTMLDialogElement>(null);
  const [dismissed, setDismissed] = useState(false);
  const [open, setOpen] = useState(false);
  const wasBad = useRef(false);
  const [moved, setMoved] = useState(false);

  // Outra janela já está mostrando uma troca de servidor ou o religar do rádio: não abre por cima.
  const [opOpen, setOpOpen] = useState(false);
  useEffect(() => { const off = subscribeOp((o) => setOpOpen(o.open)); return () => { off(); }; }, []);
  const busy = updating || hold || opOpen;

  const conn = dash?.connectivity || {};
  const loaded = Boolean(dash?.version);
  const setup = loaded && !dash?.wifi_configured && !conn.ethernet; // primeira configuração, sem rede ainda
  const unreachable = down;
  const offline = loaded && !setup && conn.internet === false;
  const link = dash?.link || {};
  const quiet = QUIET.includes(link.reason);
  const up = link.state === 'connected' || link.state === 'running';
  // Caiu: o servidor disse que desconectou, ou estava conectado e voltou a tentar.
  const before = useRef<any>({});
  const [lost, setLost] = useState(false);
  useEffect(() => {
    const was = before.current;
    before.current = link;
    if (!loaded || setup || up || quiet) setLost(false);
    else if (link.state === 'disconnected' || (was.state === 'connected' && link.state === 'connecting')) setLost(true);
  }, [loaded, setup, link.state, link.reason, link.server]);
  const noServer = loaded && !unreachable && !offline && (lost || (wasBad.current && link.state === 'connecting' && !quiet));
  const bad = !busy && (unreachable || offline || noServer);

  // Passo 1: internet de volta. Passo 2: servidor. Cada um fica o tempo de ser lido.
  const netDown = unreachable || offline;
  const [step, setStep] = useState<'' | 'net' | 'server'>('');
  useEffect(() => {
    if (netDown) { setStep('net'); return; }
    if (step !== 'net') return;
    const t = window.setTimeout(() => setStep('server'), STEP_MS);
    return () => clearTimeout(t);
  }, [netDown, step]);
  const showNet = !netDown && step === 'net';

  // Sem rede por muito tempo a pessoa precisa entrar no painel para corrigir o Wi-Fi.
  const slow = useSlow(open && bad, 20000) || (noServer && !showNet);

  useEffect(() => {
    if (bad) {
      wasBad.current = true;
      if (!dismissed) setOpen(true);
      return;
    }
    setDismissed(false);
    if (!wasBad.current || showNet || busy) return;
    const t = window.setTimeout(() => { wasBad.current = false; setOpen(false); }, STEP_MS + (link.state === 'running' ? 1500 : 300));
    return () => clearTimeout(t);
  }, [bad, dismissed, showNet, busy]);

  // sem resposta: procura o hotspot pelo nome, caso o roteador tenha trocado o endereço
  useEffect(() => {
    setMoved(false);
    if (!unreachable || busy) return;
    let on = true;
    const look = () => findMoved().then((m) => { if (on && m) { setMoved(true); setOpen(true); } });
    // Nome que falhou por um instante costuma voltar sozinho: não manda ninguém para o IP antes disso.
    const first = window.setTimeout(look, /\.local$/.test(location.hostname) ? 12000 : 0);
    const iv = window.setInterval(look, 15000);
    return () => { on = false; clearTimeout(first); clearInterval(iv); };
  }, [unreachable, busy]);

  // enquanto a janela está aberta, confere mais rápido
  useEffect(() => {
    if (!open) return;
    const iv = window.setInterval(refresh, 1500);
    return () => clearInterval(iv);
  }, [open]);

  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    if (open && !busy && !el.open) el.showModal();
    if ((!open || busy) && el.open) el.close();
  }, [open, busy]);

  const place = [link.server, link.dest_kind === 'module' ? link.dest : ''].filter(Boolean).join(' ');
  const via = conn.wifi_ssid || (conn.ethernet ? 'cabo de rede' : '');
  const goes = Boolean(link.server) && !quiet;
  let title = 'Conectado à internet';
  let text = via;
  if (!showNet && goes && up) {
    title = link.state === 'connected' ? 'Conectado ao servidor' : 'Rádio ligado';
    text = link.state === 'connected' ? place : 'Este modo não informa se o servidor aceitou a conexão.';
  }
  if (moved) {
    title = 'Achei seu hotspot em outro endereço';
    text = `Ele está funcionando, só não responde mais no endereço desta página. Abra por ${movedUrl()}`;
  } else if (unreachable) {
    title = 'Sem contato com o hotspot';
    text = 'Esta tela não está conseguindo falar com ele. Pode estar reiniciando ou sem Wi-Fi. Este aviso some sozinho.';
  } else if (offline) {
    title = 'Sem internet';
    text = conn.wifi_ssid ? `Rede ${conn.wifi_ssid} encontrada. Aguardando a internet responder.` : 'Procurando a rede do hotspot.';
  } else if (noServer && !showNet) {
    title = link.state === 'connecting' ? `Agora conectando em ${place}...` : 'Servidor desconectado';
    text = lost ? `O hotspot perdeu o servidor ${place}` : 'O hotspot está tentando voltar sozinho.';
    if (LINK_REASON[link.reason]) text = `${place}: ${LINK_REASON[link.reason]}`;
  }
  const waiting = bad && !showNet;

  const hide = () => { setDismissed(true); setOpen(false); };
  return (
    <dialog ref={ref} class="pny-dialog" aria-labelledby="pny-conn-title" onCancel={(e) => { e.preventDefault(); if (!bad || slow || moved) hide(); }}>
      <div class="working-head">{waiting && !moved && <Working icon="radio" />}<h1 id="pny-conn-title">{title}</h1></div>
      <div class="prog-track"><div class={`prog-bar ${waiting ? 'indet' : 'done'}`} /></div>
      <p role="status">{text}</p>
      {noServer && !showNet && !moved && refused(link) && <p class="dim">{REFUSED_HELP}</p>}
      {noServer && !showNet && !moved && link.reason === 'refused' && <p class="dim">{REFLECTOR_HELP}</p>}
      {bad && (slow || moved) && (
        <div class="btn-row" style="justify-content:flex-end">
          {moved && <button type="button" class="btn sm primary" onClick={openMoved}>Abrir o painel</button>}
          <button type="button" class="btn sm" onClick={hide}>Fechar</button>
        </div>
      )}
    </dialog>
  );
}
