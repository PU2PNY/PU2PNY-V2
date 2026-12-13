(() => {
  const events = [];
  const key = 'pu2pny-wifi-events';
  try {
    const saved = JSON.parse(sessionStorage.getItem(key) || '[]');
    if (Array.isArray(saved)) events.push(...saved.slice(-60));
  } catch (_) {}

  window.pu2pnyWiFiLog = (event) => {
    if (events.at(-1)?.endsWith(' ' + event)) return;
    events.push(new Date().toISOString() + ' ' + event);
    if (events.length > 60) events.shift();
    try { sessionStorage.setItem(key, JSON.stringify(events)); } catch (_) {}
  };

  document.addEventListener('click', async (event) => {
    if (!event.target.closest('[data-wifi-diagnostic]')) return;
    let server;
    try {
      const response = await fetch('/api/network/diagnostic', {
        cache: 'no-store',
        signal: AbortSignal.timeout(2200)
      });
      if (response.ok) server = await response.text();
    } catch (_) {}
    const report = [
      server || 'Hotspot inacessível no momento. Consulte também PU2PNY-BOOT.TXT no cartão.',
      '',
      'Eventos do navegador',
      ...events
    ].join('\n') + '\n';
    const url = URL.createObjectURL(new Blob([report], {type: 'text/plain;charset=utf-8'}));
    const link = document.createElement('a');
    link.href = url;
    link.download = 'PU2PNY-CONEXAO.TXT';
    document.body.appendChild(link);
    link.click();
    link.remove();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
  });
})();
