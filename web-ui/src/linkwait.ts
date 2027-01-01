import { api } from './api';
import { BAD_FREQ, LINK_REASON } from './components/LinkBar';

/** Espera a confirmação de verdade. Só diz "Conectado" quando o servidor respondeu e continuou respondendo. */
export async function confirmLink(op: any, name: string): Promise<void> {
  let link: any = {};
  let good = 0;
  let stopped = 0;
  for (let i = 0; i < 25; i++) {
    await new Promise((r) => setTimeout(r, 1000));
    const st = await api('/api/protocol/status').catch(() => null);
    if (!st) { good = 0; continue; }
    link = st.link || {};
    if (link.bad_freq && ++stopped >= 3) { op.error(BAD_FREQ); return; }
    good = st.connected || link.state === 'running' ? good + 1 : 0;
    if (good >= 2) {
      if (st.connected) op.done(`Conectado em ${name}.`, 1200);
      else op.done(`Rádio ligado em ${name}. Este modo não informa se o servidor aceitou a conexão.`, 3500);
      return;
    }
  }
  const why = LINK_REASON[link.reason];
  op.error(`${name}: ainda não conectou${why ? ` (${why})` : ''}. O hotspot continua tentando sozinho e o estado aparece em Ao Vivo.`);
}
