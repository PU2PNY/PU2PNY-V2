# PU2PNY-V2 para Orange Pi — Investigação de Hardware e Guia Completo

## 1. Qual placa Orange Pi é usada em hotspots MMDVM?

Na prática do radioamadorismo digital (MMDVM / JumboSpot / Pi-Star / WPSD, especialmente no Brasil), existem **três modelos reais** de Orange Pi usados em hotspots, divididos em duas gerações:

| Prioridade | Modelo | SoC / Arquitetura | Memória | Header GPIO | Rede | Papel no mundo MMDVM |
|---|---|---|---|---|---|---|
| **#1 Clássica (maior base instalada)** | **Orange Pi Zero / Orange Pi Zero LTS (v1.5)** | Allwinner **H2+** (ou H3) · ARMv7 32-bit Quad-Core Cortex-A7 | 256 MB / 512 MB DDR3 | **26 pinos** (compatível com os 26 primeiros pinos do RPi) | **Ethernet 100M** + **Wi-Fi XR819** | **A placa Orange Pi #1 histórica de hotspots** (imagem oficial `Pi-Star_OPiZero` e JumboSpot/MMDVM no Brasil). Ficou órfã quando o WPSD encerrou suporte em 2025. |
| **#2 Moderna (formato RPi Zero 2W)** | **Orange Pi Zero 2W** | Allwinner **H618** · ARM64 64-bit Quad-Core Cortex-A53 | 1 / 1.5 / 2 / 4 GB LPDDR4 | **40 pinos** (mesmo tamanho 65×30 mm e encaixe do RPi Zero 2W) | **Wi-Fi 5 + BT 5.0 (Unisoc UWE5622)** | **Substituta moderna direta do Raspberry Pi Zero 2W** em montagens novas: encaixa direto em HATs MMDVM Simplex/Duplex e nos mesmos gabinetes. |
| **#3 Moderna com RJ45 (26 pinos)** | **Orange Pi Zero 3** | Allwinner **H618** · ARM64 64-bit Quad-Core Cortex-A53 | 1 / 1.5 / 2 / 4 GB LPDDR4 | **26 pinos** + USB-A | **Ethernet Gigabit** + **Wi-Fi 5 (Unisoc UWE5622)** | Sucessora direta da Orange Pi Zero LTS para quem quer cabo RJ45 nativo + Wi-Fi 5 + 64-bit. |

> **Por que cada placa Orange Pi tem sua própria imagem `.img`?**
> Diferente do Raspberry Pi (onde `bootcode.bin`/`start.elf` lê `config.txt` na partição FAT e escolhe o kernel), nos chips Allwinner o BootROM carrega o **U-Boot SPL (`u-boot-sunxi-with-spl.bin`) no setor RAW de 8 KiB do cartão SD**, com inicialização de DRAM específica de cada placa (DDR3 H2+ vs LPDDR4 Zero 2W vs LPDDR4 Zero 3). Por isso o PU2PNY-V2 gera **3 imagens dedicadas** compartilhando **100% do mesmo sistema R25**.

---

## 2. Mapeamento de Pinos e Periféricos por Placa (já pré-configurado no PU2PNY-V2)

O script `S50pu2pny` detecta automaticamente a placa via `/proc/device-tree/compatible`, cria o symlink `/dev/serial0` apontando para o UART do header do HAT MMDVM, carrega o driver Wi-Fi e I2C corretos e exporta `PU2PNY_I2C_DEV` para o display OLED.

| Placa | Pinos 8 (TX) / 10 (RX) — Modem MMDVM | Symlink criado | Pinos 3 (SDA) / 5 (SCL) — OLED SSD1306/SH1106 | Driver Wi-Fi onboard | Console serial de debug |
|---|---|---|---|---|---|
| **Orange Pi Zero / LTS** | `UART1` (`PG6`/`PG7`) → `/dev/ttyS1` | `/dev/serial0 -> ttyS1` | `I2C0` (`PA11`/`PA12`) → `/dev/i2c-0` | `xradio_wlan` (XR819) | Conector separado 3 pinos (`UART0`) |
| **Orange Pi Zero 2W** | `UART0` (`PH0`/`PH1`) → `/dev/ttyS0` | `/dev/serial0 -> ttyS0` | `I2C1` (`PI7`/`PI8`) → `/dev/i2c-1` | `uwe5622_bsp_sdio` + `sprdwl_ng` | **Desligado** em `extlinux.conf` e DTS para não interferir no MMDVM |
| **Orange Pi Zero 3** | `UART5` (`PH2`/`PH3`) → `/dev/ttyS5` | `/dev/serial0 -> ttyS5` | `I2C3` (`PH4`/`PH5`) → `/dev/i2c-3` | `uwe5622_bsp_sdio` + `sprdwl_ng` | Conector separado 3 pinos (`UART0`) |

