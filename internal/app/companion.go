package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/companion"
	"douyin/internal/dy"
	"douyin/internal/hub"
	"douyin/internal/yt"
)

// 客厅伴侣服务: the desktop serves paired MyDouyin TVs on the LAN (package
// companion): its config and sign-ins, the watch history, its YouTube
// signer, its Douyin and TikTok pages, and its TVBox engine. Off by default.
type companionSvc struct {
	on      bool // the setting
	srv     *companion.Server
	err     string
	code    string
	codeExp time.Time
}

// setCompanion turns the service on or off, now and in the settings.
func (a *app) setCompanion(on bool) {
	a.comp.on = on
	if !on {
		a.stopCompanion()
		return
	}
	if a.comp.srv != nil {
		return
	}
	dir := ""
	if a.settingsFile != "" {
		dir = filepath.Dir(a.settingsFile)
	}
	name, _ := os.Hostname()
	srv := companion.NewServer(companion.ServerConfig{StateDir: dir, Name: name}, a.companionHandlers())
	if err := srv.Start(); err != nil {
		a.comp.err = "Living room companion service failed to start: " + err.Error()
		return
	}
	a.comp.srv, a.comp.err = srv, ""
}

func (a *app) stopCompanion() {
	if a.comp.srv != nil {
		a.comp.srv.Close()
		a.comp.srv = nil
	}
	a.comp.code = ""
}

func (a *app) companionHandlers() companion.Handlers {
	return companion.Handlers{
		Export:    companionExport,
		History:   a.hub,
		YTPrepare: a.companionYT,
		WebEval:   a.companionWebEval,
		EngineURL: a.companionEngine,
	}
}

// companionFiles are what an export takes, by part: paths under
// os.UserConfigDir(). Douyin's guard keys stay: they bind its writes to
// this machine, and the TV's go through this machine's page.
var companionFiles = map[string][]string{
	companion.PartConfig: {
		"Douyin/settings.json",
		"Douyin/tvbox/tvbox-state.json",
		"Douyin/tvbox/tvbox-favorites.json",
		"Douyin/tvbox/tvbox-history.json",
	},
	companion.PartSessions: {
		"Douyin/bilibili-session.json",
		"Douyin/bilibili-device.json",
		"Douyin/youtube-session.json",
		"Douyin/renren-session.json",
		"Douyin/hongguo-session.json",
		"Douyin/hongguo-device.json",
		"Douyin/cookies.json",
		"TikTok/cookies.json",
	},
}

func companionExport(_ context.Context, parts []string) (companion.Export, error) {
	root, err := os.UserConfigDir()
	if err != nil {
		return companion.Export{}, err
	}
	var out companion.Export
	for _, part := range parts {
		for _, rel := range companionFiles[part] {
			b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
			if err != nil {
				continue // not signed in there, or never set up
			}
			out.Files = append(out.Files, companion.File{Path: rel, Data: b})
		}
	}
	return out, nil
}

// companionYT signs a TV's YouTube stream with this machine's signer.
func (a *app) companionYT(ctx context.Context, req companion.YTPrepareRequest) (companion.YTPrepareResult, error) {
	var svc yt.Service
	a.call(func() {
		if y := a.ensureYT(); y != nil {
			svc = y.svc
		}
	})
	if svc == nil {
		return companion.YTPrepareResult{}, errors.New("YouTube on this computer is not ready")
	}
	switch {
	case req.ServerABRURL != "":
		u, tok, err := a.ytWeb.PrepareSABR(ctx, svc, &yt.WatchSession{VideoID: req.VideoID, ServerABRURL: req.ServerABRURL, PlayerJSURL: req.PlayerJSURL})
		return companion.YTPrepareResult{SolvedURL: u, PoToken: tok}, err
	case req.OrigN != "":
		n, err := a.ytWeb.SolveN(ctx, svc, req.PlayerJSURL, req.OrigN)
		return companion.YTPrepareResult{SolvedN: n}, err
	case req.VideoID != "":
		tok, err := a.ytWeb.MintPoToken(ctx, svc, req.VideoID)
		return companion.YTPrepareResult{PoToken: tok}, err
	}
	return companion.YTPrepareResult{}, errors.New("Missing video to sign")
}

