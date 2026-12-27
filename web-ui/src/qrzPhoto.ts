import { useEffect, useState } from 'preact/hooks';

// Client-side QRZ photo loader matching XLX026's xlx026LoadQrzPhoto() / xlx026HydrateQrzPhotos().
// Resolves via local /api/qrz-photo?callsign=... (which uses XLX026 + QRZ public + HamQTH with 7-day persistent cache).
const photoCache = new Map<string, string>();
const inFlight = new Map<string, Promise<string>>();

export function normalizeCall(raw?: string): string {
  return String(raw || '')
    .toUpperCase()
    .split('/')[0]
    .replace(/[^A-Z0-9]/g, '');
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
  if (cached !== undefined) return Promise.resolve(cached);
  const existing = inFlight.get(call);
  if (existing) return existing;

  const p = (async () => {
    const controller = new AbortController();
    const timer = window.setTimeout(() => controller.abort(), 5000);
    try {
      const r = await fetch(`/api/qrz-photo?callsign=${encodeURIComponent(call)}`, {
        cache: 'no-store',
        signal: controller.signal,
      });
      const j = r.ok ? await r.json().catch(() => null) : null;
      const url = j && j.ok && j.photo && j.url ? String(j.url) : '';
      if (!url) {
        photoCache.set(call, '');
        return '';
      }
      // Preload image to confirm it decodes cleanly before activating circular photo frame
      const ok = await new Promise<boolean>((resolve) => {
        const img = new Image();
        img.onload = () => resolve(true);
        img.onerror = () => resolve(false);
        img.src = url;
      });
      const finalUrl = ok ? url : '';
      photoCache.set(call, finalUrl);
      return finalUrl;
    } catch {
      return '';
    } finally {
      window.clearTimeout(timer);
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
