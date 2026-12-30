// Símbolos do mapa APRS: uma cor por tipo de estação e um desenho branco simples por cima.
const st = 'fill="none" stroke="#fff" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"';
const KIND: Record<string, [color: string, art: string]> = {
  home: ['#3d5a80', '<path fill="#fff" d="M12 4 3.5 11.2l1.3 1.5L6 11.7V19h4.6v-4.5h2.8V19H18v-7.3l1.2 1 1.3-1.5z"/>'],
  radio: ['#1f6f8b', `<g ${st}><path d="M12 11v9M9 20h6M8.2 12.3a5 5 0 0 1 0-6.6M15.8 5.7a5 5 0 0 1 0 6.6M5.6 14.6a8.6 8.6 0 0 1 0-11.2M18.4 3.4a8.6 8.6 0 0 1 0 11.2"/></g><circle cx="12" cy="9" r="2" fill="#fff"/>`],
  digi: ['#4b5563', `<g ${st}><path d="M12 4v4M12 8 7.5 20M12 8l4.5 12M9.4 15h5.2M8 5.5h8"/></g>`],
  gate: ['#5b4b8a', `<g ${st}><circle cx="12" cy="12" r="7.5"/><path d="M4.5 12h15M12 4.5c2.3 2.2 3.2 4.7 3.2 7.5s-.9 5.3-3.2 7.5c-2.3-2.2-3.2-4.7-3.2-7.5s.9-5.3 3.2-7.5z"/></g>`],
  weather: ['#0f766e', '<path fill="#fff" d="M7.5 18a4 4 0 0 1-.5-7.97A5.5 5.5 0 0 1 17.5 10.6 3.75 3.75 0 0 1 17.25 18z"/>'],
  car: ['#b45309', '<path fill="#fff" fill-rule="evenodd" d="M6.2 6.5h11.6l1.9 5 .8.8V18h-2.6v-1.7H6.1V18H3.5v-5.7l.8-.8zm1.3 1.7-1.2 3.2h11.4l-1.2-3.2zM7 13a1.1 1.1 0 1 0 0 2.2A1.1 1.1 0 0 0 7 13zm10 0a1.1 1.1 0 1 0 0 2.2 1.1 1.1 0 0 0 0-2.2z"/>'],
  truck: ['#b45309', '<path fill="#fff" d="M2.5 6.5h11v9h-3.3a2.3 2.3 0 0 0-4.4 0H2.5zM14.7 9h3.5l3.3 3.5v3h-1.3a2.3 2.3 0 0 0-4.4 0h-1.1z"/><circle cx="8" cy="16.5" r="1.7" fill="#fff"/><circle cx="18" cy="16.5" r="1.7" fill="#fff"/>'],
  bus: ['#b45309', '<path fill="#fff" fill-rule="evenodd" d="M7 4.5h10a2 2 0 0 1 2 2V17h-1.5v2h-2v-2h-7v2h-2v-2H5V6.5a2 2 0 0 1 2-2zM7 7v5h10V7zm1.2 6.5a1 1 0 1 0 0 2 1 1 0 0 0 0-2zm7.6 0a1 1 0 1 0 0 2 1 1 0 0 0 0-2z"/>'],
  bike: ['#b45309', `<g ${st}><circle cx="6.5" cy="15.5" r="3.3"/><circle cx="17.5" cy="15.5" r="3.3"/><path d="M6.5 15.5 9.5 9h5l3 6.5M9.5 9l3 6.5h-6M14.5 9l-1-2.5h-2"/></g>`],
  walk: ['#b45309', `<circle cx="12.5" cy="5" r="1.9" fill="#fff"/><g ${st}><path d="M12 9.5 10.5 14l3 2.5.5 4M10.5 14 8 20M12 9.5l3.5 3M12 9.5 8.5 12"/></g>`],
  boat: ['#1d4ed8', '<path fill="#fff" d="M11.2 3.5v10H5zM12.8 6v7.5h5.7zM4 15h16l-2.3 4.5H6.3z"/>'],
  plane: ['#1d4ed8', '<path fill="#fff" d="M12 3c.9 0 1.4 1 1.4 2.2v4.1l7.1 4.3v1.9l-7.1-2.2v4l2 1.5v1.5L12 19.4l-3.4.9v-1.5l2-1.5v-4l-7.1 2.2v-1.9l7.1-4.3V5.2C10.6 4 11.1 3 12 3z"/>'],
  phone: ['#4b5563', '<path fill="#fff" fill-rule="evenodd" d="M8 3.5h8a1.5 1.5 0 0 1 1.5 1.5v14a1.5 1.5 0 0 1-1.5 1.5H8A1.5 1.5 0 0 1 6.5 19V5A1.5 1.5 0 0 1 8 3.5zM8.5 6v10h7V6zm3.5 11.3a.9.9 0 1 0 0 1.8.9.9 0 0 0 0-1.8z"/>'],
  camp: ['#3d5a80', '<path fill="#fff" fill-rule="evenodd" d="M12 5 3.5 19h17zm0 6.5 3.5 7.5h-7z"/>'],
  other: ['#4b5563', '<circle cx="12" cy="12" r="4.5" fill="#fff"/>'],
  me: ['#15803d', '<path fill="#fff" d="M12 4 3.5 11.2l1.3 1.5L6 11.7V19h4.6v-4.5h2.8V19H18v-7.3l1.2 1 1.3-1.5z"/>'],
};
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
export const aprsColor = (kind: string) => (KIND[kind] || KIND.other)[0];
export const aprsArt = (kind: string) => `<svg viewBox="0 0 24 24" width="17" height="17" aria-hidden="true">${(KIND[kind] || KIND.other)[1]}</svg>`;
