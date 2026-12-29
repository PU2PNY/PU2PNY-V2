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
```
Para ver o painel no computador, depois do build:
```
cd buildroot/v2-universal/daemon && go build -o /tmp/pd .
mkdir -p /tmp/dados && echo complete > /tmp/dados/setup-complete
PU2PNY_ADDR=127.0.0.1:8098 PU2PNY_DATA_DIR=/tmp/dados PU2PNY_MMDVM_DIR=/tmp/dados PU2PNY_WWW=$PWD/../../../web-ui/dist /tmp/pd
```

## Publicar
1. Atualize `ota-notas.json`: nova revisão (R29...), título e mudanças com até 140 letras cada, diferentes das anteriores.
2. `git push` em `build/v2-universal`: publica a OTA do Raspberry e gera a imagem (cerca de 5 minutos).
3. Orange e NanoPi, push normal: publica a OTA e recompila as imagens completas (cerca de 1h20 cada família).
4. Orange e NanoPi, só OTA: commit com `[skip ci]` e, em Actions, rode `v2-orangepi-ota.yml` ou `v2-nanopi-ota.yml` no ramo certo.
5. Confira em Actions se tudo ficou verde e se o `manifest.json` de cada canal mostra a revisão nova:
   `v2-universal-ota`, `v2-orangepi-armv7-ota`, `v2-orangepi-arm64-ota`, `v2-nanopi-armv7-ota`, `v2-nanopi-arm64-ota`.

As imagens ficam nos Releases `pu2pny-v2-rNN`, `pu2pny-v2-orangepi-rNN` e `pu2pny-v2-nanopi-rNN`.
O site darionunes.com.br pega sozinho a versão mais nova de cada família.

**Não torne o repositório privado:** os hotspots instalados baixam a atualização dos Releases públicos.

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

## Regras do dono
- Avisos só dizem "Conectado" depois de confirmação real.
- Nada de amarelo no aviso de atualização: usar a cor do sistema.
- A caixa de mensagem do Direct fica presa no rodapé da conversa.
- Ao encerrar a chamada privada, conversa e anexos somem do hotspot.
- Textos simples, para radioamador.

## O que falta
1. Testar em aparelho real, em cada família: OTA, senha, recuperação pela tomada, cabo com Wi-Fi próprio desligado, rádio e chamada privada com anexo.
2. Celular real com o teclado aberto na página Direct.
3. Assinatura digital da atualização, só depois dos testes acima. Um erro aqui impede todos os aparelhos de atualizar.
