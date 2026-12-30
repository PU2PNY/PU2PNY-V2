// pu2pny-v2-seo: acrescenta textos de busca e a versão atual na página /pu2pny-v2/.
// Roda na frente do site (darionunes-site), que não é alterado. Para desfazer: apague a rota darionunes.com.br/pu2pny-v2/.
const SITE = "https://darionunes.com.br";
const TITULO = "PU2PNY-V2: sistema grátis para hotspot e jumbinho MMDVM";
const DESC = "Baixe a última versão do PU2PNY-V2 para o seu jumbinho: Raspberry Pi, Orange Pi e Nano Pi. Opção gratuita para quem usa Pi-Star, WPSD ou J-Star em DMR, C4FM e D-Star.";
const PLACAS = [
  ["pu2pny-v2", "Raspberry Pi", "Zero, Zero W, Zero 2 W, Pi 2, 3, 4 e 5"],
  ["pu2pny-v2-orangepi-zero", "Orange Pi Zero", "Zero e Zero LTS"],
  ["pu2pny-v2-orangepi-zero2w", "Orange Pi Zero 2W", "Zero 2W"],
  ["pu2pny-v2-orangepi-zero3", "Orange Pi Zero 3", "Zero 3"],
  ["pu2pny-v2-nanopi-neo", "NanoPi NEO", "NEO"],
  ["pu2pny-v2-nanopi-neo-air", "NanoPi NEO Air", "NEO Air"],
  ["pu2pny-v2-nanopi-neo2", "NanoPi NEO2", "NEO2"],
  ["pu2pny-v2-nanopi-neo-plus2", "NanoPi NEO Plus2", "NEO Plus2"],
];
const FAQ = [
  ["O PU2PNY-V2 substitui o Pi-Star, o WPSD ou o J-Star?", "Ele faz o mesmo papel: é o sistema que você grava no cartão do hotspot MMDVM. É um projeto próprio, sem ligação com o Pi-Star, o WPSD ou o J-Star. Só um sistema roda por vez, então use outro cartão se quiser guardar o que já tem."],
  ["Dá para trazer a configuração do Pi-Star ou do WPSD?", "Não. Antes de trocar, anote indicativo, ID DMR, frequência, servidor e senha de cada rede. Depois é só preencher no painel."],
  ["Funciona no openSPOT?", "Não. O openSPOT é um aparelho fechado, com o programa do próprio fabricante. O PU2PNY-V2 é para hotspot com placa MMDVM em Raspberry Pi, Orange Pi ou Nano Pi."],
  ["Como atualizar para a última versão?", "Se o PU2PNY-V2 já está instalado, o painel avisa e atualiza com um toque, sem regravar o cartão. Quem vai instalar agora baixa a imagem da sua placa, que já é a mais nova."],
  ["O hotspot parou depois de uma atualização. Como restaurar?", "O painel guarda uma cópia da versão anterior, e você pode voltar para ela. Se o hotspot nem liga, grave o cartão de novo com a imagem da sua placa. Isso apaga o cartão."],
];

const secao = v => `<section class="bloco" id="ultima-versao"><h2>Última versão para cada placa</h2>
<p class="lead">Esta tabela se atualiza sozinha quando sai versão nova.</p>
<div class="tw"><table class="ctable"><thead><tr><th>Placa</th><th>Modelos</th><th>Última versão</th><th>Baixar</th></tr></thead><tbody>
${PLACAS.map(([id, n, m], i) => `<tr><td>${n}</td><td>${m}</td><td>${v[i] || "—"}</td><td><a class="lk" href="/baixar/${id}.img.zip" download aria-label="Baixar a imagem para ${n}">Baixar imagem</a></td></tr>`).join("\n")}
</tbody></table></div></section>
<section class="bloco" id="pi-star-wpsd-j-star"><h2>Você usa Pi-Star, WPSD ou J-Star?</h2>
<div class="razao"><div><h3>Instalar no lugar</h3><p>O jumbinho é o mesmo, só muda o cartão de memória. Guarde o cartão antigo, grave o PU2PNY-V2 em outro e teste sem perder nada. <a class="lk" href="/pu2pny-v2/como-instalar/">Ver como instala</a></p></div>
<div><h3>Atualizar</h3><p>Quando sai versão nova, o painel avisa. Um toque instala, sem regravar o cartão e sem perder a configuração.</p></div>
<div><h3>Restaurar</h3><p>Antes de atualizar, o sistema guarda a versão que estava funcionando. Se a instalação falha, ele volta para ela.</p></div>
<div><h3>Corrigir</h3><p>Voz picotada, Wi-Fi trocado ou tela apagada? O painel ajuda a achar a causa e gera um relatório para mandar no grupo. <a class="lk" href="/artigos/voz-picotada-no-hotspot/">Corrigir voz picotada</a></p></div></div>
<p class="micro">Prefere continuar no Pi-Star? As imagens dele estão em <a class="lk" href="/downloads/pi-star/">Downloads, Pi-Star</a>. Pi-Star, WPSD, J-Star e openSPOT são projetos e marcas dos seus donos, sem ligação com o PU2PNY-V2.</p></section>
`;

