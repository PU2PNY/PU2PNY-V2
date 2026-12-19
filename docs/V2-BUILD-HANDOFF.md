# PU2PNY-V2 — Handoff para gerar a imagem

> Para quem vai concluir (inclui ChatGPT/Codex). LEIA as regras do projeto antes:
> NÃO reiniciar do zero, NÃO forkar Pi-Star, preservar baseline, testar antes de
> afirmar. Isto NÃO é um sistema novo — é a continuação da V2. Só falta montar a
> imagem com o código já escrito e testado em software.

## Versões correntes (as que valem)
- Daemon: `src/2pnyd-main-0.3.30.go` -> `/usr/local/bin/2pnyd`
- Update manager (OTA): `src/2pny-update-manager-0.3.31.113.py` -> `/usr/local/sbin/2pny-update-manager` (núcleo 0.3.31.112 preservado dentro)
- APRS: `src/2pny-aprs-0.3.28.py` -> `/usr/local/sbin/2pny-aprs`
- Config backup/reset: `src/2pny-config-tool-0.3.0.py` -> `/usr/local/sbin/2pny-config-tool`
- Painel: pasta `panel/` (entra pela reescrita do overlay test-1)

## PRs abertos (testados só em SW), mesclar nesta ordem
1. #3 motor OTA (download %, instalar, rollback; daemon lê releases de PU2PNY-V2)
2. #4 Expert: backup/exportar + importar + reset de fábrica
3. #5 APRS: localização manual (beacon APRS-IS)

## Passos para gerar a imagem (build roda no GitHub Actions)
1. Mesclar #3 -> #4 -> #5 chegando em `build/v2-test-3`.
2. Daemon: na cadeia `ci/prepare-5.15-backend.py` (copia o 2pnyd-main para main.go e fixa appVersion="5.15.000"), apontar a fonte do daemon de 0.3.27 para `src/2pnyd-main-0.3.30.go`. Conferir que os âncoras usados por `ci/prepare-v2-backend.py` e `ci/prepare-v2-test-2-backend.py` existem no .30 (`http.HandleFunc("/ui-0.3.0.css"...)` e `case "reboot":`) e manter a reescrita de appVersion para "5.15.000".
3. Overlay `ci/patch-image-v2-test-3.py`: no fim de apply(), com o helper put() que já existe, instalar (modo 0o755):
   - src/2pny-update-manager-0.3.31.113.py -> usr/local/sbin/2pny-update-manager
   - src/2pny-config-tool-0.3.0.py -> usr/local/sbin/2pny-config-tool
   - src/2pny-aprs-0.3.28.py -> usr/local/sbin/2pny-aprs
4. Painel: nada a fazer (expert.html/aprs.html já entram pelo overlay test-1).
5. Disparar `.github/workflows/v2-test-3-release.yml` (push em build/v2-test-3 ou workflow_dispatch). ~1,5-2h.
6. Baixar o .img.xz do release/artifact, gravar e testar no rádio (imagem de TESTE, não validada em HW).

## Riscos conhecidos (onde o CI pode falhar)
- Testes que fixam versão/conteúdo do daemon: `ci/test-5.15.py` exige appVersion="5.15.000"; `ci/test-0.3.29-regressions.py` compara o .27. Ajustar as referências para o conteúdo novo quando falharem.
- Compilar o daemon local antes: GOOS=linux GOARCH=arm GOARM=6 CGO_ENABLED=0 go build.

## Testes em SW que devem continuar passando
- ci/test-ota-package.py, ci/test-ota-download.py, ci/test-config-tool.py, ci/test-aprs-position.py

## Regra de limpeza
Não apagar as versões antigas (2pnyd-main-0.2.x, 2pny-aprs-0.3.x, build-5.x, patch-image-*): o build e a validação ainda referenciam. Só remover com certeza de que não é requisito/evidência/referência.
