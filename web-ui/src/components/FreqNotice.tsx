import { useEffect, useState } from 'preact/hooks';
import { cleanMHz, officialChannel, satellite, suggestions } from '../freq';

const RULE = 'https://informacoes.anatel.gov.br/legislacao/atos-de-requisitos-tecnicos-de-gestao-do-espectro/2024/1919-ato-926';

/** Orienta sobre a frequência: a que a placa recusa e a que não é canal de hotspot na Anatel. A escolha é da pessoa. */
export function FreqNotice({ rx, tx, duplex, rxOffset, txOffset, refuses, brazil, onPick }: { rx: string; tx: string; duplex: boolean; rxOffset: number; txOffset: number; refuses: boolean; brazil: boolean; onPick: (rx: string, tx: string) => void }) {
  const [closed, setClosed] = useState(false);
  useEffect(() => { setClosed(false); }, [rx, tx, duplex]); // outra frequência, outro aviso
  if (!cleanMHz(rx) || !cleanMHz(tx)) return null;
  const badRx = satellite(rx, rxOffset);
  const bad = refuses && (badRx || satellite(tx, txOffset));
  const official = officialChannel(rx, tx, duplex);
  if (!bad && !brazil) return null;
  if (!bad && official) return <p class="dim freq-ok">{duplex ? 'Canal de repetidora na tabela da Anatel (Ato 926/2024).' : 'Canal de hotspot na tabela da Anatel (Ato 926/2024).'}</p>;
  if (closed) return null;
  return (
    <div class={`banner freq-notice ${bad ? 'warn' : 'info'}`} role="status">
      <button type="button" class="freq-x" aria-label="Fechar" onClick={() => setClosed(true)}>×</button>
      <b>{bad ? 'A placa MMDVM não liga nesta frequência.' : duplex ? 'Este par não é canal de repetidora na tabela da Anatel.' : 'Esta frequência não é canal de hotspot na tabela da Anatel.'}</b>
      {bad && <p>De 435.000 a 438.000 MHz e de 145.800 a 146.000 MHz são faixas de satélite, e o programa da placa recusa. Com ela, o rádio para em todos os protocolos.</p>}
      {!bad && <p>Fora dos canais indicados, pode haver interferência de outras estações, e a interferência aumenta os erros de recepção (BER).</p>}
      <p>{duplex ? 'Canais de repetidora, RX / TX em MHz:' : 'Canais de hotspot no Brasil, em MHz:'}</p>
      <div class="btn-row">
        {suggestions(badRx ? rx : tx, duplex).map(([r, t]) => (
          <button type="button" class="btn sm mono" key={r} onClick={() => onPick(r, t)}>{duplex ? `${r} / ${t}` : r}</button>
        ))}
      </div>
      <p class="dim">Você pode usar outra. Ouça antes para ver se está livre, use a mesma no seu rádio e uma diferente em cada hotspot. Se o BER continuar alto, faça a Sintonia automática.</p>
      <a href={RULE} target="_blank" rel="noopener noreferrer">Ver a regra da Anatel</a>
    </div>
  );
}
