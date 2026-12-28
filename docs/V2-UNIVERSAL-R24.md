# PU2PNY-V2 — R24 (28/12/2026)

Nível: **SW**. HW: **PENDENTE**.

- **NET-R24-1:** após conectar no Wi-Fi, o painel podia pedir para abrir pelo IP em vez de `pu2pny-v2.local`. Causas corrigidas:
  - O servidor mDNS (`mdns.go`) agora espera um IP válido e se liga diretamente à interface ativa (`eth0`/`wlan0`) com `IP_MULTICAST_IF` e `IP_MULTICAST_TTL=255`, sendo acordado imediatamente após a troca de Wi-Fi (`kickMDNS()`).
  - Respostas a consultas mDNS com o bit QU (`0x8000`, RFC 6762 §5.4) também são enviadas por unicast, e respostas multicast saem com `txID=0` (§18.1), com reanúncio a cada 20 s.
  - Em modo AP (`10.43.0.1`), o hotspot não grava mais `mdns-name = 1` antes de entrar na rede Wi-Fi da casa.
  - No `moved.ts` e no `wizard.html`, o fluxo sempre testa e revalida os nomes `.local` (incluindo o `host` informado em `/healthz` e `pu2pny-v2-2.local` / `-3.local`) antes de cair para o IP.
- **UI-R24-1:** ao ativar a chamada direta no menu **Direct** (**Ficar disponível**), a tela não atualizava sozinha até recarregar a página.
  - `POST /api/direct/action` agora devolve imediatamente o objeto `direct` atualizado (com listas sempre inicializadas), e `directApp.step()` avisa a tela também quando há erro de internet, relógio ou inicialização.
  - O hook `useDirect` recebeu controle de ordem (`seqRef`) e `apply()`, impedindo que uma consulta antiga em andamento apague o estado recém-ativado; `DirectView` aplica o estado na hora e fecha a janela de ajustes ao ligar/desligar.

## Testado

- Em computador: `npm run build` (`web-ui`), `sh -n` nos scripts de boot/rede, `go vet ./...`, `go test -race ./...` (incluindo `TestR24MDNSUnicastQUAndAPGuard` e `TestR24DirectActionReturnsUpdatedState`), testes Python e compilação estática ARMv6hf + empacotamento OTA com validação contra o `manifest.json` da R23.

## Não testado

- Teste em placa real (Pi Zero e Pi 4) após conectar no Wi-Fi novo pelo assistente e ativação do menu Direct no celular/PC do Dario.
