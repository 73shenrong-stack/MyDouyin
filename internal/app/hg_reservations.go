package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/jpeg"
	"log"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"douyin/internal/hg"
)

// hgReservationsFile is where the reservations are kept, in 红果's folder.
const hgReservationsFile = "hongguo-reservations.json"

// hgReleaseNotice starts the ID of a notification that a reserved series is
// out; the series ID follows it.
const hgReleaseNotice = "hg-release:"

// The reservations are checked hgReleaseFirstCheck after launch, then every
// hgReleaseCheckEvery while the app runs.
const (
	hgReleaseFirstCheck = 10 * time.Second
	hgReleaseCheckEvery = time.Hour
)

// hgLocalReserved tells whether seriesID is reserved on this device.
func (a *app) hgLocalReserved(seriesID string) bool {
	if a.hg == nil || a.hg.res == nil || seriesID == "" {
		return false
	}
	_, ok := a.hg.res.Get(seriesID)
	return ok
}

// hgCloudReserved tells whether seriesID is in the signed-in account's upcoming reservations.
func (a *app) hgCloudReserved(seriesID string) bool {
	if a.hg == nil || !a.hg.auth.signedIn || seriesID == "" {
		return false
	}
	return hgCloudReservedIn(&a.hg.auth, seriesID)
}

// hgReserved tells whether seriesID is reserved on this device or in the signed-in account.
func (a *app) hgReserved(seriesID string) bool {
	return a.hgLocalReserved(seriesID) || a.hgCloudReserved(seriesID)
}

// hgToggleReservation reserves s, a series to come, season of the series
// it is one of, or drops its local reservation. When signed in, adding a
// reservation also submits it to the Hongguo account.
func (a *app) hgToggleReservation(s hg.Series, season string) {
	h := a.ensureHG()
	if h.res == nil || s.ID == "" {
		return
	}
	h.resRev++
	cloudRes := a.hgCloudReserved(s.ID)
	if _, ok := h.res.Get(s.ID); ok {
		if err := h.res.Unreserve(s.ID); err != nil {
			a.toast = "Failed to cancel reservation: " + err.Error()
			return
		}
		if cloudRes {
			a.toast = "Local release reminder cancelled (manage Hongguo account reservations in the phone app)"
		} else {
			a.toast = "Reservation cancelled"
		}
		return
	}
	expected := s.DisplayStatus()
	if expected == "暂未上线" || expected == "待上线" {
		expected = ""
	}
	err := h.res.Reserve(hg.ReservationEntry{
		SeriesID:          s.ID,
		Title:             s.Title,
		SeasonLabel:       season,
		CoverURL:          s.CoverURL,
		ExpectedPublishAt: s.PublishAt,
		ExpectedText:      expected,
	}, time.Now())
	if err != nil {
		a.toast = "Reservation failed: " + err.Error()
		return
	}
	if h.auth.api != nil && h.auth.signedIn && !cloudRes && !strings.HasPrefix(s.ID, "reservation:") {
		a.toast = "Local release reminder enabled; syncing Hongguo account…"
		a.hgReserve(s)
		return
	}
	if cloudRes {
		a.toast = "Local release reminder enabled"
		return
	}
	a.toast = "Reserved. You'll be reminded when it's released"
}

// hgApplyCloudOnlineReservations reconciles locally tracked reservations
// against cloud reservations that have transitioned to online, firing the
// same idempotent toast and desktop notification as batch polling.
func (a *app) hgApplyCloudOnlineReservations(h *hgApp, online []hg.CloudReservation) {
	if h == nil || h.res == nil || len(online) == 0 {
		return
	}
	now := time.Now()
	var out []hg.ReservationEntry
	for _, r := range online {
		if !r.Playable || r.Series.ID == "" {
			continue
		}
		epCount := r.Series.EpisodeCount
		if epCount <= 0 {
			epCount = 1
		}
		e, newly, err := h.res.MarkOnline(r.Series.ID, epCount, now)
		h.resRev++
		if err != nil {
			log.Printf("hongguo: reservations: %v", err)
		}
		if newly {
			out = append(out, e)
		}
	}
	switch {
	case len(out) == 1:
		a.toast = "A reserved drama is now out: \"" + out[0].Title + "\""
	case len(out) > 1:
		a.toast = fmt.Sprintf("%d reserved dramas are now released", len(out))
	}
	for _, e := range out {
		a.hgNotifyRelease(h.svc, e)
	}
}

