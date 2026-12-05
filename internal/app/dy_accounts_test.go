package app

import (
	"testing"

	"douyin/internal/dy"
)

// A switch leaves nothing of the account before: its profile, its lists,
// and what its Follow and 推荐 loaded, which load anew for the next (#167).
func TestAccountSwitchDropsTheAccountBefore(t *testing.T) {
	none := func() ([]dy.Video, error) { return nil, nil }
	a := withRoots(&app{pages: []*page{stub("推荐", 2)}})
	a.feed.next, a.picks.next = none, none
	a.follow = stub("Follow", 3)
	a.follow.restart = func() dy.Pager[dy.Video] { return none }
	a.tabPages = map[int]*page{0: a.picks}
	mine := stub("Posts", 1)
	a.mine = map[string]*page{"Posts": mine}
	a.pages = []*page{mine, stub("@某人", 1)}
	a.mineFrom = []*page{a.feed}
	a.me, a.follows, a.unread, a.signedIn = dy.User{ID: "secA", Name: "大号"}, []dy.User{{ID: "x"}}, 3, true
	a.followState = map[string]int{"x": 1}
	a.notes = &notes{}

	a.resetAccount()

	if a.me.ID != "" || a.follows != nil || a.mine != nil || a.mineFrom != nil || a.followState != nil || a.unread != 0 || a.signedIn || a.notes != nil {
		t.Fatalf("account state kept: me %+v follows %v mine %v mineFrom %v followState %v unread %d signedIn %v", a.me, a.follows, a.mine, a.mineFrom, a.followState, a.unread, a.signedIn)
	}
	if len(a.pages) != 1 || a.pages[0] != a.picks {
		t.Fatalf("pages after the switch: %d, first %q; want Featured alone in place of Me", len(a.pages), a.pages[0].title)
	}
	if len(a.follow.list) != 0 || len(a.feed.list) != 0 {
		t.Fatalf("Follow kept %d videos, 推荐 %d, of the account before", len(a.follow.list), len(a.feed.list))
	}
	if a.acctGen != 1 {
		t.Fatalf("acctGen %d: answers asked for the account before would land", a.acctGen)
	}
}
