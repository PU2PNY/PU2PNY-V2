import { useEffect, useLayoutEffect, useRef, useState } from 'preact/hooks';

/** Envolve um botão e mostra a dica ao passar o mouse; no celular, ao tocar no "i". */
export function HowTo({ label, tip, children }: { label: string; tip: any; children: any }) {
  const [open, setOpen] = useState(false);
  const [shift, setShift] = useState(0);
  const box = useRef<HTMLSpanElement>(null);
  const pop = useRef<HTMLDivElement>(null);
  const timer = useRef(0);
  const pinned = useRef(false);

  const later = (v: boolean, ms: number) => { clearTimeout(timer.current); timer.current = window.setTimeout(() => setOpen(v), ms); };
  const close = () => { pinned.current = false; clearTimeout(timer.current); setOpen(false); };
  useEffect(() => () => clearTimeout(timer.current), []);

  // não deixa o balão sair da tela
  useLayoutEffect(() => {
    if (!open || !pop.current) { setShift(0); return; }
    const r = pop.current.getBoundingClientRect();
    const w = document.documentElement.clientWidth;
    setShift(Math.max(10 - r.left, Math.min(0, w - 10 - r.right)));
  }, [open]);

  useEffect(() => {
    if (!open) return;
    const out = (e: Event) => { if (!box.current?.contains(e.target as Node)) close(); };
    const esc = (e: KeyboardEvent) => { if (e.key === 'Escape') close(); };
    document.addEventListener('pointerdown', out);
    document.addEventListener('keydown', esc);
    return () => { document.removeEventListener('pointerdown', out); document.removeEventListener('keydown', esc); };
  }, [open]);

  return (
    <span class="howto" ref={box}
      onPointerEnter={(e: any) => { if (e.pointerType === 'mouse') later(true, 350); }}
      onPointerLeave={(e: any) => { if (e.pointerType === 'mouse' && !pinned.current) later(false, 250); }}>
      {children}
      <button type="button" class="info-btn" aria-label={`Como usar: ${label}`} aria-expanded={open}
        onClick={() => { if (pinned.current) close(); else { pinned.current = true; clearTimeout(timer.current); setOpen(true); } }}>i</button>
      {open && <div class="howto-pop" ref={pop} role="note" style={{ transform: `translateX(${shift}px)` }}>{tip}</div>}
    </span>
  );
}