// hgSeasonLabel is a season's pill: its name and, for one to come, its
// status, or that it is reserved.
func (a *app) hgSeasonLabel(sn hg.Season, idx int) string {
	if sn.IsUpcoming() && a.hgReserved(sn.SeriesID) {
		return hgSeasonBaseLabel(sn, idx) + " · Reserved"
	}
	return hgSeasonPillLabel(sn, idx)
}

// hgCurrentSeason is the label of seriesID among seasons, when there are
// several.
func hgCurrentSeason(seasons []hg.Season, seriesID string) string {
	if len(seasons) < 2 {
		return ""
	}
	for i, sn := range seasons {
		if sn.SeriesID == seriesID {
			return hgSeasonBaseLabel(sn, i)
		}
	}
	return ""
}

// hgSeenRelease records that the user opened seriesID, which clears it from
// the unread count once it is out.
func (a *app) hgSeenRelease(seriesID string) {
	if a.hg == nil || a.hg.res == nil {
		return
	}
	a.hg.resRev++
	if err := a.hg.res.MarkSeenOnline(seriesID); err != nil {
		log.Printf("hongguo: reservations: %v", err)
	}
}

// hgCheckReleases asks whether the series still to come are out: on a
// timer, or at 检查上线 (manual), which also says when there is nothing new.
func (a *app) hgCheckReleases(manual bool) {
	h := a.hg
	if h == nil || h.res == nil || h.svc == nil || h.resChecking {
		return
	}
	ids := h.res.Upcoming()
	if len(ids) == 0 {
		if manual {
			a.toast = "No upcoming reservations"
		}
		return
	}
	h.resChecking = true
	svc := h.svc
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		got, err := svc.GetSeriesBatch(ctx, ids)
		cancel()
		a.post(func() { a.hgApplyReleaseCheck(h, got, err, manual) })
	}()
}

// hgApplyReleaseCheck marks the series a check found out with episodes, and
// tells the user of each the first time: a toast, and a notification.
func (a *app) hgApplyReleaseCheck(h *hgApp, got []hg.Series, err error, manual bool) {
	h.resChecking = false
	if err != nil {
		h.resErr = hg.ClassifyError(err).Message
		if manual {
			a.toast = "Release check failed: " + h.resErr
		}
		return
	}
	h.resErr, h.resCheckedAt = "", time.Now()
	var out []hg.ReservationEntry
	for _, s := range got {
		e, newly, err := h.res.MarkOnline(s.ID, s.EpisodeCount, h.resCheckedAt)
		h.resRev++
		if err != nil {
			log.Printf("hongguo: reservations: %v", err)
		}
		if newly {
			out = append(out, e)
		}
	}
	switch {
	case len(out) == 1:
		a.toast = "A reserved drama is now out: \"" + out[0].Title + "\""
	case len(out) > 1:
		a.toast = fmt.Sprintf("%d reserved dramas are now released", len(out))
	case manual:
		a.toast = "The reserved drama is not released yet"
	}
	for _, e := range out {
		a.hgNotifyRelease(h.svc, e)
	}
}

// hgReleaseText says that e is out, and with how many episodes.
func hgReleaseText(e hg.ReservationEntry) string {
	return fmt.Sprintf("\"%s\" %s is now released, %d episodes", e.Title, e.SeasonLabel, e.EpisodeCount)
}

