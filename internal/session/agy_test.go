package session

import (
	"encoding/json"
	"os"
	"path/filepath"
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
