package cli

import (
	"strings"
	"testing"

	"github.com/baalimago/slivingdoc/internal/app"
)

// jsonHelpSources returns the help text of every command of the map by its
// canonical name, so one test covers the whole documented surface.
func jsonHelpSources(t *testing.T) map[string]string {
	t.Helper()
	help := map[string]string{}
	for key, command := range Commands(&stubEngine{}, app.ProcessOptions{}) {
		name, _, _ := strings.Cut(key, "|")
		help[name] = command.Help()
	}
	return help
}

// TestHelpTextNamesJSONContract proves the help a released binary prints
// teaches the whole JSON command matrix: the spellings of the flag, the
// JSONL streams and records, the schema version, the page flags with their
// defaults, and which commands accept the flag and which refuse it, so a
// caller never learns a supported spelling from a refusal and never reads
// that a refusing command takes it (README J3, J4; DocumentJSONContract.1).
func TestHelpTextNamesJSONContract(t *testing.T) {
	t.Parallel()
	help := jsonHelpSources(t)
	flatUsage := strings.Join(strings.Fields(Usage), " ")

	// The root usage is the one place the matrix is complete: the flag
	// spellings, the JSONL streams and records, the schema version, the page
	// flags with their defaults, and both command lists.
	for _, want := range []string{
		"-json", "--json", "-json=<bool>", "JSONL", "stdout", "stderr",
		"space.list", "--page N", "--page-size N", "one-based",
		"pull and commit also write one pull or commit record",
		"serve, login, logout and encrypt refuse -json",
		"one JSON object per line",
		"schema_version 1",
		"50 rows by default",
		"command could not be completed",
	} {
		if !strings.Contains(flatUsage, want) {
			t.Fatalf("root usage does not name %q:\n%s", want, Usage)
		}
	}

	// Each supported command says what its own record is.
	for name, want := range map[string]string{
		"pull":    "the pull record",
		"commit":  "the commit record",
		"status":  `{"type":"status"`,
		"log":     `{"type":"log"`,
		"version": "-json",
		"space":   "space.list",
	} {
		if !strings.Contains(help[name], want) {
			t.Fatalf("%s -h does not name %q:\n%s", name, want, help[name])
		}
	}
	// The space help is where pagination and the listing record are taught.
	for _, want := range []string{"-json", "space.list", "--page", "--page-size", "one-based", "defaults to 50", "picker"} {
		if !strings.Contains(help["space"], want) {
			t.Fatalf("space -h does not name %q:\n%s", want, help["space"])
		}
	}

	// A command that refuses the flag must not advertise it.
	for _, name := range []string{"serve", "login", "logout", "encrypt"} {
		if strings.Contains(help[name], "-json") {
			t.Fatalf("%s -h names -json although the router refuses it:\n%s", name, help[name])
		}
	}
}
