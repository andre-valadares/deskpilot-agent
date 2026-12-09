package main

import (
	"strings"
	"testing"
)

func TestBuildUpgradeScript(t *testing.T) {
	s, err := buildUpgradeScript(&Config{Token: "tok-1", ApiURL: "https://wol.example", Debug: true})
	if err != nil {
		t.Fatal(err)
	}
	want := "& ([scriptblock]::Create((irm " + upgradeScriptURL + "))) -Token 'tok-1' -Api 'https://wol.example' -FileLog"
	if s != want {
		t.Errorf("got  %q\nwant %q", s, want)
	}
	s, _ = buildUpgradeScript(&Config{Token: "tok-1", ApiURL: "https://wol.example"})
	if strings.Contains(s, "-FileLog") {
		t.Error("sem debug não deve passar -FileLog")
	}
	// Aspas simples permitiriam injetar comandos no PowerShell
	if _, err := buildUpgradeScript(&Config{Token: "x'; Remove-Item C:\\ -Recurse; '", ApiURL: "https://a"}); err == nil {
		t.Error("esperava recusar token com aspas simples")
	}
	if _, err := buildUpgradeScript(&Config{}); err == nil {
		t.Error("esperava recusar config vazia")
	}
}
