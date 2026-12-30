# PU2PNY-V2: guia para continuar o projeto

Para qualquer pessoa ou IA (Claude, Gemini, ChatGPT) que assumir o trabalho. Leia inteiro antes de mudar algo.
Responda ao Dario (PU2PNY) em português simples. O repositório é público: nunca grave senha, chave ou dado de estação aqui.

## O que é
Sistema de hotspot MMDVM (DMR, D-Star, YSF, P25, NXDN, M17) com painel web, para Raspberry Pi, Orange Pi e NanoPi.

- `buildroot/v2-universal/daemon/`: programa principal em Go, `pu2pnyd`, sem dependências externas. Serve o painel na porta 80.
- `web-ui/`: painel em Preact + TypeScript.
- `buildroot/v2-universal/rootfs-overlay/`: scripts de início, rede e rádio.
- `buildroot/v2-orangepi/` e `buildroot/v2-nanopi/`: o que é só de cada família.
- `ota-notas.json`: revisão atual e o texto do aviso de atualização.

## Ramos (a ordem importa)
`build/v2-universal` (Raspberry) → `build/v2-orangepi` → `build/v2-nanopi`

Mudança comum entra primeiro no universal. Depois se mescla universal em orangepi, e orangepi em nanopi.
Nunca copie arquivo inteiro de um ramo para outro: os scripts de início são diferentes em cada família.

## Testar antes de publicar
```
cd web-ui && npm ci && npx tsc --noEmit && npm run build
cd buildroot/v2-universal/daemon && go vet ./... && go test -race ./...
python3 ci/test-aprs-position.py && python3 ci/test-config-tool.py
node ci/test-i18n.mjs
```
Para ver o painel no computador, depois do build:
```
cd buildroot/v2-universal/daemon && go build -o /tmp/pd .
mkdir -p /tmp/dados && echo complete > /tmp/dados/setup-complete
PU2PNY_ADDR=127.0.0.1:8098 PU2PNY_DATA_DIR=/tmp/dados PU2PNY_MMDVM_DIR=/tmp/dados PU2PNY_WWW=$PWD/../../../web-ui/dist /tmp/pd
```

## Publicar
1. Atualize `ota-notas.json`: nova revisão (R31...), título e mudanças com até 140 letras cada, diferentes das anteriores, sempre com `texto`, `en` e `es`.
   Antes disso, copie as mudanças da versão publicada para o topo de `ota-historico.json`. O painel mostra dali as novidades de quem pulou versões, e o CI recusa a publicação se faltar.
2. `git push` em `build/v2-universal`: publica a OTA do Raspberry e gera a imagem (cerca de 5 minutos).
3. Orange e NanoPi, push normal: publica a OTA e recompila as imagens completas (cerca de 1h20 cada família).
4. Orange e NanoPi, só OTA: commit com `[skip ci]` e, em Actions, rode `v2-orangepi-ota.yml` ou `v2-nanopi-ota.yml` no ramo certo.
5. Confira em Actions se tudo ficou verde e se o `manifest.json` de cada canal mostra a revisão nova:
   `v2-universal-ota`, `v2-orangepi-armv7-ota`, `v2-orangepi-arm64-ota`, `v2-nanopi-armv7-ota`, `v2-nanopi-arm64-ota`.

As imagens ficam nos Releases `pu2pny-v2-rNN`, `pu2pny-v2-orangepi-rNN` e `pu2pny-v2-nanopi-rNN`.
O site darionunes.com.br pega sozinho a versão mais nova de cada família. Não mude o nome das tags, dos arquivos nem dos `BUILD-INFO`.
Se a mudança mexer em `.github/workflows`, envie isso antes, em um commit separado com `[skip ci]`: o GitHub pode recusar criar o Release quando o último commit muda workflow.
Nas Orange e NanoPi, a OTA leva também MMDVM-Host, DMRGateway e NextionDriver. A OTA rápida reaproveita `radio-<arch>.tar.gz` da última montagem; se `buildroot/external-v2` mudou, ela não publica e a OTA sai no fim da montagem das imagens.

**Não torne o repositório privado:** os hotspots instalados baixam a atualização dos Releases públicos.

