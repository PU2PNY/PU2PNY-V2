package main

import "strings"

// ownKeyNetwork tells which DMR network only accepts the personal key of the user.
// The usual "passw0rd" is refused there, and insisting may block the address of the house.
func ownKeyNetwork(kind, addr string) string {
	kind, addr = strings.ToLower(strings.TrimSpace(kind)), strings.ToLower(strings.TrimSpace(addr))
	switch {
	case kind == "tgif", addr == "tgif.network", strings.HasSuffix(addr, ".tgif.network"):
		return "TGIF"
	case kind == "brandmeister", strings.HasSuffix(addr, ".brandmeister.network"):
		return "BrandMeister"
	}
	return ""
}

// sameServerKey: a saved password is only reused on the server it was typed for. The
// servers of one of these networks share the key of the user.
func sameServerKey(oldKind, oldAddr, kind, addr string) bool {
	if strings.EqualFold(strings.TrimSpace(oldAddr), strings.TrimSpace(addr)) {
		return true
	}
	n := ownKeyNetwork(kind, addr)
	return n != "" && n == ownKeyNetwork(oldKind, oldAddr)
}

// dpxPassword is the public one of the HotspotDPX network, the same for everybody.
const dpxPassword = "DPXBRA"

func defaultDMRPassword(kind string) string {
	if strings.EqualFold(kind, "DMR+") {
		return "PASSWORD"
	}
	if strings.EqualFold(kind, "DPX") {
		return dpxPassword
	}
	return "passw0rd"
}

// missingServerKey returns what to tell the user when the network needs a key not given.
func missingServerKey(kind, addr, pass string) string {
	if pass != "" && pass != "passw0rd" {
		return ""
	}
	switch ownKeyNetwork(kind, addr) {
	case "TGIF":
		return "O TGIF exige a sua chave de segurança. Entre em tgif.network, abra Security, copie a chave e cole no campo da senha."
	case "BrandMeister":
		return "O BrandMeister exige a sua senha de hotspot. Entre em brandmeister.network, abra SelfCare, crie a senha em Hotspot Security e digite aqui."
	}
	return ""
}

// dmrFallbackPassword is used when nothing was saved. Only HotspotDPX differs here: the
// other networks keep the configuration they always had.
func dmrFallbackPassword(kind string) string {
	if strings.EqualFold(kind, "DPX") {
		return dpxPassword
	}
	return "passw0rd"
}

// iniPassword writes the password the way DMRGateway reads it. Without quotes, "#" starts a
// comment: "ab#c" became "ab" (refused) and "#abc" became empty, which ends the program.
// Any other password is written as it always was.
func iniPassword(pw string) string {
	if strings.Contains(pw, "#") || pw != strings.TrimSpace(pw) || len(pw) > 1 && pw[0] == '"' && pw[len(pw)-1] == '"' {
		return `"` + pw + `"`
	}
	return pw
}

var dmrGatewayLog = "/var/log/dmrgateway.log"

// gatewayDeath tells why a gateway that is not running ended, when its log says it.
func gatewayDeath(gw string) string {
	if gw == "DMRGateway" {
		log := tailBytes(dmrGatewayLog, 8192)
		switch {
		case strings.Contains(log, "Could not lookup the address"):
			return "lookup"
		case strings.Contains(log, "!password.empty()"):
			return "auth"
		}
	}
	return "gateway_off"
}
