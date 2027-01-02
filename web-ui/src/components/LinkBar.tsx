// Servidor e destino (módulo, TG ou DG-ID) com o estado real informado pelo rádio.
const STATE: Record<string, [string, string]> = {
  connected: ['Conectado', 'ok'],
  connecting: ['Conectando...', 'warn'],
  running: ['Em operação', ''],
  disconnected: ['Desconectado', 'err'],
};
export const LINK_REASON: Record<string, string> = {
  direct: 'chamada privada em andamento',
  no_internet: 'sem internet',
  radio_off: 'placa MMDVM desligada',
  gateway_off: 'reiniciando a conexão',
  restarting: 'reiniciando o rádio',
  not_configured: 'nenhum modo configurado',
  auth: 'senha ou ID recusado',
  login: 'o servidor recusou este ID',
  refused: 'o refletor recusou este indicativo',
  config: 'o servidor recusou este ID',
  session: 'o servidor encerrou a conexão',
  closed: 'o servidor encerrou a conexão',
  timeout: 'servidor não responde',
  timer: 'servidor não responde',
  lookup: 'endereço não encontrado',
  user: 'desligado pelo rádio',
};
export const BAD_FREQ = 'O rádio parou porque a placa não aceita esta frequência: é faixa de satélite. Troque em Protocolos, por exemplo para 433.125.';
/** O que fazer quando o servidor recusa a entrada. */
export const REFUSED_HELP = 'Se você usa dois hotspots, cada um precisa de um ESSID diferente em Protocolos. Confira também se o ID está cadastrado na rede.';
export const REFLECTOR_HELP = 'Confira o indicativo em Protocolos ou escolha outro refletor. O hotspot tenta de novo a cada 30 minutos, ou quando você salvar.';
export const refused = (link: any) => ['login', 'config'].includes(link?.reason) && link?.state === 'disconnected';
const KIND: Record<string, string> = { module: 'Módulo', tg: 'TG', dgid: 'DG-ID' };

export function LinkBar({ link }: { link: any }) {
  if (!link) return null;
  const off = link.reason === 'radio_off';
  const [label, cls] = off ? [link.bad_freq ? 'Rádio parado' : 'Placa MMDVM desligada', 'warn'] : STATE[link.state] || STATE.disconnected;
  const why = link.bad_freq ? 'a placa não aceita esta frequência: troque em Protocolos' : off ? 'o hotspot continua ligado' : link.state === 'connected' ? '' : LINK_REASON[link.reason] || '';
  // YSF em refletor XLX: DG-ID 10 a 35 escolhe o módulo A a Z
  const n = Number(link.dest);
  const xlxMod = link.dest_kind === 'dgid' && /XLX/i.test(link.server || '') && n >= 10 && n <= 35
    ? ` (módulo ${String.fromCharCode(55 + n)})` : '';
  // Só o módulo informado pelo servidor é "conectado". TG e DG-ID vêm do seu rádio ou do que está salvo.
  const sure = link.dest_source === 'gateway';
  const destLabel = sure ? label : link.dest_source === 'radio' ? 'Último usado no rádio' : 'Salvo em Protocolos';
  return (
    <section class={`link-bar ${cls}`} aria-label="Conexão com o servidor">
      <div class="link-cell">
        <div style="min-inline-size:0">
          <small>{/^(XLX|XRF|REF|DCS)/i.test(link.server || '') ? 'Refletor' : 'Servidor'}</small>
          <strong>{link.server || '—'}</strong>
        </div>
        <div class={`link-state ${cls}`}>{label}{why && <small>{why}</small>}{link.retry_in > 0 && <small>{`nova tentativa em ${Math.ceil(link.retry_in / 60)} min`}</small>}</div>
      </div>
      {link.dest_kind && (
        <div class="link-cell">
          <div style="min-inline-size:0">
            <small>{KIND[link.dest_kind]}</small>
            <strong>{link.dest ? `${link.dest}${xlxMod}` : '—'}</strong>
          </div>
          <div class={`link-state ${link.dest && sure ? cls : ''}`}>
            {off ? '—' : link.dest ? destLabel : <small>aparece quando você transmitir</small>}
          </div>
        </div>
      )}
    </section>
  );
}
