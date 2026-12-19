#!/usr/bin/env python3
"""SW test: APRS manual-position packet formatting in 2pny-aprs 0.3.28.

Validates lat/lon -> APRS DDMM.mmN/DDDMM.mmW conversion and the full
uncompressed position packet, without any network I/O.
"""
from __future__ import annotations

import importlib.util
import sys
from pathlib import Path

REPO = Path(__file__).resolve().parents[1]
APRS = REPO / "src" / "2pny-aprs-0.3.28.py"


def load_module():
    spec = importlib.util.spec_from_file_location("aprs_mod", APRS)
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


def main() -> int:
    assert APRS.is_file(), "aprs 0.3.28 missing"
    m = load_module()

    assert m.fmt_lat(-23.3170) == "2319.02S", m.fmt_lat(-23.3170)
    assert m.fmt_lon(-46.2230) == "04613.38W", m.fmt_lon(-46.2230)
    assert m.fmt_lat(0.0) == "0000.00N", m.fmt_lat(0.0)
    assert m.fmt_lon(10.5) == "01030.00E", m.fmt_lon(10.5)

    pkt = m.position_packet("PU2PNY-10", -23.3170, -46.2230, "/-", "teste")
    assert pkt == "PU2PNY-10>APRS,TCPIP*:!2319.02S/04613.38W-teste", pkt

    # default symbol when empty -> house "/-"
    pkt2 = m.position_packet("PU2PNY-10", 0.0, 0.0, "", "")
    assert pkt2 == "PU2PNY-10>APRS,TCPIP*:!0000.00N/00000.00E-", pkt2

    print("PASS: APRS position formatting verified in software")
    return 0


if __name__ == "__main__":
    sys.exit(main())
