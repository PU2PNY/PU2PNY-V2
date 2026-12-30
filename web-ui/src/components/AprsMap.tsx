import { useEffect, useRef, useState } from 'preact/hooks';
import type { LayerGroup, Map as LMap } from 'leaflet';
import { api } from '../api';
import { t } from '../i18n';
import { aprsKind, aprsPaint } from './aprsIcons';

export interface Station { call: string; lat: number; lon: number; sym: string; comment?: string; speed?: number; course?: number; at: number; via?: string[]; trail?: [number, number][]; hops?: [string, number, number][] }

const ago = (sec: number) => (sec < 60 ? t('agora') : t(`há ${Math.floor(sec / 60)} min`));

/** Tamanho do símbolo: pequeno de longe, maior de perto. */
const sizeAt = (z: number) => (z <= 7 ? 20 : z <= 9 ? 24 : z <= 11 ? 28 : z <= 13 ? 34 : 40);

/** Esconde o nome que ficaria por cima de outro. Aproximando o mapa ou tocando na estação, ele aparece. */
function tidy(k: { map: LMap; marks: Map<string, any> }, me: string) {
  const size = sizeAt(k.map.getZoom());
  k.map.getContainer().style.setProperty('--ap', `${size}px`);
  const cells = new Map<string, number[][]>(); // só compara com os vizinhos: aguenta centenas de estações
  const near = (b: number[]) => {
    const keys: string[] = [];
    for (let x = Math.floor(b[0] / 128); x <= Math.floor(b[2] / 128); x++) for (let y = Math.floor(b[1] / 128); y <= Math.floor(b[3] / 128); y++) keys.push(`${x},${y}`);
    return keys;
  };
  const put = (b: number[]) => near(b).forEach((c) => { const l = cells.get(c); if (l) l.push(b); else cells.set(c, [b]); });
  const free = (b: number[], own: number[]) => near(b).every((c) => (cells.get(c) || []).every((u) => u === own || b[2] <= u[0] || b[0] >= u[2] || b[3] <= u[1] || b[1] >= u[3]));
  const all = [...k.marks].sort(([a], [b]) => Number(b === me) - Number(a === me) || (a < b ? -1 : 1));
  const icons = all.map(([, m]) => {
    const p = k.map.project(m.getLatLng());
    const b = [p.x - size * 0.36, p.y - size * 0.72, p.x + size * 0.36, p.y + size * 0.16];
    put(b);
    return b;
  });
  all.forEach(([call, m], n) => {
    const x = icons[n][2] + 3;
    const y = (icons[n][1] + icons[n][3]) / 2;
    const box = [x, y - 8, x + call.length * 6.4 + 6, y + 8];
    const show = call === me || free(box, icons[n]);
    if (show) put(box);
    m.getElement()?.querySelector('.ap-mark')?.classList.toggle('quiet', !show);
  });
}

const km2 = (a: [number, number], b: [number, number]) => {
  const rad = Math.PI / 180;
  const h = Math.sin(((b[0] - a[0]) * rad) / 2) ** 2 + Math.cos(a[0] * rad) * Math.cos(b[0] * rad) * Math.sin(((b[1] - a[1]) * rad) / 2) ** 2;
  return 12742 * Math.asin(Math.sqrt(h));
};
const LINKS_KEY = 'pu2pny-aprs-links';
const FRESH = 15; // segundos em que a estação ouvida agora fica acesa

