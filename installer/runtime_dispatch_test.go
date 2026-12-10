package main

import (
	"encoding/binary"
	"strings"
	"testing"
	"unicode/utf16"
)

func TestUnifiedRuntimeDispatch(t *testing.T) {
	for _, s := range []string{"--service", "--server-console", "--version", "--init", "--check-config", "--migrate-config"} {
		if !runtimeServerMode([]string{s}) {
			t.Fatal(s)
		}
	}
	for _, s := range []string{"--install", "--uninstall", "--tray", "--status", "--start", "--stop", "--restart", "--firewall", "--reset-admin"} {
		if runtimeServerMode([]string{s}) {
			t.Fatal(s)
		}
	}
	if !runtimeServerMode([]string{"--config", "example.json", "--reset-admin"}) {
		t.Fatal("worker missing")
	}
}

func TestBuildTrayAutoStartTaskXML(t *testing.T) {
	raw := buildTrayAutoStartTaskXML(`C:\Program Files\OnTechChatServer\bin\OnTechChat.Server.exe`, `C:\Program Files\OnTechChatServer`)
	if len(raw) < 4 || raw[0] != 0xFF || raw[1] != 0xFE {
		t.Fatalf("expected UTF-16LE BOM, got %x", raw[:min(len(raw), 4)])
	}
	u16 := make([]uint16, (len(raw)-2)/2)
	for i := range u16 {
		u16[i] = binary.LittleEndian.Uint16(raw[2+i*2:])
	}
	text := string(utf16.Decode(u16))
	for _, want := range []string{
		"<LogonTrigger>",
		"<Delay>PT5S</Delay>",
		"<GroupId>S-1-5-32-545</GroupId>",
		"<RunLevel>LeastPrivilege</RunLevel>",
		"<ExecutionTimeLimit>PT0S</ExecutionTimeLimit>",
		"<Arguments>--tray --startup --tray-direct</Arguments>",
		`C:\Program Files\OnTechChatServer\bin\OnTechChat.Server.exe`,
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("tray task XML missing %q", want)
		}
	}
}
