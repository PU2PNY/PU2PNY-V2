# PU2PNY-V2 — R15 (27/12/2026)

Nível: **SW**. HW: **PENDENTE**. Nenhuma configuração de rádio mudou (só o texto `description2` do D-Star).

- **UPDATE-R15-1:** erro "SHA-256 não confere". Causa: todo pacote tinha o mesmo nome; ao publicar uma versão nova, a página aberta ainda guardava a conferência da anterior. Agora cada versão tem arquivo próprio, o hotspot sempre usa o aviso publicado no momento e tenta até 3 vezes.
- **UPDATE-R15-2:** janela única: baixar, 100%, pergunta se instala, etapas, reinício, espera a volta e avisa que terminou.
- **UPDATE-R15-3:** aviso amarelo com o que mudou em linguagem simples. Fonte: `ota-notas.json`, reescrito a cada atualização (o CI recusa texto repetido).
- **UPDATE-R15-4:** registro de antes, depois e erros em `update-log.txt`, dentro de Expert > Gerar relatório.
- **SEC-R15-1:** painel **sem senha**, por decisão do Dario (27/12/2026): não prejudicar o usuário leigo.
- **SEC-R15-2:** o painel só responde à rede local, e uma página da internet não consegue comandá-lo pelo navegador do usuário. Acesso por redirecionamento de porta deixa de funcionar; rede privada (VPN) continua.
- **UI-R15-1:** nome PU2PNY-V2; versão curta de 7 caracteres, discreta no Expert.

A tag `v2-universal-ota`, a branch e o endereço do manifesto não mudam: estão gravados nos aparelhos instalados.

Limite: sem senha, qualquer pessoa conectada à mesma rede Wi-Fi pode mudar o hotspot.

## Teste em hardware
1. Atualizar da R14 ou anterior.
2. Conferir TX/RX em D-Star, YSF e DMR simplex.
3. Gerar relatório e ver o registro.
4. Reiniciar e conferir se o endereço continua o mesmo.
5. Baixar a potência e conferir o alcance.

## Rede, potência e restauração
- **NET-R15-1 (causa comprovada em SW):** o painel "sumia" após reiniciar porque o cliente de rede devolvia o endereço ao roteador ao desligar (`udhcpc -R`) e não pedia o anterior ao ligar. Agora `pu2pny-dhcp` guarda o último endereço por rede e pede o mesmo. A decisão final continua sendo do roteador.
- **NET-R15-2:** se o endereço mudar mesmo assim, a página aberta procura `pu2pny.local`, confirma pelo id que é o mesmo hotspot e oferece abrir.
- **RF-R15-1:** potência (`RFLevel`, 10 a 100%) no Expert. Padrão continua 100. `TXLevel` não é alterado. Efeito real na placa: HW pendente.
- **UI-R15-2:** "rollback" virou "Ponto de restauração: reinstalar versão anterior".
