# PU2PNY-V2 — integração completa e limite de 80 MB

**Situação em 12/12/2026:** candidata Wi‑Fi R2 disponível para o Pi Zero W. O AP e a busca de redes foram observados na R1, mas a gravação do Wi‑Fi falhou. A R2 passou em software e aguarda teste físico de conexão, recuperação do AP e rádio.

## Baselines e evidência verificadas
- Repositório: `PU2PNY/PU2PNY-V2`.
- Branch TEST-2: `build/v2-test-2`, commit `34e6bab0e1b99e95c1a4b79c11198d8d89f9b90e`.
- Última publicação V2: `pu2pny-v2-test-2`. Arquivo ARM32 `pu2pny-32-v2-test-2.img.xz` tem **729.802.744 bytes**, embora validado no CI; não atingiu 80 MB. TEST-2 aprovado em hardware pelo mantenedor em 26/11/2026. O relato aprova a imagem como baseline, sem detalhar resultados por função; a própria release conserva a classificação original.
- Branch mínima: `build/v2-minimal-80mb`, commit `ec944beca0b81c63e8af4d7d131f4f7921c79806`. GitHub Actions `45750785133`: Buildroot 2026.08.2 ARMv6 **BASE_ONLY_NOT_HOTSPOT**, `.img.xz` de **49.381.360 bytes**. Não é imagem operacional de hotspot.
- Margem matemática restante da base mínima: **30.618.640 bytes** (limite decimal = 80.000.000 bytes).
- Medição isolada adicional: `2pnyd` V2 TEST-2 recompilado para ARMv6, `go test` PASS e ELF ARM32 PASS no run `45789276902`: **7.012.536 bytes** sem compressão, **2.080.152 bytes** com XZ. Não está instalado na imagem mínima; somar tamanhos compactados de peças isoladas **não** substitui medir o conjunto final.
- Arquivos do painel V2 na árvore Git: **216.562 bytes sem compressão** (16 arquivos de origem; o stager instala 15 destinos). Teste de preparação estática: PASS.
- Após a medição isolada do `2pnyd`, a margem aritmética aproximada é **28.538.488 bytes**, ANTES dos gateways, display, managers, bibliotecas, configs, Helix, expansão e possíveis diferenças de compressão. **Não é tamanho final verificado**.
- `ci/v2-full-artifact-gate.py` rejeita imagens incompletas mesmo quando XZ está íntegro e abaixo de 80 MB; CI `45789276902` confirmou `V2_FULL_GATE_FAIL_CLOSED_PASS`. 
- O cumprimento da meta após integrar **todos** os componentes **não foi comprovado**.
- Interface V2 aprovada como fonte de UI em `panel/`, commit do HEAD da branch de UI `21fc9bd5cf4374ea507893e6630e322b2957f5b0`. Não inferir que API da UI está implementada por existir botão.
- Preservar o baseline de Nextion ON7LDS informado em `docs/PU2PNY-OS_UI_CONTRACT.md` (DISPLAY-041 / 5.00.002); não gravar HMI automaticamente nem trocar writer.
- START_HERE, MASTER_SPEC, RELEASE_STATUS, TEST_MATRIX não foram encontrados sob esses nomes no snapshot V2; `docs/V2_MINIMAL_ACCEPTANCE.md` e contrato de UI são referências disponíveis. Nunca inventar PASS físico.

## Matriz de integração atual

