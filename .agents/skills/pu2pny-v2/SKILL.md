---
name: pu2pny-v2
description: Desenvolva, revise ou valide o firmware PU2PNY-V2 para hotspots MMDVM em Raspberry Pi ARM32. Use para Buildroot, portabilidade do PU2PNY-OS 5.10, primeiro acesso, Wi-Fi, RF, displays, OTA, APRS, Direct e painel.
---

# PU2PNY-V2

## Base e limite

- Trabalhe no PU2PNY-V2, partindo da integração Buildroot existente. Use o PU2PNY-OS 5.10.000, commit 1a280662d4ab48bb1ea9726874a11c1e5a126c55, como upstream funcional. Faça o fork ou registre a origem dos componentes conforme o fluxo do repositório. Porte serviços, configurações e comportamentos úteis para a V2 com suas dependências e licenças. Confira as diferenças de ABI antes de reutilizar qualquer binário.
- A imagem completa de instalação em cartão tem limite de 80.000.000 bytes no arquivo .img.xz. Meça o artefato real e o custo por componente. Inclua na imagem o núcleo prometido para primeiro acesso, internet, rádio e telas. APRS e Direct podem ser módulos opcionais, com tamanhos de download e instalação informados.
- Use ARMv6 como piso dos binários de espaço de usuário para Pi Zero W e Pi 1. Verifique kernel, firmware, DTB, Wi-Fi, GPIO/UART e boot por modelo. Se necessário, gere variantes de placa com o mesmo sistema ARM32, cada uma dentro do limite. Valide o objetivo de cobrir todas as Raspberry Pi com uma matriz por modelo e revisão. Registre os modelos incompatíveis e a causa. Placas Pico são microcontroladores, fora da linha que inicializa Linux.
- Priorize o Jumbinho com Pi Zero W e use Pi 4 como comparação. Meça tempo até AP e painel, tempo de troca entre redes, RAM e CPU em repouso e TX/RX. Registre hardware, modem, fonte, cartão e revisão. Execute manutenção e atualização de listas fora do caminho de inicialização. Carregue módulos sob demanda. Em cada etapa, compare com a 5.10 no mesmo hardware quando disponível.

## Primeiro acesso e rede

1. No primeiro boot, disponibilize o AP **PU2PNY-V2** quando houver Wi-Fi funcional. Sirva a tela de boas-vindas pelo portal cativo no AP, com URL local de acesso manual. Após entrada no Wi-Fi doméstico ou na Ethernet, informe o IP/hostname do hotspot para continuar a configuração. A abertura automática depende do navegador e do sistema do cliente. Teste descoberta e acesso manual em cabo e Wi-Fi.
2. Comece pelo idioma. Persista a escolha e aplique-a às telas, navegação, mensagens, erros, notificações e avisos de voz disponíveis. Verifique as traduções completas dos idiomas suportados pela V2, inclusive PT, EN e ES. Envie códigos de erro estáveis da API para tradução no painel.
3. Após o idioma, detecte placa, firmware/modelo do modem e tipo de display. Use tentativa de identificação limitada e ofereça configuração manual quando a identificação for inconclusiva. Preserve o assistente acessível se o modem ou display estiver ausente.
4. Na Internet, só ofereça configuração Wi-Fi se houver interface com driver funcional. Com internet cabeada verificada, ofereça continuar por cabo ou configurar Wi-Fi se disponível. Sem internet cabeada e sem Wi-Fi utilizável, mostre instruções de conexão manual. Distinga cabo detectado, endereço IP, rota e internet alcançável.
5. Permita duas redes Wi-Fi salvas, identificadas no painel como principal e reserva, com troca automática rápida, retorno controlado e recuperação do AP. Teste senha errada, ausência de DHCP, perda de rota ou internet, reinício e alternância de sinal. Evite alternância repetitiva. Preserve acesso pelo cabo onde disponível. No hardware de rádio Wi-Fi único, valide a retomada do AP após tentativa de conexão malsucedida.
6. Ao confirmar conexão ou desconexão real, coloque o anúncio de voz em fila para TX local quando o modem e o protocolo permitirem. Respeite canal ocupado e configuração RF válida. Evite anúncios repetidos durante oscilações.

## Assistente de rádio e Expert

