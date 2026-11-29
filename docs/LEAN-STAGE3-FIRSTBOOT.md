# PU2PNY-V2 lean Stage 3 — primeiro acesso

Classificação: TEST. HW=NOT_VERIFIED.

## Fluxo

1. O primeiro acesso a `http://10.43.0.1/` é redirecionado para `/wizard` enquanto `/var/lib/pu2pny/setup-complete` não existir.
2. O operador escolhe PT, EN ou ES. A seleção é gravada em `/var/lib/pu2pny/language` e pode ser consultada em `GET /api/language`.
3. A segunda etapa mostra o estado do AP/Ethernet e permite buscar redes por `GET /api/wifi/scan` ou digitar o SSID manualmente.
4. A conexão usa `POST /api/network/connect`. Como o Pi 4 usa um único rádio Wi-Fi neste estágio, a transição para STA desliga o AP; a página avisa antes. Se houver Ethernet, ela permanece disponível e seu IP é mostrado quando o daemon o informa.
5. O operador pode concluir sem configurar Wi-Fi, mantendo o AP para testes locais. A conclusão grava `/var/lib/pu2pny/setup-complete`; então `/` abre o painel principal.
6. Depois, a página Protocolos permite salvar identidade e perfil básico (protocolo, frequências e servidor/refletor). O gateway de rede ainda é uma etapa separada.

## Segurança e persistência

- Idioma e conclusão são armazenados em `/var/lib/pu2pny`, não no repositório.
- Senha Wi-Fi não é gravada pelo wizard em arquivos de estado; é enviada somente ao endpoint de conexão já existente.
- As rotas POST verificam a origem quando o navegador envia o cabeçalho Origin.
- O wizard não ativa nem simula gateways.

## Testes SW

- `go test ./...` cobre persistência de idioma, rejeição de idioma inválido, conclusão e redirecionamento da primeira inicialização.
- O build verifica a presença de `/www/wizard.html` no rootfs.

## Limites

- CI/build não confirma abertura automática em todos os Android/iOS.
- A associação Wi-Fi, retorno do AP após senha errada, IP obtido e navegação após a troca precisam de HW.
- MMDVMHost, modem UART, TX/RX e gateways continuam sujeitos a validação física; os gateways DMR/YSF/D-Star não são incluídos por esta correção.
- O relógio 1970 observado no relatório anterior não é corrigido por este fluxo.
