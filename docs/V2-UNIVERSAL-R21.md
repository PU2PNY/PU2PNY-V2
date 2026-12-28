# PU2PNY-V2 — R21 (28/12/2026)

Nível: **SW**. HW: **PENDENTE**.

- **PROTO-R21-1:** troca de modo pelo rádio do dono, depois de soltar o PTT. D-Star: UR `DMR`, `DSTAR`, `C4FM`, `P25`, `NXDN`. DMR: chamada privada 9001 a 9005. P25 e NXDN: TG 9001 a 9005. C4FM: DG-ID 91 a 95 (99 continua desligando o hotspot). POCSAG, FM e M17 ficam fora porque não haveria volta pelo rádio.
- **PROTO-R21-2:** nove memórias de servidor, de qualquer modo (`memories.json`, 0600, senha nunca vai ao painel). D-Star `MEM1` a `MEM9`; DMR privada e TG P25/NXDN 9011 a 9019; C4FM DG-ID 81 a 89.
- **UI-R21-1:** passo a passo e comandos de cada protocolo ao passar o mouse ou tocar no "i", em Modos e em Comandos pelo rádio.
- **PROTO-R21-3:** a troca espera 1,5 s de silêncio e nunca corta uma conversa. Chamar a memória que já está em uso e conectada não reinicia o rádio.
- **SEC-R21-1:** só o indicativo ou o ID do dono, e só pelo lado do rádio. Pode ser desligado em Protocolos. Quem copiar o indicativo do dono consegue comandar: o rádio amador não tem senha.
- **Já existia nos programas oficiais, agora documentado no painel:** D-Star `XLX026DL`, U e E; DMR XLX 64000 a 64026 e 68nnn; C4FM DG-ID 10 a 35 em XLX.
- **DISPLAY-R21-1:** tempo de tela ligada (10 min, 30 min, 1 h, sempre) para Nextion e OLED, contado da última conversa, sem reiniciar o rádio. Nextion: `dim=0`; OLED: comandos 0xAE/0xAF. Com a tela apagada, o painel não responde às consultas do MMDVM-Display, porque cada resposta redesenha e acende. Padrão: sempre ligada. Simulado com MMDVM-Display e NextionDriver reais; OLED não simulada.
- **DISPLAY-R21-2:** a lista da Nextion mostra só ON7LDS L3 e L2. Quem já usa G4KLX continua funcionando.
- **UPDATE-R21-1:** Expert mostra a versão instalada e a publicada (R21 e código). Fonte única: `revisao` em `ota-notas.json`, usada também no nome da imagem.
- **NET-R21-1:** Expert, Rede e acesso SSH: IP do hotspot, comando SSH, e atalho Ver meu IP no Terminal.