// hgNotifyRelease shows the system's notification that e is out, its cover
// with it; clicking it opens e (hgOpenReleaseNotice).
func (a *app) hgNotifyRelease(svc hg.Service, e hg.ReservationEntry) {
	if a.win == nil || !mygo.NotificationsSupported() {
		return
	}
	go func() {
		var cover []byte
		if svc != nil && e.CoverURL != "" {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			raw, _ := svc.Image(ctx, e.CoverURL)
			cancel()
			cover = hgNotificationImage(raw)
		}
		n := mygo.NewNotification(mygo.NotificationOptions{
			ID:    hgReleaseNotice + e.SeriesID,
			Title: "Hongguo Short Dramas: a reserved drama is out",
			Body:  hgReleaseText(e),
			Image: cover,
		})
		if err := n.Show(); err != nil && !errors.Is(err, mygo.ErrNotificationsDenied) {
			log.Printf("hongguo: release notification: %v", err)
		}
	}()
}

// hgNotificationImage normalizes cover bytes into PNG/JPEG for OS desktop
// notifications (converting Hongguo's HEIC covers when needed).
func hgNotificationImage(raw []byte) []byte {
	if len(raw) < 4 {
		return nil
	}
	if bytes.HasPrefix(raw, []byte{0x89, 'P', 'N', 'G'}) || bytes.HasPrefix(raw, []byte{0xFF, 0xD8, 0xFF}) {
		return raw
	}
	rgba, err := decodeNativeImage(raw, 256)
	if err != nil || rgba == nil {
		return nil
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, rgba, &jpeg.Options{Quality: 85}); err != nil {
		return nil
	}
	return buf.Bytes()
}

// hgOpenReleaseNotice opens in 红果 the series a release notification id is
// about, and tells whether id was one.
func (a *app) hgOpenReleaseNotice(id string) bool {
	seriesID, ok := strings.CutPrefix(id, hgReleaseNotice)
	if !ok || seriesID == "" {
		return false
	}
	a.switchMode(modeHongguo)
	h := a.ensureHG()
	seed := hg.Series{ID: seriesID}
	if e, ok := h.res.Get(seriesID); ok {
		seed.Title, seed.CoverURL, seed.EpisodeCount = e.Title, e.CoverURL, e.EpisodeCount
	}
	a.hgOpenDetail(seed)
	return true
}

// hgWatchReleases checks the reservations on a timer until stop.
func (a *app) hgWatchReleases() (stop func()) {
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		t := time.NewTimer(hgReleaseFirstCheck)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				a.post(a.hgReleaseTick)
				t.Reset(hgReleaseCheckEvery)
			}
		}
	}()
	return cancel
}

// hgReleaseTick is a timed check. Outside 红果 it starts 红果's service for
// it, but only once there are reservations still to come.
func (a *app) hgReleaseTick() {
	if a.hg == nil {
		dir := a.hgDir()
		if dir == "" {
			return
		}
		res, err := hg.NewReservationStore(filepath.Join(dir, hgReservationsFile))
		if err != nil || len(res.Upcoming()) == 0 {
			return
		}
		a.ensureHG()
	}
	a.hgCheckReleases(false)
}

