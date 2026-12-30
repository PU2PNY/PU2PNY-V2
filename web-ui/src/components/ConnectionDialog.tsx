import { useEffect, useRef, useState } from 'preact/hooks';
import { findMoved, movedUrl, openMoved } from '../moved';
import { Working, useSlow } from './Working';

const LINK_TEXT: Record<string, string> = { connected: 'conectado', connecting: 'conectando', running: 'em operação' };

// Janela de conexão: aparece quando o hotspot acabou de ligar, reiniciou ou perdeu a
// internet, e fecha sozinha assim que tudo volta.
export function ConnectionDialog({ busy, dash, down, refresh }: { busy: boolean; dash: any; down: boolean; refresh: () => void }) {
  const ref = useRef<HTMLDialogElement>(null);
  const [dismissed, setDismissed] = useState(false);
  const [open, setOpen] = useState(false);
  const wasBad = useRef(false);
  const [moved, setMoved] = useState(false);

  const conn = dash?.connectivity || {};
  const loaded = Boolean(dash?.version);
  const setup = loaded && !dash?.wifi_configured && !conn.ethernet; // primeira configuração, sem rede ainda
  const unreachable = down;
  const offline = loaded && !setup && conn.internet === false;
  const bad = !busy && (unreachable || offline);

  // Sem rede por muito tempo a pessoa precisa entrar no painel para corrigir o Wi-Fi.
  const slow = useSlow(open && bad, 20000);

  useEffect(() => {
    if (bad) {
      wasBad.current = true;
      if (!dismissed) setOpen(true);
      return;
    }
    setDismissed(false);
    if (!wasBad.current) return;
    wasBad.current = false;
    const t = window.setTimeout(() => setOpen(false), 1800);
    return () => clearTimeout(t);
  }, [bad, dismissed]);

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

  // Voltar o contato ou a internet não quer dizer que o servidor já conectou: diz os dois.
  const link = dash?.link || {};
  let title = 'Hotspot com internet';
  let text = [conn.wifi_ssid || (conn.ethernet ? 'cabo de rede' : ''), link.server && `${link.server}: ${LINK_TEXT[link.state] || 'desconectado'}`].filter(Boolean).join(' · ');
  if (moved) {
    title = 'Achei seu hotspot em outro endereço';
    text = `Ele está funcionando, só não responde mais no endereço desta página. Abra por ${movedUrl()}`;
  } else if (unreachable) {
    title = 'Sem contato com o hotspot';
    text = 'Esta tela não está conseguindo falar com ele. Pode estar reiniciando ou sem Wi-Fi. Este aviso some sozinho.';
  } else if (offline) {
    title = 'Conectando à internet';
    text = conn.wifi_ssid ? `Rede ${conn.wifi_ssid} encontrada. Aguardando a internet responder.` : 'Procurando a rede do hotspot.';
  }

  const hide = () => { setDismissed(true); setOpen(false); };
  return (
    <dialog ref={ref} class="pny-dialog" aria-labelledby="pny-conn-title" onCancel={(e) => { e.preventDefault(); if (!bad || slow || moved) hide(); }}>
      <div class="working-head">{bad && !moved && <Working icon="radio" />}<h1 id="pny-conn-title">{title}</h1></div>
      <div class="prog-track"><div class={`prog-bar ${bad ? 'indet' : 'done'}`} /></div>
      <p role="status">{text}</p>
      {bad && (slow || moved) && (
        <div class="btn-row" style="justify-content:flex-end">
          {moved && <button type="button" class="btn sm primary" onClick={openMoved}>Abrir o painel</button>}
          <button type="button" class="btn sm" onClick={hide}>Fechar</button>
        </div>
      )}
    </dialog>
  );
}
