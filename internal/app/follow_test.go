package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"douyin/internal/dy"

	"github.com/egoist/mygo/ui"
)

func TestFollowFromVideoRailAndProfileHeaderSyncsState(t *testing.T) {
	t.Parallel()
	type call struct {
		uid, secUID string
		on          bool
	}
	var calls []call
	var failNext bool

	p := stub("推荐", 1)
	p.list[0].v = dy.Video{
		ID:        "v1",
		Author:    "博主甲",
		AuthorID:  "sec-author",
		AuthorUID: "uid-author",
	}
	ready(t, p.list[0])

	var a *app
	a = withRoots(&app{
		pages:    []*page{p},
		signedIn: true,
		me:       dy.User{ID: "sec-me", Name: "我自己", Following: 10},
		posted:   make(chan func(), 16),
		setFollowed: func(uid, secUID string, on bool) (int, error) {
			calls = append(calls, call{uid, secUID, on})
			if failNext {
				failNext = false
				return 0, errors.New("网络异常")
			}
			if on {
				return 2, nil // Mutual follow
			}
			return 0, nil
		},
		openAuthorFn: func(_ *page, name, id string) {
			u := dy.User{ID: id, UID: "uid-author", Name: name, Followers: 100}
			a.open(&page{title: "@" + name, authorID: id, user: &u, grid: true, done: true})
		},
	})
	pump := func() {
		t.Helper()
		select {
		case fn := <-a.posted:
			fn()
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for follow result")
		}
	}

	tt := newTester(a)
	a.now = tt.Now
	tt.Frame()
	if err := tt.Click("Follow author"); err != nil {
		t.Fatalf("click rail follow: %v", err)
	}
	tt.Advance(time.Second)
	if _, ok := tt.AccessByRole(ui.RoleStatus, "Followed"); ok {
		t.Fatal("rail confirmed the follow before Douyin replied")
	}
	pump()
	tt.Frame()
	if len(calls) != 1 || calls[0] != (call{"uid-author", "sec-author", true}) {
		t.Fatalf("unexpected follow call: %+v", calls)
	}
	if a.followStatus("sec-author", 0) != 2 || a.me.Following != 11 {
		t.Fatalf("follow status=%d following=%d", a.followStatus("sec-author", 0), a.me.Following)
	}
	if _, ok := tt.AccessByRole(ui.RoleStatus, "Followed"); !ok {
		t.Fatalf("rail did not confirm the successful follow: %q", tt.Texts())
	}
	tt.Move(500, 300)
	tt.Advance(700 * time.Millisecond)
	if _, ok := tt.AccessByRole(ui.RoleStatus, "Followed"); !ok {
		t.Fatal("follow confirmation disappeared too soon to read")
	}
	tt.Advance(200 * time.Millisecond)
	if _, ok := tt.AccessByRole(ui.RoleStatus, "Followed"); ok {
		t.Fatal("follow confirmation stayed under the avatar")
	}
	if _, ok := tt.Find("Unfollow author"); ok {
		t.Fatal("a badge stayed under the avatar after the pointer left")
	}

	// Open the author's profile and verify it immediately reflects Mutual follow.
	if err := tt.Click("@博主甲"); err != nil {
		t.Fatalf("open author profile: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Mutual follow") {
		t.Fatalf("profile header missing synced follow status: %q", tt.Texts())
	}

	// Failed unfollow reverts to Mutual follow and keeps follower count intact.
	failNext = true
	if err := tt.Click("Unfollow"); err != nil {
		t.Fatalf("click profile unfollow (fail): %v", err)
	}
	pump()
	tt.Frame()
	if a.followStatus("sec-author", 0) != 2 || a.cur().user.Followers != 100 {
		t.Fatalf("failed unfollow did not revert: st=%d followers=%d", a.followStatus("sec-author", 0), a.cur().user.Followers)
	}

	// Successful unfollow on profile updates follower count and syncs back to video rail.
	if err := tt.Click("Unfollow"); err != nil {
		t.Fatalf("click profile unfollow: %v", err)
	}
	pump()
	tt.Frame()
	if a.followStatus("sec-author", 0) != 0 || a.cur().user.Followers != 99 || a.me.Following != 10 {
		t.Fatalf("unfollow state wrong: st=%d followers=%d following=%d", a.followStatus("sec-author", 0), a.cur().user.Followers, a.me.Following)
	}
	if !tt.HasText("Follow") {
		t.Fatalf("profile button did not revert to Follow: %q", tt.Texts())
	}

	a.back()
	tt.Frame()
	if _, ok := tt.Find("Follow author"); !ok {
		t.Fatalf("video rail did not reflect unfollow from profile: %q", tt.Texts())
	}

	failNext = true
	if err := tt.Click("Follow author"); err != nil {
		t.Fatalf("click rail follow (fail): %v", err)
	}
	pump()
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleStatus, "Followed"); ok {
		t.Fatal("rail confirmed a failed follow")
	}
	if _, ok := tt.Find("Follow author"); !ok {
		t.Fatal("failed follow did not restore the follow button")
	}
}

