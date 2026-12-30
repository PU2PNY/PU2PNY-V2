import { useEffect, useRef, useState } from 'preact/hooks';
import type { LayerGroup, Map as LMap } from 'leaflet';
import { api } from '../api';
import { t } from '../i18n';

export interface Station { call: string; lat: number; lon: number; sym: string; comment?: string; speed?: number; course?: number; at: number }

const ICON: Record<string, string> = {
  '/>': '🚗', '/-': '🏠', '/_': '🌦️', '/#': '📡', '/&': '🌐', '/r': '📻', '/[': '🚶', '/b': '🚲', '/<': '🏍️', '/k': '🚚', '/u': '🚛', '/j': '🚙', '/v': '🚐', '/R': '🚐',
  '/U': '🚌', '/s': '🚤', '/Y': '⛵', "/'": '🛩️', '/^': '✈️', '/X': '🚁', '/O': '🎈', '/S': '🛰️', '/a': '🚑', '/f': '🚒', '/P': '🚓', '/;': '⛺', '/y': '🏠', '/$': '📱', '/=': '🚆',
};
// Tabela alternativa e letras sobrepostas usam o mesmo código de desenho nos casos comuns
const icon = (s: string) => ICON[s] || ({ '>': '🚗', '-': '🏠', _: '🌦️', '#': '📡', '&': '🌐', k: '🚚', n: '🔺', r: '📻', a: '📻', s: '🚤', '^': '✈️', v: '🚐' } as Record<string, string>)[s?.[1]] || '📍';
const ago = (sec: number) => (sec < 60 ? t('agora') : t(`há ${Math.floor(sec / 60)} min`));

/** Mapa das estações ouvidas na rede APRS em volta do hotspot. Os dados vêm do próprio hotspot. */
export function AprsMap({ me, lat, lon, km, find, onMessage }: { me: string; lat: number; lon: number; km: number; find: string; onMessage: (call: string) => void }) {
  const box = useRef<HTMLDivElement>(null);
  const kit = useRef<{ L: any; map: LMap; layer: LayerGroup; marks: Map<string, any> } | null>(null);
  const [data, setData] = useState<{ listening: boolean; stations: Station[]; now: number }>({ listening: false, stations: [], now: 0 });
  const [ready, setReady] = useState(false);
  const [failed, setFailed] = useState(false);
  const say = useRef(onMessage);
  say.current = onMessage;

  useEffect(() => {
    let live = true;
    Promise.all([import('leaflet'), import('leaflet/dist/leaflet.css')]).then(([mod]) => {
      if (!live || !box.current) return;
      const L: any = (mod as any).default || mod;
      const map: LMap = L.map(box.current, { zoomControl: true }).setView([lat, lon], 10);
      L.tileLayer('https://tile.openstreetmap.org/{z}/{x}/{y}.png', {
        maxZoom: 18, attribution: '© <a href="https://www.openstreetmap.org/copyright" target="_blank" rel="noopener">OpenStreetMap</a>',
        // o painel não envia a origem por padrão, e o OpenStreetMap recusa quem não se identifica
        referrerPolicy: 'strict-origin-when-cross-origin',
      }).addTo(map);
      kit.current = { L, map, layer: L.layerGroup().addTo(map), marks: new Map() };
      setReady(true);
    }).catch(() => live && setFailed(true));
    return () => { live = false; kit.current?.map.remove(); kit.current = null; };
  }, []);

  useEffect(() => {
    let live = true;
    const load = () => { if (!document.hidden) api('/api/aprs/stations').then((d: any) => live && setData({ listening: Boolean(d.listening), stations: d.stations || [], now: d.now || 0 })).catch(() => {}); };
    load();
    const iv = window.setInterval(load, 4000);
    return () => { live = false; clearInterval(iv); };
  }, []);

  useEffect(() => { if (ready) kit.current?.map.setView([lat, lon], km <= 25 ? 11 : km <= 75 ? 9 : km <= 150 ? 8 : 7); }, [ready, lat, lon, km]);

  useEffect(() => {
    const k = kit.current;
    if (!k) return;
    const seen = new Set<string>();
    const put = (call: string, la: number, lo: number, face: string, cls: string, body: () => HTMLElement) => {
      seen.add(call);
      let m = k.marks.get(call);
      if (!m) {
        m = k.L.marker([la, lo], { title: call }).addTo(k.layer);
        m.bindPopup(() => m.body());
        k.marks.set(call, m);
      }
      m.body = body;
      const html = document.createElement('div');
      html.className = `ap-mark ${cls}`;
      const i = document.createElement('i'); i.textContent = face;
      const b = document.createElement('b'); b.textContent = call;
      html.append(i, b);
      const key = html.outerHTML;
      if (m.key !== key) { m.key = key; m.setIcon(k.L.divIcon({ html, className: 'ap-wrap', iconSize: [30, 30], iconAnchor: [15, 15] })); }
      const at = m.getLatLng();
      if (at.lat !== la || at.lng !== lo) m.setLatLng([la, lo]);
      if (m.isPopupOpen()) m.getPopup().update();
    };
    // Textos que chegam pelo rádio entram como texto puro, nunca como código da página.
    const card = (s: Station) => () => {
      const el = document.createElement('div');
      el.className = 'ap-card';
      const line = (tag: string, text: string) => { if (!text) return; const x = document.createElement(tag); x.textContent = text; el.append(x); };
      line('b', s.call);
      line('p', s.comment || '');
      line('small', [ago(data.now - s.at), s.speed ? `${s.speed} km/h` : ''].filter(Boolean).join(' · '));
      if (/^[A-Z0-9]{3,6}(-\d{1,2})?$/.test(s.call)) {
        const b = document.createElement('button');
        b.type = 'button'; b.className = 'btn sm'; b.textContent = t('Enviar mensagem'); b.onclick = () => say.current(s.call);
        el.append(b);
      }
      return el;
    };
    for (const s of data.stations) if (s.call !== me) put(s.call, s.lat, s.lon, icon(s.sym), data.now - s.at > 3600 ? 'old' : '', card(s));
    put(me, lat, lon, '🏠', 'me', () => { const el = document.createElement('div'); el.className = 'ap-card'; const b = document.createElement('b'); b.textContent = me; const s = document.createElement('small'); s.textContent = t('Seu hotspot'); el.append(b, s); return el; });
    for (const [c, m] of k.marks) if (!seen.has(c)) { k.layer.removeLayer(m); k.marks.delete(c); }
  }, [ready, data, me, lat, lon]);

  const wanted = find.trim().toUpperCase();
  const hit = wanted ? data.stations.find((s) => s.call === wanted) || data.stations.find((s) => s.call.startsWith(wanted)) : undefined;
  useEffect(() => { if (hit && kit.current) { kit.current.map.setView([hit.lat, hit.lon], 13); kit.current.marks.get(hit.call)?.openPopup(); } }, [hit?.call]);

  return (
    <>
      <div ref={box} class="map-frame" role="region" aria-label="Mapa das estações APRS" />
      <p class="dim ap-note" role="status">
        {failed ? 'O mapa não abriu. Confira a internet deste aparelho.'
          : !data.listening ? 'Conectando à rede APRS para receber as estações...'
            : data.stations.length === 0 ? 'Ouvindo. Cada estação aparece quando transmite a posição, e isso pode levar alguns minutos.'
              : `${data.stations.length} estações ouvidas em até ${km} km nas últimas 3 horas`}
        {wanted && !hit && data.stations.length > 0 && <> · <span>Esta estação não foi ouvida por aqui.</span></>}
      </p>
    </>
  );
}
