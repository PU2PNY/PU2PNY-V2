import { useEffect, useRef, useState } from 'preact/hooks';
import { api, closeOp, hzToMHz, OpState, postJSON, startOp, subscribeOp } from './api';
import { Lang, tr } from './i18n';
import { LiveView } from './views/LiveView';
import { InternetView } from './views/InternetView';
import { ProtocolsView } from './views/ProtocolsView';
import { DirectView } from './views/DirectView';
import { AprsView } from './views/AprsView';
import { HistoryView } from './views/HistoryView';
import { DisplayView } from './views/DisplayView';
import { SystemView } from './views/SystemView';
import { ExpertView } from './views/ExpertView';
import { ConnectionDialog } from './components/ConnectionDialog';

type RouteId = 'live' | 'internet' | 'protocols' | 'direct' | 'aprs' | 'history' | 'display' | 'system' | 'expert';

const PATH_TO_ROUTE: Record<string, RouteId> = {
  '/': 'live',
  '/index.html': 'live',
  '/live': 'live',
  '/dashboard': 'live',
  '/internet': 'internet',
  '/internet.html': 'internet',
  '/protocols': 'protocols',
  '/hotspot': 'protocols',
  '/hotspot.html': 'protocols',
  '/direct': 'direct',
  '/direct.html': 'direct',
  '/aprs': 'aprs',
  '/aprs.html': 'aprs',
  '/history': 'history',
  '/history.html': 'history',
  '/display': 'display',
  '/display.html': 'display',
  '/system': 'system',
  '/system.html': 'system',
  '/expert': 'expert',
  '/expert.html': 'expert',
};

const ROUTE_TO_PATH: Record<RouteId, string> = {
  live: '/',
  internet: '/internet',
  protocols: '/protocols',
  direct: '/direct',
  aprs: '/aprs',
  history: '/history',
  display: '/display',
  system: '/system',
  expert: '/expert',
};

function resolveRoute(pathname: string): RouteId {
  return PATH_TO_ROUTE[pathname] || 'live';
}

function OperationDialog({ lang }: { lang: Lang }) {
  const [op, setOp] = useState<OpState>({ open: false, title: '', message: '', status: 'running', progress: null });
  const dlgRef = useRef<HTMLDialogElement>(null);

  useEffect(() => subscribeOp(setOp), []);

  useEffect(() => {
    const el = dlgRef.current;
    if (!el) return;
    if (op.open && !el.open) {
      el.showModal();
    } else if (!op.open && el.open) {
      el.close();
    }
  }, [op.open]);

  return (
    <dialog
      ref={dlgRef}
      class="pny-dialog"
      aria-labelledby="pny-op-title"
      onCancel={(e) => {
        if (op.status === 'running') e.preventDefault();
        else closeOp();
      }}
    >
      <h1 id="pny-op-title">{op.title || 'Aplicando...'}</h1>
      <div class="prog-track">
        <div
          class={`prog-bar ${op.status === 'done' ? 'done' : op.status === 'error' ? 'err' : op.progress == null ? 'indet' : ''}`}
          style={op.status === 'running' && op.progress != null ? { inlineSize: `${Math.max(4, Math.min(100, op.progress))}%` } : undefined}
        />
      </div>
      <p>{op.message}</p>
      {op.status !== 'running' && (
        <div class="btn-row" style="justify-content:flex-end">
          <button type="button" class="btn primary sm" autoFocus onClick={closeOp}>{tr(lang, 'close')}</button>
        </div>
      )}
    </dialog>
  );
}

