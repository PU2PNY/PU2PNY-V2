<div align="center">

# PU2PNY-V2

**Sistema de hotspot digital para radioamadores · versão oficial**

Grave o cartão, ligue o hotspot e configure tudo pelo celular ou computador.

[**Baixar**](https://darionunes.com.br/pu2pny-v2/) ·
[Como instalar](https://darionunes.com.br/pu2pny-v2/como-instalar/) ·
[Placas compatíveis](https://darionunes.com.br/pu2pny-v2/placas-compativeis/) ·
[Dúvidas](https://darionunes.com.br/pu2pny-v2/duvidas/) ·
[Suporte](#suporte)

<img src="imagens/ao-vivo.jpg" alt="Página Ao Vivo do painel PU2PNY-V2" width="900">

</div>

## O que ele faz

- **Modos digitais:** DMR, D-Star e C4FM/YSF, além de P25, NXDN, POCSAG e FM, conforme a sua placa MMDVM e o seu rádio.
- **Ao Vivo:** quem está falando, de onde, por qual servidor e com qual qualidade de sinal.
- **Direct:** conversa por voz e texto entre hotspots PU2PNY-V2, em particular ou em grupo de até 5 pessoas.
- **APRS:** mapa, posição da estação e mensagens.
- **Telas:** Nextion e OLED.
- **Controle de acesso:** hotspot público, semipúblico ou privado.
- **Três idiomas:** português, inglês e espanhol.
- **Atualização pelo painel:** sem gravar o cartão de novo.

## Baixar

Escolha a imagem **exata** da sua placa. Os botões entregam sempre a versão mais nova.

| Placa | Imagem |
|---|---|
| Raspberry Pi Zero, Zero W, Zero 2 W, 2, 3, 4 e 5 | [Baixar .zip](https://darionunes.com.br/baixar/pu2pny-v2.img.zip) · [Baixar .xz](https://darionunes.com.br/baixar/pu2pny-v2.img.xz) |
| Orange Pi Zero e Zero LTS * | [Baixar .zip](https://darionunes.com.br/baixar/pu2pny-v2-orangepi-zero.img.zip) |
| Orange Pi Zero 2W * | [Baixar .zip](https://darionunes.com.br/baixar/pu2pny-v2-orangepi-zero2w.img.zip) |
| Orange Pi Zero 3 * | [Baixar .zip](https://darionunes.com.br/baixar/pu2pny-v2-orangepi-zero3.img.zip) |
| NanoPi NEO * | [Baixar .zip](https://darionunes.com.br/baixar/pu2pny-v2-nanopi-neo.img.zip) |
| NanoPi NEO Air * | [Baixar .zip](https://darionunes.com.br/baixar/pu2pny-v2-nanopi-neo-air.img.zip) |
| NanoPi NEO2 * | [Baixar .zip](https://darionunes.com.br/baixar/pu2pny-v2-nanopi-neo2.img.zip) |
| NanoPi NEO Plus2 * | [Baixar .zip](https://darionunes.com.br/baixar/pu2pny-v2-nanopi-neo-plus2.img.zip) |

\* Versão oficial, com confirmação em placa real em andamento.

As versões e os códigos SHA-256 para conferir o arquivo estão em [Releases](https://github.com/PU2PNY/PU2PNY-V2/releases).

## Instalar

**Você precisa de:** placa compatível, placa MMDVM, cartão de memória de 4 GB ou mais e internet por Wi-Fi ou cabo.

1. Baixe a imagem da sua placa.
2. Grave o cartão com o [Rufus](https://rufus.ie/pt_BR/) (Windows) ou o [balenaEtcher](https://etcher.balena.io/) (Mac e Linux). Tudo o que estiver no cartão será apagado.
3. Coloque o cartão no hotspot e ligue.
4. No celular, conecte na rede Wi-Fi **PU2PNY-V2**. Se a configuração não abrir sozinha, acesse `http://10.43.0.1`.
5. Escolha o idioma e a sua rede Wi-Fi.
6. Em **Protocolos**, informe indicativo, ID digital, modo, servidor e frequência. Toque em **Salvar e Ativar**.

Depois disso, abra o painel em **http://pu2pny-v2.local**, na mesma rede do hotspot.

Prefere assistir? [Vídeo com o passo a passo](https://www.youtube.com/watch?v=pMI6yconPp8).

## Atualizar

O hotspot procura versão nova quando conecta na internet e avisa no painel o que mudou. Toque em **Instalar agora** e não desligue o aparelho até terminar. As suas configurações são mantidas.

## Conheça o painel

**Protocolos**: servidor, módulo, frequência e acesso em uma única página.

<img src="imagens/protocolos.jpg" alt="Página Protocolos" width="900">

**APRS**: mapa, posição e mensagens.

<img src="imagens/aprs.jpg" alt="Página APRS" width="900">

**Direct**: conversa de hotspot para hotspot.

<img src="imagens/direct.jpg" alt="Página Direct" width="900">

**Display**: escolha e teste da tela do hotspot.

<img src="imagens/telas.jpg" alt="Página Display" width="900">

<sub>Imagens reais do painel. A aparência pode mudar um pouco entre versões.</sub>

## Suporte

- [Grupo no WhatsApp](https://chat.whatsapp.com/CwW2nKDI8sb2LtHIvyr2Ow)
- [Telegram](https://t.me/xlx026_connection_state)
- [Dúvidas frequentes](https://darionunes.com.br/pu2pny-v2/duvidas/)
- [Canal no YouTube](https://www.youtube.com/@pu2pny)

Ao pedir ajuda, informe a **placa**, a **versão** (página Expert), o **modo** e o que aconteceu. Não publique senhas.

## Créditos e licenças

O PU2PNY-V2 usa programas livres da comunidade de radioamadores, entre eles o [MMDVM-Host](https://github.com/g4klx/MMDVM-Host) e o [DMRGateway](https://github.com/g4klx/DMRGateway), de Jonathan Naylor (G4KLX), e o [NextionDriver](https://github.com/on7lds/NextionDriver), de ON7LDS. Cada programa mantém a sua própria licença. Mapas © colaboradores do [OpenStreetMap](https://www.openstreetmap.org/copyright).

Use o hotspot conforme a sua licença de radioamador e as regras da sua região.

---

<div align="center">

Projeto de **Dario Nunes, PU2PNY** · [darionunes.com.br](https://darionunes.com.br) · [XLX026 Brasil](https://xlx026.net)

</div>
