package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"douyin/internal/dy"
)

func testLiveVideo(id, author string) dy.Video {
	return dy.Video{
		ID:     id,
		Desc:   "Live间 " + id,
		Author: author,
		Live:   &dy.Live{RoomID: id, WebRID: "web-" + id, Viewers: "128"},
	}
}

func testNormalVideo(id, desc string) dy.Video {
	return dy.Video{
		ID:       id,
		Desc:     desc,
		Author:   "Author",
		Duration: 30 * time.Second,
	}
}

func waitPosted(t *testing.T, a *app, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if ok() {
			return
		}
		select {
		case fn := <-a.posted:
			fn()
		case <-time.After(10 * time.Millisecond):
		}
	}
	t.Fatal("timed out waiting for posted updates")
}

// Toggling "Skip live streams toggle" in Settings -> Play persists to settings.json and reloads
// on next launch; a legacy settings.json without skipLive defaults to false.
func TestSkipLiveSettingsPersistence(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()

	legacyFile := filepath.Join(dir, "legacy.json")
	if err := os.WriteFile(legacyFile, []byte(`{"autoNext":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	legacy := &app{}
	legacy.loadSettings(legacyFile)
	if legacy.skipLive || legacy.current().SkipLive {
		t.Fatalf("legacy settings without skipLive should default to false, got %v", legacy.skipLive)
	}

	file := filepath.Join(dir, "settings.json")
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	a.loadSettings(file)
	if a.skipLive {
		t.Fatal("default skipLive should be false")
	}

	tt := newTester(a)
	if err := tt.Click("Settings"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Skip live streams") {
		t.Fatalf("play settings missing Skip live streams: %q", tt.Texts())
	}
	if err := tt.Click("Skip live streams toggle"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.skipLive {
		t.Fatal("clicking Skip live streams toggle did not enable skipLive")
	}

	flushTestSettings(t, a)
	b, err := os.ReadFile(file)
	if err != nil || !strings.Contains(string(b), `"skipLive": true`) {
		t.Fatalf("settings.json missing skipLive=true: %s, err=%v", b, err)
	}

	reloaded := &app{}
	reloaded.loadSettings(file)
	if !reloaded.skipLive || !reloaded.current().SkipLive {
		t.Fatalf("reloaded skipLive = %v, want true", reloaded.skipLive)
	}
}

// With skipLive enabled, mixed feeds filter out live rooms, auto-fetch past
// all-live batches, stop after maxEmptySkipBatches on an infinite all-live
// source, and leave the dedicated Live tab completely unfiltered.
func TestSkipLiveFeedFilteringAndLiveTabUnaffected(t *testing.T) {
	t.Parallel()
	batches := [][]dy.Video{
		{testLiveVideo("live-1", "Streamer1"), testLiveVideo("live-2", "Streamer2")},
		{testLiveVideo("live-3", "Streamer3"), testNormalVideo("v-1", "正常Videos1"), testNormalVideo("v-2", "正常Videos2")},
		{},
	}
	var calls atomic.Int32
	feed := &page{
		title: "推荐",
		next: func() ([]dy.Video, error) {
			i := int(calls.Add(1)) - 1
			if i >= len(batches) {
				return nil, nil
			}
			return batches[i], nil
		},
	}
	liveTab := &page{
		title:    "Live",
		grid:     true,
		liveOnly: true,
		next: func() ([]dy.Video, error) {
			return []dy.Video{testLiveVideo("room-1", "官方Streamer")}, nil
		},
	}
	a := withRoots(&app{pages: []*page{feed}, live: liveTab, posted: make(chan func(), 32)})
	a.setSkipLive(true)

	a.more(feed)
	waitPosted(t, a, func() bool { return len(feed.list) == 2 })
	if feed.list[0].v.ID != "v-1" || feed.list[1].v.ID != "v-2" {
		t.Fatalf("filtered feed = [%s, %s], want [v-1, v-2]", feed.list[0].v.ID, feed.list[1].v.ID)
	}
	if calls.Load() < 2 {
		t.Fatalf("expected auto-fetch past all-live first batch, got %d calls", calls.Load())
	}

	// Dedicated Live tab keeps live rooms even with skipLive enabled.
	a.more(liveTab)
	waitPosted(t, a, func() bool { return len(liveTab.list) == 1 })
	if liveTab.list[0].v.Live == nil || liveTab.list[0].v.ID != "room-1" {
		t.Fatalf("live tab filtered unexpectedly: %+v", liveTab.list[0].v)
	}

	// Infinite all-live source stops after maxEmptySkipBatches without looping forever.
	var infCalls atomic.Int32
	infFeed := &page{
		title: "推荐",
		next: func() ([]dy.Video, error) {
			n := infCalls.Add(1)
			return []dy.Video{testLiveVideo(fmt.Sprintf("inf-%d", n), "Streamer")}, nil
		},
	}
	b := withRoots(&app{pages: []*page{infFeed}, posted: make(chan func(), 64)})
	b.setSkipLive(true)
	b.more(infFeed)
	waitPosted(t, b, func() bool { return infCalls.Load() >= maxEmptySkipBatches && !infFeed.fetching })
	// Extra frames/fill calls must not restart infinite fetching.
	b.fill()
	time.Sleep(40 * time.Millisecond)
	for len(b.posted) > 0 {
		(<-b.posted)()
	}
	if got := infCalls.Load(); got != maxEmptySkipBatches {
		t.Fatalf("infinite all-live source fetched %d batches, want %d", got, maxEmptySkipBatches)
	}
	if len(infFeed.list) != 0 {
		t.Fatalf("infinite all-live source appended %d items, want 0", len(infFeed.list))
	}
}

// Clicking "Skip live streams" on a live room's bottom bar in a mixed feed immediately
// skips to the next non-live video, closes live chat & comment sheet, shows the
// guidance toast, and never renders on a dedicated liveOnly page.
func TestSkipLiveBarChipAndImmediateSkip(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "settings.json")
	feed := stub("推荐", 2)
	feed.list[0].v = testLiveVideo("live-cur", "StreamerA")
	feed.list[1].v = testNormalVideo("v-next", "下一条普通Videos")
	ready(t, feed.list[0])
	ready(t, feed.list[1])

	liveTab := stub("Live", 1)
	liveTab.grid = true
	liveTab.playing = true
	liveTab.liveOnly = true
	liveTab.list[0].v = testLiveVideo("live-tab-1", "Live页Streamer")
	ready(t, liveTab.list[0])

	a := withRoots(&app{
		pages:    []*page{feed},
		live:     liveTab,
		sheet:    &sheet{v: feed.list[0].v},
		liveChat: &liveRoomView{room: feed.list[0].v.Live},
	})
	a.loadSettings(file)

	tt := newTester(a)
	tt.Frame()
	if !tt.HasText("Skip live streams") {
		t.Fatalf("mixed-feed live room bar missing Skip live streams chip: %q", tt.Texts())
	}

	if err := tt.Click("Skip live streams"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.skipLive {
		t.Fatal("clicking Skip live streams did not turn skipLive on")
	}
	if len(feed.list) != 1 || feed.idx != 0 || feed.list[0].v.ID != "v-next" {
		t.Fatalf("after skip: len=%d idx=%d cur=%v", len(feed.list), feed.idx, feed.list)
	}
	if a.liveChat != nil {
		t.Fatal("a.liveChat was not closed after skipping live room")
	}
	if a.sheet != nil {
		t.Fatal("a.sheet was not cleared after skipping live room")
	}
	if !tt.HasText("下一条普通Videos") {
		t.Fatalf("next non-live video not shown after skip: %q", tt.Texts())
	}
	if !tt.HasText("Skip live is on. You can turn it off in \"Settings → Playback\"") {
		t.Fatalf("expected skip-live toast, got texts: %q", tt.Texts())
	}
	flushTestSettings(t, a)
	b, err := os.ReadFile(file)
	if err != nil || !strings.Contains(string(b), `"skipLive": true`) {
		t.Fatalf("clicking Skip live streams did not persist skipLive: %s, err=%v", b, err)
	}

	// Dedicated live tab (liveOnly=true) must NOT show the "Skip live streams" chip,
	// even when skipLive is off.
	a.setSkipLive(false)
	a.pages = []*page{liveTab}
	tt.Frame()
	if _, ok := tt.Find("Skip live streams"); ok {
		t.Fatalf("liveOnly page must not show Skip live streams chip: %q", tt.Texts())
	}
}

// Turning skipLive ON while watching a normal video surrounded by live rooms
// keeps the current video playing uninterrupted and steps straight to the next
// non-live video.
func TestSkipLivePreservesCurrentVideoAndStepsOverPruned(t *testing.T) {
	t.Parallel()
	feed := stub("推荐", 5)
	feed.list[0].v = testNormalVideo("v0", "Videos0")
	feed.list[1].v = testLiveVideo("live1", "Streamer1")
	feed.list[2].v = testNormalVideo("v2", "Videos2")
	feed.list[3].v = testLiveVideo("live3", "Streamer3")
	feed.list[4].v = testNormalVideo("v4", "Videos4")
	feed.idx = 2
	ready(t, feed.list[2])
	ready(t, feed.list[4])
	playingVP := feed.list[2].vp

	a := withRoots(&app{pages: []*page{feed}})
	a.fill()
	a.setSkipLive(true)

	if len(feed.list) != 3 || feed.idx != 1 || feed.list[feed.idx].v.ID != "v2" {
		t.Fatalf("after pruning: len=%d idx=%d curID=%s", len(feed.list), feed.idx, feed.list[feed.idx].v.ID)
	}
	if feed.list[feed.idx].vp != playingVP || !feed.list[feed.idx].vp.Playing() {
		t.Fatal("current non-live video was interrupted when enabling skipLive")
	}

	a.lastNav = time.Time{}
	a.step(1)
	if feed.idx != 2 || feed.list[feed.idx].v.ID != "v4" {
		t.Fatalf("step(1) landed on idx=%d id=%s, want v4", feed.idx, feed.list[feed.idx].v.ID)
	}
}

// Turning skipLive ON when the current live room is the only/last item in a
// non-done feed triggers fetching the next page and lands on the first non-live
// video that arrives.
func TestSkipLiveLastItemFetchesNextBatch(t *testing.T) {
	t.Parallel()
	nextBatch := make(chan []dy.Video, 1)
	feed := &page{
		title: "推荐",
		list: []*slot{
			{v: testLiveVideo("only-live", "Streamer"), loading: true},
		},
		next: func() ([]dy.Video, error) {
			return <-nextBatch, nil
		},
	}
	a := withRoots(&app{pages: []*page{feed}, posted: make(chan func(), 16)})

	a.setSkipLive(true)
	if len(feed.list) != 0 || feed.idx != 0 {
		t.Fatalf("pruned last live room: len=%d idx=%d, want 0/0", len(feed.list), feed.idx)
	}
	if !feed.fetching {
		t.Fatal("pruning the only item in a non-done feed did not start fetching next batch")
	}

	nextBatch <- []dy.Video{
		testLiveVideo("next-live", "Streamer2"),
		testNormalVideo("arrived-v1", "新拉到的Videos"),
	}
	close(nextBatch)
	waitPosted(t, a, func() bool { return len(feed.list) == 1 && feed.done && !feed.fetching })
	if feed.idx != 0 || feed.list[0].v.ID != "arrived-v1" {
		t.Fatalf("after next batch arrived: idx=%d id=%s, want 0/arrived-v1", feed.idx, feed.list[0].v.ID)
	}
}

// A feed whose batches are all live rooms stops fetching after
// maxEmptySkipBatches and says so where Loading… would otherwise stay forever.
func TestSkipLiveAllLiveBatchesStopWithMessage(t *testing.T) {
	t.Parallel()
	var fetches atomic.Int32
	feed := &page{
		title: "推荐",
		next: func() ([]dy.Video, error) {
			n := fetches.Add(1)
			return []dy.Video{testLiveVideo(fmt.Sprintf("live-%d", n), "Streamer")}, nil
		},
	}
	a := withRoots(&app{pages: []*page{feed}, posted: make(chan func(), 16)})
	a.skipLive = true
	a.more(feed)
	waitPosted(t, a, func() bool { return feed.msg != "" && !feed.fetching })
	if got := fetches.Load(); got != maxEmptySkipBatches {
		t.Fatalf("fetched %d batches, want %d", got, maxEmptySkipBatches)
	}
	if !strings.Contains(feed.msg, "Live") || len(feed.list) != 0 {
		t.Fatalf("msg=%q len=%d, want a Live message and no items", feed.msg, len(feed.list))
	}
	a.more(feed)
	if feed.fetching {
		t.Fatal("more fetched again after the cap without a refresh")
	}
}

// Skip ads and product promotions (#183) is off until switched on in Settings → Play, and kept. On, 推荐
// leaves Douyin's ads out, those already loaded included, fetches past
// batches of nothing else and stops after maxEmptySkipBatches of them; an
// author's videos keep theirs.
func TestSkipAdsInRecommend(t *testing.T) {
	t.Parallel()
	ad := func(id string) dy.Video { v := testNormalVideo(id, "Ads "+id); v.Ad = true; return v }

	file := filepath.Join(t.TempDir(), "settings.json")
	loaded := stub("推荐", 2)
	loaded.list[0].v, loaded.list[1].v = ad("ad-0"), testNormalVideo("v-0", "Watched的Videos")
	a := withRoots(&app{pages: []*page{loaded}})
	a.loadSettings(file)
	if a.skipAds {
		t.Fatal("skipAds on by default")
	}
	tt := newTester(a)
	if err := tt.Click("Settings"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Skip ads and product promotions toggle"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	tt.Frame()
	if !a.skipAds || len(loaded.list) != 1 || loaded.list[0].v.ID != "v-0" {
		t.Fatalf("after switching on: skipAds %v, 推荐 %d items", a.skipAds, len(loaded.list))
	}
	flushTestSettings(t, a)
	if b, err := os.ReadFile(file); err != nil || !strings.Contains(string(b), `"skipAds": true`) {
		t.Fatalf("settings.json: %s, %v", b, err)
	}

	batches := [][]dy.Video{{ad("ad-1"), ad("ad-2")}, {ad("ad-3"), testNormalVideo("v-1", "正常Videos")}}
	var calls atomic.Int32
	feed := &page{title: "推荐", next: func() ([]dy.Video, error) {
		if i := int(calls.Add(1)) - 1; i < len(batches) {
			return batches[i], nil
		}
		return nil, nil
	}}
	author := &page{title: "Author", authorID: "u1", next: func() ([]dy.Video, error) { return []dy.Video{ad("ad-author")}, nil }}
	b := withRoots(&app{pages: []*page{feed}, posted: make(chan func(), 32), skipAds: true})
	b.more(feed)
	waitPosted(t, b, func() bool { return len(feed.list) == 1 })
	if feed.list[0].v.ID != "v-1" {
		t.Fatalf("推荐 = %s, want v-1", feed.list[0].v.ID)
	}
	b.more(author)
	waitPosted(t, b, func() bool { return len(author.list) == 1 })

	var fetches atomic.Int32
	ads := &page{title: "推荐", next: func() ([]dy.Video, error) {
		return []dy.Video{ad(fmt.Sprintf("ad-%d", fetches.Add(1)))}, nil
	}}
	c := withRoots(&app{pages: []*page{ads}, posted: make(chan func(), 16), skipAds: true})
	c.more(ads)
	waitPosted(t, c, func() bool { return ads.msg != "" && !ads.fetching })
	if got := fetches.Load(); got != maxEmptySkipBatches || ads.msg != "The last several batches were all Ads; stopped for now. Click the sidebar item again to refresh" {
		t.Fatalf("fetched %d batches, msg %q", got, ads.msg)
	}
}