| Bloco | Evidência em software | Físico na imagem leve |
|---|---|---|
| Placa e imagem | Pi Zero W ARMv6, FAT de boot e ext4 verificados no CI | Confirmar início do sistema e alimentação |
| Wi-Fi | Firmware BCM43430/NVRAM e NetworkManager empacotados. A candidata acrescenta detecção cfg80211 e relatório na FAT | AP falhou em ef542d4. Retestar AP, cliente, duas redes e retorno automático ao AP |
| Painel | 2pnyd, assistente, rotas e páginas do projeto empacotados; serviço habilitado | Validar assistente, painel no AP e na rede local, fluxos e idioma |
| MMDVM, DMR, D‑STAR e YSF/C4FM | MMDVMHost e gateways ARMv6 empacotados; dependências dos gateways verificadas | Validar modem e funções conforme suporte real do hardware, simplex/duplex, RF→rede e rede→RF |
| Áudio | Arquivos/rotinas herdados do TEST‑2. Timer de hora cheia é habilitado quando presente | Testar avisos de conexão, desconexão, troca de perfil e hora cheia por protocolo. Não presumir hora cheia em DMR/YSF |
| OLED e Nextion | Pillow, SMBus, MMDVM-Display e NextionDriver ON7LDS incluídos; caminho exclusivo preservado | Verificar detecção, dados em standby/RX/TX e persistência. Não gravar HMI automaticamente |
| CPU, temperatura e velocidade | Relatório registra temperatura e carga, sem polling permanente | Medir em repouso e durante RX/TX no Pi; sem prometer desempenho ainda |
| Atualização e rollback | Pacotes OTA Debian bloqueados no Buildroot | Validação da OTA própria pendente |

## Regra para liberar release
1. Jamais renomear o Buildroot mínimo como imagem V2 completa.
2. Migrar as dependências e serviços para Buildroot com pacotes/binários realmente compatíveis com o ABI, evitando copiar executáveis Debian sem validar loader/bibliotecas.
3. Integrar todos os componentes e testar SW/VPS/CI; verificar `.img.xz` real por `stat`, `xz -t`, SHA-256 e montagem. **Tamanho <= 80.000.000 bytes em cada arquitetura**.
4. Se faltar qualquer componente essencial, funcionalidade ou teste de integridade, não publicar release completa.
5. ARM32 e ARM64 são imagens independentes. Nextion, RF, modem e display físico ficam como HW PENDENTE até evidência.
6. O novo relatório em `runtime/v2/full-report.go` exporta protocolo conhecido, estados de serviços e portas UDP locais. A release TEST-2 existente ainda inclui o relatório antigo, que pode expor credenciais. Não compartilhar exportações brutas daquela imagem.

## Integração nesta branch

- `ci/stage-v2-arm32.sh` prepara um overlay com as 15 páginas e arquivos estáticos do painel, o binário ARMv6 de 2pnyd e a unidade systemd. No build de integração, a unidade do painel é substituída pela original do TEST-2, com as restrições systemd preservadas. O build Buildroot com `--integration` compara os arquivos empacotados aos do overlay, verifica os binários MMDVM/Nextion e mede o conjunto com as dependências de rede, sem publicar imagem.
- Validado localmente com Go 1.24.9: `go test`, executável estático ELF ARM32, `GOARM=6`, teste do overlay e rejeição de imagem incompleta. Daemon novo: **7.012.536 bytes**, **2.079.236 bytes** com XZ. O total da imagem continua sem comprovação.
- O próximo ponto de integração é migrar o primeiro acesso e rede para a base Buildroot. Portar o gerenciador de Wi-Fi e as dependências de AP/STA e DHCP, integrar o assistente e validar duas redes com rollback antes de ativar o serviço do painel no boot. Em seguida, integrar RF e os gateways sem alterar o comportamento aprovado, displays e serviços restantes conforme a matriz.
- A última TEST-2 foi baixada e conferida: XZ íntegro, 729.802.744 bytes, SHA-256 `966d9d502508d4254712b89cdc57e30e5c48d57b544134667827e2af5c166261`.

## Migração dos binários de rádio e display

