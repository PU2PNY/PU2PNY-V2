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
- **UI-R20-2:** com só a placa MMDVM desligada, todas as telas dizem isso e oferecem Ligar o rádio. Botões separados: Desligar só o rádio e Desligar o hotspot. Ao ligar ou desligar o rádio, demora de resposta por até 40 s não vira aviso de queda.
- **PROTO-R20-1:** hora falada. O aviso antigo nunca chegou ao rádio: mandava pacotes `DSVT` direto ao MMDVM-Host, que só aceita `DSRP` vindos do dstargateway, e ignorava os 4 bytes `AMBE` do início do arquivo. Agora entra pela porta G2 (40000) do dstargateway, como o DGWTimeServer oficial. Laboratório com dstargateway e MMDVM-Host reais e placa simulada: 98 de 98 quadros de "São quinze horas" chegaram à placa, 0% de perda, sem ir ao refletor. Fica fora do histórico.
- **DATA-R20-2:** o fuso escolhido em Sistema só era anotado; o hotspot segue em UTC e a hora falada sairia 3 h adiantada. Agora a hora falada usa esse fuso. Sem escolha, o painel grava o fuso do navegador na primeira abertura; sem fuso, não fala a hora. O relógio das telas (Nextion/OLED) ainda usa UTC.
- **UI-R20-3:** Expert, Avisos no rádio: hora falada e indicativo em Morse com liga/desliga, idioma da voz e botão Ouvir a hora agora (`voice.json`, `/api/voice`).
- **DATA-R20-1:** todos os áudios oficiais: DMR 11 idiomas, D-Star 11 (hora em 6), P25 e NXDN 10, M17 9. O YSF não tem. O dstargateway não conhece português e cairia no inglês; a gravação portuguesa é entregue com o nome que ele procura.

Reversão: a versão anterior regenera o `MMDVM-Host.ini` sem `RSSIMappingFile`.
