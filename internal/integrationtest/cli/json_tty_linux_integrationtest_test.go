//go:build linux

package cli

// The passphrase ask of a JSONL process: it never happens, even on a
// terminal, because the record stream carries no prompt (README J1, J4).

import (
	"path/filepath"
	"strings"
	"testing"

	. "github.com/baalimago/slivingdoc/internal/integrationtest/itest"

	"github.com/baalimago/slivingdoc/internal/credentials"
	"github.com/baalimago/slivingdoc/internal/keyrecord"
)

// passphrasePromptText is the label the terminal ask writes, as the masked
// read renders it.
const passphrasePromptText = "Passphrase or recovery code: "

// TestScenarioJSONPullNeverAsks proves the ask is a text-mode fact: with an
// encrypted notebook and no key material in the environment, `-json pull`
// ends at the KEY_REQUIRED record without writing a prompt, while the same
// command without the flag still asks, stays silent on the terminal, and
// succeeds.
func TestScenarioJSONPullNeverAsks(t *testing.T) {
	t.Parallel()
	env, root, _ := RealCLIEnv(t, "integrationtest-json-prompt")
	// One configuration directory for every process of this scenario, and an
	// empty home, so the key record of the converted notebook is the only
	// key material any of them sees.
	env = append(env, credentials.DirEnv+"="+PrivateTempDir(t), "HOME="+PrivateTempDir(t))
	notes := filepath.Join(root, "notes")
	secret := "integration passphrase 5a2c"
	cheap := append(append([]string{}, env...), HelperKDFEnv+"=1")
	configured := append(append([]string{}, cheap...), keyrecord.PassphraseEnv+"="+secret)

	WriteCLIFile(t, filepath.Join(notes, "a.md"), "secret\n")
	RunCLIOK(t, "real", configured, nil, "pull", notes)
	RunCLIOK(t, "real", configured, nil, "commit", notes, "-m", "encrypt the notebook")
	if code, stdout, stderr := RunCLI(t, "real", configured, "encrypt", "init", notes); code != 0 {
		t.Fatalf("encrypt init = exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}

	code, terminal := RunCLIOnTypedTTY(t, "real", cheap, nil, "-json", "pull", notes)
	if strings.Contains(terminal, passphrasePromptText) {
		t.Fatalf("-json pull asked for a passphrase: %q", terminal)
	}
	if code != 1 {
		t.Fatalf("-json pull without key material = exit %d, want 1; terminal: %q", code, terminal)
	}
	record := onlyJSONRecord(t, jsonRecords(t, terminal, "terminal"), "error", "terminal")
	if message, _ := record["message"].(string); !strings.HasPrefix(message, "STORAGE_FAILURE · KEY_REQUIRED") {
		t.Fatalf("error record = %v, want the authored KEY_REQUIRED line", record)
	}

	// Without the flag the ask is unchanged: one masked read, then the plain
	// report of the pull it authorized (J7).
	code, terminal = RunCLIOnTypedTTY(t, "real", cheap,
		[]TtyStep{{After: passphrasePromptText, Typed: secret + "\n"}}, "pull", notes)
	if code != 0 {
		t.Fatalf("text pull with the secret typed = exit %d, want 0; terminal: %q", code, terminal)
	}
	if strings.Contains(terminal, secret) {
		t.Fatalf("the terminal echoes the typed secret: %q", terminal)
	}
	if !strings.Contains(StripANSI(terminal), "OK  generation ") {
		t.Fatalf("text pull = %q, want the plain report after the ask", terminal)
	}
}
