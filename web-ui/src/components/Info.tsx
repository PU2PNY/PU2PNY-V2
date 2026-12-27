import { useEffect, useRef, useState } from 'preact/hooks';

/** Botão "i" que abre um balão com a explicação. */
export function Info({ label, children }: { label: string; children: any }) {
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLSpanElement>(null);
  useEffect(() => {
    if (!open) return;
    const out = (e: Event) => { if (!ref.current?.contains(e.target as Node)) setOpen(false); };
    const esc = (e: KeyboardEvent) => { if (e.key === 'Escape') setOpen(false); };
    document.addEventListener('pointerdown', out);
    document.addEventListener('keydown', esc);
    return () => { document.removeEventListener('pointerdown', out); document.removeEventListener('keydown', esc); };
  }, [open]);
  return (
    <span class="info" ref={ref}>
      <button type="button" class="info-btn" aria-label={`O que é: ${label}`} aria-expanded={open} onClick={() => setOpen(!open)}>i</button>
      {open && <span class="info-pop" role="note">{children}</span>}
    </span>
  );
}