- A imagem TEST-2 publicada foi inspecionada em leitura. O sistema ext4 passou no `e2fsck -fn`. Os arquivos de procedência da imagem identificam MMDVM-Host em `590c531391dfd3146073afbc3956f70d42c62a46` e MMDVM-Display em `96a0705d818c4234960a61dd2837e32f9450f811`. O NextionDriver segue o commit `03b904270c9cb54f720d71753fc209afb1d9598f` e a etapa de endurecimento já usada pelo projeto.
- `buildroot/` fornece pacotes para recompilar os três binários na base leve. A toolchain Bootlin do Pi Zero W produziu localmente ELF ARM32/v6KZ para os três. O teste local de link de MMDVM-Host/Display usou a biblioteca MQTT da TEST-2 e os headers do Buildroot. O CI dos pacotes verifica o link com a própria biblioteca do Buildroot.
- O NextionDriver compilado preserva a porta virtual exclusiva em `/run/2pny-nextiondriver/ttyNextionDriver`. Os pacotes não ativam serviços, não alteram a configuração de RF e não gravam HMI/TFT.
- Na imagem TEST-2, `2pny-network-core.service` e `2pny-network-manager.service` dependem de NetworkManager. A base mínima ainda não inclui NetworkManager e o serviço gerenciador também requer `2pny-eventd`. A migração precisa portar esses componentes com seus estados e testar o comportamento de Wi-Fi/AP, em particular `nmcli`, `flock`, `rfkill`, regras de encaminhamento e os caminhos de firmware. O CI de software não valida RF, UART, rede sem fio física ou a tela.

- `ci/v2-arm32-integration.fragment` seleciona NetworkManager/nmcli, D-Bus do wpa_supplicant, Avahi, DHCP do dnsmasq, rfkill, flock e iptables junto aos três pacotes MMDVM/Nextion. Esses pacotes são dependências da migração; os scripts, configurações e serviços PU2PNY de rede e rádio ainda precisam ser integrados e validados.

## Baseline aprovado e geração da imagem leve

- O runtime do TEST-2 agora entra na compilação de integração a partir da imagem de referência com SHA-256 fixo, lida sem gravações. O overlay leva assistente, scripts, unidades e gateways ARMv6. O backend usa a revisão sanitizada. A etapa de migração não importa perfis, senhas ou estado do usuário.
- As unidades de rede, painel e RF ainda precisam de validação de boot como conjunto. A imagem de integração conserva a classificação de build; a aprovação física do TEST-2 não se transfere à base Buildroot.
- No TEST-2, o Helix usava ARMv7. O mesmo código de referência `b71a5fccd6371a88284866510000302f0126d565` agora é compilado para ARMv6. Passaram 47 testes de software e o autoteste do executável no QEMU com CPU ARM1176. Os modos permanecem desativados por padrão. A integração com hardware e com o rádio segue pendente.

- Na medição local do TEST-2, a cópia dos blocos alocados por `e2image -ra`, preservando MBR e partição de boot, gerou XZ íntegro de **584.222.128 bytes**. A limpeza de blocos livres, sem mexer nos arquivos, não atinge 80 MB. O overlay aprovado armazenou **642 arquivos**, cerca de **30 MiB** antes da compactação.

- A imagem de integração ativa as unidades originais de primeiro acesso, Wi-Fi e painel. Hostapd e dnsmasq continuam sob o gerenciador PU2PNY, com as unidades independentes bloqueadas. O MMDVM entra na lista de boot com a condição original de RF configurado. Gateways continuam dependentes dos perfis e o display depende da detecção.
- Em teste local ARM1176, o carregador iniciou a resolução de dependências dos seis gateways com a glibc Bootlin e as bibliotecas MQTT/TLS da referência. A verificação usa somente o carregador ELF e não inicia transmissão ou conexão de rádio. O CI repete a verificação com as bibliotecas da imagem Buildroot.

- A integração inclui conta de serviço `mmdvm`, grupos de acesso serial/I²C, fonte OLED, Pillow com FreeType, SMBus compatível e MQTT limitado a localhost. Esses ajustes são do sistema leve. O boot com modem, a persistência após reiniciar e a operação de rádio ainda não foram verificados nesta imagem.

- O CI confere o arquivo XZ contra o cartão gerado, verifica FAT e ext4, remonta a raiz em leitura e confere o painel, as unidades de boot, a conta MMDVM e a ausência de estado de provisionamento. Se passar com até 80 MB, guarda o build e o SHA no Actions para validação de engenharia. A publicação da imagem destinada a instalação permanece condicionada à validação do firmware.

- O Buildroot não aceita pacotes OTA da linha Debian 5.x. O backend do build leve informa indisponibilidade no painel e bloqueia a instalação de pacotes incompatíveis. O atualizador da imagem TEST-2 original segue como referência. OTA e rollback da imagem leve ainda têm validação pendente.

