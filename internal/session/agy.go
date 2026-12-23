package session

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"al.essio.dev/pkg/shellescape"

	"github.com/asheshgoplani/agent-deck/internal/shellwords"
)

const defaultAgyCommand = "agy"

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
	if envDir := strings.TrimSpace(os.Getenv("ANTIGRAVITY_DATA_DIR")); envDir != "" {
		return ExpandPath(envDir)
	}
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

// GetAgyOptions returns Antigravity-specific options from ToolOptionsJSON, or nil if unset.
func (i *Instance) GetAgyOptions() *AgyOptions {
	if len(i.ToolOptionsJSON) == 0 {
		return nil
	}
	opts, err := UnmarshalAgyOptions(i.ToolOptionsJSON)
	if err != nil {
		return nil
	}
	return opts
}

// SetAgyOptions stores Antigravity-specific options into ToolOptionsJSON.
func (i *Instance) SetAgyOptions(opts *AgyOptions) error {
	if opts == nil {
		i.ToolOptionsJSON = nil
		return nil
	}
	data, err := MarshalToolOptions(opts)
	if err != nil {
		return err
	}
	i.ToolOptionsJSON = data
	return nil
}

// effectiveAgySessionIDWith is EffectiveAgySessionID decided on f, a locked
// copy of the session's fields (#3639).
func (i *Instance) effectiveAgySessionIDWith(f DisplayFields) string {
	if id := strings.TrimSpace(f.AntigravitySessionID); id != "" {
		return id
	}
	if id := extractAntigravityConversationID(f.Command, f.Wrapper); id != "" {
		return id
	}
	if opts, err := UnmarshalAgyOptions(f.ToolOptionsJSON); err == nil && opts != nil {
		if id := strings.TrimSpace(opts.ResumeConversationID); id != "" {
			return id
		}
	}
	if f.AntigravitySessionCleared {
		return ""
	}
	return strings.TrimSpace(f.GenericSessionID)
}

// EffectiveAgySessionID returns the bound Antigravity conversation ID for this
// instance, preferring AntigravitySessionID (and explicit --conversation flags)
// and falling back to legacy custom-tool GenericSessionID unless cleared.
func (i *Instance) EffectiveAgySessionID() string {
	if i == nil {
		return ""
	}
	if id := i.effectiveAntigravitySessionID(); id != "" {
		return id
	}
	i.mu.RLock()
	cleared := i.antigravitySessionCleared
	generic := strings.TrimSpace(i.GenericSessionID)
	i.mu.RUnlock()
	if cleared {
		return ""
	}
	return generic
}

