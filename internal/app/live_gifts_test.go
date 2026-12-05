package app

import (
	"testing"
	"time"

	"douyin/internal/dy"
	"github.com/egoist/mygo/ui"
)

func TestLiveGiftRequiresNativeConfirmation(t *testing.T) {
	t.Parallel()
	p := stub("Live", 1)
	p.list[0].v.Author = "Streamer甲"
	room := &dy.Live{WebRID: "123"}
	p.list[0].v.Live = room
	gift := dy.LiveGift{ID: 463, Name: "小心心", Price: 1}
	chat := &liveRoomView{room: room, signedIn: true, started: time.Now()}
	a := withRoots(&app{pages: []*page{p}, liveChat: chat, signedIn: true, posted: make(chan func(), 1)})
	sent := make(chan dy.LiveGift, 2)
	chat.gifts.load = func() ([]dy.LiveGift, error) { return []dy.LiveGift{gift}, nil }
	chat.gifts.send = func(g dy.LiveGift) error { sent <- g; return dy.ErrLiveGiftUnconfirmed }
	tt := newTester(a)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	update := func() {
		t.Helper()
		select {
		case f := <-a.posted:
			f()
			tt.Frame()
		case <-time.After(time.Second):
			t.Fatal("gift operation did not complete")
		}
	}
	click("Send gift")
	update()
	click("小心心 · 1 diamonds")
	if len(tt.OpenedURLs()) != 0 || len(sent) != 0 || !tt.HasText("Gift to Streamer甲") || !tt.HasText("小心心 ×1 · deducts 1 diamonds") {
		t.Fatalf("gift selection must only display confirmation: %v", tt.Texts())
	}
	click("Cancel")
	click("小心心 · 1 diamonds")
	click("Confirm send")
	a.confirmLiveGift(chat)
	update()
	if len(sent) != 1 || <-sent != gift || !tt.HasText("No gift confirmation received. Check the gift record or diamond balance") || tt.HasText("Confirm send") {
		t.Fatalf("uncertain purchase must stay blocked: %v", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	click("Send gift")
	if !tt.HasText("No gift confirmation received. Check the gift record or diamond balance") || tt.HasText("Confirm send") {
		t.Fatal("reopening the dialog removed the unconfirmed purchase warning")
	}
}
