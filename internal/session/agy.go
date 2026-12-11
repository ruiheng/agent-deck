package session

import (
	"os"
	"path/filepath"
	"strings"
)

// IsAntigravityTool reports whether tool is the built-in Antigravity CLI tool
// ("antigravity" or legacy "agy" alias).
func IsAntigravityTool(tool string) bool {
	return CanonicalToolName(tool) == "antigravity"
}

// GetAgyCommand returns the configured Antigravity CLI command, falling back
// to the default `agy` binary.
func GetAgyCommand() string {
	return GetToolCommand("antigravity")
}

// GetAgyConfigDir returns the Antigravity CLI configuration directory
// (hosting hooks.json). Respects AGY_CONFIG_DIR and defaults to
// ~/.gemini/config. Panics in tests if it resolves inside the real home.
func GetAgyConfigDir() string {
	return sandboxedToolDir("agy config", getAgyConfigDirUnguarded())
}

func getAgyConfigDirUnguarded() string {
	if envDir := strings.TrimSpace(os.Getenv("AGY_CONFIG_DIR")); envDir != "" {
		return ExpandPath(envDir)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(os.TempDir(), ".gemini", "config")
	}
	return filepath.Join(home, ".gemini", "config")
}

// GetAgyDataDir returns the Antigravity CLI data root (hosting brain/<cid>
// transcripts and artifacts). Respects AGY_DATA_DIR and defaults to
// ~/.gemini/antigravity-cli. Panics in tests if it resolves inside real home.
func GetAgyDataDir() string {
	return sandboxedToolDir("agy data", getAgyDataDirUnguarded())
}

func getAgyDataDirUnguarded() string {
	if envDir := strings.TrimSpace(os.Getenv("AGY_DATA_DIR")); envDir != "" {
		return ExpandPath(envDir)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(os.TempDir(), ".gemini", "antigravity-cli")
	}
	return filepath.Join(home, ".gemini", "antigravity-cli")
}

// GetAgyHooksPath returns the path to Antigravity CLI's global hooks.json.
func GetAgyHooksPath() string {
	return filepath.Join(GetAgyConfigDir(), "hooks.json")
}

// EffectiveAgySessionID returns the bound Antigravity conversation ID for this
// instance, preferring AntigravitySessionID (and explicit --conversation flags)
// and falling back to legacy custom-tool GenericSessionID.
func (i *Instance) EffectiveAgySessionID() string {
	if i == nil {
		return ""
	}
	if id := i.effectiveAntigravitySessionID(); id != "" {
		return id
	}
	return strings.TrimSpace(i.GenericSessionID)
}
