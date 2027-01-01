import { useEffect, useRef, useState } from 'preact/hooks';

// Balão que a pessoa arrasta com o mouse ou com o dedo e solta em qualquer lugar. O lugar fica
// guardado neste navegador, em proporção da tela: girar o celular não esconde o balão.
const KEY = 'pu2pny-balao';
const EDGE = 8;
const MOVE = 6; // px: menos que isso é um toque

function saved(): { x: number; y: number } | null {
  try {
    const p = JSON.parse(localStorage.getItem(KEY) || '');
    if ([p.x, p.y].every((n) => typeof n === 'number' && n >= 0 && n <= 1)) return p;
  } catch {}
  return null;
}

export function useFloating() {
  const ref = useRef<HTMLDivElement>(null);
  const [at, setAt] = useState(saved);
  const [, redraw] = useState(0);
  const drag = useRef<any>(null);
  const moved = useRef(false);

  useEffect(() => {
    const again = () => redraw((n) => n + 1);
    window.addEventListener('resize', again);
    return () => window.removeEventListener('resize', again);
  }, []);

  const room = () => {
    const r = ref.current?.getBoundingClientRect();
    return { w: Math.max(1, innerWidth - (r?.width || 0) - 2 * EDGE), h: Math.max(1, innerHeight - (r?.height || 0) - 2 * EDGE) };
  };
  // O texto do balão muda de tamanho durante a chamada: confere de novo a cada desenho.
  useEffect(() => {
    const el = ref.current;
    if (!el || !at || drag.current) return;
    const { w, h } = room();
    el.style.left = `${EDGE + at.x * w}px`;
    el.style.top = `${EDGE + at.y * h}px`;
  });

  const stop = useRef<() => void>(() => {});
  useEffect(() => () => stop.current(), []);

  const on = {
    onPointerDown: (e: any) => {
      if (e.button || drag.current) return;
      const r = ref.current!.getBoundingClientRect();
      const d: any = { id: e.pointerId, dx: e.clientX - r.left, dy: e.clientY - r.top, x: e.clientX, y: e.clientY };
      drag.current = d;
      moved.current = false;
      // Na janela inteira: em um movimento rápido o ponteiro sai do balão antes do primeiro aviso.
      const move = (m: PointerEvent) => {
        const el = ref.current;
        if (m.pointerId !== d.id || !el) return;
        if (!moved.current && Math.hypot(m.clientX - d.x, m.clientY - d.y) < MOVE) return;
        moved.current = true;
        const { w, h } = room();
        const part = (v: number, max: number) => Math.min(1, Math.max(0, (v - EDGE) / max));
        d.p = { x: part(m.clientX - d.dx, w), y: part(m.clientY - d.dy, h) };
        el.style.left = `${EDGE + d.p.x * w}px`;
        el.style.top = `${EDGE + d.p.y * h}px`;
        setAt(d.p);
      };
      const end = (m: PointerEvent) => {
        if (m.pointerId !== d.id) return;
        stop.current();
        if (d.p) try { localStorage.setItem(KEY, JSON.stringify(d.p)); } catch {}
        // O clique vem logo depois de soltar; sem clique (soltou fora), o próximo toque vale.
        window.setTimeout(() => { moved.current = false; }, 0);
      };
      stop.current = () => {
        drag.current = null;
        window.removeEventListener('pointermove', move);
        window.removeEventListener('pointerup', end);
        window.removeEventListener('pointercancel', end);
      };
      window.addEventListener('pointermove', move);
      window.addEventListener('pointerup', end);
      window.addEventListener('pointercancel', end);
    },
    // Soltar depois de arrastar não pode abrir nem desligar a chamada.
    onClickCapture: (e: any) => { if (moved.current) { moved.current = false; e.stopPropagation(); e.preventDefault(); } },
  };
  return { ref, on, style: at ? { insetInlineEnd: 'auto', insetBlockEnd: 'auto' } : {} };
}
