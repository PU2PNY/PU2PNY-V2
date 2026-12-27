import { useEffect, useRef, useState } from 'preact/hooks';
import { findMoved, openMoved } from '../moved';
import { LINK_REASON } from './LinkBar';

const BOOT_SEC = 180;

// Janela de conexão: aparece quando o hotspot acabou de ligar, reiniciou ou perdeu a
// internet, e fecha sozinha assim que tudo volta.
export function ConnectionDialog({ busy, dash, fails, refresh }: { busy: boolean; dash: any; fails: number; refresh: () => void }) {
  const ref = useRef<HTMLDialogElement>(null);
  const [dismissed, setDismissed] = useState(false);
  const [open, setOpen] = useState(false);
  const wasBad = useRef(false);
  const [moved, setMoved] = useState(false);

  const conn = dash?.connectivity || {};
  const loaded = Boolean(dash?.version);
  const booting = Number(dash?.uptime_sec ?? 1e9) < BOOT_SEC;
  const setup = loaded && !dash?.wifi_configured && !conn.ethernet; // primeira configuração, sem rede ainda
  const unreachable = fails >= 2;
  const offline = loaded && !setup && conn.internet === false;
  const linking = loaded && booting && conn.internet && ['connecting', 'disconnected'].includes(dash?.link?.state)
    && !['radio_off', 'not_configured'].includes(dash?.link?.reason);
  const bad = !busy && (unreachable || offline || linking);
  const serverUp = ['connected', 'running'].includes(dash?.link?.state);

  useEffect(() => {
    if (bad) {
      wasBad.current = true;
      if (!dismissed) setOpen(true);
      return;
    }
    setDismissed(false);
    if (!wasBad.current) return;
    wasBad.current = false;
    // só mostra "Conectado" antes de fechar se o servidor realmente respondeu
    const t = window.setTimeout(() => setOpen(false), serverUp ? 1800 : 0);
    return () => clearTimeout(t);
  }, [bad, dismissed]);

  // sem resposta: procura o hotspot pelo nome, caso o roteador tenha trocado o endereço
  useEffect(() => {
    setMoved(false);
    if (!unreachable || busy) return;
    let on = true;
    const look = () => findMoved().then((m) => { if (on && m) { setMoved(true); setOpen(true); } });
    look();
    const iv = window.setInterval(look, 5000);
    return () => { on = false; clearInterval(iv); };
  }, [unreachable, busy]);

  // enquanto a janela está aberta, confere mais rápido
  useEffect(() => {
    if (!open) return;
    const iv = window.setInterval(refresh, 2500);
    return () => clearInterval(iv);
  }, [open]);

  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    if (open && !busy && !el.open) el.showModal();
    if ((!open || busy) && el.open) el.close();
  }, [open, busy]);

  let title = serverUp ? 'Conectado' : 'Internet conectada';
  let text = [dash?.link?.server, conn.wifi_ssid || (conn.ethernet ? 'cabo de rede' : '')].filter(Boolean).join(' · ');
  if (moved) {
    title = 'O endereço do hotspot mudou';
    text = 'Seu hotspot está funcionando. O roteador só deu outro endereço para ele. Para não errar, use sempre pu2pny.local.';
  } else if (unreachable) {
    title = 'Aguardando o hotspot';
    text = 'O hotspot está ligando ou reiniciando. Esta janela fecha sozinha quando ele voltar.';
  } else if (offline) {
    title = 'Conectando à internet';
    text = conn.wifi_ssid ? `Rede ${conn.wifi_ssid} encontrada. Aguardando a internet responder.` : 'Procurando a rede do hotspot.';
  } else if (linking) {
    title = `Conectando ao servidor ${dash.link.server || ''}`;
    text = LINK_REASON[dash.link.reason] ? `Internet funcionando. Servidor: ${LINK_REASON[dash.link.reason]}.` : 'Internet funcionando. Aguardando o servidor responder.';
  }

  const hide = () => { setDismissed(true); setOpen(false); };
  return (
    <dialog ref={ref} class="pny-dialog" aria-labelledby="pny-conn-title" onCancel={(e) => { e.preventDefault(); hide(); }}>
      <h1 id="pny-conn-title">{title}</h1>
      <div class="prog-track"><div class={`prog-bar ${bad ? 'indet' : 'done'}`} /></div>
      <p>{text}</p>
      {bad && (
        <div class="btn-row" style="justify-content:flex-end">
          {moved && <button type="button" class="btn sm primary" onClick={openMoved}>Abrir o painel</button>}
          <button type="button" class="btn sm" onClick={hide}>Continuar sem esperar</button>
        </div>
      )}
    </dialog>
  );
}
