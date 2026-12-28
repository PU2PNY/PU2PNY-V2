# PU2PNY-V2 — R22 (28/12/2026)

Nível: **SW**. HW: **PENDENTE**.

- **P2P-R22-1:** chamada direta entre hotspots em DMR, D-Star e C4FM, particular ou em grupo de até 5 pessoas. Todos se ligam a todos, sem central. Durante a chamada o gateway sai e o `pu2pnyd` ocupa a porta dele; no fim o gateway (e o modo anterior, se foi trocado) volta.
- **P2P-R22-2, com servidor (padrão):** o `2pny-direct-server` 0.3.24 em `xlx026.net:43070` só informa o endereço de cada um. Se a conexão direta não abrir, os pacotes já criptografados passam por ele. Nada mudou no servidor.
- **P2P-R22-3, sem servidor:** os dois trocam um código (indicativo, chave pública e verificação) e se acham pela Mainline DHT (BEP 5, só cliente, BEP 43). O ponto de encontro vem do segredo comum dos dois e muda a cada 6 horas; o indicativo não aparece na DHT, mas o IP fica visível junto a esse número. Sem repasse: não conecta quando os dois lados têm NAT simétrico. Porta preferida: UDP 43071.
- **P2P-R22-4, perdas:** cada quadro de voz vai duas vezes, com 10 ms de intervalo; a cópia repetida é descartada. Se o caminho direto cair no meio, a chamada segue pelo servidor.
- **P2P-R22-5, texto:** mensagens particulares e em grupo, até 400 letras, com confirmação de entrega. Esperam até 7 dias no hotspot de quem enviou. Ficam em `direct-chat.json` (0600, sem criptografia no cartão), 100 por conversa.
- **SEC-R22-1:** X25519 e AES-256-GCM entre cada par, com proteção contra repetição; não há sigilo futuro (uma chave roubada abre conversas gravadas). A identidade do contato é guardada na primeira conversa, e outra com o mesmo indicativo é recusada. Com servidor, essa primeira conversa confia no servidor; pelo código, não. Bloqueio, só contatos, limite de 30 mensagens por minuto por pessoa. Entre o rádio e o hotspot a voz é aberta.
- **PROTO-R22-1:** pelo rádio do dono: chamar contato 1 a 9 (`DIR1` a `DIR9`; 9021 a 9029; DG-ID 71 a 79), atender (`SIM`; 9010; 80), encerrar (`FIM`; 9000; 90).
- **UI-R22-1:** página Direct nova, com os anéis da marca, para celular, tablet e computador. Chamada tocando aparece em qualquer página e na Nextion ligada à placa.
- **RF-R22-1:** o ajuste automático de BER espera a chamada direta terminar.

## Testado

Dois hotspots completos simulados, cada um atrás de um roteador, com o MMDVM-Host real e placa simulada: voz nos dois sentidos em DMR, D-Star e C4FM; D-Star e C4FM também com a conexão direta bloqueada, pelo servidor; DMR, texto e grupo sem servidor, com uma DHT simulada.

## Não testado

Rádio e placa reais, Pi Zero real, DHT pública, servidor de produção, Nextion física e grupo com três ou mais hotspots completos (só no teste do motor).
