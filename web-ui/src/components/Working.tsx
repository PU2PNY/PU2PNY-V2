import { useEffect, useState } from 'preact/hooks';

/** Símbolo girando das janelas de espera. O texto ao lado diz o que está sendo feito. */
export function Working({ icon = 'update' }: { icon?: 'update' | 'download' | 'radio' }) {
  return (
    <span class="working" aria-hidden="true">
      <svg viewBox="0 0 24 24" width="24" height="24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
        {icon === 'download' ? <><path d="M12 4v11" /><path d="m7 11 5 5 5-5" /><path d="M5 20h14" /></>
          : icon === 'radio' ? <><path d="M12 13v8" /><circle cx="12" cy="10" r="2" /><path d="M7.8 14.2a6 6 0 0 1 0-8.4" /><path d="M16.2 5.8a6 6 0 0 1 0 8.4" /></>
            : <><path d="M20 11a8 8 0 0 0-14-4L4 9" /><path d="M4 4v5h5" /><path d="M4 13a8 8 0 0 0 14 4l2-2" /><path d="M20 20v-5h-5" /></>}
      </svg>
    </span>
  );
}

/** Fica verdadeiro quando a espera passa do limite: só então a janela oferece Fechar, para ninguém ficar preso. */
export function useSlow(active: boolean, ms: number) {
  const [slow, setSlow] = useState(false);
  useEffect(() => {
    setSlow(false);
    if (!active) return;
    const t = window.setTimeout(() => setSlow(true), ms);
    return () => clearTimeout(t);
  }, [active, ms]);
  return slow;
}