export function App() {
  const [route, setRoute] = useState<RouteId>(() => resolveRoute(location.pathname));
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [theme, setTheme] = useState<'dark' | 'light'>(() => (localStorage.getItem('pu2pny-theme') === 'light' ? 'light' : 'dark'));
  const [lang, setLang] = useState<Lang>(() => {
    const l = localStorage.getItem('pu2pny-language');
    return l === 'en' || l === 'es' ? l : 'pt';
  });
  const [dash, setDash] = useState<any>({});
  const [live, setLive] = useState<{ active: any; history: any[] }>({ active: null, history: [] });
  const [dashFails, setDashFails] = useState(0);
  const [clock, setClock] = useState('--:--:--');
  const [updBanner, setUpdBanner] = useState<{ version: string; notes: string; url: string; sha256: string } | null>(null);
  const [updDismissed, setUpdDismissed] = useState('');
  const initialVersionRef = useRef<string>('');

  function navigate(target: string) {
    const url = new URL(target, location.origin);
    history.pushState({}, '', url.pathname + url.search);
    setRoute(resolveRoute(url.pathname));
    setDrawerOpen(false);
  }

  useEffect(() => {
    const onPop = () => setRoute(resolveRoute(location.pathname));
    window.addEventListener('popstate', onPop);
    return () => window.removeEventListener('popstate', onPop);
  }, []);

  useEffect(() => {
    document.documentElement.setAttribute('data-theme', theme);
    localStorage.setItem('pu2pny-theme', theme);
  }, [theme]);

  useEffect(() => {
    document.documentElement.lang = lang === 'pt' ? 'pt-BR' : lang;
    localStorage.setItem('pu2pny-language', lang);
  }, [lang]);

  const refreshDash = () => {
    api('/api/dashboard').then((d) => {
      if (d?.version) {
        if (!initialVersionRef.current) {
          initialVersionRef.current = d.version;
        } else if (initialVersionRef.current !== d.version) {
          location.replace(`${location.pathname}?v=${encodeURIComponent(d.version)}`);
          return;
        }
      }
      setDash(d);
      setDashFails(0);
    }).catch(() => setDashFails((n) => n + 1));
  };

  const checkUpdatesSilently = () => {
    api('/api/update', { timeoutMs: 12000 })
      .then((d) => {
        const rel = (d.releases || [])[0] || {};
        if (d.available && rel.version && rel.version !== d.current) {
          setUpdBanner({
            version: rel.version,
            notes: rel.notes || '',
            url: rel.bundle_url || '',
            sha256: rel.bundle_sha256 || '',
          });
        } else {
          setUpdBanner(null);
        }
      })
      .catch(() => {});
  };

  useEffect(() => {
    api('/api/language')
      .then((d) => { if (d.language === 'pt' || d.language === 'en' || d.language === 'es') setLang(d.language); })
      .catch(() => {});
    refreshDash();
    api('/api/live').then((d) => setLive({ active: d.active || null, history: Array.isArray(d.history) ? d.history : [] })).catch(() => {});

    // Silently check for updates so a banner appears whenever fixes are published
    const updTimer = window.setTimeout(checkUpdatesSilently, 2500);
    const updIv = window.setInterval(() => { if (!document.hidden) checkUpdatesSilently(); }, 60 * 1000);
    const onShow = () => { if (!document.hidden) { checkUpdatesSilently(); refreshDash(); } };
    document.addEventListener('visibilitychange', onShow);

    // Real-time SSE stream for instant TX/RX updates across all tabs
    let es: EventSource | null = null;
    try {
      es = new EventSource('/api/live/events');
      es.addEventListener('live', (e: any) => {
        try {
          const d = JSON.parse(e.data);
          setLive({ active: d.active || null, history: Array.isArray(d.history) ? d.history : [] });
        } catch {}
      });
      es.addEventListener('meter', (e: any) => {
        try {
          const m = JSON.parse(e.data);
          setLive((l) => (l.active ? { ...l, active: { ...l.active, ...m } } : l));
        } catch {}
      });
    } catch {}

    const dashIv = window.setInterval(() => { if (!document.hidden) refreshDash(); }, 8000);
    const clkIv = window.setInterval(() => {
      setClock(new Date().toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit', hour12: false }));
    }, 1000);
    return () => {
      es?.close();
      clearTimeout(updTimer);
      clearInterval(updIv);
      document.removeEventListener('visibilitychange', onShow);
      clearInterval(dashIv);
      clearInterval(clkIv);
    };
  }, []);

  async function applyBannerUpdate() {
    if (!updBanner) return;
    const op = startOp(`Atualizando para ${updBanner.version}`, 'Baixando pacote e validando SHA-256...');
    try {
      const r1 = await postJSON('/api/update', {
        action: 'download', url: updBanner.url, sha256: updBanner.sha256, version: updBanner.version,
      }, 15000);
      if (r1.ok === false) throw new Error(r1.error || 'Falha ao iniciar download');
      for (let i = 0; i < 180; i++) {
        await new Promise((res) => setTimeout(res, 1000));
        const st = await api('/api/update').catch(() => null);
        if (!st) continue;
        const up = st.updater || {};
        op.step(up.message || 'Baixando atualização...', up.progress_percent != null ? Number(up.progress_percent) : undefined);
        if (up.state === 'downloaded') break;
        if (up.state === 'error' || up.state === 'rolled_back') throw new Error(up.message || 'Falha no download');
      }
      op.step('Criando ponto de retorno e aplicando atualização...', 75);
      const r2 = await postJSON('/api/update', {
        action: 'install-staged', url: updBanner.url, sha256: updBanner.sha256, version: updBanner.version,
      }, 15000);
      if (r2.ok === false) throw new Error(r2.error || 'Falha ao aplicar atualização');
      for (let i = 0; i < 120; i++) {
        await new Promise((res) => setTimeout(res, 1000));
        const st = await api('/api/update').catch(() => null);
        if (!st) continue;
        const up = st.updater || {};
        op.step(up.message || 'Instalando...', up.progress_percent != null ? Number(up.progress_percent) : undefined);
        if (up.state === 'done') {
          op.step('Hotspot reiniciando com a nova versão... Aguardando reconexão automática.', 95);
          setUpdBanner(null);
          await new Promise((res) => setTimeout(res, 6000));
          for (let j = 0; j < 45; j++) {
            const ok = await api('/healthz', { timeoutMs: 2500 }).then((h) => !!h?.ok).catch(() => false);
            if (ok) {
              location.replace(`${location.pathname}?v=${encodeURIComponent(updBanner.version)}`);
              return;
            }
            await new Promise((res) => setTimeout(res, 2000));
          }
          location.replace(`${location.pathname}?v=${Date.now()}`);
          return;
        }
        if (up.state === 'error' || up.state === 'rolled_back') throw new Error(up.message || 'Falha na instalação');
      }
      op.done('Atualização enviada. Aguarde alguns segundos e recarregue.');
    } catch (e: any) {
      op.error(e.message || 'Erro ao atualizar.');
    }
  }

  async function changeLang(next: Lang) {
    setLang(next);
    try { await postJSON('/api/language', { language: next }); } catch {}
  }

  const cfg = dash?.config || {};
  const conn = dash?.connectivity || {};
  const active = live?.active;
  const navMain: RouteId[] = ['live', 'protocols', 'internet', 'direct', 'aprs', 'history', 'display', 'system'];

  return (
    <div class="app-shell">
      {drawerOpen && <div class="drawer-backdrop" onClick={() => setDrawerOpen(false)} />}

      <aside class={`sidebar ${drawerOpen ? 'open' : ''}`}>
        <div class="brand-head">
          <div class="brand-row">
            <img src="/favicon.png" alt="PU2PNY" />
            <div>
              <b>PU2PNY-V2</b>
              <small>{cfg.callsign || ''}</small>
            </div>
          </div>
          <div class="brand-slogan">{tr(lang, 'slogan')}</div>
        </div>
        <nav class="nav-list" aria-label="Principal">
          {navMain.map((id) => (
            <button
              key={id}
              type="button"
              class={`nav-item ${route === id ? 'active' : ''}`}
              onClick={() => navigate(ROUTE_TO_PATH[id])}
            >
              <span class="nav-dot" />
              <span>{tr(lang, id)}</span>
            </button>
          ))}
          <hr class="nav-sep" />
          <button
            type="button"
            class={`nav-item ${route === 'expert' ? 'active' : ''}`}
            onClick={() => navigate('/expert')}
          >
            <span class={`nav-dot`} />
            <span>{tr(lang, 'expert')}</span>
            {updBanner && <span class="nav-badge">{tr(lang, 'updateBadge')}</span>}
          </button>
        </nav>
        <div class="nav-foot">
          <div>{cfg.callsign || ''}</div>
          <div>{(conn.ipv4 || [])[0] || '10.43.0.1'}</div>
        </div>
      </aside>

      <header class="topbar">
        <button type="button" class="btn sm menu-btn" onClick={() => setDrawerOpen(!drawerOpen)} aria-label="Menu">☰</button>
        <div class="telem-strip">
          <span class={`chip mono ${active ? (active.direction === 'RF' ? 'live-rx' : 'live-tx') : 'live-stby'}`}>
            <span class={`led ${active ? (active.direction === 'RF' ? 'g' : 'r') : 'm'}`} />
            {active ? `${active.direction === 'RF' ? 'Meu rádio' : 'Rede'} · ${active.callsign}` : tr(lang, 'standby')}
          </span>
          <span class="chip mono">
            {cfg.callsign || '—'} · {cfg.protocol || '—'} {cfg.rx_hz ? `${hzToMHz(cfg.rx_hz)} MHz` : ''}
          </span>
          <span class="chip mono">
            <span class={`led ${conn.internet ? 'g' : 'r'}`} />
            {conn.wifi_ssid ? `${conn.wifi_ssid} ${conn.wifi_signal ?? ''}%` : conn.ethernet ? 'Cabo' : 'Configuração'}
          </span>
        </div>
        <div class="topbar-tools">
          <span class="chip mono">{clock}</span>
          <select
            aria-label="Idioma"
            value={lang}
            onChange={(e: any) => changeLang(e.currentTarget.value as Lang)}
            style="padding:3px 6px;border-radius:4px;border:1px solid var(--border-strong);background:var(--surface-2);font-size:11.5px;font-weight:700"
          >
            <option value="pt">PT</option>
            <option value="en">EN</option>
            <option value="es">ES</option>
          </select>
          <button type="button" class="btn sm" onClick={() => setTheme(theme === 'dark' ? 'light' : 'dark')}>
            {theme === 'dark' ? `☀ ${tr(lang, 'light')}` : `☾ ${tr(lang, 'dark')}`}
          </button>
        </div>
      </header>

      <main class="main-pane">
        {updBanner && updDismissed !== updBanner.version && (
          <div class="update-banner blink" role="status">
            <div style="display:flex;align-items:center;gap:10px;font-size:13px">
              <span class="nav-badge" style="margin:0">{tr(lang, 'updateBadge')}</span>
              <span>
                <b>{tr(lang, 'updateReady')}:</b> <code class="mono">{updBanner.version}</code>
                {updBanner.notes ? <span class="dim"> — {updBanner.notes.split('\n')[0].slice(0, 90)}</span> : null}
              </span>
            </div>
            <div class="btn-row">
              <button type="button" class="btn primary sm" onClick={applyBannerUpdate}>{tr(lang, 'updateNow')}</button>
              <button type="button" class="btn sm" onClick={() => setUpdDismissed(updBanner.version)}>{tr(lang, 'updateLater')}</button>
            </div>
          </div>
        )}
        <div key={route} class="view-enter">
          {route === 'live' && <LiveView lang={lang} dash={dash} live={live} onNavigate={navigate} onRefreshDash={refreshDash} />}
          {route === 'internet' && <InternetView dash={dash} onRefreshDash={refreshDash} />}
          {route === 'protocols' && <ProtocolsView dash={dash} onRefreshDash={refreshDash} />}
          {route === 'direct' && <DirectView />}
          {route === 'aprs' && <AprsView dash={dash} />}
          {route === 'history' && <HistoryView lang={lang} dash={dash} live={live} />}
          {route === 'display' && <DisplayView dash={dash} onRefreshDash={refreshDash} />}
          {route === 'system' && <SystemView dash={dash} onRefreshDash={refreshDash} />}
          {route === 'expert' && <ExpertView />}
        </div>
      </main>

      <ConnectionDialog dash={dash} fails={dashFails} refresh={refreshDash} />
      <OperationDialog lang={lang} />
    </div>
  );
}
