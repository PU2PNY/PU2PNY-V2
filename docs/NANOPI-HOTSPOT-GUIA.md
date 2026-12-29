# PU2PNY-V2 para NanoPi — Guia Completo de Hotspot MMDVM

Versão dedicada do **PU2PNY-V2 (Buildroot)** para as placas **FriendlyARM / FriendlyElec NanoPi** usadas em hotspots digitais MMDVM, mantendo o sistema ultraleve (~23–40 MB compactado), boot rápido, zero gravação excessiva no cartão microSD e **100% de paridade** com o PU2PNY-V2 do Raspberry Pi.

## 1. Placas NanoPi suportadas

Por limitação de hardware do BootROM Allwinner (cada SoC e placa exige seu próprio bootloader U-Boot SPL no offset 8 KiB do cartão), o release oferece uma imagem pronta para cada modelo de hotspot NanoPi:

| Placa | SoC / Arquitetura | Modem MMDVM | OLED I2C | Rede / Wi-Fi | Canal OTA |
|---|---|---|---|---|---|
| **NanoPi NEO** | Allwinner H3 (ARMv7 32-bit) | UART1 (`/dev/ttyS1`) + UART2 (`/dev/ttyS2`) | I2C0 (`/dev/i2c-0`) | Ethernet 100M + USB Wi-Fi (`rtl8xxxu`, `rt2800usb`, `mt7601u`) | `v2-nanopi-armv7-ota` |
| **NanoPi NEO Air** | Allwinner H3 (ARMv7 32-bit) | UART1 (`/dev/ttyS1`) + UART2 (`/dev/ttyS2`) | I2C0 (`/dev/i2c-0`) | **AP6212 Wi-Fi integrado** (BCM43430 `brcmfmac` + NVRAM 26 MHz) | `v2-nanopi-armv7-ota` |
| **NanoPi NEO2** | Allwinner H5 (ARM64 64-bit) | UART1 (`/dev/ttyS1`) + UART2 (`/dev/ttyS2`) | I2C0 (`/dev/i2c-0`) | **Ethernet Gigabit** + USB Wi-Fi | `v2-nanopi-arm64-ota` |
| **NanoPi NEO Plus2** | Allwinner H5 (ARM64 64-bit) | UART1 (`/dev/ttyS1`) + UART2 (`/dev/ttyS2`) | I2C0 (`/dev/i2c-0`) | **Ethernet Gigabit + AP6212 Wi-Fi integrado** | `v2-nanopi-arm64-ota` |

## 2. Pinagem do Conector (24 pinos CON1) — MMDVM & OLED

Todos os modelos da família NanoPi NEO compartilham a mesma pinagem compatível com os primeiros 24 pinos do Raspberry Pi:

- **Pinos 1 / 2 / 4 / 6 / 9 / 14 / 20:** Alimentação 3.3 V, 5 V e GND.
- **Pinos 3 / 5 (`PA12` SDA / `PA11` SCL → `/dev/i2c-0`):** Display **OLED I2C** (SSD1306 / SH1106, `ArduiPi_OLED` nativo Linux I2C).
- **Pinos 8 / 10 (`PG6` TX / `PG7` RX → `/dev/ttyS1` = `/dev/serial0`):** **MMDVM_HS HAT** padrão (Simplex ou Dual/Duplex).
- **Pinos 11 / 13 (`PA0` TX / `PA1` RX → `/dev/ttyS2`):** Placas dedicadas **Repeater Builder STM32-DVM-NanoPi** (detectadas automaticamente quando o modem não responde em `ttyS1`, ou selecionáveis no modo Expert).
- **Pinos 19 / 21 / 23 / 24 (`SPI0` → `/dev/spidev0.0`):** Displays SPI/TFT.
- **USB Host (`/dev/ttyACM0`, `/dev/ttyUSB0`):** Modems MMDVM USB (ZUMspot USB, LibreKit, DVMEGA USB) e telas **Nextion** via adaptador USB-TTL (CH341, CP210x, FTDI, PL2303).
- **Console Debug (`UART0` / `/dev/ttyS0`):** Isolado no header separado de 4 pinos — nunca interfere no modem MMDVM.

## 3. O que vem incluso (paridade completa R25)

- **Kernel Linux 6.6.44 + U-Boot v2024.04 + ATF `lts-v2.10.5` (H5)** compilados nativamente em Buildroot `2024.11.3`.
- **Todos os modos e gateways MMDVM:** `MMDVM-Host`, `DMRGateway`, `YSFGateway`, `DGIdGateway`, `dstargateway` (D-Star), `P25Gateway`, `NXDNGateway`, `DAPNETGateway` (POCSAG), `M17Gateway`, `APRSGateway`, `FMGateway`, `MMDVMCal`, `xombe-xc`.
- **Displays completos:** `MMDVM-Display` + `ArduiPi_OLED` (I2C Linux nativo em `/dev/i2c-0`) + `NextionDriver-pu2pny` (ON7LDS) + `LCDproc`.
- **Painel Web PU2PNY-V2 (`pu2pnyd` + Preact SPA):** acesso em `http://pu2pny-v2.local` ou pelo IP da placa; Wi-Fi AP de recuperação `PU2PNY-V2` (em placas com Wi-Fi integrado ou dongle USB) e Ethernet DHCP prioritário.
- **OTA isolado por arquitetura:** placas 32-bit atualizam via `v2-nanopi-armv7-ota` e placas 64-bit via `v2-nanopi-arm64-ota`, preservando todas as configurações do operador.

## 4. Como gravar no cartão microSD

1. Baixe a imagem da sua placa no Release `pu2pny-v2-nanopi-r25`:
   - **Windows (Rufus):** use o arquivo `.img.zip`.
   - **Balena Etcher / Linux / macOS:** use o arquivo `.img.xz` (mais compacto, CRC32) ou `.img.zip`.
2. Grave no cartão microSD (4 GB ou maior), insira na NanoPi e ligue com fonte 5 V / 2 A estável.
3. No primeiro boot:
   - **Com cabo de rede (NEO / NEO2 / NEO Plus2):** conecte o cabo Ethernet e acesse `http://pu2pny-v2.local` (ou o IP atribuído pelo roteador).
   - **Sem cabo (NEO Air / NEO Plus2 / USB Wi-Fi):** conecte-se à rede Wi-Fi `PU2PNY-V2` e abra `http://192.168.4.1` para configurar o Wi-Fi e o indicativo.

## 5. Estado de validação

- **SW/CI:** validado (compilação nativa Buildroot ARMv7/ARM64, verificação ELF de todos os 16 binários, verificação de DTB com `dtc`, verificação QEMU do Python 3 + SSL + helpers, testes unitários Go e Python).
- **HW (bancada física):** pendente de teste em placa NanoPi real pelo operador.
