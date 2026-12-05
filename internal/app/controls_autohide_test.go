package app

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestControlsAutoHideAndHoverReveal(t *testing.T) {
	t.Parallel()
	p := stub("推荐", 2)
	p.list[0].v.Duration = 60 * time.Second
	p.list[0].v.Desc = "第一条TestVideos"
	p.list[1].v.Duration = 60 * time.Second
	p.list[1].v.Desc = "第二条TestVideos"
	a := withRoots(&app{pages: []*page{p}})
	tt := newTester(a)

	settle := func(d time.Duration) {
		tt.Advance(d)
		tt.Frame()
		tt.Advance(250 * time.Millisecond)
		tt.Frame()
	}
	assertVisible := func(ctx, desc string) {
		t.Helper()
		if _, ok := tt.Find("Progress"); !ok {
			t.Fatalf("%s: controls bar should be visible", ctx)
		}
		if _, ok := tt.Find("@Author"); !ok {
			t.Fatalf("%s: author caption should be visible", ctx)
		}
		if !tt.HasText(desc) {
			t.Fatalf("%s: description %q should be visible", ctx, desc)
		}
		if _, ok := tt.Find("Listen to Douyin"); !ok {
			t.Fatalf("%s: rail should be visible", ctx)
		}
		if tt.Cursor() == ui.CursorNone {
			t.Fatalf("%s: cursor should be visible", ctx)
		}
	}
	assertHidden := func(ctx, desc string, wantCursorNone bool) {
		t.Helper()
		if _, ok := tt.Find("Progress"); ok {
			t.Fatalf("%s: controls bar should be hidden", ctx)
		}
		if _, ok := tt.Find("@Author"); ok {
			t.Fatalf("%s: author caption should be hidden", ctx)
		}
		if tt.HasText(desc) {
			t.Fatalf("%s: description %q should be hidden", ctx, desc)
		}
		if _, ok := tt.Find("Listen to Douyin"); ok {
			t.Fatalf("%s: rail should be hidden", ctx)
		}
		if got := tt.Cursor(); wantCursorNone && got != ui.CursorNone {
			t.Fatalf("%s: cursor should be hidden (CursorNone), got %v", ctx, got)
		} else if !wantCursorNone && got == ui.CursorNone {
			t.Fatalf("%s: cursor should be visible outside stage", ctx)
		}
	}

	// Initially on load: controls, caption, description, rail, and cursor are visible.
	tt.Frame()
	bar, ok := tt.Find("Progress")
	if !ok {
		t.Fatal("controls should show initially")
	}
	assertVisible("initial load", "第一条TestVideos")

	// Idle while playing with pointer stationary over the video hides all overlays and cursor.
	videoX, videoY := bar.X+bar.W/2, bar.Y-200
	tt.Move(videoX, videoY)
	settle(controlsHideAfter + 300*time.Millisecond)
	assertHidden("idle over video", "第一条TestVideos", true)

	// Moving pointer over the video reveals all overlays and restores cursor.
	tt.Move(videoX+20, videoY)
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	assertVisible("pointer move over video", "第一条TestVideos")

	// Hovering over the bottom controls bar keeps HUD visible past timeout.
	tt.Move(bar.X+bar.W/2, bar.Y+bar.H/2)
	settle(controlsHideAfter + 500*time.Millisecond)
	assertVisible("hovering controls bar", "第一条TestVideos")

	// Hovering over the right action rail keeps HUD visible past timeout.
	railBtn, ok := tt.Find("Listen to Douyin")
	if !ok {
		t.Fatal("expected Listen to Douyin rail button")
	}
	tt.Move(railBtn.X+railBtn.W/2, railBtn.Y+railBtn.H/2)
	settle(controlsHideAfter + 500*time.Millisecond)
	assertVisible("hovering rail", "第一条TestVideos")

	// Hovering over the author caption button keeps HUD visible past timeout.
	authorBtn, ok := tt.Find("@Author")
	if !ok {
		t.Fatal("expected @Author caption button")
	}
	tt.Move(authorBtn.X+authorBtn.W/2, authorBtn.Y+authorBtn.H/2)
	settle(controlsHideAfter + 500*time.Millisecond)
	assertVisible("hovering author button", "第一条TestVideos")

	// Opening the share panel pins HUD visible past timeout even with pointer over the video.
	if err := tt.Click("Share"); err != nil {
		t.Fatalf("click Share: %v", err)
	}
	tt.Frame()
	tt.Move(videoX, videoY)
	settle(controlsHideAfter + 500*time.Millisecond)
	assertVisible("share panel open", "第一条TestVideos")
	a.shareOpen = false
	tt.Frame()

	// Moving pointer off the stage hides overlays and keeps cursor visible.
	tt.Move(10, 10)
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	assertHidden("pointer off stage", "第一条TestVideos", false)

	// Pausing pins HUD visible and restores cursor even after idling over the video.
	tt.Move(videoX, videoY)
	settle(controlsHideAfter + 300*time.Millisecond)
	assertHidden("idle before pause", "第一条TestVideos", true)
	a.paused = true
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	assertVisible("paused", "第一条TestVideos")

	// Switching videos reveals HUD for the timeout window, then auto-hides.
	a.paused = false
	a.step(1)
	tt.Frame()
	assertVisible("after video switch", "第二条TestVideos")
	settle(controlsHideAfter + 300*time.Millisecond)
	assertHidden("idle after video switch", "第二条TestVideos", true)

	// With Clear screen enabled, pointer movement reveals controls and cursor while caption and rail stay hidden.
	a.clear = true
	tt.Move(videoX+10, videoY)
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if _, ok := tt.Find("Progress"); !ok {
		t.Fatal("Clear screen: moving pointer should reveal controls")
	}
	if tt.Cursor() == ui.CursorNone {
		t.Fatal("Clear screen: moving pointer should reveal cursor")
	}
	if _, ok := tt.Find("@Author"); ok {
		t.Fatal("Clear screen: author caption should stay hidden")
	}
	if tt.HasText("第二条TestVideos") {
		t.Fatal("Clear screen: description should stay hidden")
	}
	if _, ok := tt.Find("Listen to Douyin"); ok {
		t.Fatal("Clear screen: rail should stay hidden")
	}
	settle(controlsHideAfter + 300*time.Millisecond)
	assertHidden("Clear screen idle", "第二条TestVideos", true)
}

