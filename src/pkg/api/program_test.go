package api

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func parseCommands(commands string) (*Program, error) {
	return ParseProgram([]byte(fmt.Sprintf(`{"address": "modbus.invalid:4196", "commands": %s}`, commands)))
}

func TestParseProgram_ValidCommands(t *testing.T) {
	for _, commands := range []string{
		`[[{"command": "on", "relay": 1}]]`,
		`[[{"command": "off", "relay": 256}]]`,
		`[[{"command": "toggle", "relay": 65536}]]`,
		`[]`,
	} {
		if _, err := parseCommands(commands); err != nil {
			t.Errorf("%s: %v", commands, err)
		}
	}
}

func TestParseProgram_InvalidCommands(t *testing.T) {
	tests := []struct {
		name     string
		commands string
		want     string
	}{
		{"relay 0", `[[{"command": "on", "relay": 0}]]`, "relay 0 is out of range"},
		{"negative relay", `[[{"command": "on", "relay": -1}]]`, "relay -1 is out of range"},
		{"relay past the last coil", `[[{"command": "on", "relay": 65537}]]`, "relay 65537 is out of range"},
		{"no relay", `[[{"command": "on"}]]`, "relay 0 is out of range"},
		{"unknown command", `[[{"command": "blink", "relay": 1}]]`, `unknown command "blink"`},
		{"no command", `[[{"relay": 1}]]`, `unknown command ""`},
		{
			"bad command after good ones",
			`[[{"command": "on", "relay": 1}], [{"command": "off", "relay": 1}, {"command": "on", "relay": 0}]]`,
			"command group 2, command 2: relay 0 is out of range",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := parseCommands(tt.commands)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("got %v, want an error containing %q", err, tt.want)
			}
		})
	}
}

func TestParseProgramFromFile_SamplePrograms(t *testing.T) {
	paths, err := filepath.Glob("../../../sample-programs/*.json")
	if err != nil || len(paths) == 0 {
		t.Fatalf("no sample programs found (error: %v)", err)
	}
	for _, path := range paths {
		if _, err := ParseProgramFromFile(path); err != nil {
			t.Errorf("%s: %v", path, err)
		}
	}
}
