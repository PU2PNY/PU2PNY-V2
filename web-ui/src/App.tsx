import { useEffect, useRef, useState } from 'preact/hooks';
import { TuneDialog } from './components/TuneDialog';
import { api, clearLostContact, closeOp, hzToMHz, OpState, postJSON, subscribeOp } from './api';
import { Lang, setUiLang, tr } from './i18n';
import { LiveView } from './views/LiveView';
import { InternetView } from './views/InternetView';
import { ProtocolsView } from './views/ProtocolsView';
import { DirectView } from './views/DirectView';
import { DirectHub } from './components/DirectHub';
import { AprsView } from './views/AprsView';
import { HistoryView } from './views/HistoryView';
import { DisplayView } from './views/DisplayView';
import { SystemView } from './views/SystemView';
import { ExpertView } from './views/ExpertView';
import { HOSTS_EVENT, HostsDialog } from './components/HostsDialog';
import { RadioDialog } from './components/RadioDialog';
import { ConnectionDialog } from './components/ConnectionDialog';
import { PasswordGate } from './components/PanelPassword';
import { UpdateBanner, UpdateDialog, useUpdate } from './components/Update';
import { goByName, rememberDevice } from './moved';
import { watchHotspot } from './watch';
import { checkUpdate, onRestart, rememberRun, updateBusy } from './update';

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
  const [menuHidden, setMenuHidden] = useState(() => localStorage.getItem('pu2pny-menu') === 'hidden');
  const [theme, setTheme] = useState<'dark' | 'light'>(() => (localStorage.getItem('pu2pny-theme') === 'light' ? 'light' : 'dark'));
  const [lang, setLang] = useState<Lang>(() => {
    const l = localStorage.getItem('pu2pny-language');
    return l === 'en' || l === 'es' ? l : 'pt';
  });
  setUiLang(lang); // antes de montar a página: tudo abaixo já sai no idioma escolhido
  const [dash, setDash] = useState<any>({});
  const [live, setLive] = useState<{ active: any; history: any[] }>({ active: null, history: [] });
  const [down, setDown] = useState(false);
  const [radioWait, setRadioWait] = useState(false);
  const [tuneOpen, setTuneOpen] = useState(false);
  const tuning = tuneOpen || Boolean(dash?.ber_auto?.tune?.active);
  const netRef = useRef<boolean | null>(null);
  const [clock, setClock] = useState('--:--:--');
  const upd = useUpdate();
  const initialVersionRef = useRef<string>('');

  function navigate(target: string) {
    const url = new URL(target, location.origin);
    history.pushState({}, '', url.pathname + url.search);
    setRoute(resolveRoute(url.pathname));
    setDrawerOpen(false);
  }

  // Tela estreita: o menu abre por cima. Tela larga: recolhe e devolve o espaço à página.
  function toggleMenu() {
    if (window.matchMedia('(max-width: 860px)').matches) { setDrawerOpen(!drawerOpen); return; }
    localStorage.setItem('pu2pny-menu', menuHidden ? 'shown' : 'hidden');
    setMenuHidden(!menuHidden);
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
    return api('/api/dashboard').then((d) => {
      if (d?.version) {
        if (!initialVersionRef.current) {
          initialVersionRef.current = d.version;
        } else if (initialVersionRef.current !== d.version && !updateBusy()) {
          location.replace(`${location.pathname}?v=${encodeURIComponent(d.version)}`);
          return;
        }
      }
      setDash(d);
      rememberDevice(d.device_id, d.connectivity?.ipv4?.[0], d.connectivity?.mdns_host);
      if (d.wifi_configured || d.connectivity?.ethernet) goByName(() => !updateBusy() && !d.restarting);
      rememberRun(d.run_id);
      onRestart(d.restarting, d.run_id);
      netRef.current = d.connectivity?.internet ?? null;
    }).catch(() => {});
  };

  const checkUpdatesSilently = () => { if (!updateBusy()) checkUpdate(); };

  useEffect(() => {
    api('/api/language')
      .then((d) => { if (d.language === 'pt' || d.language === 'en' || d.language === 'es') setLang(d.language); })
      .catch(() => {});
    refreshDash();
    // Primeira vez: usa o fuso deste aparelho. Depois vale o escolhido em Sistema.
    api('/api/system').then((s) => {
      const timezone = Intl.DateTimeFormat().resolvedOptions().timeZone;
      if (s.timezone_set === false && timezone) postJSON('/api/system', { action: 'timezone', timezone }).catch(() => {});
    }).catch(() => {});
    api('/api/live').then((d) => setLive({ active: d.active || null, history: Array.isArray(d.history) ? d.history : [] })).catch(() => {});

    // Silently check for updates so a banner appears whenever fixes are published
    const updTimer = window.setTimeout(checkUpdatesSilently, 2500);
    const updIv = window.setInterval(() => { if (!document.hidden) checkUpdatesSilently(); }, 60 * 1000);
    const onShow = () => { if (!document.hidden) { checkUpdatesSilently(); refreshDash(); } };
    document.addEventListener('visibilitychange', onShow);

    // Real-time SSE stream for instant TX/RX updates across all tabs
    const stopWatch = watchHotspot({
      onChange: (d) => { if (d) { setDown(true); return; } clearLostContact(); refreshDash().finally(() => setDown(false)); window.dispatchEvent(new Event('pny-direct')); window.dispatchEvent(new Event(HOSTS_EVENT)); },
      onInternet: (up) => { if (netRef.current !== null && netRef.current !== up) { netRef.current = up; refreshDash(); } },
      listen: (es) => {
        es.addEventListener('live', (e: any) => {
          try {
            const d = JSON.parse(e.data);
            setLive({ active: d.active || null, history: Array.isArray(d.history) ? d.history : [] });
          } catch {}
        });
        es.addEventListener('restart', (e: any) => {
          try { const d = JSON.parse(e.data); if (d.reason === 'link') { if (typeof d.internet === 'boolean') netRef.current = d.internet; setDash((x: any) => ({ ...x, link: d.link, connectivity: typeof d.internet === 'boolean' ? { ...x.connectivity, internet: d.internet } : x.connectivity })); } else if (d.reason === 'update') checkUpdatesSilently(); else if (d.reason === 'direct' || d.reason === 'chat') { window.dispatchEvent(new Event('pny-direct')); if (d.reason === 'direct') refreshDash(); } else if (d.reason === 'radio') window.dispatchEvent(new Event('pny-radio-restart')); else onRestart(d.reason, d.run_id); } catch {}
        });
        es.addEventListener('meter', (e: any) => {
          try {
            const m = JSON.parse(e.data);
            setLive((l) => (l.active ? { ...l, active: { ...l.active, ...m } } : l));
          } catch {}
        });
      },
    });

    const dashIv = window.setInterval(() => { if (!document.hidden) refreshDash(); }, 8000);
    const clkIv = window.setInterval(() => {
      setClock(new Date().toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit', hour12: false }));
    }, 1000);
    return () => {
      stopWatch();
      clearTimeout(updTimer);
      clearInterval(updIv);
      document.removeEventListener('visibilitychange', onShow);
      clearInterval(dashIv);
      clearInterval(clkIv);
    };
  }, []);

  async function changeLang(next: Lang) {
    setLang(next);
    try { await postJSON('/api/language', { language: next }); } catch {}
  }

  const cfg = dash?.config || {};
  const conn = dash?.connectivity || {};
  const active = live?.active;
  const unread = Number(dash?.direct?.unread || 0);
  const navMain: RouteId[] = ['live', 'protocols', 'internet', 'direct', 'aprs', 'history', 'display', 'system'];

  const freqShort = cfg.rx_hz ? hzToMHz(cfg.rx_hz).replace(/(\.\d{3}\d*?)0+$/, '$1') : '';
  // Idioma e tema: no topo em tela larga, dentro do menu no celular.
  const tools = (
    <>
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
    </>
  );

  return (
    <div class={`app-shell ${menuHidden ? 'menu-hidden' : ''}`}>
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
              {id === 'direct' && unread > 0 && <span class="nav-badge">{unread}</span>}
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
            {upd?.info.available && <span class="nav-badge">{tr(lang, 'updateBadge')}</span>}
          </button>
        </nav>
        <div class="nav-tools">{tools}</div>
        <div class="nav-foot">
          <div>{cfg.callsign || ''}</div>
          <div>{(conn.ipv4 || [])[0] || '10.43.0.1'}</div>
          {dash?.board && <div>{dash.board}</div>}
          <div class="since">Projeto PU2PNY · desde 2024</div>
        </div>
      </aside>

      <header class="topbar">
        <button type="button" class="btn sm menu-btn" onClick={toggleMenu} aria-label="Abrir ou fechar o menu" title="Abrir ou fechar o menu">☰</button>
        <div class="telem-strip">
          <span class={`chip mono ${active ? (active.direction === 'RF' ? 'live-rx' : 'live-tx') : 'live-stby'}`}>
            <span class={`led ${active ? (active.direction === 'RF' ? 'g' : 'r') : dash?.link?.reason === 'radio_off' ? 'y' : 'm'}`} />
            {active ? `${active.direction === 'RF' ? 'Meu rádio' : 'Rede'} · ${[active.callsign, active.call_module].filter(Boolean).join(' ')}` : tr(lang, dash?.link?.reason === 'radio_off' ? 'radioOff' : 'standby')}
          </span>
          <span class={`chip mono only-narrow ${conn.internet === false ? 'live-tx' : ''}`} role="img" aria-label={conn.internet === false ? 'Sem internet' : 'Internet'}>
            <span class={`led ${conn.internet ? 'g' : 'r'}`} />
            {conn.internet === false ? 'Sem internet' : ''}
          </span>
          {freqShort && <span class="chip mono only-narrow">{freqShort}</span>}
          <span class="chip mono only-wide">
            {cfg.callsign || '—'} · {cfg.protocol || '—'} {cfg.rx_hz ? `${hzToMHz(cfg.rx_hz)} MHz` : ''}
          </span>
          <span class="chip mono only-wide">
            <span class={`led ${conn.internet ? 'g' : 'r'}`} />
            {conn.wifi_ssid ? `${conn.wifi_ssid} ${conn.wifi_signal ?? ''}%` : conn.ethernet ? 'Cabo' : 'Configuração'}
          </span>
        </div>
        <div class="topbar-tools">
          <span class="chip mono">{clock}</span>
          {tools}
        </div>
      </header>

      <main class="main-pane">
        <UpdateBanner />
        <div key={route} class="view-enter">
          {route === 'live' && <LiveView lang={lang} dash={dash} live={live} onNavigate={navigate} onRefreshDash={refreshDash} />}
          {route === 'internet' && <InternetView dash={dash} onRefreshDash={refreshDash} />}
          {route === 'protocols' && <ProtocolsView dash={dash} onRefreshDash={refreshDash} />}
          {route === 'direct' && <DirectView live={live} dash={dash} />}
          {route === 'aprs' && <AprsView />}
          {route === 'history' && <HistoryView lang={lang} dash={dash} live={live} />}
          {route === 'display' && <DisplayView dash={dash} onRefreshDash={refreshDash} />}
          {route === 'system' && <SystemView dash={dash} onRefreshDash={refreshDash} />}
          {route === 'expert' && <ExpertView />}
        </div>
      </main>

      <UpdateDialog />
      <DirectHub live={live} page={route} protocol={cfg.protocol || ''} onOpen={() => navigate('/direct')} />
      <RadioDialog dash={dash} refresh={refreshDash} onOpen={setRadioWait} hold={tuning || down || ['calling', 'active'].includes(dash?.direct?.state) || dash?.connectivity?.internet === false || Boolean(upd && upd.phase !== 'closed')} />
      <HostsDialog sync={dash?.hosts_sync} hold={tuning || radioWait || down || dash?.connectivity?.internet === false || Boolean(upd && upd.phase !== 'closed')} />
      <ConnectionDialog busy={Boolean(upd && upd.phase !== 'closed')} dash={dash} down={down} hold={radioWait || tuning} refresh={refreshDash} />
      <TuneDialog onOpen={setTuneOpen} refresh={refreshDash} />
      <OperationDialog lang={lang} />
      <PasswordGate />
    </div>
  );
}
