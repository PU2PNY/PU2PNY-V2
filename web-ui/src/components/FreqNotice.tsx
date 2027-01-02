import { useEffect, useState } from 'preact/hooks';
import { BAND_PLANS, cleanMHz, recommended, satellite, suggestions } from '../freq';

/** Recomenda frequências de hotspot, em qualquer país. Nunca bloqueia: a escolha é da pessoa. */
export function FreqNotice({ rx, tx, duplex, rxOffset, txOffset, refuses, onPick }: { rx: string; tx: string; duplex: boolean; rxOffset: number; txOffset: number; refuses: boolean; onPick: (rx: string, tx: string) => void }) {
  const [closed, setClosed] = useState(false);
  useEffect(() => { setClosed(false); }, [rx, tx, duplex]); // outra frequência, outro aviso
  if (!cleanMHz(rx) || !cleanMHz(tx)) return null;
  const badRx = satellite(rx, rxOffset);
  const sat = badRx || satellite(tx, txOffset);
  const bad = refuses && sat;
  if (!sat && recommended(rx, tx, duplex)) return <p class="dim freq-ok">Frequência recomendada para hotspot.</p>;
  if (closed) return null;
  return (
    <div class={`banner freq-notice ${bad ? 'warn' : 'info'}`} role="status">
      <button type="button" class="freq-x" aria-label="Fechar" onClick={() => setClosed(true)}>×</button>
      <b>{bad ? 'A placa MMDVM não liga nesta frequência.' : 'Recomendação de frequência'}</b>
      {bad && <p>De 435.000 a 438.000 MHz e de 145.800 a 146.000 MHz são faixas de satélite, e o programa da placa recusa. Com ela, o rádio para em todos os protocolos.</p>}
      {sat && !bad && <p>Esta é uma faixa de satélite (435.000 a 438.000 e 145.800 a 146.000 MHz). Prefira outra, para não atrapalhar os satélites.</p>}
      <p>{duplex ? 'Pares mais indicados, RX / TX em MHz:' : 'Frequências mais indicadas para hotspot, em MHz:'}</p>
      {suggestions(badRx ? rx : tx, duplex).map((r) => (
        <div class="freq-region" key={r.name}>
          <span class="dim">{r.name}</span>
          <div class="btn-row">
            {r.list.map(([a, b]) => <button type="button" class="btn sm mono" key={a} onClick={() => onPick(a, b)}>{duplex ? `${a} / ${b}` : a}</button>)}
          </div>
        </div>
      ))}
      <p class="dim">É só uma recomendação: você pode usar a frequência que quiser. As regras mudam de um país para outro. Ouça antes para ver se está livre e use uma diferente em cada hotspot.</p>
      <a href={BAND_PLANS} target="_blank" rel="noopener noreferrer">Ver os planos de faixa da IARU</a>
    </div>
  );
}