export function jsonld(txt, versao) {
  const d = JSON.parse(txt);
  for (const n of d["@graph"] || []) {
    if (n["@type"] === "WebPage") { n.name = TITULO; n.description = DESC; }
    if (n["@type"] === "SoftwareApplication") { n.description = DESC; if (versao) n.softwareVersion = versao; }
    if (n["@type"] === "FAQPage") {
      const ja = new Set(n.mainEntity.map(q => q.name));
      for (const [q, a] of FAQ) if (!ja.has(q)) n.mainEntity.push({ "@type": "Question", name: q, acceptedAnswer: { "@type": "Answer", text: a } });
    }
  }
  return JSON.stringify(d).replace(/</g, "\\u003c");
}

async function versao(id) {
  try {
    const r = await fetch(`${SITE}/baixar/versao/${id}.json`, { signal: AbortSignal.timeout(1500) });
    const v = r.ok && (await r.json()).versao;
    // R25 é a reserva fixa do site quando o GitHub recusa a consulta: não é a última versão.
    return /^R\d+$/.test(v || "") && Number(v.slice(1)) > 25 ? v : "";
  } catch { return ""; }
}
async function versoes(ctx) {
  const c = caches.default, k = new Request(`${SITE}/__seo/versoes-v2`);
  const ok = await c.match(k).catch(() => null);
  if (ok) return ok.json();
  const v = await Promise.all(PLACAS.map(p => versao(p[0])));
  ctx.waitUntil(c.put(k, new Response(JSON.stringify(v), { headers: { "Cache-Control": `max-age=${v.every(Boolean) ? 300 : 30}` } })).catch(() => {}));
  return v;
}

export default {
  async fetch(req, env, ctx) {
    ctx.passThroughOnException();
    if (req.method !== "GET" && req.method !== "HEAD") return fetch(req);
    const ida = new Headers(req.headers);
    for (const h of ["If-None-Match", "If-Modified-Since", "Range", "If-Range"]) ida.delete(h);
    const [r, v] = await Promise.all([fetch(new Request(req, { headers: ida })), versoes(ctx)]);
    if (r.status !== 200 || !/text\/html/.test(r.headers.get("Content-Type") || "")) return r;
    const cab = new Headers(r.headers);
    for (const h of ["ETag", "Last-Modified", "Content-Length"]) cab.delete(h);
    const base = new Response(r.body, { status: 200, headers: cab });
    const attr = (n, val) => ({ element(e) { e.setAttribute(n, val); } });
    let ld = "", secaoPosta = false;
    return new HTMLRewriter()
      .on("head > title", { element(e) { e.setInnerContent(TITULO); } })
      .on('meta[name="description"]', attr("content", DESC))
      .on('meta[property="og:title"]', attr("content", TITULO))
      .on('meta[property="og:description"]', attr("content", DESC))
      .on('script[type="application/ld+json"]', { text(t) {
        ld += t.text;
        if (!t.lastInTextNode) return t.remove();
        let novo = ld; try { novo = jsonld(ld, v[0]); } catch (e) { console.error("ld", e.message); }
        ld = ""; t.replace(novo, { html: true });
      } })
      .on("[data-versao]", { element(e) { if (v[0]) e.setInnerContent(`Versão de teste ${v[0]}`); } })
      .on("#raspberry-pi small[data-v]", { element(e) { if (v[0]) e.setInnerContent(`Última versão: ${v[0]}`); } })
      .on("section#demo", { element(e) { if (!secaoPosta) { secaoPosta = true; e.before(secao(v), { html: true }); } } })
      .on("div.faq", { element(e) { e.append(FAQ.map(([q, a]) => `<details><summary>${q}</summary><p>${a}</p></details>`).join(""), { html: true }); } })
      .transform(base);
  },
};