## Correção do AP no Pi Zero W

Na imagem ARM32 de `d0205ac`, o módulo `brcmfmac` estava presente, mas faltavam o firmware BCM43430 e o NVRAM específico do Pi Zero W. O build passa a empacotar o binário, o CLM e o NVRAM extraídos do TEST-2 aprovado. A validação do cartão verifica esses três arquivos, o módulo e o SSID do AP. O teste físico da rede PU2PNY-V2 continua pendente.

## Regressão de primeiro acesso no Pi Zero W — 30/11/2026

O mantenedor reportou ausência do AP após gravar as duas versões enviadas. A imagem `ef542d4` (65.005.716 bytes) passou no CI de conteúdo e inclui firmware/NVRAM, porém o teste em placa continua FAIL para o AP. O sintoma não permite determinar sozinho se houve boot, inicialização do chip ou falha de configuração do AP. O alvo deste trabalho é exclusivamente Pi Zero W ARMv6 e o teto permanece 80.000.000 de bytes no arquivo XZ.

A próxima candidata mantém os serviços de rede do TEST-2, reconhece interfaces pelo vínculo cfg80211 `phy80211` além da entrada legada, inclui o NVRAM genérico com os mesmos bytes da placa e carrega explicitamente `brcmfmac`. Cerca de 90 s após o boot, `PU2PNY-BOOT.TXT` na partição FAT registra estado do Wi-Fi, painel, temperatura e carga, sem senhas, SSIDs privados ou logs brutos. O timer existente da hora cheia é ligado se presente. O áudio por protocolo depende da lógica e dos arquivos de voz existentes.

Pendentes em hardware: boot, AP PU2PNY-V2, Wi-Fi cliente e retorno ao AP, acesso ao painel, RF DMR/D-STAR/YSF, funções MMDVM suportadas pelo modem, avisos de conexão/desconexão/troca de perfil, hora cheia, OLED e Nextion ON7LDS, carga e temperatura. A presença do código no cartão não comprova operação. OTA própria segue pendente.

### Candidata de recuperação do AP para teste físico

