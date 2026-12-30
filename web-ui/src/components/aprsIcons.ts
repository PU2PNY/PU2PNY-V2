// Símbolos do mapa APRS: objetos em 3D numa imagem só (4x4). Fonte dos modelos: tools/aprs-3d.
import sheet from '../assets/aprs-3d.webp';

const ORDER = ['home', 'me', 'radio', 'digi', 'gate', 'weather', 'car', 'truck', 'bus', 'bike', 'walk', 'boat', 'plane', 'phone', 'camp', 'other'];
const CODE: Record<string, string> = {
  '-': 'home', y: 'home', r: 'radio', '#': 'digi', '&': 'gate', _: 'weather', '>': 'car', j: 'car', v: 'car', R: 'car', P: 'car', a: 'car', k: 'truck', u: 'truck', f: 'truck',
  U: 'bus', '=': 'bus', '<': 'bike', b: 'bike', '[': 'walk', s: 'boat', Y: 'boat', "'": 'plane', '^': 'plane', X: 'plane', $: 'phone', ';': 'camp',
};

/** Tipo de desenho para o símbolo APRS (tabela + código). Só devolve nomes fixos desta lista. */
export function aprsKind(sym: string): string {
  const table = sym?.[0], code = sym?.[1];
  if (code === 'a' && table !== '/') return 'radio'; // na tabela alternativa "a" não é ambulância
  return (Object.hasOwn(CODE, code || '') && CODE[code]) || 'other';
}
/** Coloca no elemento o quadro do símbolo pedido. */
export function aprsPaint(el: HTMLElement, kind: string) {
  const n = Math.max(0, ORDER.indexOf(kind));
  el.style.backgroundImage = `url("${sheet}")`;
  el.style.backgroundPosition = `${((n % 4) * 100) / 3}% ${(Math.floor(n / 4) * 100) / 3}%`;
}
