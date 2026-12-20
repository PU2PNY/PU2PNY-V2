# PU2PNY-V2 — Handoff para gerar a imagem

## ALVO ATUAL (decisão do dono, 19/12/2026)
Imagem **COMPLETA em Buildroot**, tamanho **<= 500 MB (ideal ~150 MB)**. NÃO é 30 MB:
com painel + Python + todos os gateways, 30 MB é impossível; ~150 MB é a meta realista.
Isto substitui a entrega na linha Raspbian test-3 (que funciona, mas é grande) como alvo final.

> Regras do projeto valem: NÃO reiniciar do zero, NÃO forkar Pi-Star/WPSD, preservar baseline,
> testar antes de afirmar, fazer POR ETAPAS mantendo o AP vivo (tentar num tiro só já quebrou o AP).

## De onde partir
A linha Buildroot JÁ existe e chegou ao stage3: releases `pu2pny-v2-lean-stage1/2/3`
(pizerow e pi4). Continuar dessa linha, não começar outra.

## O que portar pra cima do Buildroot (código já pronto e testado em SW)
- Daemon Go `src/2pnyd-main-0.3.30.go` -> `/usr/local/bin/2pnyd` (binário estático ARM, roda no lean sem dependência).
- Painel: pasta `panel/` servida pelo daemon.
- Helpers em Python (EXIGEM python3 no Buildroot — é isso que puxa o tamanho pra ~dezenas de MB):
  - `src/2pny-update-manager-0.3.31.113.py` (OTA) -> `/usr/local/sbin/2pny-update-manager`
  - `src/2pny-config-tool-0.3.0.py` (backup/reset) -> `/usr/local/sbin/2pny-config-tool`
  - `src/2pny-aprs-0.3.28.py` (APRS) -> `/usr/local/sbin/2pny-aprs`
- Protocolos (pacotes a cross-compilar p/ ARM): MMDVMHost (g4klx, versão antiga c/ tela), DMRGateway,
  YSFClients, F4FXL/DStarGateway, P25Clients, NXDNClients; telas NextionDriver (on7lds) + ArduiPi_OLED;
  transcode xombe (já cross-compilado na linha test-3).

## Plano por etapas (testar CADA etapa no HW antes da próxima)
1. Base Buildroot mínima + AP PU2PNY-V2 + assistente (já provado ~28 MB, stage3).
2. + python3 no defconfig + daemon/painel + os 3 helpers (OTA, config, APRS). Conferir tamanho.
3. + MMDVMHost + DMRGateway (DMR funcionando: simplex e duplex).
4. + YSFGateway, DStarGateway (+xombe), depois P25/NXDN.
5. + telas Nextion/OLED (layout ON7LDS).
6. Fechar tamanho <=500 MB (ideal ~150). Se estourar, cortar o que menos importa.

## Decisão de tamanho (se bater no teto)
Se Python + tudo passar de 500 MB: reescrever os 3 helpers em Go (dobra no daemon, sem python3)
derruba muito o tamanho. Só fazer isso se precisar.

## Build e validação
Build no GitHub Actions (grátis). Cada etapa: gerar .img.xz + SHA-256, gravar e testar no rádio.
É imagem de TESTE até validar no hardware. Preservar o release anterior pra rollback.

## Regra de limpeza
Não apagar versões antigas (2pnyd-main-0.2.x, build-5.x, patch-image-*, aprs-0.3.x): o build ainda referencia.