- Commit da imagem `88b93d41f867f42053caae957706c2c66b89ff76`, sobre a imagem Buildroot `ef542d4`. O CI recompôs o cartão a partir do artefato verificado, aplicou a correção à partição do sistema e comparou o hash da partição de boot antes e depois.
- CI `46515937573` PASS. FAT, ext4, configuração de Wi‑Fi, sintaxe dos scripts, integridade do XZ e limite de tamanho conferidos. Tamanho `65007852` bytes, SHA‑256 `4d2b90ce139fa547b8aae2dbf97817ed67e4490dd03884a8d51b66d98d4b6a29`.
- [Download da candidata](https://github.com/PU2PNY/PU2PNY-V2/actions/runs/46515937573/artifacts/15425816692). Extraia o ZIP externo e grave o `.img.xz`. Esta candidata é para teste, com Wi-Fi e demais itens físicos pendentes.
- Após ligar, espere dois minutos. Se a rede PU2PNY-V2 não aparecer, desligue a placa antes de retirar o cartão e verifique `PU2PNY-BOOT.TXT` na partição de boot. O arquivo distingue uma falha observada no Wi-Fi de um sistema cuja inicialização não está confirmada.

### Retorno de bancada — 11/12/2026

- **Boot, AP e acesso local confirmados** pelo mantenedor no Raspberry Pi Zero W Rev 1.1 com a candidata `88b93d4`. O assistente abriu manualmente e a navegação pareceu rápida. O relato não inclui cronometragem.
- **Primeiro acesso incompleto**. O portal não abriu automaticamente e o Wi-Fi doméstico não pôde ser salvo. A página mostrou busca em andamento e indicou “AP desligado” durante o teste por AP. O acesso manual por `http://pu2pny-v2.local/` ainda precisa ser verificado no AP e na rede doméstica.
- **RF pendente**. O assistente identificou a placa, mas não confirmou o modem. O bloqueio da ativação DMR impediu TX e a captura mostrou o mesmo aviso repetido. Salvar a configuração local e ativar RF devem ser etapas separadas.
- [Issue #1 com critérios de reteste](https://github.com/PU2PNY/PU2PNY-V2/issues/1).

### Retorno de bancada — Wi‑Fi R1 — 12/12/2026

- **HW PASS parcial:** o Pi Zero W abriu o assistente. A busca listou sete redes e permitiu selecionar a rede doméstica. O botão **Salvar Wi‑Fi e reiniciar** mostrou o aviso e o progresso.
- **HW FAIL:** a gravação retornou “Não foi possível salvar a rede Wi-Fi”. O hotspot permaneceu no AP e não apareceu no roteador. Após reiniciar manualmente, o AP reapareceu, mas o operador não conseguiu reconectar. `pu2pny-v2.local` retornou `ERR_NAME_NOT_RESOLVED`. Sem associação e IP confirmados na LAN, o erro de nome não isola a causa.
- **UI:** no modo claro, avisos azuis e erros vermelhos ficaram pouco legíveis. A indicação “AP desligado” apareceu durante o acesso pelo AP. A primeira candidata tinha iniciado e aberto o painel local em bancada; este resultado não comprova o funcionamento da R1 ou R2.

### Candidata Wi‑Fi R2 — 12/12/2026

- Revisão [`909c4a1`](https://github.com/PU2PNY/PU2PNY-V2/commit/909c4a126dac4a81502070dc7df2792aa0861069), branch `build/v2-zero-w-wifi-restart`. A partir do artefato de integração `9ec4600`, a R2 gera o perfil de rede com `nmcli --offline`, grava o arquivo com permissão `0600` e reinicia após a gravação. A alteração evita depender de uma alteração de perfil no NetworkManager ativo enquanto o AP está em uso. A causa exata da falha da R1 não foi reproduzida em bancada de desenvolvimento.
- Cadastra o PID real do hostapd para o estado e controle do AP. Ajusta contraste no modo claro e separa as mensagens de falha ao preparar o perfil e ao escrever no cartão. Mantém o botão **Salvar Wi‑Fi e reiniciar** e o retorno ao AP de recuperação quando a associação falha.
- **SW PASS:** testes Go, geração de perfil com o `nmcli` da imagem em ARMv6 emulado, compilação ARMv6, integridade de ext4 e XZ, partição de boot preservada e imagem comprimida abaixo de 80.000.000 bytes. O ZIP publicado tem 72.350.977 bytes. [GitHub Actions](https://github.com/PU2PNY/PU2PNY-V2/actions/runs/48918516074).
- **Download:** [baixar Wi‑Fi R2](https://github.com/PU2PNY/PU2PNY-V2/actions/runs/48918516074/artifacts/16592286634). O ZIP contém `PU2PNY-V2-Zero-W-WiFi-R2.img.xz` e o SHA-256. A gravação apaga o cartão escolhido. No primeiro acesso, conecte-se ao AP `PU2PNY-V2`, abra `http://10.43.0.1/` e confira a identificação **V2 · Wi-Fi R2**.
- **HW PENDENTE:** confirmar AP/DHCP, busca, persistência da rede, aviso e reinício, associação com IPv4 no roteador, retomada automática e manual em `http://pu2pny-v2.local/`, recuperação após senha inválida e restauração do último protocolo ativo. Se o nome local falhar com DHCP confirmado, testar o IP informado no roteador. O domínio `pu2pny-v2.com.br` não foi resolvido na verificação e não é endereço ativo desta imagem.
- **Escopo:** a R2 continua uma candidata para Pi Zero W. Modem, TX/RX, Nextion/OLED, catálogos DMR/D‑STAR/YSF no assistente, OTA, módulos e compatibilidade com outras placas seguem com as validações próprias em aberto. A R2 não habilita OTA. [Issue #1](https://github.com/PU2PNY/PU2PNY-V2/issues/1) · [Issue #2](https://github.com/PU2PNY/PU2PNY-V2/issues/2).