- Depois da Internet, colete indicativo e ID de rádio digital. A seguir, mostre os protocolos disponíveis no modem e a configuração de frequência, simplex ou repetidor, público/privado e opção de restringir a indicativos selecionados. Depois, selecione servidor, refletor ou rede aplicável. Atualize hosts e diretórios em segundo plano, com cache e restauração da última lista válida. Ofereça cadastro manual no Expert. Conclua no Ao Vivo.
- Inventarie funções da 5.10 e preserve o que existe de fato. Mapeie MMDVMHost, modem, calibração, gateways e perfis com persistência. Verifique DMR, D-STAR, YSF/C4FM, P25, NXDN, POCSAG/DAPNET e FM onde suportados. Documente separadamente o que depende do modem, da rede e de hardware adicional. Teste RF→rede e rede→RF, simplex e repetidor onde aplicável. Deixe estado e erro explícitos no painel.
- Salve vários perfis, inclusive variantes do mesmo protocolo. Permita alterar indicativo e ID no Expert. Permita troca de perfil e desligamento completo no Expert e por comando de rádio, desativado por padrão. Exija autorização verificável e proteção contra repetição para ações remotas. Indicativo/ID e tom recebido, isoladamente, não autenticam o operador. Bloqueie o comando quando a autenticação não puder ser confirmada. Registre resultado, preserve a configuração anterior se a troca falhar e permita recuperação local.
- Anuncie a hora de hora em hora e o indicativo no fim de cada câmbio, com controles independentes de ativação. Use os caminhos de voz compatíveis com cada protocolo e respeite a ocupação do canal. Use relógio sincronizado e fuso configurado. Teste reinício, mudança de rede e operação sem internet. Faça TX somente após configuração válida, com autorização operacional e nos modos/frequências permitidos.

## Displays e dados

- Preserve a integração Nextion ON7LDS de referência do projeto, com um responsável pela escrita na porta do display. Preserve o HMI instalado. Detecte por resposta do dispositivo quando houver suporte, com confirmação manual quando necessário.
- Ofereça configuração para Nextion, OLED, LED e displays genéricos ligados ao MMDVM conforme controlador, interface e capacidade. Permita seleção manual, brilho, rotação e opções aplicáveis. Verifique cada combinação suportada em repouso, RX e TX. A tela física pode ficar apagada antes da configuração.
- Alimente painel e adaptadores com dados reais do mesmo estado operacional: TX/RX, protocolo, frequência ou destino, BER e RSSI quando medidos, CPU, indicativo, nome e cidade do interlocutor quando resolvidos no diretório autorizado. Use cache local, respeite a licença dos dados e indique indisponibilidade conforme a tela. Evite mostrar nome, cidade ou BER de um câmbio anterior.

## Atualizações e módulos

- O GitHub publica manifesto autenticado, versão, placa/ABI, tamanho, integridade, dependências e notas de correção ou novo serviço. Notifique no painel e aguarde a decisão do usuário. Valide a assinatura do manifesto e o hash do pacote, bloqueie downgrade acidental, instale em etapas e mantenha restauração após falha e reinício. Teste interrupções durante download e aplicação. Separe atualização de sistema, módulo e listas de dados.
- APRS instalável. Permita posição manual da estação com publicação optativa via APRS-IS e aparecimento no aprs.fi sujeito à aceitação da rede. Use identificador/SSID próprio para a estação e preserve posição, origem e horário dos pacotes GPS recebidos de rádios APRS/D-PRS. Teste as duas origens simultaneamente.
- Direct opcional. Permita chamada por indicativo e grupo privado entre V2 sem servidor intermediário para o tráfego. Use identidade verificável e configure descoberta/endereço direto. Teste LAN, IPv6 e conexões com portas acessíveis. Informe quando a rede, por exemplo CGNAT sem caminho direto, impedir a chamada. Ao aceitar a chamada, suspenda o vínculo anterior. Restaure o protocolo e servidor ao encerrar, cancelar, perder o par ou reiniciar após interrupção. Teste entrada e saída de participantes e aceite conforme preferências do operador.

## Interface