/** Mapa das estações ouvidas na rede APRS em volta do hotspot. Os dados vêm do próprio hotspot. */
export function AprsMap({ me, lat, lon, km, find, onMessage }: { me: string; lat: number; lon: number; km: number; find: string; onMessage: (call: string) => void }) {
  const box = useRef<HTMLDivElement>(null);
  const kit = useRef<{ L: any; map: LMap; layer: LayerGroup; marks: Map<string, any>; lines: LayerGroup } | null>(null);
  const [data, setData] = useState<{ listening: boolean; stations: Station[]; now: number; total: number }>({ listening: false, stations: [], now: 0, total: 0 });
  const [links, setLinks] = useState(() => { try { return localStorage.getItem(LINKS_KEY) !== 'off'; } catch { return true; } });
  const [picked, setPicked] = useState('');
  const [ready, setReady] = useState(false);
  const [failed, setFailed] = useState(false);
  const say = useRef(onMessage);
  say.current = onMessage;
  const mine = useRef(me);
  mine.current = me;

  useEffect(() => {
    let live = true;
    Promise.all([import('leaflet'), import('leaflet/dist/leaflet.css')]).then(([mod]) => {
      if (!live || !box.current) return;
      const L: any = (mod as any).default || mod;
      const map: LMap = L.map(box.current, { zoomControl: true, minZoom: 3, maxBounds: [[-85, -180], [85, 180]], preferCanvas: false }).setView([lat, lon], 10);
      L.tileLayer('https://tile.openstreetmap.org/{z}/{x}/{y}.png', {
        maxZoom: 18, attribution: '© <a href="https://www.openstreetmap.org/copyright" target="_blank" rel="noopener">OpenStreetMap</a>',
        // o painel não envia a origem por padrão, e o OpenStreetMap recusa quem não se identifica
        referrerPolicy: 'strict-origin-when-cross-origin',
      }).addTo(map);
      kit.current = { L, map, lines: L.layerGroup().addTo(map), layer: L.layerGroup().addTo(map), marks: new Map() };
      map.on('moveend', () => window.dispatchEvent(new Event('pny-aprs-view')));
      map.on('popupclose', () => setPicked(''));
      map.on('zoomend', () => kit.current && tidy(kit.current, mine.current));
      setReady(true);
    }).catch(() => live && setFailed(true));
    return () => { live = false; kit.current?.map.remove(); kit.current = null; };
  }, []);

  useEffect(() => {
    let live = true;
    let asked = 0;
    const load = () => {
      if (document.hidden) return;
      const b = kit.current?.map.getBounds();
      const q = b ? `?n=${b.getNorth().toFixed(3)}&s=${b.getSouth().toFixed(3)}&w=${b.getWest().toFixed(3)}&e=${b.getEast().toFixed(3)}` : '';
      const mine = ++asked;
      api(`/api/aprs/stations${q}`).then((d: any) => live && mine === asked && setData({ listening: Boolean(d.listening), stations: d.stations || [], now: d.now || 0, total: d.total || 0 })).catch(() => {});
    };
    let soon = 0;
    const moved = () => { clearTimeout(soon); soon = window.setTimeout(load, 350); };
    window.addEventListener('pny-aprs-view', moved);
    load();
    const iv = window.setInterval(load, 4000);
    return () => { live = false; clearInterval(iv); clearTimeout(soon); window.removeEventListener('pny-aprs-view', moved); };
  }, []);

  useEffect(() => { if (ready) kit.current?.map.setView([lat, lon], km <= 25 ? 11 : km <= 75 ? 9 : km <= 150 ? 8 : 7); }, [ready, lat, lon, km]);

  useEffect(() => {
    const k = kit.current;
    if (!k) return;
    const seen = new Set<string>();
    const put = (call: string, la: number, lo: number, kind: string, cls: string, body: () => HTMLElement) => {
      seen.add(call);
      let m = k.marks.get(call);
      if (!m) {
        m = k.L.marker([la, lo], { title: call }).addTo(k.layer);
        m.bindPopup(() => m.body());
        m.on('popupopen', () => setPicked(call));
        k.marks.set(call, m);
      }
      m.body = body;
      const html = document.createElement('div');
      html.className = `ap-mark ${cls}`;
      const i = document.createElement('i'); aprsPaint(i, kind);
      const b = document.createElement('b'); b.textContent = call;
      html.append(i, b);
      const key = `${cls}|${kind}|${call}`;
      if (m.key !== key) { m.key = key; m.setIcon(k.L.divIcon({ html, className: 'ap-wrap', iconSize: [0, 0], iconAnchor: [0, 0], popupAnchor: [0, -20] })); }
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
      const heard = s.via?.[s.via.length - 1];
      if (heard) {
        const at = s.hops?.find((h) => h[0] === heard);
        line('small', at ? t(`Ouvida por ${heard}, a ${Math.round(km2([s.lat, s.lon], [at[1], at[2]]))} km`) : t(`Ouvida por ${heard}`));
        if (s.via!.length > 1) line('small', t(`Passou por ${s.via!.slice(0, -1).join(', ')}`));
      }
      line('small', [ago(data.now - s.at), s.speed ? `${s.speed} km/h` : ''].filter(Boolean).join(' · '));
      if (/^[A-Z0-9]{3,6}(-\d{1,2})?$/.test(s.call)) {
        const b = document.createElement('button');
        b.type = 'button'; b.className = 'btn sm'; b.textContent = t('Enviar mensagem'); b.onclick = () => say.current(s.call);
        el.append(b);
      }
      return el;
    };
    for (const s of data.stations) if (s.call !== me) put(s.call, s.lat, s.lon, aprsKind(s.sym), data.now - s.at > 3600 ? 'old' : data.now - s.at < FRESH ? 'now' : '', card(s));
    put(me, lat, lon, 'me', 'me', () => { const el = document.createElement('div'); el.className = 'ap-card'; const b = document.createElement('b'); b.textContent = me; const s = document.createElement('small'); s.textContent = t('Seu hotspot'); el.append(b, s); return el; });
    for (const [c, m] of k.marks) if (!seen.has(c)) { k.layer.removeLayer(m); k.marks.delete(c); }
    tidy(k, me);

    // Trajetos e ligações: de quem transmitiu até quem ouviu e pôs na internet.
    k.lines.clearLayers();
    for (const s of data.stations) {
      const sel = s.call === picked;
      if (!links && !sel) continue;
      const age = data.now - s.at;
      if (s.trail && s.trail.length > 1) {
        k.L.polyline(s.trail, { color: '#1d4ed8', weight: sel ? 4 : 2.5, opacity: sel ? 0.95 : 0.65, interactive: false }).addTo(k.lines);
      }
      if (!s.hops?.length || (!sel && age > 600)) continue;
      const way = [[s.lat, s.lon], ...s.hops.map((h) => [h[1], h[2]])];
      const hot = sel || age < FRESH;
      k.L.polyline(way, { color: hot ? '#d9301f' : '#7c3aed', weight: hot ? 3 : 1.5, opacity: hot ? 0.95 : 0.4, className: hot ? 'ap-link hot' : 'ap-link', interactive: false }).addTo(k.lines);
    }
  }, [ready, data, me, lat, lon, links, picked]);

  const wanted = find.trim().toUpperCase();
  const hit = wanted ? data.stations.find((s) => s.call === wanted) || data.stations.find((s) => s.call.startsWith(wanted)) : undefined;
  useEffect(() => { if (hit && kit.current) { kit.current.map.setView([hit.lat, hit.lon], 13); kit.current.marks.get(hit.call)?.openPopup(); } }, [hit?.call]);

  return (
    <>
      <div ref={box} class="map-frame" role="region" aria-label="Mapa das estações APRS" />
      <div class="ap-key">
        <label><input type="checkbox" checked={links} onChange={(e: any) => { const v = e.currentTarget.checked; setLinks(v); try { localStorage.setItem(LINKS_KEY, v ? 'on' : 'off'); } catch {} }} /> Mostrar ligações e trajetos</label>
        {links && <><span><i class="hot" />Ouvida agora</span><span><i class="link" />Ligação entre estações</span><span><i class="way" />Trajeto</span></>}
      </div>
      <p class="dim ap-note" role="status">
        {failed ? 'O mapa não abriu. Confira a internet deste aparelho.'
          : !data.listening ? 'Conectando à rede APRS para receber as estações...'
            : data.stations.length === 0 ? 'Ouvindo esta área. Cada estação aparece quando transmite a posição, e isso pode levar alguns minutos.'
              : data.total > data.stations.length ? `Mostrando as ${data.stations.length} mais recentes de ${data.total}. Aproxime o mapa para ver todas.`
                : `${data.total} estações nesta área, nas últimas 3 horas. Mova o mapa para ouvir outro lugar.`}
        {wanted && !hit && data.stations.length > 0 && <> · <span>Esta estação não foi ouvida por aqui.</span></>}
      </p>
    </>
  );
}
