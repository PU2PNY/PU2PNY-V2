# PU2PNY-V2 — R23 (28/12/2026)

Nível: **SW**. HW: **PENDENTE**.

- **UI-R23-1:** a página Direct travava logo depois de "Ficar disponível" e só abria ao recarregar. Causa: por alguns instantes a API respondia sem o nome da estação e o desenho dos anéis falhava. A API agora sempre manda o nome, o desenho aceita nome vazio, e a página acompanha de segundo em segundo até ficar disponível. Se não conectar, mostra o motivo.
- **NET-R23-1:** dois hotspots na mesma rede respondiam juntos por `pu2pny-v2.local`, e o navegador pulava de um para o outro. Agora o primeiro fica com o nome e os outros viram `pu2pny-v2-2.local`, `-3`... (até 9). O número fica guardado em `mdns-name`. Se o dono do nome principal sai do ar por mais de 100 s, outro também responde por ele até o dono voltar. Só conta como rival quem responde `/healthz` como outro PU2PNY-V2. Diante de uma versão antiga, que não cede, quem cede é a nova.
- **NET-R23-2:** resposta correta a quem também pede endereço IPv6 (NSEC, RFC 6762 6.1) e a programas simples (6.7); o hotspot entra de novo no grupo da rede se ficar 5 minutos sem ouvir nada.
- **UI-R23-2:** quando o endereço falha, o painel procura primeiro pelo nome e só oferece o IP se nenhum nome responder. Antes o IP sempre vencia, por ser mais rápido. Em uma falha curta do nome, espera 12 s antes de sugerir outro endereço.
- **TEST-R23-1:** os testes esperam as tarefas curtas em paralelo terminarem, para não falharem por acaso na publicação.

## Testado

Reproduzido no painel da R22 o erro da página Direct, e conferido que não acontece na R23. Dois serviços completos e um computador em uma rede simulada, com um leitor de nomes independente (python-zeroconf).

## Não testado

Aparelho real, Windows, Android e iPhone. A causa do endereço no aparelho do Dario não foi confirmada: com dois hotspots ligados na mesma rede, o conflito de nome é a explicação mais provável.