func TestControlsAutoHideSubtitleMenuPinned(t *testing.T) {
	t.Parallel()
	p := stub("推荐", 1)
	p.list[0].v.Duration = 60 * time.Second
	p.list[0].v.Desc = "SubtitlesTestVideos"
	a := withRoots(&app{pages: []*page{p}})
	tt := newTester(a)

	settle := func(d time.Duration) {
		tt.Advance(d)
		tt.Frame()
		tt.Advance(250 * time.Millisecond)
		tt.Frame()
	}

	tt.Frame()
	bar, ok := tt.Find("Progress")
	if !ok {
		t.Fatal("controls should show initially")
	}
	videoX, videoY := bar.X+bar.W/2, bar.Y-200

	a.subtitleOpen = true
	tt.Move(videoX, videoY)
	settle(controlsHideAfter + 500*time.Millisecond)
	if _, ok := tt.Find("Progress"); !ok {
		t.Fatal("subtitle menu open: controls bar should stay visible past timeout")
	}
	if tt.Cursor() == ui.CursorNone {
		t.Fatal("subtitle menu open: cursor should stay visible past timeout")
	}

	a.subtitleOpen = false
	settle(controlsHideAfter + 300*time.Millisecond)
	if _, ok := tt.Find("Progress"); ok {
		t.Fatal("subtitle menu closed: controls bar should auto-hide")
	}
}

func TestEscapeClosesStagePopovers(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		open func(a *app)
		isUp func(a *app) bool
	}{
		{"subtitle", func(a *app) { a.subtitleOpen = true }, func(a *app) bool { return a.subtitleOpen }},
		{"quality", func(a *app) { a.qualityOpen = true }, func(a *app) bool { return a.qualityOpen }},
		{"speed", func(a *app) { a.speedOpen = true }, func(a *app) bool { return a.speedOpen }},
		{"volume", func(a *app) { a.volumeOpen = true }, func(a *app) bool { return a.volumeOpen }},
		{"more", func(a *app) { a.moreOpen = true }, func(a *app) bool { return a.moreOpen }},
		{"share", func(a *app) { a.shareOpen = true }, func(a *app) bool { return a.shareOpen }},
		{"dmSettings", func(a *app) { a.dmSettingsOpen = true }, func(a *app) bool { return a.dmSettingsOpen }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := withRoots(&app{
				pages:   []*page{stub("推荐", 1), stub("Details", 1)},
				theater: true,
			})
			tc.open(a)
			a.escape()
			if tc.isUp(a) {
				t.Fatalf("escape did not close %s popover", tc.name)
			}
			if !a.theater {
				t.Fatalf("escape exited theater mode while closing %s popover", tc.name)
			}
			if len(a.pages) != 2 {
				t.Fatalf("escape navigated back while closing %s popover: pages=%d", tc.name, len(a.pages))
			}
		})
	}
}

// #143: with Immersive playback turned off in the settings, the overlays stay up as on
// douyin.com instead of fading while the video plays, and stay off after a
// restart.
func TestControlsStayWithImmersiveOff(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "settings.json")
	p := stub("推荐", 1)
	p.list[0].v.Duration = 60 * time.Second
	a := withRoots(&app{pages: []*page{p}})
	a.loadSettings(file)
	tt := newTester(a)
	if err := tt.Click("Settings"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Immersive playback toggle"); err != nil {
		t.Fatalf("play settings missing Immersive playback: %v", err)
	}
	a.settingsOpen = false
	tt.Frame()

	bar, ok := tt.Find("Progress")
	if !ok {
		t.Fatal("controls should show initially")
	}
	tt.Move(bar.X+bar.W/2, bar.Y-200)
	tt.Advance(controlsHideAfter + 500*time.Millisecond)
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	for _, name := range []string{"Progress", "@Author", "Listen to Douyin"} {
		if _, ok := tt.Find(name); !ok {
			t.Fatalf("immersive off: %s should stay visible past the timeout", name)
		}
	}
	if tt.Cursor() == ui.CursorNone {
		t.Fatal("immersive off: cursor should stay visible")
	}

	flushTestSettings(t, a)
	reloaded := &app{}
	reloaded.loadSettings(file)
	if !reloaded.keepOverlay {
		t.Fatal("reloaded settings lost Immersive playback off")
	}
}
