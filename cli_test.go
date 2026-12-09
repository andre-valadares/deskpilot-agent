package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestIsCLICommand(t *testing.T) {
	cases := map[string]struct {
		args []string
		want bool
	}{
		"sem args (serviço)": {nil, false},
		"flag de instalação": {[]string{"--install", "--token=x"}, false},
		"subcomando":         {[]string{"restart"}, true},
	}
	for name, c := range cases {
		if got := isCLICommand(c.args); got != c.want {
			t.Errorf("%s: got %v want %v", name, got, c.want)
		}
	}
}

func TestRunCLIVersionAndUnknown(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := runCLI([]string{"version"}, &out, &errOut); code != 0 || strings.TrimSpace(out.String()) != version {
		t.Fatalf("version: code=%d out=%q", code, out.String())
	}
	out.Reset()
	if code := runCLI([]string{"xpto"}, &out, &errOut); code != 2 || !strings.Contains(errOut.String(), "comando desconhecido") {
		t.Fatalf("desconhecido: code=%d err=%q", code, errOut.String())
	}
}

func TestParseOnOff(t *testing.T) {
	for in, want := range map[string]bool{"on": true, "TRUE": true, "off": false, "false": false} {
		got, err := parseOnOff(in)
		if err != nil || got != want {
			t.Errorf("%q: got %v err %v", in, got, err)
		}
	}
	if _, err := parseOnOff("talvez"); err == nil {
		t.Error("esperava erro para valor inválido")
	}
}

func TestMaskToken(t *testing.T) {
	if got := maskToken("7f5c2e51-a0f7-47d4-863a-ae82beec80f9"); got != "7f5c…80f9" {
		t.Errorf("got %q", got)
	}
	if got := maskToken("curto"); got != "****" {
		t.Errorf("got %q", got)
	}
}
