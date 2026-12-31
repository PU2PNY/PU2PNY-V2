import { useEffect, useState } from 'preact/hooks';
import { setSound, SOUND_EVENT, SoundKind, soundOn } from '../sound';

const LIST: [SoundKind, string, string][] = [
  ['call', 'Chamadas', 'Toque, início e fim da chamada por voz'],
  ['msg', 'Mensagens', 'Quando um contato escreve para você'],
  ['group', 'Grupos', 'Quando alguém escreve em um grupo'],
];

/** Liga e desliga, em separado, o som das chamadas, das mensagens e dos grupos. */
export function SoundSwitches() {
  const [, again] = useState(0);
  useEffect(() => {
    const f = () => again((x) => x + 1);
    window.addEventListener(SOUND_EVENT, f);
    return () => window.removeEventListener(SOUND_EVENT, f);
  }, []);
  return (
    <div class="dx-sounds">
      {LIST.map(([k, name, help]) => (
        <label key={k}><span><b>{name}</b><small>{help}</small></span><input type="checkbox" role="switch" checked={soundOn(k)} onChange={(e: any) => setSound(k, e.currentTarget.checked)} /></label>
      ))}
    </div>
  );
}
