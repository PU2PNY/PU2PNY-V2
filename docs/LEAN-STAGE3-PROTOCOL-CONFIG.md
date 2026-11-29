# PU2PNY-V2 lean Stage 3 — configuração básica de protocolo

Classificação: TEST. HW=NOT_VERIFIED.

## API

- `GET /api/protocol/profiles` retorna o perfil atualmente salvo em `profiles` e o protocolo ativo.
- `POST /api/protocol/profiles` aceita `action=save` com `protocol`, `rx_hz`, `tx_hz`, `use_mode`, `server_name`, `server_address`, `server_port`, `network_kind`, `module`, `color_code` e `dmr_slot`.
- `action=activate` reaplica o perfil já salvo.
- `POST /api/protocol/apply` permanece disponível como rota compatível.

## Painel

A página Protocolos permite salvar identidade e perfil básico. RX/TX são informadas em MHz na interface e convertidas para Hz antes de enviar. O modo hotspot usa TX=RX; repetidora exige TX explícita.

O perfil salva endereço/porta para uso do gateway, mas esta imagem ainda não inclui DMRGateway, YSFGateway ou DStarGateway. Portanto, salvar o servidor não comprova link ao refletor.

## MMDVMHost

O pacote instala `/usr/local/bin/MMDVM-Host`. O helper agora usa esse caminho absoluto, ajusta PATH e verifica se o processo continua ativo após iniciar. Se o processo sair, o log fica em `/var/log/mmdvmhost.log`.

## Captive portal

A deduplicação das sondas do sistema operacional é por IP de cliente, com janela de 12 segundos: primeiro probe redireciona para o assistente e probes seguintes do mesmo cliente recebem 204. Outro cliente não é bloqueado pela janela do primeiro.

## Testes

- `go test ./...` cobre o redirecionamento inicial, idioma, conclusão e deduplicação por cliente.
- CI verifica a sintaxe do helper, o caminho absoluto do MMDVMHost, a rota de perfis e o formulário do painel.
- HW=NOT_VERIFIED: modem, UART, TX/RX, ligação ao XLX026 e Nextion ainda exigem teste físico.
