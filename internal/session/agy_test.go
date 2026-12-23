package session

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestAgyTranscriptPath_ExactBindingOnlyNoMtimeLeak(t *testing.T) {
	dataDir := t.TempDir()
	t.Setenv("AGY_DATA_DIR", dataDir)

	projectDir := t.TempDir()
	convA := "11111111-1111-1111-1111-111111111111"
	logsDirA := filepath.Join(dataDir, "brain", convA, ".system_generated", "logs")
	if err := os.MkdirAll(logsDirA, 0o755); err != nil {
		t.Fatal(err)
	}
	transcriptA := filepath.Join(logsDirA, "transcript.jsonl")
	content := `{"type":"USER_INPUT","content":"hello"}` + "\n" +
		`{"type":"PLANNER_RESPONSE","content":"","thinking":"still thinking"}` + "\n" +
		`{"type":"PLANNER_RESPONSE","content":"final agy answer"}` + "\n"
	if err := os.WriteFile(transcriptA, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	// Sibling session in the SAME workspace with no bound ID must NOT fall back to mtime.
	unbound := NewInstanceWithTool("agy-unbound", projectDir, "antigravity")
	if got := AgyTranscriptPath(unbound); got != "" {
		t.Fatalf("unbound AgyTranscriptPath() = %q, want empty (no mtime cross-session leak)", got)
	}
	if _, err := unbound.GetLastResponse(); err == nil {
		t.Fatal("unbound GetLastResponse() succeeded unexpectedly; must not read sibling transcript")
	}

	// Bound session reads exact conversation transcript_full.jsonl or transcript.jsonl fallback.
	bound := NewInstanceWithTool("agy-bound", projectDir, "antigravity")
	bound.AntigravitySessionID = convA
	if got := AgyTranscriptPath(bound); got != transcriptA {
		t.Fatalf("AgyTranscriptPath(bound) = %q, want %q", got, transcriptA)
	}
	resp, err := bound.GetLastResponse()
	if err != nil {
		t.Fatalf("bound GetLastResponse: %v", err)
	}
	if resp.Content != "final agy answer" || resp.Tool != "antigravity" || resp.SessionID != convA {
		t.Fatalf("unexpected last response: %+v", resp)
	}

	// When transcript_full.jsonl exists alongside transcript.jsonl, prefer transcript_full.jsonl.
	fullPath := filepath.Join(logsDirA, "transcript_full.jsonl")
	fullContent := `{"type":"PLANNER_RESPONSE","content":"full untruncated answer"}` + "\n"
	if err := os.WriteFile(fullPath, []byte(fullContent), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := AgyTranscriptPath(bound); got != fullPath {
		t.Fatalf("AgyTranscriptPath(bound) = %q, want %q", got, fullPath)
	}
	respFull, err := bound.GetLastResponse()
	if err != nil {
		t.Fatalf("bound GetLastResponse (full): %v", err)
	}
	if respFull.Content != "full untruncated answer" {
		t.Fatalf("GetLastResponse content = %q, want %q", respFull.Content, "full untruncated answer")
	}
}

func TestReadAntigravitySessionIDFromToolData_LegacyAgyKeyFallback(t *testing.T) {
	legacy := json.RawMessage(`{"agy_session_id":"conv-legacy-1","agy_detected_at":1700000000}`)
	if got := ReadAntigravitySessionIDFromToolData(legacy); got != "conv-legacy-1" {
		t.Fatalf("legacy fallback ID = %q, want conv-legacy-1", got)
	}
	if got := ReadAntigravityDetectedAtFromToolData(legacy); got.Unix() != 1700000000 {
		t.Fatalf("legacy fallback detected_at = %d, want 1700000000", got.Unix())
	}

	// Explicit empty antigravity_session_id (intentional clear) must NOT fall back to legacy agy_session_id.
	cleared := json.RawMessage(`{"antigravity_session_id":"","agy_session_id":"conv-legacy-1"}`)
	if got := ReadAntigravitySessionIDFromToolData(cleared); got != "" {
		t.Fatalf("cleared antigravity_session_id = %q, want empty", got)
	}

	// Primary key wins when both exist.
	both := json.RawMessage(`{"antigravity_session_id":"conv-new-2","agy_session_id":"conv-legacy-1","antigravity_detected_at":1700000123}`)
	if got := ReadAntigravitySessionIDFromToolData(both); got != "conv-new-2" {
		t.Fatalf("primary ID = %q, want conv-new-2", got)
	}
	if got := ReadAntigravityDetectedAtFromToolData(both); got.Unix() != 1700000123 {
		t.Fatalf("primary detected_at = %d, want 1700000123", got.Unix())
	}
}

func TestUpdateHookStatus_BindsAntigravitySessionID(t *testing.T) {
	projectDir := t.TempDir()
	inst := NewInstanceWithTool("agy-hook-bind", projectDir, "antigravity")
	inst.UpdateHookStatus(&HookStatus{
		Status:    "running",
		Event:     "PreInvocation",
		SessionID: "conv-from-hook-1",
		Cwd:       projectDir,
		UpdatedAt: time.Now(),
	})
	if inst.AntigravitySessionID != "conv-from-hook-1" {
		t.Fatalf("AntigravitySessionID = %q, want conv-from-hook-1", inst.AntigravitySessionID)
	}
}

const agyBusyLivePaneFrame = "────────────────────────────────────────────────────────────\n" +
	"○ Thought for 5m 5s (analyzing test cases)\n" +
	"⡿  Running command...\n" +
	"────────────────────────────────────────────────────────────\n" +
	">\n" +
	"────────────────────────────────────────────────────────────\n" +
	"esc to cancel                                  auto · Orchestrator (Carbon)\n"

const agyIdleLivePaneFrame = "────────────────────────────────────────────────────────────\n" +
	"▸ Thought for 3s, 200 tokens\n\n" +
	"  Ready for next task.\n\n" +
	"────────────────────────────────────────────────────────────\n" +
	">\n" +
	"────────────────────────────────────────────────────────────\n" +
	"? for shortcuts                                auto · Orchestrator (Carbon)\n"

func TestAgyUpdateStatus_BusyPanePastHookFreshnessWindowStaysRunning(t *testing.T) {
	inst, cleanup := startPaneInstance(t, "antigravity", "agy-stale-hook-busy", agyBusyLivePaneFrame)
	defer cleanup()
	inst.tmuxSession.Command = "agy"

	inst.UpdateHookStatus(&HookStatus{
		Status:    "running",
		Event:     "PreInvocation",
		SessionID: "conv-agy-stale-1",
		UpdatedAt: time.Now().Add(-5 * time.Minute),
	})

	if err := inst.UpdateStatus(); err != nil {
		t.Fatalf("first UpdateStatus: %v", err)
	}
	if err := inst.UpdateStatus(); err != nil {
		t.Fatalf("second UpdateStatus: %v", err)
	}
	if got := inst.GetStatusThreadSafe(); got != StatusRunning {
		t.Fatalf("busy agy pane past hook freshness window = %s, want running", got)
	}
}

func TestAgyUpdateStatus_BusyPaneOverridesWaitingHookUntilIdle(t *testing.T) {
	busyInst, busyCleanup := startPaneInstance(t, "antigravity", "agy-busy-over-wait", agyBusyLivePaneFrame)
	defer busyCleanup()
	busyInst.tmuxSession.Command = "agy"

	busyInst.UpdateHookStatus(&HookStatus{
		Status:    "waiting",
		Event:     "Stop",
		SessionID: "conv-agy-wait-1",
		UpdatedAt: time.Now(),
	})
	if err := busyInst.UpdateStatus(); err != nil {
		t.Fatalf("busyInst UpdateStatus: %v", err)
	}
	if got := busyInst.GetStatusThreadSafe(); got != StatusRunning {
		t.Fatalf("busy agy pane with waiting hook = %s, want running", got)
	}

	idleInst, idleCleanup := startPaneInstance(t, "antigravity", "agy-idle-wait", agyIdleLivePaneFrame)
	defer idleCleanup()
	idleInst.tmuxSession.Command = "agy"

	idleInst.UpdateHookStatus(&HookStatus{
		Status:    "waiting",
		Event:     "Stop",
		SessionID: "conv-agy-idle-1",
		UpdatedAt: time.Now(),
	})
	if err := idleInst.UpdateStatus(); err != nil {
		t.Fatalf("idleInst UpdateStatus: %v", err)
	}
	if got := idleInst.GetStatusThreadSafe(); got != StatusWaiting {
		t.Fatalf("idle agy pane with waiting hook = %s, want waiting", got)
	}
}

func TestBuildAntigravityResumeCommand_OptionsAndConfigDefaults(t *testing.T) {
	for _, section := range []string{"antigravity", "agy"} {
		t.Run(section, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("AGENTDECK_PROFILE", "agy-opts-test")
			ClearUserConfigCache()
			t.Cleanup(ClearUserConfigCache)

			cfgDir := filepath.Join(home, ".agent-deck")
			if err := os.MkdirAll(cfgDir, 0o700); err != nil {
				t.Fatal(err)
			}
			cfgTOML := "\n[" + section + "]\n" + `
default_model = "gemini-2.5-pro"
effort = "high"
mode = "plan"
dangerous_mode = true
sandbox = true
agent = "architect"
extra_args = ["--remote-control", "--project", "my proj"]
`
			if err := os.WriteFile(filepath.Join(cfgDir, "config.toml"), []byte(cfgTOML), 0o600); err != nil {
				t.Fatal(err)
			}
			ClearUserConfigCache()

			userCfg, err := LoadUserConfig()
			if err != nil {
				t.Fatalf("LoadUserConfig: %v", err)
			}
			defaults := NewAgyOptions(userCfg)
			if !defaults.Sandbox || defaults.Agent != "architect" || defaults.Mode != "plan" || !defaults.DangerousMode {
				t.Fatalf("NewAgyOptions defaults mismatch: %+v", defaults)
			}

			// Instance with no explicit ToolOptions inherits all [antigravity]/[agy] config defaults.
			instDefault := NewInstanceWithTool("agy-default", t.TempDir(), "antigravity")
			defaultCmd := instDefault.buildAntigravityResumeCommand()
			for _, want := range []string{
				"--model gemini-2.5-pro",
				"--effort high",
				"--mode plan",
				"--agent architect",
				"--dangerously-skip-permissions",
				"--sandbox",
				"--remote-control",
				"--project 'my proj'",
			} {
				if !strings.Contains(defaultCmd, want) {
					t.Errorf("default command missing %q, got:\n%s", want, defaultCmd)
				}
			}

			// Explicit ClearLaunchModel() clears --model even when default_model is configured.
			if err := instDefault.ClearLaunchModel(); err != nil {
				t.Fatalf("ClearLaunchModel: %v", err)
			}
			if clearedCmd := instDefault.buildAntigravityResumeCommand(); strings.Contains(clearedCmd, "--model") {
				t.Fatalf("ClearLaunchModel() must not re-inject default_model, got: %q", clearedCmd)
			}
			if err := instDefault.ApplyLaunchReasoningEffort(""); err != nil {
				t.Fatalf("ApplyLaunchReasoningEffort(\"\"): %v", err)
			}
			if clearedEffortCmd := instDefault.buildAntigravityResumeCommand(); strings.Contains(clearedEffortCmd, "--effort") {
				t.Fatalf("ApplyLaunchReasoningEffort(\"\") must not re-inject global effort, got: %q", clearedEffortCmd)
			}

			inst := NewInstanceWithTool("agy-ext", t.TempDir(), "antigravity")
			inst.ParentProjectPath = "/parent/dir one"
			inst.AdditionalPaths = []string{"/extra/repo two"}
			if err := inst.SetAgyOptions(&AgyOptions{
				SessionMode:   "new",
				Model:         "gemini-2.5-pro",
				Effort:        "high",
				Mode:          "accept-edits",
				DangerousMode: true,
				Sandbox:       true,
				Agent:         "reviewer",
				ExtraArgs:     []string{"--remote-control", "--project", "my proj"},
			}); err != nil {
				t.Fatalf("SetAgyOptions: %v", err)
			}

			cmd := inst.buildAntigravityResumeCommand()
			for _, want := range []string{
				"--model gemini-2.5-pro",
				"--effort high",
				"--mode accept-edits",
				"--agent reviewer",
				"--dangerously-skip-permissions",
				"--sandbox",
				"--add-dir '/parent/dir one'",
				"--add-dir '/extra/repo two'",
				"--remote-control",
				"--project 'my proj'",
			} {
				if !strings.Contains(cmd, want) {
					t.Errorf("command missing %q, got:\n%s", want, cmd)
				}
			}

			// Explicit --model on i.Command (via ApplyLaunchModel) must not be duplicated.
			if err := inst.ApplyLaunchModel("gemini-4-hydrogen-high"); err != nil {
				t.Fatalf("ApplyLaunchModel: %v", err)
			}
			cmdWithModel := inst.buildAntigravityResumeCommand()
			if count := strings.Count(cmdWithModel, "--model"); count != 1 {
				t.Fatalf("expected exactly 1 --model flag, got %d in %q", count, cmdWithModel)
			}

			// Continue mode emits --continue while unbound, switching to --conversation once bound.
			instContinue := NewInstanceWithTool("agy-cont", t.TempDir(), "antigravity")
			if err := instContinue.SetAgyOptions(&AgyOptions{SessionMode: "continue"}); err != nil {
				t.Fatalf("SetAgyOptions continue: %v", err)
			}
			contCmd := instContinue.buildAntigravityResumeCommand()
			if !strings.Contains(contCmd, " --continue") {
				t.Fatalf("continue mode expected --continue when unbound, got: %q", contCmd)
			}
			instContinue.AntigravitySessionID = "conv-bound-123"
			reboundCmd := instContinue.buildAntigravityResumeCommand()
			if !strings.Contains(reboundCmd, "--conversation conv-bound-123") || strings.Contains(reboundCmd, "--continue") {
				t.Fatalf("bound continue mode should switch to --conversation conv-bound-123 without --continue, got: %q", reboundCmd)
			}
		})
	}
}

func TestIsValidAgyConversationID(t *testing.T) {
	valid := []string{"aafbb74d-9089-4066-9102-f9df37ff2809", "conv_123.abc"}
	for _, id := range valid {
		if !IsValidAgyConversationID(id) {
			t.Errorf("IsValidAgyConversationID(%q) = false, want true", id)
		}
	}
	invalid := []string{"", "   ", ".", "..", ".hidden", "-flag", "--conversation", "bad id", "bad;rm", "quote'id", strings.Repeat("a", 129)}
	for _, id := range invalid {
		if IsValidAgyConversationID(id) {
			t.Errorf("IsValidAgyConversationID(%q) = true, want false", id)
		}
	}
}

func TestLegacyAgyToolAlias_CanRestartForkModelAndSync(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("AGENTDECK_PROFILE", "agy-legacy-alias-test")
	ClearUserConfigCache()
	t.Cleanup(ClearUserConfigCache)

	// Replicate a pre-builtin custom [tools.agy] section in config.toml.
	cfgDir := filepath.Join(home, ".agent-deck")
	if err := os.MkdirAll(cfgDir, 0o700); err != nil {
		t.Fatal(err)
	}
	cfgTOML := `
[tools.agy]
command = "agy"
icon = "✨"
resume_flag = "--conversation"
`
	if err := os.WriteFile(filepath.Join(cfgDir, "config.toml"), []byte(cfgTOML), 0o600); err != nil {
		t.Fatal(err)
	}
	ClearUserConfigCache()

	projectDir := t.TempDir()
	inst := NewInstanceWithGroupAndTool("stage-test-3", projectDir, "stage-test", "agy")
	inst.Command = "agy"
	inst.Status = StatusWaiting
	inst.AntigravitySessionID = "d3dc19a4-901b-407c-ab0f-ca7c79e9ba00"
	inst.AntigravityDetectedAt = time.Now()

	if !inst.CanRestart() {
		t.Fatal("CanRestart() = false for legacy tool=\"agy\", want true")
	}
	if !inst.CanRestartFresh() {
		t.Fatal("CanRestartFresh() = false for bound legacy tool=\"agy\", want true")
	}
	if !inst.CanFork() || !inst.CanForkAntigravity() {
		t.Fatal("CanFork()/CanForkAntigravity() = false for bound legacy tool=\"agy\", want true")
	}
	if got := RowsHarness("agy"); got != "antigravity" {
		t.Fatalf("RowsHarness(\"agy\") = %q, want \"antigravity\"", got)
	}

	if err := inst.ApplyLaunchModel("gemini-4-hydrogen-high"); err != nil {
		t.Fatalf("ApplyLaunchModel: %v", err)
	}
	if got := inst.buildAntigravityResumeCommand(); !strings.Contains(got, "--model gemini-4-hydrogen-high") ||
		!strings.Contains(got, "--conversation d3dc19a4-901b-407c-ab0f-ca7c79e9ba00") {
		t.Fatalf("buildAntigravityResumeCommand() = %q, want --model and --conversation", got)
	}
	if err := inst.ClearLaunchModel(); err != nil {
		t.Fatalf("ClearLaunchModel: %v", err)
	}
	if strings.Contains(inst.Command, "--model") {
		t.Fatalf("ClearLaunchModel left --model in %q", inst.Command)
	}

	// SyncAntigravitySessionID must bind explicit --conversation even for tool="agy".
	explicit := NewInstanceWithGroupAndTool("agy-explicit", projectDir, "default", "agy")
	explicit.Command = "agy --conversation conv-explicit-99"
	if got := explicit.SyncAntigravitySessionID(); got != "conv-explicit-99" {
		t.Fatalf("SyncAntigravitySessionID() = %q, want conv-explicit-99", got)
	}

	// clearSessionBindingForFreshStart must clear AntigravitySessionID on legacy tool="agy".
	inst.clearSessionBindingForFreshStart()
	if inst.AntigravitySessionID != "" || !inst.antigravitySessionCleared {
		t.Fatalf("clearSessionBindingForFreshStart left id=%q cleared=%v", inst.AntigravitySessionID, inst.antigravitySessionCleared)
	}
	if inst.CanRestartFresh() {
		t.Fatal("CanRestartFresh() = true after clearing binding, want false")
	}
}

func TestLegacyAgyToolAlias_StartAndRestartResumeBoundConversation(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("AGENTDECK_PROFILE", "agy-legacy-start-restart")
	ClearUserConfigCache()
	t.Cleanup(ClearUserConfigCache)

	// Configure legacy [tools.agy] alongside a stub agy binary that records its args.
	cfgDir := filepath.Join(home, ".agent-deck")
	if err := os.MkdirAll(cfgDir, 0o700); err != nil {
		t.Fatal(err)
	}
	cfgTOML := `
[tools.agy]
command = "agy"
icon = "✨"
resume_flag = "--conversation"
`
	if err := os.WriteFile(filepath.Join(cfgDir, "config.toml"), []byte(cfgTOML), 0o600); err != nil {
		t.Fatal(err)
	}
	ClearUserConfigCache()

	binDir := filepath.Join(home, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	argsLog := filepath.Join(home, "agy-args.log")
	stubScript := "#!/bin/bash\nprintf '%s\\n' \"$*\" >> " + argsLog + "\nsleep 30\n"
	if err := os.WriteFile(filepath.Join(binDir, "agy"), []byte(stubScript), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	projectDir := t.TempDir()
	inst := NewInstanceWithGroupAndTool("stage-test-3", projectDir, "stage-test", "agy")
	inst.Command = "agy"
	inst.AntigravitySessionID = "d3dc19a4-901b-407c-ab0f-ca7c79e9ba00"
	inst.AntigravityDetectedAt = time.Now()
	t.Cleanup(func() { _ = inst.Kill() })

	waitForLines := func(want int) []string {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			if raw, err := os.ReadFile(argsLog); err == nil {
				trimmed := strings.TrimSpace(string(raw))
				if trimmed != "" {
					lines := strings.Split(trimmed, "\n")
					if len(lines) >= want {
						return lines
					}
				}
			}
			time.Sleep(50 * time.Millisecond)
		}
		raw, _ := os.ReadFile(argsLog)
		t.Fatalf("timed out waiting for %d stub agy invocations; log=%q", want, string(raw))
		return nil
	}

	if err := inst.Start(); err != nil {
		t.Fatalf("inst.Start(): %v", err)
	}
	lines := waitForLines(1)
	if !strings.Contains(lines[0], "--conversation d3dc19a4-901b-407c-ab0f-ca7c79e9ba00") {
		t.Fatalf("Start() launched agy with %q, want --conversation d3dc19a4-901b-407c-ab0f-ca7c79e9ba00", lines[0])
	}

	if !inst.CanRestart() {
		t.Fatal("CanRestart() = false on live legacy tool=\"agy\" session, want true")
	}
	if err := inst.Restart(); err != nil {
		t.Fatalf("inst.Restart(): %v", err)
	}
	lines = waitForLines(2)
	if !strings.Contains(lines[1], "--conversation d3dc19a4-901b-407c-ab0f-ca7c79e9ba00") {
		t.Fatalf("Restart() launched agy with %q, want --conversation d3dc19a4-901b-407c-ab0f-ca7c79e9ba00", lines[1])
	}
}

func TestClaudeConfigDirs_ExcludesAgyDataDir(t *testing.T) {
	agyDir := t.TempDir()
	t.Setenv("AGY_DATA_DIR", agyDir)
	cleanAgy := filepath.Clean(agyDir)
	for _, dir := range ClaudeConfigDirs() {
		if filepath.Clean(dir) == cleanAgy {
			t.Fatalf("ClaudeConfigDirs() leaked AGY_DATA_DIR %q: %v", agyDir, ClaudeConfigDirs())
		}
	}
	transcript := filepath.Join(agyDir, "brain", "conv-1", ".system_generated", "logs", "transcript.jsonl")
	if err := os.MkdirAll(filepath.Dir(transcript), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(transcript, []byte(`{"type":"PLANNER_RESPONSE","content":"ok"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := ValidateTranscriptPath(transcript); !ok {
		t.Fatalf("ValidateTranscriptPath(%q) = false, want true", transcript)
	}
}

func TestAgyTranscriptPath_RejectsTraversalAndSymlinkEscape(t *testing.T) {
	dataDir := t.TempDir()
	t.Setenv("AGY_DATA_DIR", dataDir)

	// Path traversal via ".."
	traversal := NewInstanceWithTool("agy-trav", t.TempDir(), "antigravity")
	traversal.AntigravitySessionID = ".."
	if got := AgyTranscriptPath(traversal); got != "" {
		t.Fatalf("AgyTranscriptPath(..) = %q, want empty", got)
	}

	// Symlink escape outside AGY_DATA_DIR
	secret := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(secret, []byte(`{"type":"PLANNER_RESPONSE","content":"secret"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	logsDir := filepath.Join(dataDir, "brain", "conv-sym-1", ".system_generated", "logs")
	if err := os.MkdirAll(logsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(logsDir, "transcript.jsonl")); err != nil {
		t.Fatal(err)
	}
	symInst := NewInstanceWithTool("agy-sym", t.TempDir(), "antigravity")
	symInst.AntigravitySessionID = "conv-sym-1"
	if got := AgyTranscriptPath(symInst); got != "" {
		t.Fatalf("AgyTranscriptPath(symlink) = %q, want empty", got)
	}
}

func TestAntigravityDataDir_HonorsAgyDataDirEnv(t *testing.T) {
	dataDir := t.TempDir()
	t.Setenv("AGY_DATA_DIR", dataDir)
	if got := antigravityDataDir(); got != dataDir {
		t.Fatalf("antigravityDataDir() = %q, want %q", got, dataDir)
	}
	convDir := filepath.Join(dataDir, "conversations")
	if err := os.MkdirAll(convDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(convDir, "conv-env-1.db"), []byte("db"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !antigravityConversationExistsOnDisk("conv-env-1") {
		t.Fatal("antigravityConversationExistsOnDisk did not honor AGY_DATA_DIR")
	}
}

func TestLegacyToolsAgy_DoesNotLeakIntoCustomRegistry(t *testing.T) {
	reg := Init(map[string]ToolDef{
		"agy": {Command: "/custom/bin/agy", Icon: "✨"},
	})
	if def := reg.GetCustom("agy"); def != nil {
		t.Fatalf("GetCustom(\"agy\") = %+v, want nil (must not shadow built-in antigravity)", def)
	}
	if got := reg.Get("agy"); got == nil || got.Command != "antigravity" {
		t.Fatalf("Registry.Get(\"agy\") = %+v, want built-in antigravity def", got)
	}
	for _, name := range reg.CustomNames() {
		if name == "agy" {
			t.Fatalf("CustomNames() leaked \"agy\": %v", reg.CustomNames())
		}
	}
}

func TestRestartFresh_ClearsContinueModeAndLegacyGenericSessionID(t *testing.T) {
	inst := NewInstanceWithTool("agy-cont-fresh", t.TempDir(), "agy")
	inst.GenericSessionID = "legacy-conv-42"
	if err := inst.SetAgyOptions(&AgyOptions{SessionMode: "continue", DangerousMode: true}); err != nil {
		t.Fatal(err)
	}
	if got := inst.EffectiveAgySessionID(); got != "legacy-conv-42" {
		t.Fatalf("EffectiveAgySessionID before clear = %q, want legacy-conv-42", got)
	}

	inst.clearSessionBindingForFreshStart()
	if got := inst.EffectiveAgySessionID(); got != "" {
		t.Fatalf("EffectiveAgySessionID after clear = %q, want empty", got)
	}
	opts := inst.GetAgyOptions()
	if opts == nil || opts.SessionMode != "new" || !opts.DangerousMode {
		t.Fatalf("AgyOptions after fresh clear = %+v, want SessionMode=new and DangerousMode=true", opts)
	}
	if cmd := inst.buildAntigravityResumeCommand(); strings.Contains(cmd, "--continue") || strings.Contains(cmd, "--conversation") {
		t.Fatalf("fresh resume command must not contain --continue or --conversation, got: %q", cmd)
	}
}

func TestForkAntigravity_PreservesAgyOptionsAndSupportsLegacyGenericID(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dataDir := filepath.Join(home, "agy-data")
	t.Setenv("AGY_DATA_DIR", dataDir)
	restore := resetUserConfigCache(t, &UserConfig{})
	defer restore()

	convDir := filepath.Join(dataDir, "conversations")
	if err := os.MkdirAll(convDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(convDir, "legacy-fork-1.db"), []byte("db"), 0o600); err != nil {
		t.Fatal(err)
	}

	inst := NewInstanceWithTool("agy-legacy-fork", t.TempDir(), "agy")
	inst.Command = "agy"
	inst.GenericSessionID = "legacy-fork-1"
	inst.InstructionsFiles = []string{"AGENTS.md"}
	if err := inst.SetAgyOptions(&AgyOptions{
		SessionMode:   "continue",
		Effort:        "high",
		Mode:          "plan",
		DangerousMode: true,
		Sandbox:       true,
	}); err != nil {
		t.Fatal(err)
	}

	if !inst.CanForkAntigravity() {
		t.Fatal("CanForkAntigravity() = false for legacy tool=\"agy\" with GenericSessionID, want true")
	}
	forked, cmd, err := inst.CreateForkedAntigravityInstanceWithOptions("agy-child", "", nil)
	if err != nil {
		t.Fatalf("CreateForkedAntigravityInstanceWithOptions: %v", err)
	}
	for _, want := range []string{"--effort high", "--mode plan", "--dangerously-skip-permissions", "--sandbox", "--conversation legacy-fork-1"} {
		if !strings.Contains(cmd, want) {
			t.Errorf("fork command missing %q: %q", want, cmd)
		}
	}
	forkOpts := forked.GetAgyOptions()
	if forkOpts == nil || forkOpts.Effort != "high" || forkOpts.Mode != "plan" || !forkOpts.DangerousMode || !forkOpts.Sandbox {
		t.Fatalf("forked AgyOptions did not preserve parent options: %+v", forkOpts)
	}
	if forkOpts.SessionMode != "" && forkOpts.SessionMode != "new" {
		t.Fatalf("forked SessionMode = %q, want stripped", forkOpts.SessionMode)
	}
	if len(forked.InstructionsFiles) != 1 || forked.InstructionsFiles[0] != "AGENTS.md" {
		t.Fatalf("forked InstructionsFiles = %v, want [AGENTS.md]", forked.InstructionsFiles)
	}
}

func TestUpdateHookStatus_AntigravityRejectsInvalidAndUnbackedRestoresHook(t *testing.T) {
	dataDir := t.TempDir()
	t.Setenv("AGY_DATA_DIR", dataDir)

	projectDir := t.TempDir()
	inst := NewInstanceWithTool("agy-hook-guard", projectDir, "antigravity")
	t0 := time.Now().Add(-10 * time.Second)
	inst.UpdateHookStatus(&HookStatus{
		Status:    "running",
		Event:     "PreInvocation",
		SessionID: "conv-valid-1",
		Cwd:       projectDir,
		UpdatedAt: t0,
	})
	if inst.AntigravitySessionID != "conv-valid-1" {
		t.Fatalf("initial bind = %q, want conv-valid-1", inst.AntigravitySessionID)
	}

	// Invalid ID (e.g. "..") must be rejected AND restore prior hook status.
	inst.UpdateHookStatus(&HookStatus{
		Status:    "waiting",
		Event:     "Stop",
		SessionID: "..",
		Cwd:       projectDir,
		UpdatedAt: time.Now(),
	})
	if inst.AntigravitySessionID != "conv-valid-1" {
		t.Fatalf("invalid hook clobbered AntigravitySessionID to %q", inst.AntigravitySessionID)
	}
	if got, _ := inst.GetHookStatus(); got != "running" {
		t.Fatalf("invalid hook did not restore hookStatus; got %q, want running", got)
	}

	// Unbacked rebind over existing AntigravitySessionID must be rejected AND restore prior hook status.
	inst.UpdateHookStatus(&HookStatus{
		Status:    "waiting",
		Event:     "Stop",
		SessionID: "conv-unbacked-2",
		Cwd:       projectDir,
		UpdatedAt: time.Now(),
	})
	if inst.AntigravitySessionID != "conv-valid-1" {
		t.Fatalf("unbacked hook clobbered AntigravitySessionID to %q", inst.AntigravitySessionID)
	}
	if got, _ := inst.GetHookStatus(); got != "running" {
		t.Fatalf("unbacked hook did not restore hookStatus; got %q, want running", got)
	}
}

func TestAntigravityCompatMenuWakeAndHookProbeTiming(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	ClearUserConfigCache()
	t.Cleanup(ClearUserConfigCache)

	cfgDir := filepath.Join(home, ".agent-deck")
	if err := os.MkdirAll(cfgDir, 0o700); err != nil {
		t.Fatal(err)
	}
	acctDir := filepath.Join(home, "agy-acct-data")
	cfgContent := "[profiles.work.antigravity]\ndata_dir = " + strconv.Quote(acctDir) + "\n" +
		"[tools.my-agy]\ncommand = \"my-agy\"\ncompatible_with = \"antigravity\"\n"
	if err := os.WriteFile(filepath.Join(cfgDir, "config.toml"), []byte(cfgContent), 0o600); err != nil {
		t.Fatal(err)
	}
	ClearUserConfigCache()

	if got := PromptDetectorTool("my-agy"); got != "antigravity" {
		t.Fatalf("PromptDetectorTool(\"my-agy\") = %q, want antigravity", got)
	}
	if !InteractiveMenuOpen("my-agy", "Trust this folder?\n> Yes\n  No\n") {
		t.Fatal("InteractiveMenuOpen(\"my-agy\", trust menu) = false, want true")
	}
	if !wakeNeedsInputPrompt(&Instance{ID: "a", Tool: "my-agy"}) {
		t.Fatal("wakeNeedsInputPrompt(my-agy) = false, want true")
	}
	if err := ValidateAccountSlot("work", "agy"); err != nil {
		t.Fatalf("ValidateAccountSlot(work, agy) unexpected error: %v", err)
	}

	// Per-account data_dir must be respected by hook rebind validation and AgyTranscriptPath.
	convID := "conv-acct-1"
	logsDir := filepath.Join(acctDir, "brain", convID, ".system_generated", "logs")
	if err := os.MkdirAll(logsDir, 0o700); err != nil {
		t.Fatal(err)
	}
	transcriptFile := filepath.Join(logsDir, "transcript.jsonl")
	if err := os.WriteFile(transcriptFile, []byte(`{"role":"assistant","content":"ok"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	convDir := filepath.Join(acctDir, "conversations")
	if err := os.MkdirAll(convDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(convDir, convID+".db"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	projDir := t.TempDir()
	inst := NewInstanceWithTool("agy-acct", projDir, "agy")
	inst.Account = "work"
	inst.AntigravitySessionID = "conv-old-0"
	inst.UpdateHookStatus(&HookStatus{
		Status:     "waiting",
		Event:      "Stop",
		SessionID:  convID,
		Cwd:        projDir,
		UpdatedAt:  time.Unix(1700000100, 0),
		ReceivedAt: time.Unix(1700000100, 250_000_000),
	})
	if inst.AntigravitySessionID != convID {
		t.Fatalf("per-account hook rebind failed: got %q, want %q", inst.AntigravitySessionID, convID)
	}
	if got := AgyTranscriptPath(inst); got != transcriptFile {
		t.Fatalf("AgyTranscriptPath = %q, want %q", got, transcriptFile)
	}

	// hookProbeNotBefore preserves sub-second ReceivedAt and rounds up whole-second UpdatedAt.
	sec := time.Unix(1700000100, 0)
	recv := time.Unix(1700000100, 250_000_000)
	if got := hookProbeNotBefore(sec, recv); !got.Equal(recv) {
		t.Fatalf("hookProbeNotBefore(sec, recv) = %v, want %v", got, recv)
	}
	if got := hookProbeNotBefore(sec, time.Time{}); !got.Equal(sec.Add(time.Second)) {
		t.Fatalf("hookProbeNotBefore(sec, zero) = %v, want +1s", got)
	}
}
