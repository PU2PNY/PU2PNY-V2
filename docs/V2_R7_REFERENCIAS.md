# Pesquisa de referências para a R7

Amostra: 12 resultados por consulta, 60 no total. O GitHub retornou 5.490 resultados para Raspberry Pi Zero, 429 para MMDVM, 6.844 para Pi-Star, 129 para WPSD e 15 para SharkRF na consulta de metadados. Os resultados incluem nomes semelhantes e podem se sobrepor. A triagem abaixo é por projeto, com leitura de documentação e arquivos relevantes para os candidatos selecionados.

## Aplicação na R7

- Rede: a documentação do Raspberry Pi Imager distingue preparação de perfil e aplicação no boot. Na V2, a rede continua sendo cadastrada pelo AP. A R7 gera uma chave WPA/WPA2 no formato de PSK hexadecimal a partir da senha e aceita PSK hexadecimal já fornecida. O SSID é codificado sem ambiguidades de aspas. [Raspberry Pi Imager](https://github.com/raspberrypi/rpi-imager/blob/main/doc/os_customisation_formats.md)
- Diagnóstico: Pi-Star separa supervisão de rádio e atualização de catálogos. A documentação do openSPOT separa a API de controle e o transporte de rádio. A R7 aplica essa separação ao relatório local, com estado de autenticação, DHCP, rota, mDNS, modem e gateways, usando somente ferramentas presentes na imagem. [Pi-Star watchdog](https://github.com/AndyTaylorTweet/Pi-Star_Binaries_sbin/blob/master/pistar-watchdog) · [openSPOT API](https://github.com/sharkrf/osp-http-api)
- A R7 preserva MMDVMHost, gateways e a recuperação do AP da V2. O arquivo `PU2PNY-BOOT.TXT` apresenta estados predefinidos. Credenciais, SSID doméstico, indicativos e logs brutos ficam fora dele. [Implementação R7](https://github.com/PU2PNY/PU2PNY-V2/commit/80a9a6337ec329bccc91729fce186d37a4c5f67b)
- Catálogos e displays: os formatos de DMR, D-STAR e YSF do Pi-Star e WPSD servem para comparar a compatibilidade do cache da V2. Os layouts Nextion servem para mapear tamanhos e modelos em bancada. Adoção de listas de terceiros depende de origem e licença. Adoção de layouts depende do HMI e do controlador serial. [Atualizador Pi-Star](https://github.com/AndyTaylorTweet/Pi-Star_Binaries_sbin/blob/master/HostFilesUpdate.sh) · [WPSD HostFiles](https://github.com/airphel/WPSD-HostFiles) · [WPSD Nextion](https://github.com/N3t4Ds/WPSD_Nextion)
- Kernel e boot: usar kernel, firmware e DTBs compatíveis com cada Raspberry Pi, mantendo a revisão que a base Buildroot usa até uma atualização controlada. [Kernel Raspberry Pi](https://github.com/raspberrypi/linux) · [Firmware Raspberry Pi](https://github.com/raspberrypi/firmware)

## Triagem por projeto

### Raspberry Pi Zero

- Fora do escopo de rádio digital. [RoganDawes/P4wnP1](https://github.com/RoganDawes/P4wnP1)
- Terminal portátil para Zero 2 W. Display e placa diferentes do alvo. [ZitaoTech/Hackberry-Pi_Zero](https://github.com/ZitaoTech/Hackberry-Pi_Zero)
- Instalação de Node.js. O firmware atual serve arquivos estáticos. [audstanley/NodeJs-Raspberry-Pi](https://github.com/audstanley/NodeJs-Raspberry-Pi)
- Robótica FPV. [CoretechR/ZeroBot](https://github.com/CoretechR/ZeroBot)
- Fora do escopo de rádio digital. [wismna/HackPi](https://github.com/wismna/HackPi)
- MicroPython bare metal. O firmware usa Linux. [boochow/micropython-raspberrypi](https://github.com/boochow/micropython-raspberrypi)
- Exemplos bare metal. Referência de estudo, sem reaproveitamento de código na imagem. [dwelch67/raspberrypi-zero](https://github.com/dwelch67/raspberrypi-zero)
- Mineração. Fora do escopo. [demogorgonz/RaspberryPi-CPUMiner](https://github.com/demogorgonz/RaspberryPi-CPUMiner)
- Instalação de Node e versões antigas. Sem dependência de execução na V2. [sdesalas/node-pi-zero](https://github.com/sdesalas/node-pi-zero)
- Teclado programável. Fora do escopo. [pimoroni/keybow-firmware](https://github.com/pimoroni/keybow-firmware)
- Acessório opcional de alimentação. Avaliação separada para hardware compatível. [PiSugar/PiSugar](https://github.com/PiSugar/PiSugar)
- Assinador Bitcoin. Fora do escopo. [SeedSigner/seedsigner](https://github.com/SeedSigner/seedsigner)

### MMDVM

- Firmware do modem. Consultar capacidades e documentação por modelo, sem regravar o modem automaticamente. [g4klx/MMDVM](https://github.com/g4klx/MMDVM)
- Núcleo de rádio já empacotado na V2. Preservar configurações e testar DMR simplex TX/RX. [g4klx/MMDVM-Host](https://github.com/g4klx/MMDVM-Host)
- Referência para identificar modems MMDVM_HS e capacidades por firmware. [juribeparada/MMDVM_HS](https://github.com/juribeparada/MMDVM_HS)
- Referência de duplex. Adoção depende de placa e teste em bancada. [phl0/MMDVM_HS_Dual_Hat](https://github.com/phl0/MMDVM_HS_Dual_Hat)
- Cross-mode opcional. Verificar compatibilidade de modos, codecs e uso de CPU. [juribeparada/MMDVM_CM](https://github.com/juribeparada/MMDVM_CM)
- Gateway DMR já presente. Preservar comportamento de redes e regras de encaminhamento. [g4klx/DMRGateway](https://github.com/g4klx/DMRGateway)
- Referência de placas HAT e serial do Zero. [mathisschmieder/MMDVM_HS_Hat](https://github.com/mathisschmieder/MMDVM_HS_Hat)
- Calibração opcional para bancada. Exige operação manual, condição RF válida e modem confirmado. [g4klx/MMDVMCal](https://github.com/g4klx/MMDVMCal)
- Painel arquivado. Referência de apresentação e atividade recente. [dg9vh/MMDVMHost-Dashboard](https://github.com/dg9vh/MMDVMHost-Dashboard)
- Referência de modelos e layouts. Verificar licença de cada recurso e compatibilidade HMI antes de distribuir. [WA6HXG/MMDVM-Nextion-Screen-Layouts](https://github.com/WA6HXG/MMDVM-Nextion-Screen-Layouts)
- Instalação Debian Jessie arquivada. Dependências incompatíveis com a base Buildroot. [N4IRS/MMDVM-Install](https://github.com/N4IRS/MMDVM-Install)
- Referência de empacotamento por função. Receitas OpenWrt não são executáveis na V2. [lazywalker/mmdvm-openwrt](https://github.com/lazywalker/mmdvm-openwrt)

### Pi-Star

- Painel Pygame para outro uso. [tobykurien/rpi_lcars](https://github.com/tobykurien/rpi_lcars)
- Projeto sem vínculo com hotspots. [lw0129-jj/PiggyPhone.JJ-STAR](https://github.com/lw0129-jj/PiggyPhone.JJ-STAR)
- Piloto automático Pixhawk. [JcZou/StarryPilot](https://github.com/JcZou/StarryPilot)
- Software automotivo. [StarPilotHQ/StarPilot](https://github.com/StarPilotHQ/StarPilot)
- Exercício de arte em pixels. [udacity/project-pixel-art-maker-starter](https://github.com/udacity/project-pixel-art-maker-starter)
- Gestos de mouse no Windows. [Star-Pie/StarPie](https://github.com/Star-Pie/StarPie)
- Scripts de manutenção e catálogos. Usar como referência de atualização de listas e estado de serviço, sem transplantar binários. [AndyTaylorTweet/Pi-Star_Binaries_sbin](https://github.com/AndyTaylorTweet/Pi-Star_Binaries_sbin)
- Modelo de aplicação web com dependências externas ao hotspot. [pinecone-io/pinecone-vercel-starter](https://github.com/pinecone-io/pinecone-vercel-starter)
- Referência de fluxo e suporte. Manter o frontend leve próprio. [AndyTaylorTweet/Pi-Star_DV_Dash](https://github.com/AndyTaylorTweet/Pi-Star_DV_Dash)
- Ferramenta de modelagem de objetivos. [jhcp/piStar](https://github.com/jhcp/piStar)
- Kits genéricos de Raspberry Pi. [Freenove/Freenove_Ultimate_Starter_Kit_for_Raspberry_Pi](https://github.com/Freenove/Freenove_Ultimate_Starter_Kit_for_Raspberry_Pi)
- Modelo de páginas web. Sem integração. [StartBootstrap/startbootstrap-full-width-pics](https://github.com/StartBootstrap/startbootstrap-full-width-pics)

### WPSD

- SDK Android para WordPress. [SK8-PTY-LTD/WPSDK_Android](https://github.com/SK8-PTY-LTD/WPSDK_Android)
- Espelho do dashboard. Referência de fluxos, sujeita à confirmação de licença e origem. [ytlzq0228/W0CHP-PiStar-Dash](https://github.com/ytlzq0228/W0CHP-PiStar-Dash)
- Espelho de catálogos. Conferir procedência/licença de cada arquivo antes de redistribuir. [airphel/WPSD-HostFiles](https://github.com/airphel/WPSD-HostFiles)
- Referência de integração Home Assistant e estado da última comunicação. Módulo futuro. [rodgrech/WPSD-home-assistant](https://github.com/rodgrech/WPSD-home-assistant)
- Aplicação de gestão de dados, sem componente de rádio. [merchantai/WPSDataManagement](https://github.com/merchantai/WPSDataManagement)
- Referência de tamanhos e variantes Nextion. HMI/TFT só com compatibilidade confirmada e aplicação opcional. [N3t4Ds/WPSD_Nextion](https://github.com/N3t4Ds/WPSD_Nextion)
- Espelho do instalador. Sistema e pacotes diferentes do Buildroot. [ytlzq0228/W0CHP-PiStar-Installer](https://github.com/ytlzq0228/W0CHP-PiStar-Installer)
- Espelho de binários. Exige confirmação de origem, ABI e licença. [ytlzq0228/W0CHP-PiStar-bin](https://github.com/ytlzq0228/W0CHP-PiStar-bin)
- Aplicativo para documentos. [Ashley2222222/WPSDemo](https://github.com/Ashley2222222/WPSDemo)
- Espelho de scripts de sistema. Referência com dependências diferentes. [ytlzq0228/W0CHP-PiStar-sbin](https://github.com/ytlzq0228/W0CHP-PiStar-sbin)
- Tela auxiliar independente. Candidato a acessório opcional. [iz7zak/WPSD_Companion](https://github.com/iz7zak/WPSD_Companion)
- Integração Home Assistant. Fora do núcleo R7. [EthicalHat/WPSD-in-home-assistant](https://github.com/EthicalHat/WPSD-in-home-assistant)

### SharkRF

- Servidor do protocolo IP Connector. Candidato a módulo separado se houver openSPOT para teste. [sharkrf/srf-ip-conn-srv](https://github.com/sharkrf/srf-ip-conn-srv)
- Referência de interoperabilidade por UDP. Depende do protocolo e equipamento compatível. [sharkrf/srf-ip-conn](https://github.com/sharkrf/srf-ip-conn)
- Cliente Python da API openSPOT. Referência de uso, sem dependência no sistema. [battlehax/shark-py](https://github.com/battlehax/shark-py)
- Atualizador de equipamento SharkRF. Fora do caminho de atualização da V2. [sharkrf/srf-fwu](https://github.com/sharkrf/srf-fwu)
- Ferramentas utilitárias openSPOT. Referência, sem integração. [oh7nfc/srf-osp-utility](https://github.com/oh7nfc/srf-osp-utility)
- Descrição insuficiente para confirmar compatibilidade. [dblackmanwells/G1WXC](https://github.com/dblackmanwells/G1WXC)
- Variação do cliente Python. Referência, sem integração. [kf7eel/shark-py](https://github.com/kf7eel/shark-py)
- Instalação automatizada do servidor para Pi 3. Sem evidência de compatibilidade ARMv6. [VE3OY/srf-ip-conn-srv](https://github.com/VE3OY/srf-ip-conn-srv)
- Descrição insuficiente para confirmar compatibilidade. [17classdeveloper-design/SharkRFRadio](https://github.com/17classdeveloper-design/SharkRFRadio)
- Exemplo de descoberta mDNS em macOS. O firmware já usa Avahi. [n2ape/sharkrf-link-macos](https://github.com/n2ape/sharkrf-link-macos)
- Painel Phoenix para openSPOT. Dependências e API distintas. [tonyc/openspot_live](https://github.com/tonyc/openspot_live)
- Envio de SMS via Node-RED e openSPOT. Candidato opcional para integração externa. [JayGe/node-red-contrib-openspotsms](https://github.com/JayGe/node-red-contrib-openspotsms)
