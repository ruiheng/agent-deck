package tmux

import (
	"slices"
	"strings"
	"testing"
	"time"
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

func TestAntigravityComposerWithUsageIndicatorsAndCustomStatusLine(t *testing.T) {
	tests := []struct {
		name       string
		pane       string
		wantFrame  FrameVerdict
		wantPrompt bool
		wantBusy   bool
	}{
		{
			name: "live capture ANSI busy with all 3 usageIndicators (context + quota + reset)",
			pane: "⣻ \x1b[38;5;246mRun\x1b[38;5;32mning \x1b[38;5;246mcommand... 3s\x1b[39m\n" +
				"\x1b[38;5;246m└ Tip: Use /skills to browse and manage agent skills.\x1b[39m\n" +
				"\x1b[38;5;23m" + strings.Repeat("─", 80) + "\n" +
				"\x1b[38;5;32m>\x1b[39m\n" +
				"\x1b[38;5;23m" + strings.Repeat("─", 69) + "\x1b[38;5;246m ctx \x1b[38;5;166m73%\x1b[38;5;246m \x1b[38;5;23m──\n" +
				"\x1b[38;5;246mesc to cancel\x1b[39m                               \x1b[38;5;166mauto\x1b[38;5;246m · Gemini Neon · high · \x1b[38;5;166m▃ 25%(1d)\n",
			wantFrame:  FrameActive,
			wantPrompt: false,
			wantBusy:   true,
		},
		{
			name: "live capture ANSI idle with all 3 usageIndicators (context + quota + reset)",
			pane: "▸ Thought for 13.0s\n\n" +
				"  Done.\n\n" +
				"\x1b[38;5;23m" + strings.Repeat("─", 80) + "\n" +
				"\x1b[38;5;32m>\x1b[39m\n" +
				"\x1b[38;5;23m" + strings.Repeat("─", 69) + "\x1b[38;5;246m ctx \x1b[38;5;166m73%\x1b[38;5;246m \x1b[38;5;23m──\n" +
				"\x1b[38;5;246m? for shortcuts\x1b[39m                             \x1b[38;5;166mauto\x1b[38;5;246m · Gemini Neon · high · \x1b[38;5;166m▃ 25%(1d)\n",
			wantFrame:  FrameWaiting,
			wantPrompt: true,
			wantBusy:   false,
		},
		{
			name: "idle with context indicator on bottom divider (trailing rule)",
			pane: "────────────────────────────────────────────────────────────\n" +
				"> \n" +
				"───────────────────────────────────────────────── ctx 42% ──\n" +
				"? for shortcuts                auto · Orchestrator (Carbon) · 82%(3h)\n",
			wantFrame:  FrameWaiting,
			wantPrompt: true,
			wantBusy:   false,
		},
		{
			name: "idle with context indicator on bottom divider (no trailing rule)",
			pane: "────────────────────────────────────────────────────────────\n" +
				"> \n" +
				"─────────────────────────────────────────────────── ctx 42%\n" +
				"? for shortcuts                                auto · Gemini 4 Neon\n",
			wantFrame:  FrameWaiting,
			wantPrompt: true,
			wantBusy:   false,
		},
		{
			name: "idle with wrapped footer (? for shortcuts on second row)",
			pane: "────────────────────────────────────────\n" +
				"> \n" +
				"─────────────────────────── ctx 68% ──\n" +
				"auto · Orchestrator (Carbon) · 82%(3h)\n" +
				"? for shortcuts\n",
			wantFrame:  FrameWaiting,
			wantPrompt: true,
			wantBusy:   false,
		},
		{
			name: "idle with stacked custom statusLine (5 rows below shortcuts)",
			pane: "────────────────────────────────────────────────────────────\n" +
				"> \n" +
				"───────────────────────────────────────────────── ctx 42% ──\n" +
				"? for shortcuts                auto · Orchestrator (Carbon) · 82%(3h)\n" +
				"  agent-deck   feat/v1.16.46   Gemini 4 Neon   42%\n" +
				"  82% (3h)   $1.20\n" +
				"  mcp: 2 ready   skills: 5\n" +
				"  Toast: settings saved\n",
			wantFrame:  FrameWaiting,
			wantPrompt: true,
			wantBusy:   false,
		},
		{
			name: "idle with custom statusLine replacing default (no ? for shortcuts, Braille widget in bar)",
			pane: "▸ Thought for 2s, 110 tokens\n\n" +
				"  All checks passed.\n\n" +
				"────────────────────────────────────────────────────────────\n" +
				"> \n" +
				"───────────────────────────────────────────────── ctx 42% ──\n" +
				"  agent-deck   feat/v1.16.46   Gemini 4 Neon   ⣿⣶ 42%\n" +
				"  ⠋ quota 82% (3h)   $1.20\n",
			wantFrame:  FrameWaiting,
			wantPrompt: true,
			wantBusy:   false,
		},
		{
			name: "idle with custom statusLine and trailing blank tmux rows",
			pane: "────────────────────────────────────────────────────────────\n" +
				"> \n" +
				"───────────────────────────────────────────────── ctx 42% ──\n" +
				"  agent-deck   feat/v1.16.46   Gemini 4 Neon   42%\n" +
				strings.Repeat("   \n", 15),
			wantFrame:  FrameWaiting,
			wantPrompt: true,
			wantBusy:   false,
		},
		{
			name: "busy with context indicator on bottom divider and esc to cancel",
			pane: "⡿  Running command...\n" +
				"└ Tip: Use /feedback to share your experience with the team.\n" +
				"────────────────────────────────────────────────────────────\n" +
				"> \n" +
				"───────────────────────────────────────────────── ctx 42% ──\n" +
				"esc to cancel                  auto · Orchestrator (Carbon) · 82%(3h)\n",
			wantFrame:  FrameActive,
			wantPrompt: false,
			wantBusy:   true,
		},
		{
			name: "busy with custom statusLine hiding esc to cancel (live spinner above composer)",
			pane: "● Explored 3 files\n" +
				"⡿  Running command...\n" +
				"└ Tip: Use /feedback to share your experience with the team.\n" +
				"────────────────────────────────────────────────────────────\n" +
				"> \n" +
				"───────────────────────────────────────────────── ctx 42% ──\n" +
				"  agent-deck   feat/v1.16.46   Gemini 4 Neon   42%\n",
			wantFrame:  FrameActive,
			wantPrompt: false,
			wantBusy:   true,
		},
		{
			name: "busy queued message with context indicator on bottom divider",
			pane: "────────────────────────────────────────────────────────────\n" +
				"> Press up to edit queued messages\n" +
				"───────────────────────────────────────────────── ctx 42% ──\n" +
				"? for shortcuts                auto · Orchestrator (Carbon) · 82%(3h)\n",
			wantFrame:  FrameActive,
			wantPrompt: false,
			wantBusy:   true,
		},
		{
			name: "stale composer with custom statusLine above trust menu must not read ready",
			pane: "────────────────────────────────────────────────────────────\n" +
				"> \n" +
				"───────────────────────────────────────────────── ctx 42% ──\n" +
				"  agent-deck   Gemini 4 Neon\n" +
				"Trust this folder?\n" +
				"> Yes\n" +
				"  No\n",
			wantFrame:  FrameWaiting,
			wantPrompt: false,
			wantBusy:   false,
		},
		{
			name: "busy with custom statusLine and wrapped Tip continuation row above composer",
			pane: "⡿  Running command... 5s\n" +
				"└ Tip: Use /skills to browse and manage\n" +
				"  agent skills in your workspace.\n" +
				"────────────────────────────────────────\n" +
				"> \n" +
				"─────────────────────────── ctx 42% ──\n" +
				"  agent-deck   main   Gemini 4 Neon\n",
			wantFrame:  FrameActive,
			wantPrompt: false,
			wantBusy:   true,
		},
		{
			name: "markdown rules and blockquote must not read as idle custom statusLine composer",
			pane: "──────────────\n" +
				"> Note: this migration requires downtime.\n" +
				"──────────────\n" +
				"Step 1: back up the database.\n",
			wantFrame:  FrameUnknown,
			wantPrompt: false,
			wantBusy:   false,
		},
		{
			name: "rounded modal dialog below stale shortcuts composer must not read ready",
			pane: "────────────────────────────────────────────────────────────\n" +
				">\n" +
				"───────────────────────────────────────────────── ctx 42% ──\n" +
				"? for shortcuts                                auto · Gemini\n" +
				"╭──────────────────────────╮\n" +
				"│ Allow command?           │\n" +
				"│ > Yes                    │\n" +
				"│   No                     │\n" +
				"╰──────────────────────────╯\n",
			wantFrame:  FrameWaiting,
			wantPrompt: false,
			wantBusy:   false,
		},
		{
			name: "post-exit shell prompt below old custom statusLine composer must not read ready",
			pane: "────────────────────────────────────────────────────────────\n" +
				"> \n" +
				"───────────────────────────────────────────────── ctx 42% ──\n" +
				"  agent-deck   main   Gemini 4 Neon   42%\n" +
				"Error: connection reset by peer\n" +
				"user@host:~/project$\n",
			wantFrame:  FrameUnknown,
			wantPrompt: false,
			wantBusy:   false,
		},
		{
			name: "ruled approval picker must not read ready",
			pane: "────────────────────────────────────────────────────────────\n" +
				"> 1. Allow once\n" +
				"  2. Allow always\n" +
				"  3. Deny\n" +
				"────────────────────────────────────────────────────────────\n" +
				"↑↓ navigate · enter confirm · esc cancel\n",
			wantFrame:  FrameWaiting,
			wantPrompt: false,
			wantBusy:   false,
		},
		{
			name: "stale busy footer above trust menu must stay waiting not active",
			pane: "────────────────────────────────────────\n" +
				">\n" +
				"────────────────────────────────────────\n" +
				"esc to cancel\n" +
				"Trust this folder?\n" +
				"> Yes\n" +
				"  No\n",
			wantFrame:  FrameWaiting,
			wantPrompt: false,
			wantBusy:   false,
		},
		{
			name: "prose mentioning rendering mode above live busy composer must stay busy",
			pane: "● Editing internal/tmux/detector.go\n" +
				"  Fixed rendering mode detection in status scanner.\n" +
				"⡿  Running command... 12s\n" +
				"└ Tip: Use /skills to browse and manage agent skills.\n" +
				"────────────────────────────────────────────────────────────\n" +
				">\n" +
				"───────────────────────────────────────────────── ctx 42% ──\n" +
				"esc to cancel                                  auto · Gemini\n",
			wantFrame:  FrameActive,
			wantPrompt: false,
			wantBusy:   true,
		},
		{
			name: "custom statusLine with internal horizontal divider and Braille widget stays idle",
			pane: "────────────────────────────────────────────────────────────\n" +
				"> \n" +
				"───────────────────────────────────────────────── ctx 42% ──\n" +
				"  agent-deck   main   Gemini 4 Neon   42%\n" +
				"────────────────────────────────────────────────────────────\n" +
				"  ⠋ quota 82% (3h)   $1.20\n",
			wantFrame:  FrameWaiting,
			wantPrompt: true,
			wantBusy:   false,
		},
		{
			name: "narrow divider with multiple indicators and NBSP before prompt",
			pane: "────────────────────────────────\n" +
				"\u00a0> \n" +
				"── ctx 100% · 82%(3h) · $1.20 ──\n" +
				"? for shortcuts   Gemini\n",
			wantFrame:  FrameWaiting,
			wantPrompt: true,
			wantBusy:   false,
		},
		{
			name: "custom statusLine mentioning esc to cancel mid-line stays idle",
			pane: "────────────────────────────────────────────────────────────\n" +
				"> \n" +
				"───────────────────────────────────────────────── ctx 42% ──\n" +
				"  agent-deck   fix/esc to cancel-bug   Gemini 4 Neon\n",
			wantFrame:  FrameWaiting,
			wantPrompt: true,
			wantBusy:   false,
		},
		{
			name: "draft containing menu phrase inside composer does not trigger blocking menu",
			pane: "────────────────────────────────────────────────────────────\n" +
				"> please explain Enter to confirm behavior\n" +
				"───────────────────────────────────────────────── ctx 42% ──\n" +
				"? for shortcuts                                auto · Gemini\n",
			wantFrame:  FrameWaiting,
			wantPrompt: true,
			wantBusy:   false,
		},
	}

	for _, tool := range []string{"antigravity", "agy"} {
		d := NewPromptDetector(tool)
		for _, tc := range tests {
			t.Run(tool+"/"+tc.name, func(t *testing.T) {
				if got := ClassifyPaneFrame(tool, tc.pane); got != tc.wantFrame {
					t.Errorf("ClassifyPaneFrame = %s, want %s", got, tc.wantFrame)
				}
				if got := d.HasPrompt(tc.pane); got != tc.wantPrompt {
					t.Errorf("HasPrompt = %v, want %v", got, tc.wantPrompt)
				}
				if got := hasAgyLiveBusy(tc.pane); got != tc.wantBusy {
					t.Errorf("hasAgyLiveBusy = %v, want %v", got, tc.wantBusy)
				}
			})
		}
	}
}

func TestAntigravitySubstateMenuSpinnerAndQuietInherit(t *testing.T) {
	// Fallback agyLiveSpinnerContent must strip ANSI so leading SGR codes don't hide spinners.
	ansiSpinner := "\x1b[38;5;32m⣾ Running build...\x1b[39m\n"
	gotSpin := agyLiveSpinnerContent(ansiSpinner)
	if strings.Contains(gotSpin, "\x1b[") {
		t.Fatalf("agyLiveSpinnerContent fallback leaked ANSI: %q", gotSpin)
	}
	if _, _, found := findSpinnerInContent(gotSpin, agySpinnerChars); !found {
		t.Fatalf("findSpinnerInContent missed stripped ANSI spinner: %q", gotSpin)
	}

	// Substate and CompletedTurnAtIdlePrompt for Antigravity.
	d := NewPromptDetector("antigravity")
	idlePane := "────────────────────────────────────────\n> \n─────────────────────────── ctx 42% ──\n? for shortcuts   Gemini\n"
	busyPane := "────────────────────────────────────────\n> \n─────────────────────────── ctx 42% ──\nesc to cancel     Gemini\n"
	menuPane := "────────────────────────────────────────\n> 1. Allow once\n  2. Deny\n────────────────────────────────────────\n↑↓ navigate · enter confirm · esc cancel\n"

	if got := d.ClassifySubstate(idlePane); got != SubstateIdleAtEmptyPrompt {
		t.Errorf("ClassifySubstate(idle) = %s, want idle-at-empty-prompt", got)
	}
	if got := d.ClassifySubstate(busyPane); got != SubstateRunning {
		t.Errorf("ClassifySubstate(busy) = %s, want running", got)
	}
	if got := d.ClassifySubstate(menuPane); got != SubstateInteractiveMenu {
		t.Errorf("ClassifySubstate(menu) = %s, want interactive-menu", got)
	}
	if !AntigravityMenuOpen(menuPane) || AntigravityMenuOpen(idlePane) {
		t.Errorf("AntigravityMenuOpen mismatch: menu=%v idle=%v", AntigravityMenuOpen(menuPane), AntigravityMenuOpen(idlePane))
	}
	if !d.CompletedTurnAtIdlePrompt(idlePane) || !d.CompletedTurnAtIdlePrompt(menuPane) || d.CompletedTurnAtIdlePrompt(busyPane) {
		t.Errorf("CompletedTurnAtIdlePrompt mismatch: idle=%v menu=%v busy=%v",
			d.CompletedTurnAtIdlePrompt(idlePane), d.CompletedTurnAtIdlePrompt(menuPane), d.CompletedTurnAtIdlePrompt(busyPane))
	}

	// InheritQuietProbeState must carry over agyBusy cache fields.
	prev := &Session{Name: "agentdeck_agy_quiet"}
	prev.agyBusy = true
	prev.agyBusyCheckedAt = time.Unix(1700000123, 0)
	prev.agyBusyPaneActivity = 1700000123
	next := &Session{Name: "agentdeck_agy_quiet"}
	next.InheritQuietProbeState(prev)
	if !next.agyBusy || !next.agyBusyCheckedAt.Equal(prev.agyBusyCheckedAt) || next.agyBusyPaneActivity != 1700000123 {
		t.Fatalf("InheritQuietProbeState did not copy agyBusy state: busy=%v at=%v act=%d",
			next.agyBusy, next.agyBusyCheckedAt, next.agyBusyPaneActivity)
	}
}
