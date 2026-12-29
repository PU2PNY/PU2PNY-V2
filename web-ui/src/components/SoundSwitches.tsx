import { useEffect, useState } from 'preact/hooks';
import { setSound, SOUND_EVENT, SoundKind, soundOn } from '../sound';

/** Liga e desliga, em separado, o som da chamada por voz e o das mensagens. */
export function SoundSwitches() {
  const [, again] = useState(0);
  useEffect(() => {
    const f = () => again((x) => x + 1);
    window.addEventListener(SOUND_EVENT, f);
    return () => window.removeEventListener(SOUND_EVENT, f);
  }, []);
  const one = (k: SoundKind, label: string) => {
    const on = soundOn(k);
    return <button type="button" role="switch" aria-checked={on} class={on ? 'on' : ''} onClick={() => setSound(k, !on)}><span aria-hidden="true">{on ? '🔔' : '🔕'}</span>{label}<small>{on ? 'ligado' : 'desligado'}</small></button>;
  };
  return <div class="dx-sounds" role="group" aria-label="Sons neste aparelho">{one('call', 'Som da chamada')}{one('msg', 'Som de mensagem')}</div>;
}
