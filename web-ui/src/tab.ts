import { t } from './i18n';

// A aba do navegador mostra o que acontece: chamada tocando, quem fala e mensagens novas.
const BASE = document.title || 'PU2PNY-V2';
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

/** text vazio volta ao normal; blink alterna o título e o ícone. */
export function tabNotice(raw: string, color = '', blink = false) {
  const text = t(raw);
  const key = `${text}|${color}|${blink}`;
  if (key === shown) return;
  shown = key;
  clearInterval(timer);
  document.title = text || BASE;
  setIcon(text ? color : '');
  if (!text || !blink) return;
  let on = true;
  timer = window.setInterval(() => {
    on = !on;
    document.title = on ? text : `● ${BASE}`;
    setIcon(on ? color : '');
  }, 900);
}
