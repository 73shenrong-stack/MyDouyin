package app

import (
	"context"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/hg"
)

// #166: 分屏 in the player's bar moves the drama playing in 红果 beside 抖音, where it plays on
// with its own mute, pause and episodes; opening 红果 in the main pane swaps
// them, 固定到分屏 puts it back, and 关闭分屏 lets its stream go. The player
// is never opened again on the way.
func TestSplitKeepsHongguoPlayingBesideDouyin(t *testing.T) {
	t.Parallel()
	svc := &playerStubHGService{
		resolveFn: func(_ context.Context, epID string) (hg.Playback, error) {
			return hg.Playback{
				EpisodeID: epID, Duration: 120 * time.Second, ExpiresAt: time.Now().Add(10 * time.Minute),
				Streams: []hg.Stream{{Definition: "720p", Codec: "h264", URL: "https://cdn.example/" + epID + ".mp4", Height: 720}},
			}, nil
		},
	}
	a, tt, opened, mu := newHGPlayerTestEnv(t, svc, 120*time.Second)
	streams := func() []openedStreamRecord {
		mu.Lock()
		defer mu.Unlock()
		return append([]openedStreamRecord(nil), *opened...)
	}
	a.switchMode(modeHongguo)
	tt.Frame()
	a.hgOpenPlayer(hg.Series{ID: "ser-s", Title: "Split screen短剧", EpisodeCount: 3}, []hg.Episode{
		{ID: "ep-1", Index: 1, Duration: 120 * time.Second},
		{ID: "ep-2", Index: 2, Duration: 120 * time.Second},
		{ID: "ep-3", Index: 3, Duration: 120 * time.Second},
	}, 0)
	waitUntil(t, a, tt, "episode 1 playing", func() bool {
		return a.hg.player != nil && a.hg.player.pl.vp != nil && !a.hg.player.loading
	})
	ep1 := streams()[0].player

	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatalf("%s: %v; texts %q", label, err, tt.Texts())
		}
		tt.Frame()
	}
	tt.Move(400, 400)
	tt.Frame()
	shot(t, tt, "hg-single.png")
	click("Split screen") // in the player's bar
	if !a.split.on || a.split.side != modeHongguo || a.mode != modeDouyin {
		t.Fatalf("Split screen: on %v, side %v, main %v", a.split.on, a.split.side, a.mode)
	}
	if n := len(streams()); n != 1 || ep1.closed || !ep1.Playing() {
		t.Fatalf("the drama moving beside 抖音: %d streams opened, closed %v, playing %v", n, ep1.closed, ep1.Playing())
	}
	if !tt.HasText("Split screen短剧 · Ep 1") || !tt.HasText("MyHongguo") {
		t.Fatalf("the side pane shows %q", tt.Texts())
	}
	if _, ok := tt.Find("Split divider"); !ok {
		t.Fatal("no divider between the panes")
	}
	shot(t, tt, "split.png")

	// Each pane's mute is its own: the main pane's leaves the side playing aloud.
	click("Mute side pane")
	if !ep1.muted || a.muted {
		t.Fatalf("Mute side pane: side muted %v, main muted %v", ep1.muted, a.muted)
	}
	a.setVolume(a.volume, true)
	click("Unmute side pane")
	if ep1.muted || !a.muted {
		t.Fatalf("main muted, side unmuted: side muted %v, main muted %v", ep1.muted, a.muted)
	}
	a.setVolume(a.volume, false)

	// The side's episodes and pause are its own; the main pane stays 抖音.
	click("Side pane next episode")
	waitUntil(t, a, tt, "episode 2 playing beside", func() bool {
		return len(streams()) == 2 && a.hg.player.pl.vp != nil && !a.hg.player.loading
	})
	if !ep1.closed || a.hg.player.epIdx != 1 || a.mode != modeDouyin || !tt.HasText("Split screen短剧 · Ep 2") {
		t.Fatalf("Side pane next episode: episode 1 closed %v, episode %d, main %v, texts %q", ep1.closed, a.hg.player.epIdx, a.mode, tt.Texts())
	}
	ep2 := streams()[1].player
	click("Pause side pane")
	if !a.hg.player.paused || ep2.Playing() {
		t.Fatalf("Pause side pane: paused %v, playing %v", a.hg.player.paused, ep2.Playing())
	}
	click("Play side pane")

	// A double click on the divider puts it back at half.
	a.split.percent = 70
	tt.Frame()
	tt.ClickAt(1100*0.7, 380) // the divider, 70% along the window's 1100
	tt.ClickAt(1100*0.7, 380)
	tt.Frame()
	if a.split.percent != 50 {
		t.Fatalf("after a double click the main pane has %v%%", a.split.percent)
	}

	// 副栏全屏 shows the side alone until Escape.
	click("Side pane fullscreen")
	if _, ok := tt.Find("Split divider"); ok || !tt.HasText("Split screen短剧 · Ep 2") {
		t.Fatalf("Side pane fullscreen shows %q", tt.Texts())
	}
	a.escape()
	tt.Frame()
	if a.split.zoomed {
		t.Fatal("Escape left the side pane filling the window")
	}

	// 红果 in the main pane plays on there; 抖音 stays out of the side.
	click("Switch mode")
	click("Switch to MyHongguo")
	if a.mode != modeHongguo || a.split.side != modeNone || len(streams()) != 2 || ep2.closed {
		t.Fatalf("红果 to the main pane: main %v, side %v, %d streams, closed %v", a.mode, a.split.side, len(streams()), ep2.closed)
	}
	shot(t, tt, "split-hg-main.png")
	tt.Move(250, 400) // the bar shows under the pointer
	tt.Frame()
	click("Pin to split screen") // in the player's bar
	if a.mode != modeDouyin || a.split.side != modeHongguo || len(streams()) != 2 || ep2.closed {
		t.Fatalf("Pin to split screen: main %v, side %v, %d streams, closed %v", a.mode, a.split.side, len(streams()), ep2.closed)
	}

	click("Close split screen")
	if a.split.on || !ep2.closed || a.hg.player.pl.vp != nil {
		t.Fatalf("Close split screen: on %v, stream closed %v, player %v", a.split.on, ep2.closed, a.hg.player.pl.vp)
	}
	if _, ok := tt.Find("Split divider"); ok || tt.HasText("Split screen短剧 · Ep 2") {
		t.Fatalf("after Close split screen the window shows %q", tt.Texts())
	}
}

// From 抖音, 分屏 opens the side with nothing in it yet, offering the
// long-video modes to put there.
func TestSplitFromDouyinOffersTheSide(t *testing.T) {
	t.Parallel()
	a, tt, _, _ := newHGPlayerTestEnv(t, &playerStubHGService{}, time.Minute)
	tt.Frame()
	a.splitOpen()
	tt.Frame()
	if !a.split.on || a.split.side != modeHongguo || a.mode != modeDouyin {
		t.Fatalf("Split screen from 抖音: on %v, side %v, main %v", a.split.on, a.split.side, a.mode)
	}
	if !tt.HasText("MyHongguo is not playing right now") || !tt.HasText("Side pane: MyBili") {
		t.Fatalf("the empty side shows %q", tt.Texts())
	}
	shot(t, tt, "split-empty.png")
}

// shot saves what tt shows to DY_SPLIT_SHOT, for a look by eye.
func shot(t *testing.T, tt *ui.Tester, name string) {
	dir := os.Getenv("DY_SPLIT_SHOT")
	if dir == "" {
		return
	}
	img := tt.Image()
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}
