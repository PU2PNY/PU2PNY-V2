# PU2PNY-V2 Universal — R12 (27/12/2026)

Nível de validação: **SW**. HW (Pi Zero + jumbospot, OLED, rádio C4FM): **PENDENTE**.

| ID | Defeito relatado | Causa | Correção |
|---|---|---|---|
| DISPLAY-R12-1 | OLED com movimento | `Scroll=1` no MMDVM-Display | `Scroll=0` sempre, inclusive em `display.json` já salvo |
| QRZ-R12-1 | ID no lugar do indicativo, sem foto | `dmrid.dat` do RadioID usa `;`; o leitor só aceitava TAB/espaço (MMDVM-Host e NextionDriver também não aceitam `;`) | `RadioID.dat` com busca binária em disco; `DMRIds.dat` gerado no formato que os dois leem |
| QRZ-R12-2 | Foto não aparece por horas | falha de rede era gravada como "sem foto" por 12 h | só grava "sem foto" quando a fonte respondeu isso |
| LIVE-R12-1 | Painel preso em quem falou primeiro | SIGHUP após baixar a lista de IDs reinicia o MMDVM-Host no meio da chamada e o evento `end` se perde; fila SSE cheia também podia perder o `end` | sem SIGHUP durante chamada; encerra a chamada em `mode=idle`, reinício/parada do host ou após 190 s; SSE guarda sempre o estado mais novo |
| PROTO-R12-1 | YSF não funciona após ligar | com FCS ligado, o YSFGateway encerra se o DNS não responde (o rádio sobe antes do Wi-Fi) e ninguém o religava | FCS só quando uma sala FCS é escolhida; supervisor religa gateway parado e reconecta YSF que perdeu o servidor |
| LIVE-R12-2 | Mostrar servidor/módulo/TG/DG-ID | o aviso `{"link":{...}}` dos gateways nunca era lido | faixa Servidor/Destino com estado real; D-Star lido do log; M17, DG-ID, DAPNET e FM não informam e aparecem como "Em operação" |
| UI-R12-1 | Aviso ao ligar/reiniciar | — | janela de conexão que fecha sozinha |
| UI-R12-2 | Texto técnico e cores | — | textos simples, paleta neutra sem brilho |
| DATA-R12-1 | Regras do RadioID | consultas repetidas da mesma estação | 1 por vez, no máximo 1/s, dados guardados 30 dias, pausa se o serviço recusar, lista baixada no máximo 1x/dia |
| PERF-R12-1 | Peso na Pi Zero | ~20 `pidof` por atualização do painel e histórico inteiro a cada leitura de sinal | uma leitura de `/proc` por segundo; sinal/BER em mensagem própria |

## Regressão (SW)
Arquivos de rádio gerados por R11 e R12 comparados: DMR XLX simplex/duplex, DMR BrandMeister, D-Star, P25, NXDN e M17 idênticos. YSF muda uma linha (`[FCS Network] Enable`).

## Teste em HW pendente
- [ ] OLED parada em espera e em RX
- [ ] DMR simplex TX/RX (baseline)
- [ ] DMR duplex TX/RX, D-Star TX/RX
- [ ] YSF: ligar da tomada, esperar conectar, TX/RX com DG-ID 12
- [ ] Foto, nome e cidade em RX da rede
- [ ] Voltar para "Aguardando transmissão" ao fim da chamada

Rollback: Expert → Pontos de retorno.
