# PU2PNY-V2 Universal (Imagem Única 32 + 64 bits / Buildroot)

Continuação direta da linha Buildroot `pu2pny-v2-lean-stage3` → `stage4a`, sem fork de Pi-Star ou WPSD, unificando todas as correções de engenharia e trazendo o ecossistema completo MMDVM em **um único arquivo `.img.xz`**.

## Como o mesmo arquivo funciona em 32 bits (Pi Zero) e 64 bits (Pi 4 / Pi 3 / Zero 2 W / Pi 5)

A partição FAT32 de boot (`PU2PNYBOOT`) contém o conjunto multi-kernel Linux 6.6 LTS compilado da mesma revisão pinada do Buildroot (`raspberrypi/linux @ 576cc10e`):

- **Pi Zero / Pi Zero W (`[pi0]`, `[pi0w]`)**: carrega `kernel.img` (**32-bit ARMv6**) + `bcm2708-rpi-zero*.dtb`.
- **Pi 2 (`[pi2]`)**: carrega `kernel7.img` (**32-bit ARMv7**).
- **Pi 3 / Pi Zero 2 W / Pi 4 / CM4 / Pi 5 (`[pi02]`, `[pi3]`, `[pi4]`, `[pi5]`)**: carrega `kernel8.img` (**64-bit ARM64** com `CONFIG_COMPAT=y` para executar o userland universal ARMv6hf em alta velocidade e com suporte completo à RAM do Pi 4).
- Todos os módulos (`/lib/modules/*-v6`, `-v7`, `-v7l`, `-v8`), DTBs, overlays (`disable-bt.dtbo`) e firmwares Wi-Fi Broadcom (`43430` e `43455`) convivem no mesmo cartão SD.

## Erros corrigidos em relação ao Stage 3 / Stage 4A

1. **`MMDVM-Host.ini` compatível com upstream `g4klx/MMDVM-Host`**: corrigidas as chaves `UARTPort`, `UARTSpeed`, `RXFrequency`/`TXFrequency` em `[Modem]`, `MQTTLevel`, `[MQTT] Name=host` e `[DMR Network] GatewayAddress/GatewayPort/LocalAddress/LocalPort/Slot1/Slot2`.
2. **UART do modem livre no boot**: `config.txt` aplica `enable_uart=1` + `dtoverlay=disable-bt` + `gpu_mem=16`; `cmdline.txt` remove `console=ttyAMA0,115200` / `console=serial0,115200`; `S50pu2pny` cria `/dev/serial0 -> ttyAMA0`.
3. **Wi-Fi rápido + Wi-Fi backup + AP de recuperação + persistência no reboot**:
   - No boot tenta **Wi-Fi principal → Wi-Fi backup → AP `PU2PNY-V2` (`10.43.0.1`)**.
   - `pu2pny-net` valida handshake WPA real (`wpa_cli status` = `COMPLETED`), mantém `udhcpc` em daemon (renovação contínua de lease) e só confirma após IPv4 real.
   - Rollback automático para a rede anterior ou AP em caso de falha de senha/DHCP.
   - Ethernet (`eth0`) sobe a interface antes de ler `carrier` e tem prioridade sobre o Wi-Fi.
4. **mDNS nativo em Go (`pu2pny.local` e `pu2pny-v2.local`)**: sem D-Bus nem Avahi, sempre respondendo com o IPv4 ativo (Ethernet, Wi-Fi ou AP).
5. **OTA seguro sem brick no rollback**: `backupAndApply` salva permissões exatas em `.modes.json`, `restoreBackupAt` restaura modos originais e força `+x` em `/usr/local/bin/`, `/usr/local/sbin/` e `/etc/init.d/`; manifesto em cache de 5 min; `ca-certificates` incluído.
6. **Alinhamento completo Painel ↔ API**: `/api/wifi/scan` retorna `state:"ready"`, `rssi_dbm` numérico (corrige `dBm dBm`), `/api/network/wifi/profiles`, `/api/display/detection`, `/api/display/override`, `/api/hardware/scan`, `/api/aprs`, `/api/direct/*`, `/api/config/export`, `/api/config/import`, `operational-off/on`, `factory-reset` e proteção CSRF `Origin` em todos os POSTs.
7. **APRS `2pny-aprs-0.3.28.py`**: corrigido bug de arredondamento de `60.00` minutos em `fmt_lat`/`fmt_lon`.
8. **Logs em `tmpfs`** (`/var/log`, `/tmp`, `/run`) para baixo desgaste do cartão SD.

## Protocolos e Displays empacotados

- **Protocolos**: `MMDVM-Host`, `MMDVMCal`, `DMRGateway`, `YSFGateway`, `DGIdGateway`, `F4FXL/DStarGateway`, `P25Gateway`, `NXDNGateway`, `DAPNETGateway`, `M17Gateway`, `APRSGateway`, `FMGateway`, `xombe` (opt-in/OFF por padrão).
- **Displays (sem disputa de serial)**: `MMDVM-Display` (com `ArduiPi_OLED` para OLED I2C/SPI, Nextion via `Port=modem` MQTT ou USB, HD44780, LCDproc, TFTSurenoo) + `NextionDriver-pu2pny` (ON7LDS endurecido em `/run/2pny-nextiondriver/ttyNextionDriver`).

## Estado de validação

- **SW / CI**: testes unitários Go (`-race`), testes Python (APRS, config-tool, OTA), validação QEMU ARMv6 do Python alvo e checagens de ELF/fsck/SHA-256 executados no workflow `.github/workflows/v2-universal-release.yml`.
- **HW (bancada física)**: **PENDENTE** — validar boot, AP/Wi-Fi/backup, UART/RF e display na Pi Zero W e na Pi 4 após gravação da imagem gerada pelo GitHub Actions.