// hgReservationsView is 追剧's 我的预约, this device's and the signed-in
// account's: what is out first, to watch, then what is to come, with 检查上线
// to ask now.
func (a *app) hgReservationsView(c *ui.Context, h *hgApp, items []hgReservation) {
	au := &h.auth
	cloud := au.api != nil && au.signedIn
	upcoming := 0
	for _, it := range items {
		if !it.Online {
			upcoming++
		}
	}
	checking := h.resChecking || (cloud && au.resvLoading)
	ui.Row(c.Key("hg-res-head")).Padding(4, 24+barGutter, 4, 24).Gap(12).AlignItems(ui.Center).Children(func() {
		summary := fmt.Sprintf("%d upcoming · %d released", upcoming, len(items)-upcoming)
		switch {
		case checking:
			summary += " · Checking…"
		case h.resErr != "":
			summary += " · Check failed: " + h.resErr
		case cloud && au.resvErr != "":
			summary += " · Account reservation sync failed: " + au.resvErr
		case !h.resCheckedAt.IsZero():
			summary += " · Checked " + ago(h.resCheckedAt, time.Now())
		}
		ui.Text(c, summary).FontSize(12.5).TextColor(pal.muted).SingleLine().Grow(1).Shrink(1).MinWidth(0)
		check := ui.Button(c.Key("hg-res-check"), onOff(checking, "Checking…", "Check releases"))
		if checking || upcoming == 0 {
			check.Disabled(true)
		} else if check.Clicked() {
			if h.res != nil && len(h.res.Upcoming()) > 0 {
				a.hgCheckReleases(true)
			}
			a.hgRefreshCloud()
		}
	})
	if len(items) == 0 {
		ui.Column(c.Key("hg-res-empty")).Grow(1).Center().Padding(24).Gap(8).Children(func() {
			ui.Icon(c, iconBell).Size(36, 36).TextColor(pal.faint)
			ui.Text(c, "No reservations yet. Click \"Remind me on release\" on an upcoming drama's detail page to add one").FontSize(13.5).TextColor(pal.muted)
		})
		return
	}
	h.resList.Key = func(row int) any {
		if row < len(items) {
			return items[row].Series.ID
		}
		return row
	}
	ui.List(c.Key("hg-res-list"), &h.resList, len(items), func(row int) {
		it := items[row]
		s := it.Series
		title := a.trText(s.Title)
		if it.SeasonLabel != "" {
			title = hgFirstNonEmpty(title, "Untitled drama") + " · " + it.SeasonLabel
		}
		meta := func() {
			if it.Online {
				hgTag(c, onOff(s.EpisodeCount > 0, fmt.Sprintf("Released · %d eps", s.EpisodeCount), "Released"), pal.accent)
			} else {
				hgTag(c, "Upcoming", ui.Hex("#e08b36"))
			}
			if it.Unread {
				ui.Box(c).Size(8, 8).Radius(4).Background(pal.accent).Label("New release")
			}
			if !it.Online && it.When != "" {
				ui.Text(c, it.When).FontSize(12).TextColor(pal.muted).SingleLine()
			}
		}
		actions := func() {
			switch {
			case !it.Playable:
				ui.Text(c, "Upcoming").FontSize(12.5).TextColor(pal.faint)
				return
			case it.Online:
				if ui.Button(c.Key("res-watch:"+s.ID), "Watch now").Clicked() {
					a.hgSeenRelease(s.ID)
					a.hgOpenPlayer(s, nil, 0)
				}
			case !it.InLocal:
				if ui.Button(c.Key("res-local:"+s.ID), "Enable local reminder").Clicked() {
					s.PublishAt, s.StatusText, s.ReleaseStatus = it.publish, it.When, hg.ReleaseUpcoming
					a.hgToggleReservation(s, it.SeasonLabel)
				}
			}
			if it.InLocal && ui.Button(c.Key("res-drop:"+s.ID), onOff(it.Online, "Remove", onOff(it.InCloud, "Cancel reminder", "Cancel reservation"))).Clicked() {
				a.hgToggleReservation(s, "")
			}
		}
		a.hgListCard(c, h, "res", s, title, it.Playable, meta, time.Time{}, actions)
	}).Grow(1).Padding(4, 0, 12, 0)
}

// hgExpectedRelease is when e is to come out, as announced.
func hgExpectedRelease(e hg.ReservationEntry) string {
	switch {
	case e.ExpectedText != "":
		return hg.EnglishStatus(e.ExpectedText)
	case !e.ExpectedPublishAt.IsZero():
		return e.ExpectedPublishAt.Local().Format("Released Jan 2")
	}
	return "Release date TBD"
}
