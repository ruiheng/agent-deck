package tmux

import (
	"slices"
	"testing"
)

func TestDetectToolFromCommand_Agy(t *testing.T) {
	tests := []struct {
		name    string
		command string
		want    string
	}{
		{"bare agy", "agy", "antigravity"},
		{"agy uppercase", "AGY", "antigravity"},
		{"agy full path", "/usr/local/bin/agy --conversation abc-123", "antigravity"},
		{"agy with exports", "export AGENTDECK_INSTANCE_ID=id1; agy --model gemini-2.5-pro", "antigravity"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := detectToolFromCommand(tt.command); got != tt.want {
				t.Fatalf("detectToolFromCommand(%q) = %q, want %q", tt.command, got, tt.want)
			}
		})
	}
}

func TestDetectToolFromCommand_Agy_Negative(t *testing.T) {
	tests := []struct {
		name    string
		command string
	}{
		{"substring autophagy", "autophagy"},
		{"username directory", "/Users/nagy/bin/zsh"},
		{"argument only", "echo agy --help"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := detectToolFromCommand(tt.command); got == "antigravity" || got == "agy" {
				t.Fatalf("detectToolFromCommand(%q) = %q, must not match antigravity", tt.command, got)
			}
		})
	}
}

func TestDefaultRawPatterns_Agy(t *testing.T) {
	for _, tool := range []string{"antigravity", "agy"} {
		raw := DefaultRawPatterns(tool)
		if raw == nil {
			t.Fatalf("DefaultRawPatterns(%q) = nil, want antigravity patterns", tool)
		}
		if _, err := CompilePatterns(raw); err != nil {
			t.Fatalf("CompilePatterns(%q): %v", tool, err)
		}
		for _, ch := range []string{"⣾", "⡿", "⠋"} {
			if !slices.Contains(raw.SpinnerChars, ch) {
				t.Errorf("%s SpinnerChars missing %q: %v", tool, ch, raw.SpinnerChars)
			}
		}
	}
}

func TestClassifyPaneFrame_Agy_RealCaptures(t *testing.T) {
	const busySpinnerFrame = `
      ▄▀▀▄        Antigravity CLI 1.5.10
     ▀▀▀▀▀▀       user@example.com
    ▀▀▀▀▀▀▀▀      Orchestrator (Carbon)
   ▄▀▀    ▀▀▄     ~/work/project
  ▄▀▀      ▀▀▄

────────────────────────────────────────────────────────────
○ Thought for 5m 5s (checking route evidence calculation)
● Ran (rg -n "required_checkpoint_keys") (ctrl+o to expand)
⡿  Running command...
└ Tip: Use /feedback to share your experience with the team.
────────────────────────────────────────────────────────────
>
────────────────────────────────────────────────────────────
esc to cancel                                  auto · Orchestrator (Carbon)
`

	const busyFooterOnlyFrame = `
────────────────────────────────────────────────────────────
● Explored 3 files
└ Tip: Use /feedback to share your experience with the team.
────────────────────────────────────────────────────────────
>
────────────────────────────────────────────────────────────
esc to cancel                                  auto · Orchestrator (Carbon)
`

	const waitingFrame = `
────────────────────────────────────────────────────────────
▸ Thought for 3s, 200 tokens

  All checks passed and the session is ready for your next prompt.

────────────────────────────────────────────────────────────
>
────────────────────────────────────────────────────────────
? for shortcuts                                auto · Orchestrator (Carbon)
`

	const quotedProseAboveIdleComposerFrame = `
────────────────────────────────────────────────────────────
▸ Thought for 2s, 110 tokens

  Previously the worker pane displayed:
⡿  Running command...
esc to cancel                                  auto · Orchestrator (Carbon)

────────────────────────────────────────────────────────────
>
────────────────────────────────────────────────────────────
? for shortcuts                                auto · Orchestrator (Carbon)
`

	for _, tool := range []string{"antigravity", "agy"} {
		d := NewPromptDetector(tool)
		for _, tc := range []struct {
			name       string
			pane       string
			wantFrame  FrameVerdict
			wantPrompt bool
		}{
			{"busy spinner + esc to cancel footer", busySpinnerFrame, FrameActive, false},
			{"busy footer between tool calls", busyFooterOnlyFrame, FrameActive, false},
			{"idle waiting ? for shortcuts footer", waitingFrame, FrameWaiting, true},
			{"quoted prose in reply above idle composer", quotedProseAboveIdleComposerFrame, FrameWaiting, true},
		} {
			t.Run(tool+"/"+tc.name, func(t *testing.T) {
				if got := ClassifyPaneFrame(tool, tc.pane); got != tc.wantFrame {
					t.Errorf("ClassifyPaneFrame(%q, %q) = %s, want %s", tool, tc.name, got, tc.wantFrame)
				}
				if got := d.HasPrompt(tc.pane); got != tc.wantPrompt {
					t.Errorf("HasPrompt(%q) = %v, want %v", tc.name, got, tc.wantPrompt)
				}
				if got := hasAgyLiveBusy(tc.pane); got != (tc.wantFrame == FrameActive) {
					t.Errorf("hasAgyLiveBusy(%q) = %v, want %v", tc.name, got, tc.wantFrame == FrameActive)
				}
			})
		}
	}
}

func TestAgyLiveStatus_ScrollbackSpinnerAndTallMenuGuards(t *testing.T) {
	// Stray braille glyph >15 lines above bottom in a non-composer pane must not keep spinner active.
	scrollbackPane := "⡿  Old command from earlier output\n" +
		"line 1\nline 2\nline 3\nline 4\nline 5\nline 6\nline 7\nline 8\n" +
		"line 9\nline 10\nline 11\nline 12\nline 13\nline 14\nline 15\nline 16\n"
	if got := agyLiveSpinnerContent(scrollbackPane); got != "" {
		if _, _, found := findSpinnerInContent(got, agySpinnerChars); found {
			t.Fatalf("agyLiveSpinnerContent leaked scrollback spinner >15 lines up: %q", got)
		}
	}

	// Tall onboarding/selection menu (>6 lines, <=25 lines) must suppress busy detection.
	tallMenuPane := "Select option:\n" +
		"❯ 1. Trust this workspace\n" +
		"  2. Do not trust\n" +
		"  3. Option three\n" +
		"  4. Option four\n" +
		"  5. Option five\n" +
		"  6. Option six\n" +
		"  7. Option seven\n" +
		"  8. Option eight\n" +
		"esc to cancel\n"
	if hasAgyLiveBusy(tallMenuPane) {
		t.Fatal("hasAgyLiveBusy(tallMenuPane) = true, want false when selection menu is open")
	}
	if got := agyLiveSpinnerContent(tallMenuPane); got != "" {
		t.Fatalf("agyLiveSpinnerContent(tallMenuPane) = %q, want empty", got)
	}
}
