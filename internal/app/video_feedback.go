package app

import (
	"errors"
	"log"
	"time"

	"douyin/internal/dy"
	"github.com/egoist/mygo/ui"
)

type videoFeedbackAction uint8

const (
	feedbackRecommend videoFeedbackAction = iota
	feedbackNotInterested
)

type videoFeedbackState struct {
	pending     bool
	recommended *bool
}

const videoFeedbackNoticeTime = 2 * time.Second

type videoFeedbackNotice struct {
	page  *page
	text  string
	until time.Time // zero while waiting for Douyin
}

func (a *app) videoRecommended(s *slot) bool {
	if !a.signedIn {
		return false
	}
	if state := a.videoFeedback[s.v.ID]; state != nil && state.recommended != nil {
		return *state.recommended
	}
	return s.v.Recommended
}

func (a *app) canMarkNotInterested(s *slot) bool {
	return a.mode == modeDouyin && s != nil && s.v.ID != "" && s.v.Live == nil &&
		a.markNotInterested != nil && a.cur() == a.feed
}

func (a *app) canRecommend(s *slot) bool {
	return a.mode == modeDouyin && s != nil && s.v.ID != "" && s.v.Live == nil && a.setRecommended != nil
}

func (a *app) sendVideoFeedback(s *slot, action videoFeedbackAction) {
	if a.mode != modeDouyin || s == nil || a.shownVideo() != s || s.v.ID == "" || s.v.Live != nil {
		return
	}
	p := a.cur()
	id, nav := s.v.ID, a.lastNav
	want := !a.videoRecommended(s)
	label := onOff(want, "Recommend to friends", "Undo recommendation")
	var send func() error
	if action == feedbackNotInterested {
		if !a.canMarkNotInterested(s) {
			return
		}
		mark := a.markNotInterested
		send = func() error { return mark(id) }
		label = "Not interested"
	} else {
		if !a.canRecommend(s) {
			return
		}
		set := a.setRecommended
		send = func() error { return set(id, want) }
	}
	if !a.signedIn {
		a.openActiveLogin()
		return
	}
	state := a.videoFeedback[id]
	if state == nil {
		if a.videoFeedback == nil {
			a.videoFeedback = make(map[string]*videoFeedbackState)
		}
		state = &videoFeedbackState{}
		a.videoFeedback[id] = state
	}
	if state.pending {
		return
	}
	state.pending = true
	a.moreOpen = false
	pending := "Recommending…"
	switch {
	case action == feedbackNotInterested:
		pending = "Marking as not interested…"
	case !want:
		pending = "Undoing recommendation…"
	}
	notice := &videoFeedbackNotice{page: p, text: pending}
	a.feedbackNotice = notice
	go func() {
		err := send()
		a.post(func() {
			if a.videoFeedback[id] != state {
				return
			}
			state.pending = false
			if err == nil && action == feedbackRecommend {
				state.recommended = &want
			}
			if state.recommended == nil {
				delete(a.videoFeedback, id)
			}
			result := "Marked as not interested"
			switch {
			case err != nil:
				result = label + " failed: " + err.Error()
				log.Print(result)
			case action == feedbackRecommend:
				result = onOff(want, "Recommended to friends", "Recommendation undone")
			}
			notice.text, notice.until = result, a.clockNow().Add(videoFeedbackNoticeTime)
			if a.mode != modeDouyin {
				return
			}
			if errors.Is(err, dy.ErrNeedLogin) {
				a.recheckLogin(label)
			}
			if err == nil && action == feedbackNotInterested && a.shownVideo() == s && a.cur() == p && a.lastNav == nav {
				a.moveVideo(p, p.idx+1, 1, time.Now())
			}
		})
	}()
}

func (a *app) drawVideoFeedback(c *ui.Context, p *page) {
	notice := a.feedbackNotice
	if notice == nil || a.mode != modeDouyin || notice.page != p {
		return
	}
	if !notice.until.IsZero() {
		left := notice.until.Sub(a.clockNow())
		if left <= 0 {
			a.feedbackNotice = nil
			return
		}
		c.After(left)
	}
	ui.Box(c.Key("video-feedback")).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().ZIndex(22).PassThrough().Children(func() {
		ui.Box(c).Center().MaxWidth(380).Padding(8, 15).Radius(10).PassThrough().
			Background(pal.popover).Border(1, pal.popoverBd).Shadow(0, 5, 18, -4, pal.cardShadow).Children(func() {
			ui.Text(c, notice.text).FontSize(13).FontWeight(600).TextColor(pal.text).MaxLines(3).TextAlign(ui.Center).Role(ui.RoleStatus).PassThrough()
		})
	})
}