## Página do site e busca no Google (29/12/2026)
- A página `darionunes.com.br/pu2pny-v2/` vem do Worker `darionunes-site` (Cloudflare). O código-fonte dele não está neste repositório.
- Título, descrição, tabela de versões, seção Pi-Star/WPSD/J-Star e 5 dúvidas são acrescentados por um segundo Worker, `pu2pny-v2-seo` (cópia em `site/pu2pny-v2-seo.js`), na rota `darionunes.com.br/pu2pny-v2/`. Para desfazer, apague a rota. Se o site original for refeito com esses textos, apague a rota também, para não repetir.
- Textos honestos: o projeto não é Pi-Star, WPSD nem J-Star, e não funciona no openSPOT.
- Versão mais nova no `darionunes-site` (corrigido em 30/12/2026): ele lê a `revision` do canal de OTA da placa (`<canal>/manifest.json`) e confere se a imagem daquela versão está completa; se ainda não está, usa a anterior completa. A lista do GitHub ficou só como segundo caminho, porque ela recusa a Cloudflare (erro 429). Sem resposta nenhuma, vale a última versão confirmada e, sem ela, o site pede para tentar de novo (503). Não existe mais reserva fixa R25.
- Por isso, a tag da imagem tem que ser `pu2pny-v2-rN`, `pu2pny-v2-orangepi-rN` ou `pu2pny-v2-nanopi-rN`, com o mesmo N da `revision` da OTA.
- Voltar atrás no `darionunes-site`: versão anterior `dc605273-533b-4a85-b3b9-d404f73ab9f6`.

## Senha do painel (R28)
Código em `daemon/panel_auth.go`; janela em `web-ui/src/components/PanelPassword.tsx`; testes em `r28_test.go`.

- Sem senha: ouvir, falar, trocar servidor e modo, Direct, APRS, reiniciar e desligar.
- Com senha: terminal, SSH, cópia de segurança, Wi-Fi, indicativo, quem pode usar, potência, atualização e reset de fábrica. A lista fica em `panelProtected`. Ação nova em `/api/system` ou `/api/update` já nasce protegida.
- A senha padrão aparece na tela e só serve para criar a senha do dono. Sozinha não abre nada.
- A senha criada fica em `auth.json` com PBKDF2, nunca em texto. A sessão dura 12 horas e termina ao reiniciar.
- Cinco erros seguidos fazem aquele aparelho esperar, cada vez mais.
- Esqueceu: ligar, esperar 1 minuto e tirar da tomada, 4 vezes; na quinta, deixar ligado. A senha volta à padrão. O desligamento normal não conta (`S50pu2pny stop` zera a contagem), para ninguém fazer isso pela rede.
- Orange e NanoPi não têm partição que o Windows leia. Por isso a recuperação não usa arquivo no cartão.

Com o cabo funcionando, a rede própria `PU2PNY-V2` desliga (`ownNetworkOff`, em `wifi.go`). Fica ligada até terminar a primeira configuração e volta se o cabo parar.

## Idiomas (R30): regra obrigatória
O painel é escrito em português. A tradução é automática e fica em `web-ui/src/i18n/`:

- `phrases.ts`: cada texto do painel e do hotspot, com inglês e espanhol. As partes que mudam viram `{0}`, `{1}`.
- `auto.ts`: troca o texto na hora em que ele vai para a tela, inclusive as mensagens que vêm do programa em Go. Fora de uma tela, use `t('texto')`.
- `ci/test-i18n.mjs`: **impede a publicação** se faltar tradução. Nome próprio, comando ou palavra igual nos três idiomas vai em `ci/i18n-same.json`.
- Texto escrito por pessoas (conversa, nome, cidade, terminal) precisa de `data-raw` no elemento, para nunca ser traduzido.
- Mensagem do Go montada com `+` não é conferida pelo teste. Cadastre a frase inteira com `{0}`.

## APRS ao vivo (R30)
- Fonte: a própria rede APRS-IS, sem chave e sem site de terceiros. O `2pny-aprs` pede um filtro `r/lat/lon/km` em volta do hotspot e grava as estações só na memória (`/run/2pny/aprs-stations.json`, até 300, por 3 horas).
- O painel lê `/api/aprs/stations` a cada 4 segundos e desenha com Leaflet e OpenStreetMap. O mapa só é carregado na página APRS.
- Sem latitude e longitude salvas não há filtro, e o mapa pede os dados. A rede não manda o passado: a estação aparece quando transmite.
- Comentário de estação vem de fora: só entra na página como texto (`textContent`).
- O OpenStreetMap recusa pedidos sem origem. Como o painel usa `Referrer-Policy: same-origin`, o mapa define `referrerPolicy` nos quadros.