### Displays suportados
- **OLED I2C (0.96" SSD1306 / 1.3" SH1106):** `pu2pny-arduipi-oled` recebeu o patch `0001-linux-i2c-non-bcm-support.patch` para operar 100% via Linux `/dev/i2c-*` sem tentar `mmap(/dev/mem)` de registradores Broadcom BCM2835.
- **Nextion (Modem / USB-TTL):** `MMDVM-Display` (com correção `bkcmd=0`) e `NextionDriver-pu2pny` (com guarda single-owner incluindo `/dev/ttyS0`, `/dev/ttyS1`, `/dev/ttyS5` e `/dev/serial0`).
- **Simultâneo Nextion + OLED I2C** e **LEDs de status da placa** (pulso `heartbeat` automático no LED verde/vermelho da Orange Pi).

---

## 3. Tudo que vem integrado (paridade R25)

- **Protocolos completos:** DMR (`DMRGateway` com correção de voz XLX sem mistura), D-Star (`dstargateway` + correção RSSI), YSF/C4FM + FCS + DG-ID, P25, NXDN, M17, POCSAG/DAPNET, FM, APRS/D-PRS (`2pny-aprs`), Direct P2P entre hotspots e `xombe` (opt-in).
- **Rede e Primeiro Acesso:** Ethernet DHCP prioritário (Zero/LTS e Zero 3), AP de recuperação `PU2PNY-V2` (`10.43.0.1`) via `hostapd` + `dnsmasq`, failover Wi-Fi primário/backup, mDNS `pu2pny-v2.local`, e fallback para dongles Wi-Fi USB comuns (`rtl8xxxu`, `rt2800usb`, `mt7601u`).
- **Atualizações OTA seguras por arquitetura:**
  - Orange Pi Zero / LTS (ARMv7): canal `v2-orangepi-armv7-ota`
  - Orange Pi Zero 2W e Zero 3 (ARM64): canal `v2-orangepi-arm64-ota`
  - Nunca mistura binários ARMv6 do Raspberry Pi com Orange Pi ARMv7/ARM64.

---

## 4. Como gravar no cartão microSD

1. Baixe a imagem da **sua placa exata** na aba Releases (`pu2pny-v2-orangepi-rXX`):
   - **Orange Pi Zero / Zero LTS:** `pu2pny-v2-orangepi-zero-*.img.zip` (ou `.img.xz`)
   - **Orange Pi Zero 2W:** `pu2pny-v2-orangepi-zero2w-*.img.zip` (ou `.img.xz`)
   - **Orange Pi Zero 3:** `pu2pny-v2-orangepi-zero3-*.img.zip` (ou `.img.xz`)
2. Grave no microSD (4 GB+ Classe 10) com **Rufus** (Windows) ou **Balena Etcher** (Windows/Linux/macOS).
3. Insira na Orange Pi e ligue com fonte 5V/2A estável.
4. Conecte-se ao Wi-Fi **`PU2PNY-V2`** (ou acesse pela Ethernet em `http://pu2pny-v2.local/` ou pelo IP do roteador) para concluir o assistente inicial.

---

## 5. Estado de Validação

- **DOC / SW / CI:** Código, patches DTS/OLED, testes Go (`go test -race`), testes Python, staging multi-arquitetura e build Buildroot automatizada em `.github/workflows/v2-orangepi-release.yml`.
- **HW (bancada física):** **Pendente** até teste em placa física Orange Pi Zero LTS, Orange Pi Zero 2W e Orange Pi Zero 3 com HAT MMDVM_HS, Wi-Fi AP/STA e OLED/Nextion.
