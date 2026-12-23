package tmux

import (
	"regexp"
	"strings"
	"time"
)

// agySpinnerChars lists Antigravity CLI's 8-dot Braille circle spinner alongside
// standard 6-dot Braille spinners.
var agySpinnerChars = []string{
	"⣾", "⣽", "⣻", "⢿", "⡿", "⣟", "⣯", "⣷",
	"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏",
}

// agyBusyFooterRe matches Antigravity CLI's bottom status footer while running.
var agyBusyFooterRe = regexp.MustCompile(`(?im)^[ \t]*esc to (?:cancel|interrupt)(?:[ \t]{2,}\S.*|[ \t]*$)`)

// agyComposerIsIdle reports whether Antigravity's live composer is waiting for
// input (default "? for shortcuts" footer, opt-in divider/footer indicators, or
// a custom statusLine replacing the default footer) without an active busy,
// queued, spinner, or onboarding menu cue.
func agyComposerIsIdle(stripped string) bool {
	return antigravityComposerReady(stripped)
}

func agyHasBlockingMenu(stripped string) bool {
	return hasOpenInteractiveMenu(stripped) ||
		antigravityMenuRow.MatchString(strings.Join(lastNLines(stripped, 25), "\n"))
}

// agyLiveSpinnerContent drops spinner scanning when Antigravity's live
// composer or an interactive/onboarding menu proves the turn is waiting.
// When a composer frame is visible, scanning is restricted to up to 15 lines
// above the top divider so Braille glyphs inside custom statusLine widgets
// below the composer never produce false active status.
func agyLiveSpinnerContent(content string) string {
	stripped := StripANSI(content)
	if agyComposerIsIdle(stripped) || agyHasBlockingMenu(stripped) {
		return ""
	}
	if p, ok := parseAntigravityComposerFrame(stripped); ok {
		start := p.topIdx - 15
		if start < 0 {
			start = 0
		}
		return strings.Join(p.lines[start:p.topIdx], "\n")
	}
	return strings.Join(lastNLines(content, 15), "\n")
}

// hasAgyLiveBusy reports whether a captured pane shows Antigravity CLI actively
// running a turn (live `esc to cancel` footer, queued input, or spinner above
// the composer / in recent pane).
func hasAgyLiveBusy(content string) bool {
	stripped := StripANSI(content)
	if agyHasBlockingMenu(stripped) || agyComposerIsIdle(stripped) {
		return false
	}
	if antigravityBusy.MatchString(stripped) || antigravityQueued.MatchString(stripped) {
		return true
	}
	if !antigravityMenuAfterFooter(stripped) && agyBusyFooterRe.MatchString(strings.Join(lastNLines(stripped, 7), "\n")) {
		return true
	}
	_, _, found := findSpinnerInContent(agyLiveSpinnerContent(stripped), agySpinnerChars)
	return found
}

// AgyForegroundBusySince captures the pane at most once per bgWorkCacheTTL (or
// skips capture while the pane is quiet and already classified non-busy,
// mirroring BackgroundWorkSince). When notBefore is newer than the last probe,
// any older capture-pane cache entry is invalidated so a pre-Stop busy frame
// cannot hide a post-Stop idle composer.
func (s *Session) AgyForegroundBusySince(notBefore time.Time) bool {
	currentActivity := s.GetCachedWindowActivity()
	s.mu.Lock()
	if !s.agyBusyCheckedAt.IsZero() && !s.agyBusyCheckedAt.Before(notBefore) {
		freshTTL := time.Since(s.agyBusyCheckedAt) < bgWorkCacheTTL
		paneQuiet := !s.agyBusy &&
			s.agyBusyPaneActivity > 0 &&
			currentActivity == s.agyBusyPaneActivity &&
			s.agyBusyCheckedAt.Sub(time.Unix(s.agyBusyPaneActivity, 0)) >= 2*time.Second
		if freshTTL || paneQuiet {
			busy := s.agyBusy
			s.mu.Unlock()
			return busy
		}
	}
	s.mu.Unlock()

	if !notBefore.IsZero() {
		s.cacheMu.Lock()
		if !s.cacheTime.IsZero() && s.cacheTime.Before(notBefore) {
			s.cacheTime = time.Time{}
		}
		s.cacheMu.Unlock()
	}

	rawContent, err := s.CapturePane()
	if err != nil {
		return false
	}
	busy := hasAgyLiveBusy(rawContent)

	s.mu.Lock()
	s.agyBusy = busy
	s.agyBusyCheckedAt = time.Now()
	s.agyBusyPaneActivity = currentActivity
	s.mu.Unlock()
	return busy
}
