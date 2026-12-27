import { normalizeCall } from '../qrzPhoto';

// Atalhos do operador. Cada ícone só aparece quando há o dado que a página precisa:
// indicativo válido para QRZ e aprs.fi, ID digital para RadioID.
export function OperatorLinks({ callsign, id }: { callsign?: string; id?: string | number }) {
  const call = normalizeCall(callsign);
  const okCall = /^[A-Z0-9]{1,3}[0-9][A-Z0-9]{0,4}$/.test(call) && /[A-Z]/.test(call);
  const dmr = String(id || (/^\d{7}$/.test(call) ? call : '')).trim();
  const links = [
    okCall && {
      name: 'QRZ.com', href: `https://www.qrz.com/db/${call}`,
      icon: <><circle cx="10.5" cy="10.5" r="6.5" /><path d="M15.5 15.5 21 21" /></>,
    },
    /^\d{7}$/.test(dmr) && {
      name: 'RadioID.net', href: `https://radioid.net/database/view?id=${dmr}`,
      icon: <><rect x="3" y="5" width="18" height="14" rx="2" /><circle cx="8.5" cy="11" r="2" /><path d="M5.5 16c.6-1.6 5.4-1.6 6 0M14.5 10h4M14.5 14h4" /></>,
    },
    okCall && {
      name: 'aprs.fi', href: `https://aprs.fi/#!call=a%2F${call}`,
      icon: <><path d="M12 21s-6.5-6-6.5-11a6.5 6.5 0 0 1 13 0c0 5-6.5 11-6.5 11z" /><circle cx="12" cy="10" r="2.2" /></>,
    },
  ].filter(Boolean) as { name: string; href: string; icon: any }[];
  if (!links.length) return <span class="dim">—</span>;
  return (
    <span class="op-links">
      {links.map((l) => (
        <a key={l.name} href={l.href} target="_blank" rel="noopener noreferrer" title={`Ver ${call || dmr} no ${l.name}`} aria-label={`Ver ${call || dmr} no ${l.name}`}>
          <svg viewBox="0 0 24 24" width="17" height="17" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">{l.icon}</svg>
        </a>
      ))}
    </span>
  );
}
