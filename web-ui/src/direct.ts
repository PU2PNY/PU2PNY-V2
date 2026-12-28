import { useEffect, useState } from 'preact/hooks';
import { api, postJSON } from './api';

export const MODE: Record<string, string> = { DMR: 'DMR', DSTAR: 'D-Star', YSF: 'C4FM' };

/** Estado da página Direct: atualiza por aviso do hotspot, e de tempos em tempos. */
export function useDirect(every = 8000) {
  const [d, setD] = useState<any>(null);
  const load = () => api('/api/direct').then(setD).catch(() => {});
  useEffect(() => {
    load();
    window.addEventListener('pny-direct', load);
    const iv = window.setInterval(() => { if (!document.hidden) load(); }, every);
    return () => { window.removeEventListener('pny-direct', load); clearInterval(iv); };
  }, [every]);
  return { d, load };
}

export const act = (action: string, body: any = {}) => postJSON('/api/direct/action', { action, ...body }, 20000);
