# PU2PNY-V2 — R25 (28/12/2026)

Nível: **SW**. HW: **PENDENTE**.

- **RF-R25-1 (DMR caindo e reconectando):** no relatório da Pi Zero (`2026-12-28T21:35:00Z`), o BER de RF em DMR estava em **4,5%**, e o **Auto-BER** estava reiniciando o rádio (`MMDVM-Host` + `DMRGateway`) sozinho a cada 3 transmissões com BER > 1,2%. Agora (`ber_auto.go`), o Auto-BER apenas mede e sugere o `suggested_offset` em **Protocolos → Auto-BER**, sem nunca alterar `RXOffset`/`TXOffset` ou reiniciar o rádio automaticamente. Os botões manuais continuam funcionando.
- **NET-R25-1 (`pu2pny-v2.local` na Pi Zero e redes Mesh/IPv6):**
  - `ipv4Of(ifc)` (`radio.go`) foi trocado de `sh -c "ip ... | awk ..."` para leitura direta em Go (`net.InterfaceByName`), eliminando milhares de processos no `mdns.go` (o relatório da Pi Zero mostrava PIDs próximos de `5900` em apenas 9 minutos).
  - O laço de escuta do mDNS agora usa o `ip4` já fixado no socket, sem consultar interfaces por pacote; o relógio de silêncio passou a usar `time.Time` monotônico (imune ao salto `1970 -> 2026` do NTP).
  - Respostas `NSEC` para consultas `AAAA` agora também levam o registro `A` na seção Additional (`ARCOUNT=1`), e foi adicionado o listener IPv6 `[ff02::fb]:5353` (`startMDNS6()`).
  - `pu2pny-dhcp` passou a anunciar `-x hostname:pu2pny-v2` e tentar mais vezes (`-t 12 -T 2 -A 5`).
  - `buildReport()` agora inclui a seção `[mdns]` com `running`, `ipv6`, `iface`, `ip`, `host`, `recv`, `queries`, `sent` e `last_err`.
- **PWR-R25-1 (Volta após queda de energia):**
  - No boot com Wi-Fi salvo, o hotspot tenta o modo cliente por até ~3 minutos (6 rodadas) antes de abrir o AP `PU2PNY-V2`, evitando alternância AP↔STA que pode travar o `brcmfmac`.
  - No AP de recuperação, novas tentativas só rodam a cada ~90 s se ninguém estiver usando o painel.
  - Watchdog reconecta se o Wi-Fi estiver com IP mas sem rota padrão por 45 s.
  - `pu2pny-net` espera o DHCP por 25 s (cutucando com `USR1` em 12 s) e recarrega o driver `brcmfmac` se `iface_missing`/`link_up`/`wpa_start` falharem.
  - `syncClock()` não desiste mais após 40 min.
  - `superviseGateways()` religa **apenas o gateway** (nunca `MMDVM-Host`, nunca durante chamada) uma vez se a internet voltar e ele continuar desconectado após 15 s.

## Testado

- Em computador: validação de scripts shell, `go vet ./...`, `go test -race ./...` (Go 1.24), testes Python e compilação estática ARMv6hf + empacotamento OTA contra o `manifest.json` da R24.

## Não testado

- Teste físico pendente na Pi Zero e na Pi 4.
