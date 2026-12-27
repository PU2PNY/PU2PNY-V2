# PU2PNY-V2 Universal — R14 (27/12/2026)

Nível: **SW**. HW: **PENDENTE**. Nenhum arquivo de rádio mudou.

- **LIVE-R14-1:** coluna Perfil no Ao Vivo e no Histórico, com ícones para QRZ.com, RadioID.net e aprs.fi do operador.
- **REL-R14-1:** imagem nova `pu2pny-v2-universal-r14` com tudo da R12 à R14.
- **UPDATE-R14-1 (verificado em SW):** o pacote OTA é completo, não incremental. Aplicado direto sobre R5 a R12: aceito em todas. Ficam fora da OTA: kernel, `config.txt`, `fstab` e os binários MMDVM. Por isso, imagens anteriores à R6 com Nextion precisam ser regravadas (correção do MMDVM-Display).
