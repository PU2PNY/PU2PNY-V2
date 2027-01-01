package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// Report of PY3NY: in DMR on XLX026, choosing TGIF with the field empty sent the password
// of the XLX, and TGIF refused it without any explanation.
func TestR38OwnKeyNetworks(t *testing.T) {
	_, do := r21Setup(t)
	c := loadConfig()
	c.Protocol, c.Profiles = "DMR", map[string]ProtocolProfile{}
	if err := saveConfig(c); err != nil {
		t.Fatal(err)
	}
	post := func(action, body string) (int, string) {
		code, b := do("POST", "/api/protocol/profiles", `{"action":"`+action+`","activate":false,"slot":4,"protocol":"DMR","rx":"438.800","dmr_slot":"2","color_code":1,`+body+`}`)
		return code, marshalCompact(b)
	}
	const (
		xlx  = `"network_kind":"XLX","server_name":"XLX026","server_address":"82.152.175.30","server_port":62030,"module":"C"`
		tgif = `"network_kind":"TGIF","server_name":"TGIF_Network","server_address":"tgif.network","server_port":62031`
		bm   = `"network_kind":"BrandMeister","server_name":"BM_7242","server_address":"7242.master.brandmeister.network","server_port":62031`
		bm2  = `"network_kind":"BrandMeister","server_name":"BM_3102","server_address":"3102.master.brandmeister.network","server_port":62031`
		free = `"network_kind":"FreeDMR","server_name":"FreeDMR_Brasil","server_address":"br.freedmr.uk","server_port":62031`
	)
	pass := func() string { return loadConfig().Profiles["DMR"].ServerPassword }
	ok := func(body, want string) {
		t.Helper()
		if code, b := post("save", body); code != 200 || pass() != want || loadConfig().ServerPassword != want {
			t.Fatalf("%d %s perfil=%q ativo=%q quero=%q", code, b, pass(), loadConfig().ServerPassword, want)
		}
	}
	refused := func(action, body, word string) {
		t.Helper()
		before := pass()
		if code, b := post(action, body); code != 400 || !strings.Contains(b, word) || pass() != before {
			t.Fatal(action, code, b)
		}
	}
	ok(xlx+`,"server_password":"passw0rd"`, "passw0rd")
	refused("save", tgif, "TGIF")
	refused("slot", tgif, "TGIF")
	refused("save", tgif+`,"server_password":"passw0rd"`, "TGIF")
	refused("save", bm, "BrandMeister")
	refused("save", xlx+`,"dmr_slot":"both","dmr_net2_enabled":true,"dmr_net2_kind":"TGIF","dmr_net2_address":"tgif.network"`, "TGIF")
	ok(tgif+`,"server_password":"chaveTGIF"`, "chaveTGIF")
	ok(tgif, "chaveTGIF")
	if err := writeDMRGatewayINI(loadConfig()); err != nil {
		t.Fatal(err)
	}
	ini := readFile(filepath.Join(mmdvmDir, "DMRGateway.ini"))
	for _, w := range []string{"Address=tgif.network", "Password=chaveTGIF", "PassAllTG=2"} {
		if !strings.Contains(ini, w) {
			t.Error("falta no DMRGateway.ini:", w)
		}
	}
	refused("save", bm, "BrandMeister") // the key of TGIF does not go to BrandMeister
	ok(free, "passw0rd")                // nor to a server that uses the common password
	ok(bm+`,"server_password":"senhaBM"`, "senhaBM")
	ok(bm2, "senhaBM") // same network, same key
	ok(xlx, "passw0rd")
}