// PersistAntigravitySessionBindingFromHook validates and persists an Antigravity
// hook conversation ID onto an existing Antigravity instance row in this storage.
// It refuses invalid IDs, non-Antigravity instances, foreign-cwd hooks, and
// unbacked overwrites of an already-bound conversation ID.
func (s *Storage) PersistAntigravitySessionBindingFromHook(id, sessionID, cwd string, detectedAt time.Time) (bool, error) {
	sessionID = strings.TrimSpace(sessionID)
	if id == "" || !IsValidAgyConversationID(sessionID) {
		return false, nil
	}
	normalized, err := normalizeToolSessionID(FieldAntigravitySessionID, sessionID)
	if err != nil || normalized != sessionID {
		return false, nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db == nil {
		return false, fmt.Errorf("storage database not initialized")
	}
	row, err := s.db.LoadInstanceByID(id)
	if err != nil {
		return false, err
	}
	if row == nil {
		return false, nil
	}
	if !IsAntigravityTool(row.Tool) {
		return true, nil
	}
	var extraPaths []string
	if len(row.ToolData) > 0 {
		var td struct {
			AdditionalPaths []string `json:"additional_paths"`
		}
		if json.Unmarshal(row.ToolData, &td) == nil {
			extraPaths = td.AdditionalPaths
		}
	}
	probe := &Instance{
		ProjectPath:     row.ProjectPath,
		WorktreePath:    row.WorktreePath,
		AdditionalPaths: extraPaths,
	}
	if probe.hookCwdIsForeign(cwd) {
		return true, nil
	}
	existing := ReadAntigravitySessionIDFromToolData(row.ToolData)
	if existing == sessionID {
		return true, nil
	}
	rowAccount := instanceDataFromRow(row).Account
	dataDir := antigravityDataDirFor(rowAccount, s.profile, true)
	if existing != "" && !antigravityConversationExistsInDir(dataDir, sessionID) {
		return true, nil
	}
	return true, s.db.WriteAntigravitySessionBinding(id, sessionID, detectedAt)
}

// IsValidAgyConversationID reports whether id is a well-formed Antigravity
// conversation identifier safe to pass directly to `--conversation <id>` and
// join as a single path segment. Accepts 1..128 characters starting with an
// ASCII alphanumeric followed by `[a-zA-Z0-9._-]`.
func IsValidAgyConversationID(id string) bool {
	trimmed := strings.TrimSpace(id)
	if trimmed == "" || len(trimmed) > 128 {
		return false
	}
	for idx, r := range trimmed {
		isAlphaNum := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
		if idx == 0 {
			if !isAlphaNum {
				return false
			}
			continue
		}
		if !isAlphaNum && r != '.' && r != '_' && r != '-' {
			return false
		}
	}
	return true
}

func antigravityTokensHaveFlag(tokens []string, flag string) bool {
	prefix := flag + "="
	for _, tok := range tokens {
		if tok == flag || strings.HasPrefix(tok, prefix) {
			return true
		}
	}
	return false
}

// agyOptionFlagsFor formats Antigravity CLI flags from per-session AgyOptions
// and [antigravity] config defaults, omitting any flag already explicitly
// present in baseCommand.
func (i *Instance) agyOptionFlagsFor(baseCommand string, opts *AgyOptions) string {
	tokens, _ := shellwords.Split(baseCommand)

	var model, effort, mode, agent string
	var dangerous, sandbox bool
	var extraArgs []string
	if opts != nil {
		model = strings.TrimSpace(opts.Model)
		effort = strings.TrimSpace(opts.Effort)
		mode = strings.TrimSpace(opts.Mode)
		agent = strings.TrimSpace(opts.Agent)
		dangerous = opts.DangerousMode
		sandbox = opts.Sandbox
		extraArgs = opts.ExtraArgs
	} else if userConfig, err := LoadUserConfig(); err == nil && userConfig != nil {
		eff := userConfig.EffectiveAntigravitySettings()
		model = strings.TrimSpace(eff.DefaultModel)
		effort = strings.TrimSpace(eff.Effort)
		mode = strings.TrimSpace(eff.Mode)
		agent = strings.TrimSpace(eff.Agent)
		dangerous = eff.DangerousMode
		sandbox = eff.Sandbox
		extraArgs = eff.ExtraArgs
	}

	var b strings.Builder
	if model != "" && !antigravityTokensHaveFlag(tokens, "--model") {
		b.WriteString(" --model ")
		b.WriteString(shellescape.Quote(model))
	}
	if effort != "" && !antigravityTokensHaveFlag(tokens, "--effort") {
		b.WriteString(" --effort ")
		b.WriteString(shellescape.Quote(effort))
	}
	if mode != "" && !antigravityTokensHaveFlag(tokens, "--mode") {
		b.WriteString(" --mode ")
		b.WriteString(shellescape.Quote(mode))
	}
	if agent != "" && !antigravityTokensHaveFlag(tokens, "--agent") {
		b.WriteString(" --agent ")
		b.WriteString(shellescape.Quote(agent))
	}
	if dangerous && !antigravityTokensHaveFlag(tokens, "--dangerously-skip-permissions") {
		b.WriteString(" --dangerously-skip-permissions")
	}
	if sandbox && !antigravityTokensHaveFlag(tokens, "--sandbox") {
		b.WriteString(" --sandbox")
	}
	if i != nil {
		if parentDir := strings.TrimSpace(i.ParentProjectPath); parentDir != "" && parentDir != i.ProjectPath &&
			!antigravityHasAddDir(baseCommand, parentDir) {
			b.WriteString(" --add-dir ")
			b.WriteString(shellescape.Quote(parentDir))
		}
		for _, addPath := range i.AdditionalPaths {
			if trimmedPath := strings.TrimSpace(addPath); trimmedPath != "" &&
				!antigravityHasAddDir(baseCommand, trimmedPath) {
				b.WriteString(" --add-dir ")
				b.WriteString(shellescape.Quote(trimmedPath))
			}
		}
	}
	for _, arg := range extraArgs {
		if trimmedArg := strings.TrimSpace(arg); trimmedArg != "" {
			b.WriteString(" ")
			b.WriteString(shellescape.Quote(trimmedArg))
		}
	}
	return b.String()
}
