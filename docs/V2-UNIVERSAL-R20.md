# PU2PNY-V2 — R20 (28/12/2026)

Nível: **SW**. HW: **PENDENTE** (sinal, D-Star e DMR TX/RX, Nextion).

- **UI-R20-1:** o botão de menu não fazia nada em tela larga (`.btn` vencia `.menu-btn`). Agora recolhe e abre, e lembra a escolha.
- **LIVE-R20-1:** sinal recebido. O `MMDVM-Host.ini` não tinha `RSSIMappingFile`, então toda leitura virava zero. O firmware MMDVM_HS envia o valor em dBm sem o sinal de menos (`CIO::readRSSI`). Valores acima de 140 (placas com leitura analógica) ficam sem leitura.
- **RF-R20-1:** MMDVM-Host com a correção oficial `83bb6b0`. Ligar o sinal no original causa divisão por zero no fim de algumas transmissões D-Star. Simulado com placa falsa: original encerra (SIGFPE) com 64 e 127 quadros; corrigido passa em 12 tamanhos. O sinal só é ligado se existir `/etc/pu2pny/mmdvm-host-rssi`, instalado junto do programa corrigido.
- **LIVE-R20-2:** TX mostra a potência ajustada (`RFLevel`). A placa não mede o sinal que chega ao rádio.
- **LIVE-R20-3:** o quadro Destino mostrava o módulo salvo na configuração. Agora: módulo real do refletor (D-Star), TG (DMR), DG-ID (C4FM).
- **LIVE-R20-4:** letra do indicativo D-Star. O JSON do MMDVM-Host corta no primeiro espaço; a letra vem da linha de registro publicada antes.
- **DISPLAY-R20-1:** a tela preta com linhas é a abertura do NextionDriver ("NextionDriver", "1.26", "Started") e só existe no L3. Na simulação, L2 vai direto à tela de espera e atualiza. Ao aplicar, a Nextion passa a mostrar layout e modelo por 5 s, e o relatório registra se ela respondeu.
- **NET-R20-1:** DMR: 3 de 6 chamadas da rede com 3% ou mais de perda aumentam a proteção (Jitter) para 600 ms. Só salva: vale na próxima partida do rádio, que nunca é reiniciado por isso (decisão do Dario: sistema sempre ativo). Pacote que não chegou não pode ser recuperado.

Reversão: a versão anterior regenera o `MMDVM-Host.ini` sem `RSSIMappingFile`.