- React, Tailwind CSS e Lucide React. Gere arquivos estáticos de produção e sirva localmente, inclusive sem internet. Use props ou JSON ligados à API real. Separe dados de demonstração do firmware. Mantenha interface responsiva, acessível por teclado e rápida em cliente modesto.
- Modo claro com fundo #F8F9FA ou #FFFFFF e borda #E2E8F0. Escuro com fundo #0D1117, superfície #161B22 e borda #30363D. Use #0051C3 ou outra única cor de ação sóbria, com contraste nos dois temas. Verde, âmbar e vermelho para estados. Use system-ui ou Inter e monoespaçada com números tabulares para métricas. Espaçamento de 12–16 px, cantos de 6–8 px. Evite neon, vidro, sombras fortes, cápsulas grandes e elementos decorativos.
- Sidebar de 240 px no desktop, recolhível no celular, com atalho para Ao Vivo, Internet, Protocolos, Display, Histórico, Módulos, Sistema e Expert. Cabeçalho de 56 px com caminho da página, status e busca rápida com Ctrl/⌘K. Use seletor de período nas páginas com dados históricos.
- Ao Vivo com quatro cartões compactos ligados a sinais úteis, série temporal simples quando houver dados e tabela de câmbios com busca, filtros e ordenação. Use rótulos e unidades reais. Exiba variações e gráficos somente quando houver medições suficientes. Mostre estados desconectado, indisponível e carregando de forma distinta. Evite números inventados.

## Fontes e seleção

- [PU2PNY-OS 5.10.000](https://github.com/PU2PNY/2PNY-OS/releases/tag/pu2pny-v5.10.000) e [V2](https://github.com/PU2PNY/PU2PNY-V2). A 5.10 já traz correção ARMv6 para o Direct, mas registra pendências em YSF, grupos e CPU/IP no Nextion. Verifique a paridade com execução e testes.
- [MMDVMHost](https://github.com/g4klx/MMDVM-Host) e [MMDVM_HS](https://github.com/juribeparada/MMDVM_HS) para modem, protocolos e caminhos de RF. Avalie [DMRGateway](https://github.com/g4klx/DMRGateway), [YSFClients](https://github.com/g4klx/YSFClients), [ircDDBGateway](https://github.com/g4klx/ircDDBGateway), [P25Clients](https://github.com/g4klx/P25Clients), [NXDNClients](https://github.com/g4klx/NXDNClients) e [DAPNETGateway](https://github.com/g4klx/DAPNETGateway) conforme a configuração.
- [NextionDriver ON7LDS](https://github.com/on7lds/NextionDriver) para integração do display e diretório DMR. [Pi-Star Dashboard](https://github.com/AndyTaylorTweet/Pi-Star_DV_Dash) como referência de configuração e operação em hotspot.
- [Dire Wolf](https://github.com/wb2osz/direwolf) como referência APRS/iGate. [LoRa APRS Tracker](https://github.com/richonguzman/LoRa_APRS_Tracker) e [LoRaMesher](https://github.com/LoRaMesher/LoRaMesher) para estudo de módulos com hardware LoRa separado. Suporte a LoRa não é presumido no MMDVM.
- [Vilnek P2P](https://github.com/vilnek/p2p) como referência de identidade e sessões diretas. Antes de reutilizar, verifique descoberta, dependências de terceiros e adequação à voz do MMDVM e ao ARMv6.
- Para cada integração, confira licença, atividade, dependências, ABI e tamanho medido. Fixe versões e hashes. Reutilize o código e empacotamento já presentes na V2 quando cumprirem os critérios.

## Definição de conclusão

1. Compare a 5.10 e a V2 por função. Registre fonte, código integrado, teste automatizado e bancada por placa, modem e display.
2. Valide o caminho normal: cartão novo → primeiro acesso → idioma → rede → identidade → perfil → servidor → Ao Vivo. Teste também os caminhos sem Wi-Fi/sem internet, troca de rede e reinício.
3. Verifique arquitetura e integridade da imagem, serviços, persistência, regressões RF, voz, OTA, módulos, comandos e privacidade dos relatórios. Exclua segredos das saídas de diagnóstico.
4. Só classifique como versão completa após comprovar tamanho e requisitos. Marque validação de hardware como pendente até observar resultados físicos. Informe regressões conhecidas, medições e links do commit, build e testes.
