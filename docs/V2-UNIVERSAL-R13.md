# PU2PNY-V2 Universal — R13 (27/12/2026)

Nível: **SW**. HW: **PENDENTE**. Nenhum arquivo de rádio mudou em relação à R12.

- **APRS-R13-1 (não salvava):** a página recarregava a cada 15 s e apagava o que estava sendo digitado; vírgula decimal virava vazio; SSID vazio derrubava o serviço; o comentário era gravado com um nome que o serviço não lia; o indicativo antigo ficava preso. Corrigidos. Salvar APRS reinicia só o APRS, não o rádio. Passcode saiu da tela (é calculado).
- **UI-R13-1:** mesma falha no fuso horário (Sistema) corrigida.
- **NET-R13-1:** "Rede Wi-Fi 1" e "Rede Wi-Fi 2", com identificação livre (até 24 letras).
- **LIVE-R13-1:** últimas 24 horas com uma linha por operador e submenu 1-1, 1-2...; coluna Sufixo retirada.
- **UPDATE-R13-1:** aviso amarelo piscante em todas as páginas; painel aberto verifica a cada 60 s; o texto do aviso vem do título do commit.
