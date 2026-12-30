import { useEffect, useState } from 'preact/hooks';

// Client-side QRZ photo loader matching XLX026's xlx026LoadQrzPhoto() / xlx026HydrateQrzPhotos().
// Resolves via local /api/qrz-photo?callsign=... (which uses XLX026 + QRZ public + HamQTH with 7-day persistent cache).
const photoCache = new Map<string, string>();
const missAt = new Map<string, number>(); // sem foto: tenta de novo depois de 1 min
const MISS_MS = 60_000;
const inFlight = new Map<string, Promise<string>>();

// O navegador só abre 6 conexões com o hotspot. As fotos usam no máximo 3, para o resto do painel não esperar.
let photoSlots = 3;
const photoQueue: (() => void)[] = [];
const takeSlot = () => new Promise<void>((go) => { if (photoSlots > 0) { photoSlots--; go(); } else photoQueue.push(go); });
const freeSlot = () => { const next = photoQueue.shift(); if (next) next(); else photoSlots++; };

export function normalizeCall(raw?: string): string {
  // "PU2PNY-ND", "PU2PNY/DAR" e "CT7/PU2PNY" são o mesmo operador
  const parts = String(raw || '').toUpperCase().split(/[^A-Z0-9]+/).filter(Boolean);
  const isCall = (p: string) => /^[A-Z0-9]{1,3}[0-9][A-Z0-9]{0,4}$/.test(p);
  return parts.reduce((best, p) => (isCall(p) && (p.length > best.length || !isCall(best)) ? p : best), parts[0] || '');
}

export function getCachedQrzPhoto(raw?: string): string | undefined {
  const call = normalizeCall(raw);
  if (!call) return undefined;
  return photoCache.get(call);
}

export function loadQrzPhoto(raw?: string): Promise<string> {
  const call = normalizeCall(raw);
  if (!call || call.length < 3) return Promise.resolve('');
  const cached = photoCache.get(call);
  if (cached) return Promise.resolve(cached);
  if (Date.now() - (missAt.get(call) || 0) < MISS_MS || /^\d+$/.test(call)) return Promise.resolve('');
  const existing = inFlight.get(call);
  if (existing) return existing;

  const p = (async () => {
    await takeSlot();
    const controller = new AbortController();
    const timer = window.setTimeout(() => controller.abort(), 25000);
    try {
      const r = await fetch(`/api/qrz-photo?callsign=${encodeURIComponent(call)}`, {
        cache: 'no-store',
        signal: controller.signal,
      });
      const j = r.ok ? await r.json().catch(() => null) : null;
      const url = j && j.ok && j.photo && j.url ? String(j.url) : '';
      if (!url) {
        missAt.set(call, Date.now());
        return '';
      }
      // Preload image to confirm it decodes cleanly before activating circular photo frame
      const ok = await new Promise<boolean>((resolve) => {
        const img = new Image();
        img.onload = () => resolve(true);
        img.onerror = () => resolve(false);
        img.src = url;
      });
      if (ok) photoCache.set(call, url);
      else missAt.set(call, Date.now());
      return ok ? url : '';
    } catch {
      missAt.set(call, Date.now());
      return '';
    } finally {
      window.clearTimeout(timer);
      freeSlot();
      inFlight.delete(call);
    }
  })();

  inFlight.set(call, p);
  return p;
}

export function useQrzPhoto(callsign?: string): string {
  const call = normalizeCall(callsign);
  const [url, setUrl] = useState<string>(() => (call ? photoCache.get(call) || '' : ''));

  useEffect(() => {
    if (!call || call.length < 3) {
      setUrl('');
      return;
    }
    const cached = photoCache.get(call);
    if (cached !== undefined) {
      setUrl(cached);
      return;
    }
    let cancelled = false;
    setUrl('');
    loadQrzPhoto(call).then((u) => {
      if (!cancelled) setUrl(u);
    });
    return () => {
      cancelled = true;
    };
  }, [call]);

  return url;
}

export function useQrzPhotoMap(callsigns: string[]): Record<string, string> {
  const key = Array.from(new Set(callsigns.map(normalizeCall).filter((c) => c.length >= 3))).slice(0, 24).join(',');
  const [map, setMap] = useState<Record<string, string>>(() => {
    const init: Record<string, string> = {};
    key.split(',').forEach((c) => {
      if (!c) return;
      const v = photoCache.get(c);
      if (v) init[c] = v;
    });
    return init;
  });

  useEffect(() => {
    if (!key) return;
    let cancelled = false;
    const calls = key.split(',').filter(Boolean);
    const next: Record<string, string> = {};
    const missing: string[] = [];
    for (const c of calls) {
      const v = photoCache.get(c);
      if (v !== undefined) {
        if (v) next[c] = v;
      } else {
        missing.push(c);
      }
    }
    if (Object.keys(next).length > 0) {
      setMap((prev) => ({ ...prev, ...next }));
    }
    if (missing.length === 0) return;
    Promise.all(
      missing.map(async (c) => [c, await loadQrzPhoto(c)] as const)
    ).then((pairs) => {
      if (cancelled) return;
      const patch: Record<string, string> = {};
      for (const [c, u] of pairs) {
        if (u) patch[c] = u;
      }
      if (Object.keys(patch).length > 0) {
        setMap((prev) => ({ ...prev, ...patch }));
      }
    });
    return () => {
      cancelled = true;
    };
  }, [key]);

  return map;
}
