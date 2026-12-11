package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/asheshgoplani/agent-deck/internal/session"
)

// TestAntigravityPreviewPane_SingleStatusLine verifies that selecting an
// Antigravity session in the TUI renders only one tool status line (from the
// Antigravity section) and never falls through into the generic custom-tool
// section that would print a duplicate "Status:  ○ Not connected" line.
func TestAntigravityPreviewPane_SingleStatusLine(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	session.ClearUserConfigCache()
	t.Cleanup(session.ClearUserConfigCache)

	// Even when a user has a legacy [tools.antigravity] section in config.toml,
	// preview must not render the generic custom-tool block alongside Antigravity.
	cfgDir := filepath.Join(home, ".agent-deck")
	if err := os.MkdirAll(cfgDir, 0o700); err != nil {
		t.Fatal(err)
	}
	cfgContent := "[tools.antigravity]\ncommand = \"agy\"\nicon = \"🪐\"\n"
	if err := os.WriteFile(filepath.Join(cfgDir, "config.toml"), []byte(cfgContent), 0o600); err != nil {
		t.Fatal(err)
	}
	session.ClearUserConfigCache()

	h := NewHome()
	h.width, h.height = 120, 40

	inst := session.NewInstanceWithTool("agy-worker", t.TempDir(), "antigravity")
	inst.Status = session.StatusWaiting
	inst.AntigravitySessionID = "conv-agy-preview-1"
	inst.AntigravityDetectedAt = time.Now()

	h.flatItems = []session.Item{{Type: session.ItemTypeSession, Session: inst}}
	h.refreshSessionRenderSnapshot([]*session.Instance{inst})

	plain := stripAnsi(h.renderPreviewPane(100, 40))

	if got := strings.Count(plain, "Status:"); got != 1 {
		t.Fatalf("expected exactly 1 Status: line in Antigravity preview, got %d:\n%s", got, plain)
	}
	if strings.Contains(plain, "Not connected") {
		t.Fatalf("bound Antigravity preview must not show 'Not connected':\n%s", plain)
	}
	if !strings.Contains(plain, "conv-agy-preview-1") {
		t.Fatalf("bound Antigravity preview missing conversation ID:\n%s", plain)
	}
}