func TestRecommendedLiveShowsHostFollowStatus(t *testing.T) {
	c, _ := fakeDouyin(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/aweme/v1/web/tab/feed/" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `{"status_code":0,"aweme_list":[
			{"aweme_id":"video","video":{"play_addr":{"url_list":["https://example.test/aweme/v1/play/?id=video"]}}},
			{"cell_room":{"rawdata":"{\"id_str\":\"room1\",\"status\":2,\"owner\":{\"id_str\":\"42\",\"sec_uid\":\"sec-host\",\"follow_info\":{\"follow_status\":2}},\"stream_url\":{\"hls_pull_url\":\"https://example.test/room1.m3u8\"}}"}},
			{"cell_room":{"rawdata":"{\"id_str\":\"room2\",\"status\":2,\"owner\":{\"id_str\":\"43\",\"sec_uid\":\"sec-other\",\"follow_info\":{\"follow_status\":0}},\"stream_url\":{\"hls_pull_url\":\"https://example.test/room2.m3u8\"}}"}}
		]}`)
	})
	vs, err := c.Feed()
	if err != nil || len(vs) != 3 || vs[0].Live != nil || vs[1].Live == nil || vs[2].Live == nil {
		t.Fatalf("expected a video followed by two live rooms: %+v, %v", vs, err)
	}
	if vs[1].AuthorUID != "42" {
		t.Errorf("live author UID = %q, want 42", vs[1].AuthorUID)
	}
	p := stub("推荐", 1)
	a := withRoots(&app{pages: []*page{p}, signedIn: true, me: dy.User{ID: "sec-me"}})
	tt := ui.NewTester(func(c *ui.Context) { a.rail(c, p, p.list[0], 760, 1, true) }, 1100, 760)
	p.list[0].v = vs[1]
	tt.Frame()
	if _, ok := tt.Find("Unfollow author"); ok {
		t.Error("already-followed host has a badge under the avatar at rest")
	}
	if _, ok := tt.AccessByRole(ui.RoleStatus, "Followed"); ok {
		t.Error("already-followed host shows a new follow confirmation")
	}
	avatar, ok := tt.Find("Author profile")
	if !ok {
		t.Fatal("missing live host's avatar")
	}
	tt.Move(avatar.X+avatar.W/2, avatar.Y+avatar.H/2)
	if _, ok := tt.Find("Unfollow author"); !ok {
		t.Error("hovering over the followed host's avatar did not offer unfollow")
	}
	tt.Move(500, 300)
	if _, ok := tt.Find("Unfollow author"); ok {
		t.Error("unfollow stayed visible after leaving the avatar")
	}
	tt.Key(0, ui.KeyTab)
	if !tt.Focused("Author profile") {
		t.Fatal("Tab did not focus the host's avatar")
	}
	tt.Key(0, ui.KeyTab)
	if !tt.Focused("Unfollow author") {
		t.Error("Tab did not reach the unfollow control from the avatar")
	}
	var opened string
	a.openAuthorFn = func(_ *page, _, id string) { opened = id }
	if err := tt.Click("Author profile"); err != nil || opened != vs[1].AuthorID {
		t.Fatalf("clicking the avatar did not open the author's profile: id=%q, err=%v", opened, err)
	}
	tt.Move(500, 300)
	if _, ok := tt.Find("Unfollow author"); ok {
		t.Error("mouse focus kept the unfollow control visible after leaving the avatar")
	}

	p.list[0].v = vs[2]
	tt.Frame()
	if _, ok := tt.Find("Follow author"); !ok {
		t.Error("missing follow button for the unfollowed host")
	}
}

func TestDouyinUnfollowAfterOpeningFollowingVideo(t *testing.T) {
	t.Parallel()
	c, _ := fakeDouyin(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/aweme/v1/web/user/following/list/":
			fmt.Fprint(w, `{"status_code":0,"followings":[{"sec_uid":"sec-author","uid":"42","nickname":"博主甲","follow_status":2}]}`)
		case "/aweme/v1/web/follow/feed/":
			fmt.Fprint(w, `{"status_code":0,"data":[{"aweme":{"aweme_id":"v1","desc":"Follow的Videos","author":{"sec_uid":"sec-author","nickname":"博主甲"},"video":{"play_addr":{"url_list":["https://example.test/aweme/v1/play/?id=video"]}}}}]}`)
		case "/aweme/v1/web/user/profile/other/":
			fmt.Fprint(w, `{"status_code":0,"user":{"sec_uid":"sec-author","nickname":"博主甲","follower_count":100}}`)
		default:
			http.NotFound(w, r)
		}
	})
	us, err := c.Following("sec-me")()
	if err != nil || len(us) != 1 {
		t.Fatalf("following = %+v, %v", us, err)
	}
	if us[0].UID != "42" || us[0].FollowStatus != 2 {
		t.Errorf("following entry lost UID or relation: %+v", us[0])
	}
	vs, err := c.FollowFeed()()
	if err != nil || len(vs) != 1 {
		t.Fatalf("follow feed = %+v, %v", vs, err)
	}
	profile, err := c.Profile("sec-author")
	if err != nil {
		t.Fatal(err)
	}

	for _, entry := range []string{"VideosAuthor徽标", "Their posts", "Author profile"} {
		t.Run(entry, func(t *testing.T) {
			p := stub("Follow", 1)
			p.grid, p.list[0].v = true, vs[0]
			ready(t, p.list[0])
			a := withRoots(&app{pages: []*page{p}, follow: p, signedIn: true, follows: us,
				me: dy.User{ID: "sec-me", Following: 1}, posted: make(chan func(), 16)})
			a.setFollowed = func(uid, secUID string, on bool) (int, error) {
				if uid != "42" || secUID != "sec-author" || on {
					t.Errorf("sent follow(%q, %q, %v), want unfollow for author 42", uid, secUID, on)
					return 0, errors.New("wrong follow request")
				}
				return 0, nil
			}
			a.openAuthorFn = func(_ *page, name, id string) {
				u := profile
				a.open(&page{title: "@" + name, authorID: id, user: &u, grid: true, done: true})
			}
			tt := newTester(a)
			click := func(label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatalf("click %q: %v", label, err)
				}
				tt.Advance(time.Second)
				tt.Frame()
			}
			assertUnfollowGone := func() {
				t.Helper()
				if _, ok := tt.Find("Unfollow"); ok {
					t.Fatalf("still offers unfollow: %q", tt.Texts())
				}
			}
			click("Follow的Videos")
			label := "Unfollow author"
			if entry == "VideosAuthor徽标" {
				avatar, ok := tt.Find("Their posts")
				if !ok {
					t.Fatal("missing video author's avatar")
				}
				tt.Move(avatar.X+avatar.W/2, avatar.Y+avatar.H/2)
			} else {
				click("Their posts")
				label = "Unfollow"
				if entry == "Author profile" {
					click("View 博主甲's profile")
				}
			}
			click(label)
			drain(t, a, func() bool { return a.toast == "Unfollowed" })
			tt.Frame()
			if entry == "Author profile" {
				assertUnfollowGone()
				click("Back")
			}
			tt.Move(300, 610) // back over the video to show its controls
			tt.Advance(250 * time.Millisecond)
			tt.Frame()
			if _, ok := tt.Find("Follow author"); !ok {
				t.Fatalf("rail still shows the old relationship: %q", tt.Texts())
			}
			if a.sheet == nil {
				click("Their posts")
			}
			assertUnfollowGone()
			click("View 博主甲's profile")
			assertUnfollowGone()
			click("Back")
			click("Back")
			if _, ok := tt.Find("博主甲"); ok {
				t.Fatal("cancelled author is still in the following row")
			}
		})
	}
}

func TestFollowAndProfileLiveEntrances(t *testing.T) {
	t.Parallel()
	const owner = `{"id_str":"42","sec_uid":"sec-anchor","nickname":"Streamer甲","web_rid":"9001"}`
	const stream = "https://example.test/live.m3u8"
	var ended atomic.Bool
	c, asked := fakeDouyin(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/webcast/feed/follow_top/":
			if r.Method != http.MethodPost || r.FormValue("source_key") != "web_homepage_follow_top" {
				http.Error(w, "missing follow feed parameters", http.StatusBadRequest)
				return
			}
			status := 2
			if ended.Load() {
				status = 4
			}
			fmt.Fprintf(w, `{"data":[{"web_rid":"9001","data":{"id_str":"123","status":%d,"owner":`+owner+`}}]}`, status)
		case "/aweme/v1/web/user/profile/other/":
			fmt.Fprintf(w, `{"user":{"sec_uid":"sec-anchor","uid":"42","nickname":"Streamer甲","live_status":1,"room_id_str":"123","room_data":%q}}`, `{"status":2,"owner":`+owner+`}`)
		case "/aweme/v1/web/aweme/post/":
			fmt.Fprint(w, `{"aweme_list":[]}`)
		case "/webcast/room/web/enter/":
			if r.URL.Query().Get("web_rid") != "9001" {
				http.NotFound(w, r)
				return
			}
			fmt.Fprint(w, `{"data":{"data":[{"id_str":"123","status":2,"title":"真实房间标题","owner":`+owner+`,"stream_url":{"hls_pull_url":"`+stream+`"}}]}}`)
		default:
			http.NotFound(w, r)
		}
	})
	p := &page{title: "Follow", grid: true, done: true}
	a := withRoots(&app{
		c: c, pages: []*page{p}, follow: p, signedIn: true, skipLive: true,
		follows: []dy.User{{ID: "sec-offline", Name: "离线Author"}, {ID: "sec-anchor", Name: "Streamer甲"}},
		posted:  make(chan func(), 8),
		openLive: func(_ context.Context, address string, _ bool) (players, error) {
			if address != stream {
				return players{}, fmt.Errorf("unexpected live stream %s", address)
			}
			vp, err := ui.NewVideoPlayer(still{})
			return players{vp: vp}, err
		},
	})
	tt := newTester(a)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatalf("click %q: %v", label, err)
		}
		tt.Frame()
	}
	assertPlays := func() {
		t.Helper()
		if a.cur() == p || len(a.cur().list) != 1 {
			t.Fatal("click did not open a room")
		}
		s := a.cur().list[0]
		drain(t, a, func() bool { return !s.loading })
		if s.err != nil || s.vp == nil || s.v.Live.RoomID != "123" || s.v.Desc != "真实房间标题" {
			t.Fatalf("live room did not play: video=%+v error=%v", s.v, s.err)
		}
	}

	tt.Frame()
	drain(t, a, func() bool { return !a.followLiveSync.busy })
	tt.Frame()
	if !tt.HasText("Live") || !tt.HasText("离线Author") {
		t.Fatalf("following row = %v", tt.Texts())
	}
	click("Watch Streamer甲's live stream")
	assertPlays()
	click("Back")
	click("Streamer甲")
	drain(t, a, func() bool { return a.cur().user != nil })
	tt.Frame()
	if !tt.HasText("Live") {
		t.Fatalf("profile header = %v", tt.Texts())
	}
	click("Watch live")
	assertPlays()
	click("Back")
	if a.cur().user == nil || a.cur().user.ID != "sec-anchor" {
		t.Fatal("back did not return to the profile")
	}
	var roomRequests int
	for _, u := range asked() {
		if u.Path == "/webcast/room/web/enter/" {
			roomRequests++
		}
	}
	if roomRequests != 2 {
		t.Fatalf("room refreshes = %d, want one per entrance", roomRequests)
	}

	ended.Store(true)
	a.followLiveSync.at = time.Now().Add(-accountCooldown)
	click("Back")
	drain(t, a, func() bool { return !a.followLiveSync.busy })
	tt.Frame()
	if tt.HasText("Live") || !tt.HasText("Streamer甲") {
		t.Fatalf("following row after the room ended = %v", tt.Texts())
	}
}

func TestSelfProfileHasNoFollowButton(t *testing.T) {
	t.Parallel()
	a := withRoots(&app{
		pages:    []*page{stub("推荐", 1)},
		signedIn: true,
		me:       dy.User{ID: "sec-me", Name: "我自己"},
	})
	a.mine = map[string]*page{"Their posts": {title: "Me", grid: true, done: true}}
	a.mineTab = "Their posts"
	a.pages = []*page{a.mine["Their posts"]}
	tt := newTester(a)
	tt.Frame()
	if _, ok := tt.Find("Unfollow"); ok {
		t.Fatal("self profile must not show unfollow button")
	}
	// Only the stats label Follow should exist, no profile-follow button on self.
	if a.followStatus("sec-me", 0) != 0 {
		t.Fatal("unexpected follow state for self")
	}
}
