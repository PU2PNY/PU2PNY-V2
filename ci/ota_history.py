"""History of what each version brought, for people who skipped some of them.

ota-historico.json keeps the past versions, newest first. The panel shows only the ones newer
than the installed version. "placas" limits an item to one image family.
"""
import json
import re
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
KINDS = ("Novo", "Corrigido", "Melhorado")


def history(family: str, revision: str, changes: list[dict]) -> list[dict]:
    """family: raspberry, orangepi or nanopi. Returns the current version plus the past ones."""
    past = json.loads((ROOT / "ota-historico.json").read_text(encoding="utf-8"))
    out = [{"revision": revision, "changes": changes}]
    last = int(revision[1:])
    for v in past:
        assert re.fullmatch(r"R\d+", v["revisao"]), "revisao: R e o número"
        n = int(v["revisao"][1:])
        if n == int(revision[1:]):
            continue
        assert n < last, "ota-historico.json: da versão mais nova para a mais antiga, sem repetir"
        last = n
        items = []
        for c in v["mudancas"]:
            assert c["tipo"] in KINDS, f"tipo deve ser um de {KINDS}"
            assert all(0 < len(c[k]) <= 140 for k in ("texto", "en", "es")), f"texto, en e es: 1 a 140 letras: {c}"
            if family in c.get("placas", [family]):
                items.append({"kind": c["tipo"], "text": c["texto"], "en": c["en"], "es": c["es"]})
        if items:
            out.append({"revision": v["revisao"], "changes": items})
    return out


def check_previous(manifest: dict, revision: str) -> None:
    """The version published today has to be in the history before a new one replaces it."""
    old = manifest.get("revision")
    past = {v["revisao"] for v in json.loads((ROOT / "ota-historico.json").read_text(encoding="utf-8"))}
    assert not old or old == revision or old in past, f"copie as mudanças da {old} para ota-historico.json"
