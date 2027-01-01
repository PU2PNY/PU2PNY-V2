import { t } from './i18n';

// A aba do navegador mostra o que acontece: chamada tocando, quem fala e mensagens novas.
const NAME = 'PU2PNY-V2';
let base = document.title || NAME;
let count = 0;
let icon: HTMLLinkElement | null = null;
let iconBase = '';
let img: HTMLImageElement | null = null;
let shown = '';
let timer = 0;

function setIcon(color: string) {
  icon = icon || document.querySelector('link[rel~="icon"]');
  if (!icon) return;
  if (!iconBase) { iconBase = icon.href; img = new Image(); img.src = iconBase; }
  if (!color) { icon.href = iconBase; return; }
  const c = document.createElement('canvas');
  c.width = c.height = 64;
  const g = c.getContext('2d');
  if (!g) return;
  if (img?.complete && img.naturalWidth) g.drawImage(img, 0, 0, 64, 64);
  g.beginPath(); g.arc(44, 44, 19, 0, 7); g.fillStyle = '#fff'; g.fill();
  g.beginPath(); g.arc(44, 44, 15, 0, 7); g.fillStyle = color; g.fill();
  try { icon.href = c.toDataURL('image/png'); } catch {}
}

const withCount = (s: string) => (count > 0 ? `(${count}) ${s}` : s);

/** Nome normal da aba, com o protocolo em uso, e o número de mensagens não lidas. */
export function tabBase(protocol: string, unread: number) {
  base = protocol ? `${protocol} · ${NAME}` : NAME;
  count = unread;
  shown = ''; // o próximo tabNotice escreve de novo
}

/** text vazio volta ao normal; blink alterna o título e o ícone. */
export function tabNotice(raw: string, color = '', blink = false) {
  const text = t(raw);
  const key = `${text}|${color}|${blink}`;
  if (key === shown) return;
  shown = key;
  clearInterval(timer);
  document.title = withCount(text || base);
  setIcon(text ? color : '');
  if (!text || !blink) return;
  let on = true;
  timer = window.setInterval(() => {
    on = !on;
    document.title = withCount(on ? text : base);
    setIcon(on ? color : '');
  }, 900);
}