// companionWebEval runs a TV's script on this machine's Douyin or TikTok
// page, signed in as here.
func (a *app) companionWebEval(ctx context.Context, req companion.WebEvalRequest) (companion.WebEvalResult, error) {
	var w dy.Web = &a.web
	if req.Platform == "tiktok" {
		w = &a.ttWeb
	}
	var out companion.WebEvalResult
	switch req.Op {
	case companion.OpEval:
		v, err := w.Eval(ctx, req.JS)
		if err != nil {
			return out, err
		}
		if len(v) == 0 || !json.Valid(v) {
			v = []byte("null")
		}
		out.Value = v
	case companion.OpLoad:
		if err := w.Load(ctx, req.URL, false); err != nil {
			return out, err
		}
		out.Value = []byte("true")
	case companion.OpCookies:
		cs, err := w.Cookies()
		if err != nil {
			return out, err
		}
		for _, k := range cs {
			out.Cookies = append(out.Cookies, companion.WebCookie{Name: k.Name, Value: k.Value, Domain: k.Domain, Path: k.Path})
		}
		out.Value = []byte("null")
	default:
		return out, fmt.Errorf("Unknown action %q", req.Op)
	}
	return out, nil
}

// companionEngine starts this machine's TVBox T3 engine for a TV.
func (a *app) companionEngine(ctx context.Context) (string, error) {
	var t *tvApp
	a.call(func() { t = a.ensureTV() })
	cs := t.companion()
	if cs == nil {
		return "", errors.New("The Android source engine is not on this computer")
	}
	st, err := cs.StartCompanion(ctx)
	if err != nil {
		return "", err
	}
	if st.BaseURL == "" {
		return "", errors.New("The Android source engine on this computer is not running")
	}
	return st.BaseURL, nil
}

// tvSendToLivingRoom sends what MyTV plays to the TV, at the point it is at, as
// the player records it on the hub's timeline.
func (a *app) tvSendToLivingRoom(tp *tvPlayer, send func(companion.Handoff) int) {
	if send == nil {
		a.toast = "First turn on \"Living room companion service\" in Settings"
		return
	}
	pos := tp.currentPos()
	it := hub.Item{
		Source:    hub.TVBox,
		ID:        tvHubEncodeID(tp.site.Key, tp.vod.ID),
		Episode:   tp.epIdx + 1,
		Title:     tp.title(),
		Author:    tp.site.Name,
		Cover:     tp.vod.CoverURL,
		Duration:  tp.duration(),
		Progress:  pos,
		WatchedAt: time.Now(),
	}
	h := companion.Handoff{Item: it, PositionSec: int(pos.Seconds()), Episode: max(0, tp.epIdx)}
	if send(h) == 0 {
		a.toast = "No living room TV online"
		return
	}
	a.toast = "Sent to the living room TV, from " + fmtClock(pos) + " continue"
}

func fmtClock(d time.Duration) string {
	s := int(d.Seconds())
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// companionRows are the settings' rows of 客厅伴侣服务.
func (a *app) companionRows(c *ui.Context, row func(label, note string, control func())) {
	row("Living room companion service", "Lets the MyDouyin TV edition on the same local network sync this computer's subscriptions, logins and watch records, and compute YouTube, Douyin and TikTok signatures for it", func() {
		on := a.comp.on
		if ui.Switch(c.Key("companion"), &on).Label("Living room companion service toggle").Changed() {
			a.setCompanion(on)
		}
	})
	if a.comp.err != "" {
		row(a.comp.err, "", nil)
	}
	srv := a.comp.srv
	if srv == nil {
		return
	}
	note := "Enter it in the TV sidebar under \"Desktop companion\"; valid for 5 minutes"
	code := a.comp.code
	if code == "" || time.Now().After(a.comp.codeExp) {
		code, note = "——", "Click \"Generate\" to get a pairing code"
	}
	row("Pairing code "+code, note, func() {
		if ui.Button(c.Key("companion-code"), "Generate").Clicked() {
			a.comp.code, a.comp.codeExp = srv.NewCode()
		}
	})
	devs := srv.Devices()
	label := fmt.Sprintf("%d TV(s) paired, %d online", len(devs), srv.Online())
	row(label, fmt.Sprintf("Port %d", srv.Port()), nil)
	for _, d := range devs {
		row(d.Name, "Paired on "+d.PairedAt.Format("2006-01-02 15:04"), func() {
			if ui.Button(c.Key("companion-forget:"+d.ID), "Unpair").Clicked() {
				if err := srv.Forget(d.ID); err != nil {
					a.toast = "Unpairing failed: " + err.Error()
				} else {
					a.toast = "Unpaired \"" + d.Name + "\" pairing"
				}
			}
		})
	}
}
