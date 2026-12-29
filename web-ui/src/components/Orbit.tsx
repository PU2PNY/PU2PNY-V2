/** Avatar com os anéis da marca PU2PNY. Os anéis pulsam enquanto toca ou fala. */
export function Orbit({ call: who, photo, size = 44, tone = '', group = false }: { call: string; photo?: string; size?: number; tone?: '' | 'on' | 'busy' | 'ring' | 'talk'; group?: boolean }) {
  const call = who || '';
  const text = group ? call.trim().slice(0, 2).toUpperCase() : call.replace(/-\d+$/, '').slice(-3);
  return (
    <span class={`orbit ${tone}`} style={{ inlineSize: `${size}px`, blockSize: `${size}px`, fontSize: `${Math.round(size * 0.27)}px` }} aria-hidden="true">
      <i /><i />
      <span class="orbit-core">{photo ? <img src={photo} alt="" /> : text}</span>
    </span>
  );
}
