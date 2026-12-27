# PU2PNY-V2 — R18 (27/12/2026)

Nível: **SW**. HW: **PENDENTE**.

- **DISPLAY-R18-1:** Nextion ligada na MMDVM com layout L3. O NextionDriver usava uma porta inexistente (`FD_SET(-1)`) e era encerrado ao iniciar. Visto no relatório do Dario (Pi 4, MMDVM_HS_Dual_Hat 1.5.2) e reproduzido em laboratório com a mesma mensagem.
- **DISPLAY-R18-2:** detecção da Nextion pela própria MMDVM (`connect` por `host/display-in`, resposta em `host/display-out`). O layout L3 é reconhecido pelo objeto `status`.
- **DISPLAY-R18-3:** identificação automática uma vez por partida, com o rádio ligado e sem ninguém falando. Corrige o layout se o desenho gravado for outro. Respeita quem desligou a tela.
- **P2P-R18-1:** a página Direct não faz chamada: nada chegava ao outro hotspot. O botão foi desativado e a página avisa que está em construção. Motor em `src/direct-core`, ainda fora do sistema.
- **PROTO-R18-1:** DMR XLX: a voz da rede fica bloqueada durante o aviso de conexão. Antes 81 quadros misturados, depois nenhum; a voz volta 10 ms após o aviso.
- **NET-R18-1:** vigia do roteador: Wi-Fi associado sem tráfego por cerca de 45 s é reconectado. Só age se o roteador já respondeu antes e o painel não está em uso.
- **NET-R18-2:** o nome `pu2pny.local` é reanunciado a cada 45 s e a página procura o hotspot também pelo último IP.
- **NET-R18-3:** diário da rede (`net-log.txt`) no relatório.
- **UI-R18-1:** aviso "Reiniciando o rádio" em todas as telas até conectar.
- **DATA-R18-1:** lista de servidores ao ligar, com aviso; o botão manual continua. RadioID no máximo 1 vez por dia.
- **RF-R18-1:** acesso Público, Semipúblico e Privado. Semipúblico usa `WhiteList` do MMDVM-Host: D-Star por indicativo, DMR por ID. YSF, P25, NXDN e M17 não têm lista no MMDVM-Host e ficam só com o dono.
- **UPDATE-R18-1:** decisão do Dario: quem já instalou recebe tudo por OTA. Por isso DMRGateway e NextionDriver corrigidos vão dentro do pacote (`rootfs-overlay/usr/local/bin`). Código das correções: `buildroot/v2-universal/patches/` (GPL-2.0).

Em aberto: a perda de contato após o primeiro Wi-Fi ("Failed to fetch") não foi reproduzida; as medidas NET-R18 cobrem as causas prováveis e o diário vai mostrar o motivo se repetir.

Teste na imagem real em Raspberry Pi Zero simulado: DMRGateway e NextionDriver novos permanecem ligados; o NextionDriver antigo encerra com o mesmo erro do relatório.
