import { satellite, suggestions } from '../freq';

/** Avisa antes de salvar que a placa não liga nesta frequência. Só orienta: a escolha é da pessoa. */
export function FreqNotice({ rx, tx, duplex, rxOffset, txOffset, onPick }: { rx: string; tx: string; duplex: boolean; rxOffset: number; txOffset: number; onPick: (rx: string, tx: string) => void }) {
  const badRx = satellite(rx, rxOffset);
  if (!badRx && !satellite(tx, txOffset)) return null;
  return (
    <div class="banner warn freq-notice" role="status">
      <b>A placa MMDVM não liga nesta frequência.</b>
      <p>De 435.000 a 438.000 MHz e de 145.800 a 146.000 MHz são faixas de satélite, e o programa da placa recusa. Com ela, o rádio para em todos os protocolos.</p>
      <p>{duplex ? 'Sugestões de RX / TX, em MHz:' : 'Sugestões, em MHz:'}</p>
      <div class="btn-row">
        {suggestions(badRx ? rx : tx, duplex).map(([r, t]) => (
          <button type="button" class="btn sm mono" key={r} onClick={() => onPick(r, t)}>{duplex ? `${r} / ${t}` : r}</button>
        ))}
      </div>
      <p class="dim">Você também pode digitar outra. Veja antes se ela está livre na sua região, use a mesma no seu rádio e uma diferente em cada hotspot.</p>
    </div>
  );
}
