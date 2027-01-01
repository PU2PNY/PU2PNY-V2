# PU2PNY-V2 — R42 (01/01/2027)

Nível: **SW**. HW: **PENDENTE**.

- **APRS-R42-1, localização em 6 formatos** (`web-ui/src/geo.ts`): Plus Code, UTM (WGS 84), Grid Square, DMS, DMM e DD com letra. O hotspot continua guardando latitude e longitude decimais; `location_format` guarda o formato escolhido. Trocar o formato nunca muda o ponto salvo. Plus Code curto usa o ponto mais próximo da localização anterior. Aceite: `ci/test-geo.mjs`, conferido com as bibliotecas `openlocationcode` e `pyproj`.
- **APRS-R42-2, responder com um toque:** o indicativo da lista de mensagens preenche Destinatário.
- **APRS-R42-3, contador de 60 a 0:** conta bytes, igual ao hotspot. Letra com acento vale 2.
- **NET-R42-1 (regra obrigatória do dono):** `http://pu2pny-v2.local/`, `-2`, `-3` e `-4` têm de abrir sempre, mesmo se o IP mudar. Nenhuma mudança de rede pode ser publicada sem esse teste.
  - Defeito corrigido: sem o cabo, a `eth0` guarda o IP antigo, e o nome apontava para ele mesmo com o Wi-Fi funcionando.
  - A troca de IP é percebida em 1 s (eram até 5 s), e o endereço antigo não é mais respondido.
  - Na rede própria, todos os nomes da família abrem o hotspot.
  - Medido com 4 hotspots simulados (programa real, redes separadas): troca de IP, de 2,5 a 5,3 s antes e de 0,4 a 2,4 s depois; cabo retirado, não abria em 60 s antes e 1 s depois.
  - Limite: `.local` depende de o roteador deixar passar mDNS entre os aparelhos. Rede de convidados ou "isolamento de clientes" bloqueia, e o hotspot não resolve isso.
- **PROTO-R42-1, frequência** (`web-ui/src/freq.ts`): `146.`, `146,25`, `146250` e `146.250.000` são entendidos. Sem entender, o painel avisa; antes, o programa mantinha a frequência antiga sem dizer nada. Aceite: `ci/test-freq.mjs`.

Voltar atrás: reverter o commit da R42, com revisão nova em `ota-notas.json`.
