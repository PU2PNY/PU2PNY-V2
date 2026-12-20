# PU2PNY-V2 Buildroot — Stage 4A (handoff, passo 2 / subetapa de empacotamento)

Base direta: `fcc6f991bc2031ff2f3ab043fc4dc3f664cdbca7` (Stage 3 Zero W, inclui linha Pi 4).
Fonte do handoff: `1f3c812b6bc99b61a5d3a149c2a9db6435eef661`.
Alvo final <= 500.000.000 bytes XZ, ideal ~150 MB; nenhuma fork.

## Gate de segurança
O daemon completo 0.3.30 usa systemctl, /var/lib/2pny e /usr/share/2pny; a
linha lean usa BusyBox init, /var/lib/pu2pny e /www. Trocar o daemon ativo
de uma vez repetiria o risco de perda do AP e múltiplos donos de configuração.
Stage 4A instala o binário Go estático ARMv6, o painel íntegro separado e as
três versões Python exatas, sem iniciar o daemon completo nem os helpers
automaticamente. O daemon Stage 3 continua atendendo :80; AP, wizard, RF,
OTA lean e MMDVMHost continuam como antes. Os novos componentes **não são
funcionalidade homologada**. Não há mudança de boot, rede, serviço ou painel ativo.

## Matriz / próximo passo
| Gate | Estado |
|---|---|
| SW: testes do handoff + testes lean | CI obrigatório |
| SW: ELF ARM32, Python target (SSL/zlib/bz2/lzma), helpers import/CLI, overlay íntegro | CI obrigatório |
| Imagem .img.xz + SHA-256 + XZ íntegro + teto de tamanho por placa | CI obrigatório |
| HW: boot, AP PU2PNY-V2, portal, Wi-Fi cliente/retorno, Ethernet quando aplicável, MMDVM | PENDENTE teste físico |
| Stage 4B: adaptação BusyBox de serviços/estado, painel completo ativo com rollback | BLOQUEADO até HW 4A |
| DMRGateway e DMR simplex/duplex | PENDENTE; não avançar antes do gate |
| YSF/D-Star/xombe/P25/NXDN | PENDENTE |
| Nextion ON7LDS/OLED | PENDENTE |

Gates não substituem hardware. Após CI verde, gravar cartão **separado** e
testar AP (SSID PU2PNY-V2, http://10.43.0.1), wizard, idioma, associação e IPv4,
senha inválida/recuperação, MMDVM sem regressão. Preservar a imagem anterior
e a configuração; rollback físico pelo cartão anterior.