- Símbolos 3D (R31): `web-ui/src/assets/aprs-3d.webp`, ordem em `aprsIcons.ts`, modelos em `tools/aprs-3d`. Nomes que se encostam são escondidos por `tidy()` em `AprsMap.tsx`.

- Área vista (R33): o painel manda os limites do mapa em `/api/aprs/stations?n=&s=&w=&e=`; o daemon grava `/run/2pny/aprs-view.json` e o `2pny-aprs` troca o filtro com `#filter` (`a/` da área e `b/` de quem ouviu alguém e não tem posição). Vale 60 s sem ninguém olhando. Máximo de 30 posições por segundo e 1500 estações.
- Ligações: `via` (quem repetiu e quem pôs na internet) sai do caminho do pacote; `trail` guarda 30 pontos.

## Tela (R33): a configuração salva manda
- A MMDVM-Display só desenha a página de espera ao ligar e depois de uma conversa. Tudo que recarrega a página (busca, teste, religar o rádio) tem de terminar em `redrawIdle()`, uma vez só: a fila dela tem 2000 bytes.
- Nada muda sozinho o que a pessoa salvou: `autoDetectDisplay` só age sem `display.json`; a proteção automática do DMR só age no valor padrão (360 ms).
- `keepScreenPrograms` religa o programa da tela se ele parar.
- Prova com o programa oficial: `PU2PNY_DISPLAY_BIN=<MMDVM-Display compilado> go test -run TestScreenComes` (precisa de mosquitto).

## Senha salva no aparelho (R33)
- `panel-devices.json` guarda só a impressão da chave do aparelho, presa à senha atual. Trocar ou recuperar a senha apaga todos. Fora da cópia de segurança.

## Janelas de espera (R31)
- Use `Working` e `useSlow` (`components/Working.tsx`): símbolo girando, texto do que está sendo feito e fechamento automático. Não existe mais "Continuar sem esperar" (pedido do Dario). "Fechar" só aparece se demorar demais, para ninguém ficar preso sem internet.

## Direct (R30)
- Estado: `on`, `busy`, `off`. Em `busy` as mensagens chegam, a chamada é recusada como ocupado e vira chamada perdida uma vez.
- Contatos e grupos ficam em `direct.json`. **A conversa nunca vai para o cartão**: vive na memória e some ao encerrar a chamada ou reiniciar.
- Cada hotspot informa o protocolo em uso. Se for diferente, o painel avisa antes de chamar, também em grupo. O cross mode ainda **não existe**: o aviso diz "em breve".
- Em Ao Vivo, o ícone de pessoa salva indicativo e nome nos contatos (`SaveContact.tsx`).

## Orange Pi e NanoPi: correções da R29, incluídas na R30
- `iw reg reload` no `S50pu2pny`: o cfg80211 é embutido e procura as regras de rádio antes de o cartão montar. A Orange Pi Zero (kernel 6.6.3) precisa também do certificado `wens.hex`.
- `single_dhcp`: só um pedido de IP no cabo. `pu2pny-mac`: endereço Wi-Fi fixo no AP6212.
- `CONFIG_MOTORCOMM_PHY` (cabo da Zero 3), `RUNTIME_UARTS=8`, firmware dos adaptadores USB, `BOOTDELAY=-2` na Zero 2W, `xombe` sem biblioteca externa.
- No ramo da Raspberry o `xombe` ainda procura `libxombe.so` e não abre. Nada usa o `xombe` hoje. Corrija isso antes de começar o cross mode.

## Regras do dono
- Avisos só dizem "Conectado" depois de confirmação real.
- Nada de amarelo no aviso de atualização: usar a cor do sistema.
- A caixa de mensagem do Direct fica presa no rodapé da conversa.
- Ao encerrar a chamada privada, conversa e anexos somem do hotspot.
- Textos simples, para radioamador, sempre em português, inglês e espanhol.
- Contatos ficam salvos; conversa não.
- Todo aviso que fica na tela tem um X para fechar.

## O que falta
0. Nada da R29 e da R30 foi testado em aparelho: mapa APRS com a rede real, Ocupado entre dois hotspots, e nenhuma Orange Pi ou NanoPi foi ligada na bancada.
1. Testar em aparelho real, em cada família: OTA, senha, recuperação pela tomada, cabo com Wi-Fi próprio desligado, rádio e chamada privada com anexo.
2. Celular real com o teclado aberto na página Direct.
3. Assinatura digital da atualização, só depois dos testes acima. Um erro aqui impede todos os aparelhos de atualizar.
