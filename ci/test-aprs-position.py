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

    # Stations around, for the live map
    near = lambda got, want: abs(got - want) < 0.002
    st = m.parse_station("PU2AAA-9>APDR16,TCPIP*,qAC,T2BR:=2319.02S/04613.38W>088/036 indo para casa")
    assert near(st["lat"], -23.3170) and near(st["lon"], -46.2230) and st["sym"] == "/>" and st["speed"] == 67 and st["course"] == 88, st
    assert st["comment"] == "indo para casa", st
    st = m.parse_station("N0CALL>APRS:/092345z4903.50N/07201.75W_220/004g005t077")
    assert near(st["lat"], 49.0583) and "speed" not in st, st
    st = m.parse_station("N0CALL>APRS:!/5L!!<*e7>7P[teste")
    assert near(st["lat"], 49.5) and near(st["lon"], -72.75) and st["sym"] == "/>" and st["speed"] == 67, st
    st = m.parse_station("N0CALL-9>S32U6T,WIDE1-1:`(_fn\"Oj/]teste=")
    assert near(st["lat"], 33.4273) and near(st["lon"], -12.129) and st["sym"] == "/j" and st["speed"] == 37 and st["course"] == 251, st
    st = m.parse_station("PY2XX>APRS:;REPETIDOR*111111z2319.02S/04613.38Wr145.350")
    assert st["call"] == "REPETIDOR" and st["sym"] == "/r", st
    assert m.parse_station("PY2XX>APRS:;REPETIDOR_111111z2319.02S/04613.38Wr")["gone"]
    for bad in ("", "x", "A>B:", "A>B:>status", "A>B:!lixo", "A>B:`", "A>B::PU2PNY-10:oi"):
        assert m.parse_station(bad) is None, bad
    assert m.map_filter({"latitude": -23.317, "longitude": -46.223}) == "r/-23.3170/-46.2230/50"
    assert m.map_filter({}) == "" and m.map_filter({"latitude": "x", "longitude": 1}) == ""
    assert m.login_line("PU2PNY-10").count("filter") == 0
    # Links between stations, trail and the area open on the panel
    hb = m.heard_by
    assert hb("APRS,PY2AAA-3*,WIDE2-1,qAR,PY2IGT-10") == ["PY2AAA-3", "PY2IGT-10"]
    assert hb("APRS,PY2AAA-3,WIDE1*,PY2BBB-1*,WIDE2*,qAO,PY2IGT") == ["PY2AAA-3", "PY2BBB-1", "PY2IGT"]
    assert hb("APRS,WIDE1-1,WIDE2-1,qAR,PY2IGT") == ["PY2IGT"]
    assert hb("APRS,TCPIP*,qAC,T2BR") == [] and hb("APRS,qAS,PY2X") == [] and hb("APRS") == [] and hb("APRS,qAR") == []
    st = m.parse_station("PU2AAA-9>APDR16,PY2AAA-3*,qAR,PY2IGT:=2319.02S/04613.38W>")
    assert st["via"] == ["PY2AAA-3", "PY2IGT"], st
    assert "via" not in m.parse_station("PY2XX>APRS,qAR,PY2IGT:;REPETIDOR*111111z2319.02S/04613.38Wr")
    box = {}
    P = lambda la, **k: dict({"call": "PU2AAA-9", "lat": la, "lon": -46.0}, **k)
    m.keep_station(box, P(-23.0, via=["PY2IGT"]), 100); m.keep_station(box, P(-23.0001), 110)
    assert "trail" not in box["PU2AAA-9"] and box["PU2AAA-9"]["via"] == ["PY2IGT"], box
    assert m.buddies(box, 120) == "b/PY2IGT"
    for i in range(50):
        m.keep_station(box, P(-23.0 - i / 100), 200 + i * 60)
    assert len(box["PU2AAA-9"]["trail"]) == m.TRAIL and box["PU2AAA-9"]["trail"][-1] == [-23.49, -46.0] and "via" not in box["PU2AAA-9"]
    v = {"n": -22, "w": -47, "s": -24, "e": -45, "at": 1000}
    assert m.view_filter(v, 1010) == "a/-22.00/-47.00/-24.00/-45.00"
    assert m.view_filter(v, 1100) == "" and m.view_filter({}, 1) == "" and m.view_filter({**v, "n": -30}, 1010) == "" and m.view_filter({**v, "n": "x y"}, 1010) == ""
    box = {}
    for i in range(1700):
        m.keep_station(box, {"call": f"S{i}", "lat": 0, "lon": 0}, i)
    assert len(box) == m.MAX_STATIONS and "S1699" in box

    print("PASS: APRS position formatting verified in software")
    return 0


if __name__ == "__main__":
    sys.exit(main())
