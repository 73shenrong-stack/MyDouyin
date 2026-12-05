package app

import (
	"testing"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"douyin/internal/aisub"
	"douyin/internal/dy"
	"douyin/internal/yt"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// settings are what the app keeps between launches: the choices of the
// settings dialog, and of the bar under the video that are the same ones
// (连播, the bullet comments, the definition, the volume). They live beside
// the login's cookies.
type settings struct {
	AutoNext       bool          `json:"autoNext"`
	TranslateContent *bool       `json:"translateContent,omitempty"` // nil or true shows titles, synopses and comments in English too
	SkipLive       bool          `json:"skipLive,omitempty"`
	SkipAds        bool          `json:"skipAds,omitempty"`      // 推荐 skips what Douyin marks an ad, 带货 among them (#183)
	LoudnessNorm   bool          `json:"loudnessNorm,omitempty"` // 音量均衡
	Danmaku        bool          `json:"danmaku"`
	DanmakuSpeed   float64       `json:"danmakuSpeed,omitempty"`
	DanmakuSize    float32       `json:"danmakuSize,omitempty"`
	DanmakuWeight  int           `json:"danmakuWeight,omitempty"`
	DanmakuStroke  string        `json:"danmakuStroke,omitempty"`
	DanmakuOpacity float32       `json:"danmakuOpacity,omitempty"`
	DanmakuArea    float32       `json:"danmakuArea,omitempty"`
	DanmakuMerge   *bool         `json:"danmakuMerge,omitempty"` // nil or true folds repeats into one, as 来了×12
	DanmakuBlock   []string      `json:"danmakuBlock,omitempty"` // words whose bullet comments are not shown
	Quality        string        `json:"quality"`                // "" or 智能 for Douyin's pick
	LiveQuality    string        `json:"liveQuality,omitempty"`  // "" or 智能 for live default
	Volume         float64       `json:"volume"`
	PlaybackSpeed  float64       `json:"playbackSpeed"`
	SpeedStep      float64       `json:"speedStep,omitempty"` // 调速步进 of the speed keys
	Muted          bool          `json:"muted"`
	AutoUpdate     bool          `json:"autoUpdate"`
	Theme          string        `json:"theme,omitempty"` // "", "light", or "dark"
	Mode           string        `json:"mode,omitempty"`
	ModeOrder      []string      `json:"modeOrder,omitempty"`   // the modes' order in the lists, by appMode.String; nil for appMode's (#197)
	HiddenModes    []string      `json:"hiddenModes,omitempty"` // the modes the lists leave out
	EdgeDockOff    bool          `json:"edgeDockOff,omitempty"` // the window's left edge brings no mode dock out
	HGDirect       *bool         `json:"hgDirect,omitempty"`
	HGSignerURL    string        `json:"hgSignerURL,omitempty"`
	HGSignerToken  string        `json:"hgSignerToken,omitempty"`
	HGFeedScope    string        `json:"hgFeedScope,omitempty"`    // what 红果刷剧 plays: "" for all, 真人剧 or 漫剧
	HGFeedEpisodes bool          `json:"hgFeedEpisodes,omitempty"` // 刷剧's wheel and ↑/↓ go to the next episode, not drama
	HGNextSeason   *bool         `json:"hgNextSeason,omitempty"`   // nil or true: a season's last episode goes on to the next season's first (#189)
	HGSourceReader bool          `json:"hgSourceReader,omitempty"` // Media Engine here rejected 红果's HEVC (#52)
	ExtPlayer      string        `json:"extPlayer,omitempty"`      // 外部播放器's ID, "" for the first found (#185)
	ExtPlayerPath  string        `json:"extPlayerPath,omitempty"`  // the player program picked by hand
	ExtPlayerArgs  string        `json:"extPlayerArgs,omitempty"`  // the options it starts with: 超分, 插帧
	ProxyURL       string        `json:"proxyUrl,omitempty"`       // TikTok's proxy, http(s):// or socks5://; "" finds the system's
	TikTokRegion   string        `json:"tiktokRegion,omitempty"`   // e.g. "US", "JP", "GB"
	Subtitles      *bool         `json:"subtitles,omitempty"`      // nil or true shows WebVTT subtitles on TikTok
	SubTranslate   *bool         `json:"subTranslate,omitempty"`   // nil or true translates non-Chinese subtitles to Chinese
	SubtitleSize   float32       `json:"subtitleSize,omitempty"`   // 字幕大小, a scale of subSizes; 0 for 标准
	SeeThrough     float64       `json:"seeThrough,omitempty"`     // the pinned window's and 小窗's 透明度, 0 to maxSeeThrough
	CloseToTray    bool          `json:"closeToTray,omitempty"`    // 关闭窗口时缩到托盘 rather than quit
	KeepOverlays   bool          `json:"keepOverlays,omitempty"`   // 沉浸播放 off: Douyin's overlays stay while it plays (#143)
	DockLabels     bool          `json:"dockLabels,omitempty"`     // 侧栏显示文字: each dock entry's name under its icon (#151)
	Companion      bool          `json:"companion,omitempty"`      // 客厅伴侣服务: serve paired MyDouyin TVs on the LAN
	UIScale        float32       `json:"uiScale,omitempty"`        // 界面大小, one of uiScales; 0 for 100%
	YTQuality      int           `json:"ytQuality,omitempty"`      // MyYouTube's 固定画质, a height of ytQualities; 0 for 自动 (#128)
	YTTheater      bool          `json:"ytTheater,omitempty"`      // MyYouTube opens videos in 剧场 (#130)
	AISub          *aisub.Config `json:"aiSub,omitempty"`          // AI 实时字幕用户自填接口配置
	AISubAuto      bool          `json:"aiSubAuto,omitempty"`      // 无自带字幕时自动启用 AI 字幕

	// KeyBindings are the shortcuts bound to other keys than their defaults,
	// by keyAction id, as "speedUp": "Shift+Period"; "" for none.
	KeyBindings map[string]string `json:"keyBindings,omitempty"`
}

func (s settings) equal(other settings) bool {
	d1, d2 := true, true
	if s.HGDirect != nil {
		d1 = *s.HGDirect
	}
	if other.HGDirect != nil {
		d2 = *other.HGDirect
	}
	eqBoolPtr := func(a, b *bool, def bool) bool {
		va, vb := def, def
		if a != nil {
			va = *a
		}
		if b != nil {
			vb = *b
		}
		return va == vb
	}
	eqAISub := func(a, b *aisub.Config) bool {
		var va, vb aisub.Config
		if a != nil {
			va = a.Normalized()
		}
		if b != nil {
			vb = b.Normalized()
		}
		return va == vb
	}
	return s.AutoNext == other.AutoNext &&
		eqBoolPtr(s.TranslateContent, other.TranslateContent, true) &&
		s.SkipLive == other.SkipLive &&
		s.SkipAds == other.SkipAds &&
		s.LoudnessNorm == other.LoudnessNorm &&
		s.Danmaku == other.Danmaku &&
		s.DanmakuSpeed == other.DanmakuSpeed &&
		s.DanmakuSize == other.DanmakuSize &&
		s.DanmakuWeight == other.DanmakuWeight &&
		s.DanmakuStroke == other.DanmakuStroke &&
		s.DanmakuOpacity == other.DanmakuOpacity &&
		s.DanmakuArea == other.DanmakuArea &&
		eqBoolPtr(s.DanmakuMerge, other.DanmakuMerge, true) &&
		slices.Equal(s.DanmakuBlock, other.DanmakuBlock) &&
		s.Quality == other.Quality &&
		s.LiveQuality == other.LiveQuality &&
		s.Volume == other.Volume &&
		s.PlaybackSpeed == other.PlaybackSpeed &&
		s.SpeedStep == other.SpeedStep &&
		s.Muted == other.Muted &&
		s.AutoUpdate == other.AutoUpdate &&
		s.Theme == other.Theme &&
		s.Mode == other.Mode &&
		slices.Equal(s.ModeOrder, other.ModeOrder) &&
		slices.Equal(s.HiddenModes, other.HiddenModes) &&
		s.EdgeDockOff == other.EdgeDockOff &&
		d1 == d2 &&
		s.HGSignerURL == other.HGSignerURL &&
		s.HGSignerToken == other.HGSignerToken &&
		s.HGFeedScope == other.HGFeedScope &&
		s.HGFeedEpisodes == other.HGFeedEpisodes &&
		eqBoolPtr(s.HGNextSeason, other.HGNextSeason, true) &&
		s.HGSourceReader == other.HGSourceReader &&
		s.ExtPlayer == other.ExtPlayer && s.ExtPlayerPath == other.ExtPlayerPath && s.ExtPlayerArgs == other.ExtPlayerArgs &&
		s.ProxyURL == other.ProxyURL &&
		s.TikTokRegion == other.TikTokRegion &&
		eqBoolPtr(s.Subtitles, other.Subtitles, true) &&
		eqBoolPtr(s.SubTranslate, other.SubTranslate, true) &&
		s.SubtitleSize == other.SubtitleSize &&
		s.SeeThrough == other.SeeThrough &&
		s.CloseToTray == other.CloseToTray &&
		s.KeepOverlays == other.KeepOverlays &&
		s.DockLabels == other.DockLabels &&
		s.Companion == other.Companion &&
		s.UIScale == other.UIScale &&
		s.YTQuality == other.YTQuality &&
		s.YTTheater == other.YTTheater &&
		eqAISub(s.AISub, other.AISub) &&
		s.AISubAuto == other.AISubAuto &&
		maps.Equal(s.KeyBindings, other.KeyBindings)
}

// defaultSettings are a first launch's. HGDirect stays nil so unmarshaling
// cannot mutate a shared pointer and absent values default to true.
var defaultSettings = settings{Danmaku: true, Volume: 1, PlaybackSpeed: 1, AutoUpdate: true}

// settingsFile is where they are kept; "" without a configuration
// directory, as in a test.
func settingsFile() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "Douyin", "settings.json")
}

// loadSettings reads the settings, the defaults for what is not there, and
// puts them in place.
func (a *app) loadSettings(file string) {
	s := defaultSettings
	if b, err := os.ReadFile(file); err == nil {
		json.Unmarshal(b, &s) // a damaged file leaves the defaults
	} else if !errors.Is(err, os.ErrNotExist) {
		a.toast = "Settings could not be read: " + err.Error()
	}
	hgDirect := true
	if s.HGDirect != nil {
		hgDirect = *s.HGDirect
	}
	a.autoNext, a.dmOff, a.quality, a.liveQuality, a.upd.auto = s.AutoNext, !s.Danmaku, normSmart(s.Quality), normSmart(s.LiveQuality), s.AutoUpdate
	a.setSkipLive(s.SkipLive)
	a.translateTitles = !testing.Testing() && (s.TranslateContent == nil || *s.TranslateContent) // tests never call the translator
	a.setSkipAds(s.SkipAds)
	a.setDanmakuStyle(danmakuStyle{
		Speed:   s.DanmakuSpeed,
		Size:    s.DanmakuSize,
		Weight:  s.DanmakuWeight,
		Stroke:  s.DanmakuStroke,
		Opacity: s.DanmakuOpacity,
		Area:    s.DanmakuArea,
	})
	a.dmMergeOff = s.DanmakuMerge != nil && !*s.DanmakuMerge
	a.setDanmakuBlock(s.DanmakuBlock)
	a.orbit.theme = s.Theme
	a.mode = parseAppMode(s.Mode)
	a.modes, a.dockOff = parseModeLayout(s.ModeOrder, s.HiddenModes), s.EdgeDockOff
	a.hgDirect = hgDirect
	a.hgSignerURL = strings.TrimSpace(s.HGSignerURL)
	a.hgSignerToken = strings.TrimSpace(s.HGSignerToken)
	if slices.ContainsFunc(hgFeedScopes, func(sc struct{ label, value string }) bool { return sc.value == s.HGFeedScope }) {
		a.hgFeedScope = s.HGFeedScope
	}
	a.hgFeedEpisodes = s.HGFeedEpisodes
	a.hgNextSeasonOff = s.HGNextSeason != nil && !*s.HGNextSeason
	a.hgSourceReader = s.HGSourceReader
	a.ext.id, a.ext.path, a.ext.args = s.ExtPlayer, s.ExtPlayerPath, s.ExtPlayerArgs
	a.applyThemeSource()
	a.loudnessNorm = s.LoudnessNorm
	loudnessNormNow.Store(a.loudnessNorm)
	a.setVolume(s.Volume, s.Muted)
	a.setSpeed(s.PlaybackSpeed)
	a.speedStep = s.SpeedStep
	a.setKeyBindings(resolveKeys(s.KeyBindings))
	a.subtitlesOff = s.Subtitles != nil && !*s.Subtitles
	a.subTranslateOff = s.SubTranslate != nil && !*s.SubTranslate
	a.subSize = s.SubtitleSize
	a.seeThrough = min(maxSeeThrough, max(0, s.SeeThrough))
	a.closeToTray = s.CloseToTray
	a.keepOverlay = s.KeepOverlays
	a.dockLabels = s.DockLabels
	a.comp.on = s.Companion // started once the hub's log is open (Run)
	if slices.Contains(uiScales, s.UIScale) {
		a.uiScale = s.UIScale
	}
	if slices.Contains(ytQualities, s.YTQuality) {
		a.ytQuality = s.YTQuality
	}
	a.ytTheater = s.YTTheater
	if s.AISub != nil {
		a.aiSub.cfg = s.AISub.Normalized()
	} else {
		a.aiSub.cfg = aisub.Config{}
	}
	a.aiSub.autoEnable = s.AISubAuto
	a.applyTikTokRegion(s.TikTokRegion)
	if s.ProxyURL != "" {
		if err := a.applyProxySetting(s.ProxyURL); err != nil {
			a.toast = "Invalid proxy settings: " + err.Error()
		}
	}
	a.backup.dav = loadWebDAV(webdavFile(file))
	a.backup.saved = a.backup.dav
	a.settingsFile, a.saved = file, a.current()
}

// current is the settings as they are now.
func (a *app) current() settings {
	hgDirect := a.hgDirect
	dm := a.danmakuStyle()
	region := a.ttRegion
	if region == "" || region == "US" {
		region = ""
	}
	var subs, subTr, dmMerge, nextSeason *bool
	if a.dmMergeOff {
		f := false
		dmMerge = &f
	}
	if a.hgNextSeasonOff {
		f := false
		nextSeason = &f
	}
	if a.subtitlesOff {
		f := false
		subs = &f
	}
	if a.subTranslateOff {
		f := false
		subTr = &f
	}
	var transContent *bool
	if !a.translateTitles {
		f := false
		transContent = &f
	}
	var aiSubCfg *aisub.Config
	if norm := a.aiSub.cfg.Normalized(); !norm.IsZero() {
		aiSubCfg = &norm
	}
	modeOrder, hiddenModes := a.modes.names()
	return settings{
		AutoNext:       a.autoNext,
		SkipLive:       a.skipLive,
		TranslateContent: transContent,
		SkipAds:        a.skipAds,
		LoudnessNorm:   a.loudnessNorm,
		Danmaku:        !a.dmOff,
		DanmakuSpeed:   dm.Speed,
		DanmakuSize:    dm.Size,
		DanmakuWeight:  dm.Weight,
		DanmakuStroke:  dm.Stroke,
		DanmakuOpacity: dm.Opacity,
		DanmakuArea:    dm.Area,
		DanmakuMerge:   dmMerge,
		DanmakuBlock:   a.dmBlock,
		Quality:        a.quality,
		LiveQuality:    a.liveQuality,
		Volume:         a.volume,
		PlaybackSpeed:  a.playSpeed(),
		SpeedStep:      a.playSpeedStep(),
		Muted:          a.muted,
		AutoUpdate:     a.upd.auto,
		Theme:          a.orbit.theme,
		Mode:           a.mode.String(),
		ModeOrder:      modeOrder,
		HiddenModes:    hiddenModes,
		EdgeDockOff:    a.dockOff,
		HGDirect:       &hgDirect,
		HGSignerURL:    strings.TrimSpace(a.hgSignerURL),
		HGSignerToken:  strings.TrimSpace(a.hgSignerToken),
		HGFeedScope:    a.hgFeedScope,
		HGFeedEpisodes: a.hgFeedEpisodes,
		HGNextSeason:   nextSeason,
		HGSourceReader: a.hgSourceReader,
		ExtPlayer:      a.ext.id,
		ExtPlayerPath:  a.ext.path,
		ExtPlayerArgs:  a.ext.args,
		ProxyURL:       a.proxyURL,
		TikTokRegion:   region,
		Subtitles:      subs,
		SubTranslate:   subTr,
		SubtitleSize:   a.subSize,
		SeeThrough:     a.seeThrough,
		CloseToTray:    a.closeToTray,
		KeepOverlays:   a.keepOverlay,
		DockLabels:     a.dockLabels,
		Companion:      a.comp.on,
		UIScale:        onOff(a.uiScale == 1, 0, a.uiScale),
		YTQuality:      a.ytQuality,
		YTTheater:      a.ytTheater,
		AISub:          aiSubCfg,
		AISubAuto:      a.aiSub.autoEnable,
		KeyBindings:    a.keyOverrides,
	}
}

type settingsWriter struct {
	mu      sync.Mutex
	writeMu sync.Mutex
	pending *settings
	timer   *time.Timer
}

// saveSettings queues the latest changed settings at the end of a frame.
func (a *app) saveSettings() {
	if a.settingsFile == "" {
		return
	}
	s := a.current()
	if s.equal(a.saved) {
		return
	}
	s.DanmakuBlock = slices.Clone(s.DanmakuBlock)
	s.KeyBindings = maps.Clone(s.KeyBindings)
	a.saved = s
	w := &a.settingsSave
	w.mu.Lock()
	defer w.mu.Unlock()
	w.pending = &s
	if w.timer == nil {
		path, win := a.settingsFile, a.win
		var timer *time.Timer
		timer = time.AfterFunc(1500*time.Millisecond, func() {
			if err := w.write(path, timer); err != nil && win != nil {
				win.Update(func() { a.toast = "Settings were not saved: " + err.Error() })
			}
		})
		w.timer = timer
	}
}

func (a *app) flushSettings() error {
	a.saveSettings()
	return a.settingsSave.write(a.settingsFile, nil)
}

func (w *settingsWriter) write(path string, timer *time.Timer) error {
	w.writeMu.Lock()
	defer w.writeMu.Unlock()
	w.mu.Lock()
	if timer != nil && w.timer != timer || w.pending == nil {
		w.mu.Unlock()
		return nil
	}
	if w.timer != nil {
		w.timer.Stop()
		w.timer = nil
	}
	s := w.pending
	w.pending = nil
	w.mu.Unlock()

	err := writeSettings(path, s)
	if err != nil {
		w.mu.Lock()
		if w.pending == nil {
			w.pending = s
		}
		w.mu.Unlock()
	}
	return err
}

func writeSettings(path string, s *settings) error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// qualityChoices are the settings dialog's definitions, Douyin's pick first.
var qualityChoices = []string{"Smart", "4K", "2K", "1080P", "720P", "540P"}

// settingsPage is a page of the settings, which the dialog's side lists.
type settingsPage int

const (
	settingsPlay settingsPage = iota
	settingsModes
	settingsAISub
	settingsDanmaku
	settingsHongguo
	settingsTV
	settingsKeys
	settingsAccount
	settingsBackup
	settingsUpdate
)

var settingsPageNames = [...]string{"Play", "Modes", "AI subtitles", "Danmaku", "Hongguo Short Dramas", "MyTV", "Shortcuts", "Account", "Backup", "Updates"}

// openSettings opens the settings on page p rather than the mode's own.
func (a *app) openSettings(p settingsPage) {
	a.settingsOpen, a.settingsWasOpen, a.settingsPage = true, true, p
}

// settingsDialog is the settings, over the window while open: its pages
// listed down the side, the one chosen beside them in cards of rows. It
// opens on the mode's own page.
func (a *app) settingsDialog(c *ui.Context) {
	if a.settingsOpen && !a.settingsWasOpen {
		switch a.mode {
		case modeHongguo:
			a.settingsPage = settingsHongguo
		case modeTVBox:
			a.settingsPage = settingsTV
		default:
			a.settingsPage = settingsPlay
		}
	}
	// The signer's fields apply as they lose focus, the page or the dialog
	// closing with them.
	urlFocused, tokFocused := c.Focused(a.hgSignerURLBox), c.Focused(a.hgSignerTokenBox)
	if (a.hgSignerURLFocused && !urlFocused || a.hgSignerTokenFocused && !tokFocused) && a.hg != nil && a.hgConfig() != a.hg.cfg {
		a.reconfigureHG()
	}
	a.hgSignerURLFocused, a.hgSignerTokenFocused = urlFocused, tokFocused
	_, winH := c.Size()
	ui.DialogBase(c.Key("settings"), &a.settingsOpen, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, 0.45))
		panel.Width(720).Height(min(520, winH-48)).Radius(14).Clip().Background(pal.popover).
			Border(1, pal.popoverBd).Shadow(0, 10, 30, -6, pal.cardShadow).Label("Settings")
		// Window theme leaves Background transparent for the native video hole;
		// restore an opaque background inside the dialog so ui.Select popups do
		// not render transparent over the rows behind them.
		dlgTheme := *c.Theme()
		dlgTheme.Background = pal.popover
		ui.Themed(c, &dlgTheme).Grow(1).Background(ui.Transparent).Children(func() {
			ui.Row(c).Grow(1).AlignItems(ui.Stretch).Children(func() {
				ui.Column(c.Key("settings-nav")).Width(172).Padding(22, 12, 22, 12).Gap(2).
					Background(onOff(pal.dark, pal.raised, pal.bg)).Role(ui.RoleTabList).Children(func() {
					ui.Text(c, "Settings").FontSize(17).FontWeight(700).TextColor(pal.strong).Padding(0, 10, 14, 10)
					for i, name := range settingsPageNames {
						p := settingsPage(i)
						if p == settingsAccount && a.c == nil && a.mode != modeYouTube && a.mode != modeRenren && a.mode != modeHongguo {
							continue
						}
						on := p == a.settingsPage
						b := ui.ButtonBase(c.Key("settings-nav-" + name)).Role(ui.RoleTab).AccessSelected(on).Label(name).
							Height(36).PaddingX(12).Radius(8).AlignItems(ui.Center).Justify(ui.Start).FocusRing(false)
						switch {
						case on:
							b.Background(pal.press)
						case b.Hovered() || b.FocusVisible():
							b.Background(pal.hover)
						}
						b.Children(func() {
							ui.Text(c, name).FontSize(14).FontWeight(onOff(on, 600, 400)).TextColor(onOff(on, pal.strong, pal.muted))
						})
						if b.Clicked() {
							a.settingsPage = p
							if p != settingsKeys {
								a.keyRec = nil
							}
						}
					}
				})
				ui.Box(c).Width(1).Background(pal.hairline)
				ui.Column(c).Grow(1).MinWidth(0).Padding(22, 16, 0, 28).Children(func() {
					ui.Row(c).AlignItems(ui.Center).Padding(0, barGutter, 0, 0).Margin(0, 0, 16, 0).Children(func() {
						ui.Text(c, settingsPageNames[a.settingsPage]).FontSize(15).FontWeight(700).TextColor(pal.strong).Grow(1)
						if iconButton(c.Key("close"), iconClose, 16, pal.muted, "Close settings").Clicked() {
							a.settingsOpen = false
						}
					})
					ui.Scroll(c.Key(fmt.Sprint("settings-page", a.settingsPage))).Grow(1).Padding(0, barGutter, 24, 0).Children(func() {
						a.settingsBody(c)
					})
				})
			})
		})
	})
	if a.settingsWasOpen && !a.settingsOpen {
		a.keyRec = nil
		a.hgSignerURLFocused, a.hgSignerTokenFocused = false, false
		if a.hg != nil && a.hgConfig() != a.hg.cfg {
			a.reconfigureHG()
		}
		if err := a.saveWebDAV(); err != nil {
			a.toast = err.Error()
		}
	}
	a.settingsWasOpen = a.settingsOpen
}

// settingsBody is the rows of the page chosen, in cards.
func (a *app) settingsBody(c *ui.Context) {
	rows := 0 // in the card being built, each after the first under a line
	group := func(title string, body func()) {
		if title != "" {
			ui.Text(c, title).FontSize(12).FontWeight(600).TextColor(pal.faint).Margin(18, 4, 8, 4)
		}
		ui.Column(c).Radius(12).Background(pal.hover).Children(func() {
			rows = 0
			body()
		})
	}
	row := func(label, note string, control func()) {
		if rows > 0 {
			ui.Box(c).Height(1).Background(pal.hairline)
		}
		rows++
		ui.Row(c).Gap(16).AlignItems(ui.Center).MinHeight(52).Padding(10, 16, 10, 16).Children(func() {
			ui.Column(c).Gap(3).Grow(1).Shrink(1).MinWidth(0).Children(func() {
				ui.Text(c, label).FontSize(14).TextColor(pal.text)
				if note != "" {
					ui.Text(c, note).FontSize(12).TextColor(pal.faint)
				}
			})
			if control != nil {
				control()
			}
		})
	}
	field := func(key string, box *ui.Handle, text *string, placeholder, label string) {
		ui.Row(c.Key(key+"-wrap")).Width(230).Height(32).PaddingX(10).Radius(8).AlignItems(ui.Center).
			Background(pal.searchTint).Border(1, onOff(c.Focused(*box), pal.focusBorder, pal.searchBorder)).Children(func() {
			in := ui.TextInputBase(c.Key(key), text).Bind(box).Grow(1).Placeholder(placeholder).FontSize(12.5).Label(label)
			if in.Submitted() {
				a.reconfigureHG()
				a.toast = "Hongguo signing config applied"
			}
		})
	}
	switch a.settingsPage {
	case settingsPlay:
		q := a.quality
		if q == "" {
			q = "Smart"
		}
		group("", func() {
			row("Autoplay", "Auto-play next when finished", func() { ui.Switch(c.Key("autoNext"), &a.autoNext).Label("Autoplay toggle") })
			row("Skip live streams", "Skip live rooms in Recommended, Following and similar feeds (the \"Live\" page is unaffected)", func() {
				on := a.skipLive
				if ui.Switch(c.Key("skipLive"), &on).Label("Skip live streams toggle").Changed() {
					a.setSkipLive(on)
				}
			})
			row("Translate content to English", "Show drama and video titles, descriptions and comments in English. The text is sent to Google Translate (online); titles are cached on this computer", func() {
				on := a.translateTitles
				if ui.Switch(c.Key("translateTitles"), &on).Label("Translate content toggle").Changed() {
					a.translateTitles = on
				}
			})
			row("Skip ads and product promotions", "Skip videos Douyin marks as ads in the Recommended feed, including product promotions (author pages and search are unaffected)", func() {
				on := a.skipAds
				if ui.Switch(c.Key("skipAds"), &on).Label("Skip ads and product promotions toggle").Changed() {
					a.setSkipAds(on)
				}
			})
			row("Immersive playback", "During Douyin playback, hide the controls, description and right-side buttons after 2.5 seconds of no mouse movement", func() {
				on := !a.keepOverlay
				if ui.Switch(c.Key("immersive"), &on).Label("Immersive playback toggle").Changed() {
					a.keepOverlay = !on
				}
			})
			row("Volume balancing", "Automatically balance loudness differences between videos and live rooms", func() {
				on := a.loudnessNorm
				if ui.Switch(c.Key("loudnessNorm"), &on).Label("Volume balancing toggle").Changed() {
					a.setLoudnessNorm(on)
				}
			})
			row("Global speed", "Kept across switches and restarts, except live streams", func() {
				choices := speeds
				if sp := a.playSpeed(); !slices.Contains(speeds, sp) { // set by the speed keys
					i := slices.IndexFunc(speeds, func(p float64) bool { return p < sp })
					if i < 0 {
						i = len(speeds)
					}
					choices = slices.Insert(slices.Clone(speeds), i, sp)
				}
				labels := make([]string, len(choices))
				for i, speed := range choices {
					labels[i] = fmt.Sprintf("%gx", speed)
				}
				label := fmt.Sprintf("%gx", a.playSpeed())
				if ui.Select(c.Key("playbackSpeed"), &label, labels).Width(120).Label("Global speed selection").Changed() {
					a.setSpeed(choices[slices.Index(labels, label)])
				}
			})
			row("Speed step", "How much each press of the speed up/down shortcuts changes", func() {
				labels := make([]string, len(speedSteps))
				for i, step := range speedSteps {
					labels[i] = fmt.Sprintf("%gx", step)
				}
				label := fmt.Sprintf("%gx", a.playSpeedStep())
				if ui.Select(c.Key("speedStep"), &label, labels).Width(120).Label("Speed step selection").Changed() {
					a.speedStep = speedSteps[slices.Index(labels, label)]
				}
			})
			row("Subtitle size", "Subtitles on all playback pages; scaled automatically with the picture size and adjustable in the subtitle menu during playback", func() {
				labels := make([]string, len(subSizes))
				label := "Standard"
				for i, s := range subSizes {
					labels[i] = s.label
					if s.scale == a.subtitleScale() {
						label = s.label
					}
				}
				if ui.Select(c.Key("subtitleSize"), &label, labels).Width(120).Label("Subtitle size selection").Changed() {
					a.subSize = subSizes[slices.Index(labels, label)].scale
				}
			})
			row("Quality", "Smart: choose automatically by network speed", func() {
				if ui.Select(c.Key("quality"), &q, qualityChoices).Width(120).Label("Quality").Changed() {
					a.setQuality(q)
				}
			})
		})
		a.extPlayerSettings(c, group, row)
		group("Window", func() {
			row("Interface size", "Text and buttons scale together; you can also press "+zoomKeyName, func() {
				labels := make([]string, len(uiScales))
				label := ""
				for i, s := range uiScales {
					labels[i] = fmt.Sprintf("%d%%", int(math.Round(float64(s)*100)))
					if s == a.zoomScale() {
						label = labels[i]
					}
				}
				if ui.Select(c.Key("uiScale"), &label, labels).Width(120).Label("Interface size selection").Changed() {
					a.uiScale = uiScales[slices.Index(labels, label)]
				}
			})
			row("Show sidebar labels", "Show the name under every sidebar icon all the time; sidebar width stays the same", func() {
				ui.Switch(c.Key("dockLabels"), &a.dockLabels).Label("Sidebar labels toggle")
			})
			row("Opacity", "Applies when the window is pinned on top or in mini-window; you can also press "+seeThroughKeyName+" or right-click the pin button", func() {
				tenths := math.Round(a.seeThrough * 10) // whole steps: a step of 0.1 snaps 0.7 down to 0.6
				ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
					if ui.Slider(c.Key("seeThrough"), &tenths, 0, maxSeeThrough*10).Step(1).Width(160).Label("Window opacity").Changed() {
						a.setSeeThrough(tenths / 10)
					}
					ui.Text(c, fmt.Sprintf("%d%%", int(math.Round(a.seeThrough*100)))).FontSize(13).TextColor(pal.muted).Width(36)
				})
			})
			row("Minimize to tray when closing the window", "The video pauses first; click the tray icon to reopen, right-click the tray icon to quit", func() {
				ui.Switch(c.Key("closeToTray"), &a.closeToTray).Label("Minimize to tray when closing the window")
			})
		})
		group("Living room TV", func() { a.companionRows(c, row) })
		if a.mode == modeYouTube {
			group("MyYouTube", func() {
				row("Fixed quality", "Every video starts at this level; if a video lacks it, the highest level not above it is used", func() {
					labels := make([]string, len(ytQualities))
					label := ""
					for i, h := range ytQualities {
						labels[i] = yt.QualityLabel(h, 0)
						if h == a.ytQuality {
							label = labels[i]
						}
					}
					if ui.Select(c.Key("ytQuality"), &label, labels).Width(120).Label("YouTube fixed quality").Changed() {
						a.ytSetQuality(ytQualities[slices.Index(labels, label)])
					}
				})
				row("Default theater mode", "Videos open filling the window with the sidebar collapsed; the \"Theater\" button on the playback bar also changes this", func() {
					ui.Switch(c.Key("ytTheater"), &a.ytTheater).Label("Default theater mode toggle")
				})
			})
		}
		if a.isTikTok() || a.mode == modeYouTube {
			subOn := !a.subtitlesOff
			trOn := !a.subTranslateOff
			group("Subtitles", func() {
				row("Show subtitles", "Automatically load and show multilingual video subtitles", func() {
					if ui.Switch(c.Key("subtitles"), &subOn).Label("Show subtitles toggle").Changed() {
						a.subtitlesOff = !subOn
					}
				})
				row("Auto-translate subtitles to Chinese", "Foreign-language subtitles are auto-translated to Chinese", func() {
					if ui.Switch(c.Key("subTranslate"), &trOn).Label("Auto-translate subtitles to Chinese toggle").Changed() {
						a.subTranslateOff = !trOn
					}
				})
			})
		}
	case settingsModes:
		a.modeSettings(c, group, row)
	case settingsAISub:
		a.aiSubSettings(c, group, row)
	case settingsDanmaku:
		on := !a.dmOff
		group("", func() {
			row("Show danmaku", "", func() {
				if ui.Switch(c.Key("danmaku"), &on).Label("Show danmaku toggle").Changed() {
					a.dmOff = !on
				}
			})
		})
		merge := !a.dmMergeOff
		group("Filter", func() {
			row("Merge duplicate danmaku", "Show the same line only once while it crosses the screen, displayed as \"Here ×12\"", func() {
				if ui.Switch(c.Key("dmMerge"), &merge).Label("Merge duplicate danmaku toggle").Changed() {
					a.dmMergeOff = !merge
				}
			})
			row("Blocked words", "Danmaku containing these words are hidden; stored only on this computer", func() {
				ui.Row(c.Key("dmBlock-wrap")).Width(230).Height(32).PaddingX(10).Radius(8).AlignItems(ui.Center).
					Background(pal.searchTint).Border(1, onOff(c.Focused(a.dmBlockBox), pal.focusBorder, pal.searchBorder)).Children(func() {
					in := ui.TextInputBase(c.Key("dmBlock"), &a.dmBlockText).Bind(&a.dmBlockBox).Grow(1).Placeholder("Type a word and press Enter to add").FontSize(12.5).Label("Add blocked word")
					if in.Submitted() && strings.TrimSpace(a.dmBlockText) != "" {
						a.setDanmakuBlock(append(slices.Clone(a.dmBlock), a.dmBlockText))
						a.dmBlockText = ""
					}
				})
			})
			if len(a.dmBlock) == 0 {
				return
			}
			ui.Row(c.Key("dmBlock-list")).Wrap().Gap(6).Padding(0, 16, 14, 16).Children(func() {
				for i, w := range a.dmBlock {
					b := ui.ButtonBase(c.Key("dmBlock:"+w)).Row().Height(26).PaddingX(10).Gap(5).Radius(13).AlignItems(ui.Center).
						FocusRing(false).Label("Remove blocked word "+w).Border(1, pal.hairline)
					b.Background(onOff(b.Hovered() || b.FocusVisible(), pal.press, pal.pillBg))
					b.Children(func() {
						ui.Text(c, w).FontSize(12.5).TextColor(pal.text).SingleLine()
						ui.Icon(c, iconClose).Size(10, 10).TextColor(pal.muted)
					})
					if b.Clicked() {
						a.setDanmakuBlock(slices.Delete(slices.Clone(a.dmBlock), i, i+1))
					}
				}
			})
		})
		dm := a.danmakuStyle()
		styleRow := func(key, title, label string, labels []string, set func(v string)) {
			row(title, "", func() {
				if ui.Select(c.Key(key), &label, labels).Width(120).Label("Danmaku" + title).Changed() {
					set(label)
					a.setDanmakuStyle(dm)
				}
			})
		}
		group("Style", func() {
			styleRow("dmStroke", "Outline", dmLabelFor(dmStrokeChoices, dm.Stroke, "Heavy ink"), dmChoiceLabels(dmStrokeChoices), func(v string) {
				dm.Stroke = dmValueFor(dmStrokeChoices, v, defaultDanmakuStyle.Stroke)
			})
			styleRow("dmSize", "Font size", dmLabelFor(dmSizeChoices, dm.Size, "Standard"), dmChoiceLabels(dmSizeChoices), func(v string) {
				dm.Size = dmValueFor(dmSizeChoices, v, defaultDanmakuStyle.Size)
			})
			styleRow("dmWeight", "Font weight", dmLabelFor(dmWeightChoices, dm.Weight, "Bold"), dmChoiceLabels(dmWeightChoices), func(v string) {
				dm.Weight = dmValueFor(dmWeightChoices, v, defaultDanmakuStyle.Weight)
			})
			styleRow("dmOpacity", "Opacity", dmLabelFor(dmOpacityChoices, dm.Opacity, "100%"), dmChoiceLabels(dmOpacityChoices), func(v string) {
				dm.Opacity = dmValueFor(dmOpacityChoices, v, defaultDanmakuStyle.Opacity)
			})
			styleRow("dmArea", "Display area", dmLabelFor(dmAreaChoices, dm.Area, "Half screen"), dmChoiceLabels(dmAreaChoices), func(v string) {
				dm.Area = dmValueFor(dmAreaChoices, v, defaultDanmakuStyle.Area)
			})
			styleRow("dmSpeed", "Speed", dmLabelFor(dmSpeedChoices, dm.Speed, "1x"), dmChoiceLabels(dmSpeedChoices), func(v string) {
				dm.Speed = dmValueFor(dmSpeedChoices, v, defaultDanmakuStyle.Speed)
			})
		})
	case settingsHongguo:
		group("", func() {
			row("Bypass system proxy", "Hongguo API and direct video connection", func() {
				if ui.Switch(c.Key("hgDirect"), &a.hgDirect).Label("Hongguo direct connection toggle").Changed() {
					a.reconfigureHG()
				}
			})
			nextSeason := !a.hgNextSeasonOff
			row("Auto-play next season", "When a multi-season drama finishes a season's last episode, continue with episode 1 of the next season (not while browsing)", func() {
				if ui.Switch(c.Key("hgNextSeason"), &nextSeason).Label("Auto-play next season switch").Changed() {
					a.hgNextSeasonOff = !nextSeason
				}
			})
			a.hgAccountSettingsRow(c, row)
			row("Anonymous device", "Reset if something goes wrong", func() {
				b := ui.Button(c.Key("hg-reset-device"), onOff(a.hgResetBusy, "Resetting…", "Reset"))
				if a.hgResetBusy {
					b.Disabled(true)
				} else if b.Clicked() {
					a.resetHGDevice()
				}
			})
		})
		group("Signing service", func() {
			row("Address", "Leave empty to use the built-in signature", func() {
				field("hgSignerURL", &a.hgSignerURLBox, &a.hgSignerURL, "https://...", "Hongguo signing service address")
			})
			row("Token", "Optional", func() {
				field("hgSignerToken", &a.hgSignerTokenBox, &a.hgSignerToken, "Token", "Hongguo signing service token")
			})
		})
	case settingsTV:
		a.tvSettings(c, group, row)
	case settingsBackup:
		a.backupSettings(c, group, row)
	case settingsKeys:
		pill := func(e ui.Element, name string, color ui.Color) {
			e.Height(26).PaddingX(10).Radius(6).AlignItems(ui.Center).Background(pal.raised).Border(1, color).Children(func() {
				ui.Text(c, name).FontSize(12.5).FontWeight(600).TextColor(pal.text).SingleLine()
			})
		}
		for _, g := range keyGroups {
			group(g.title, func() {
				for _, k := range g.fixed {
					row(k.what, "", func() { pill(ui.Row(c), k.name, pal.hairline) })
				}
				for _, id := range g.acts {
					act := keyActions[id]
					r := a.keyRec
					if r == nil || r.id != id {
						desc := ""
						if id == actBoss {
							desc = onOff(a.bossErr != "", a.bossErr, "Pause and hide the window; press again to bring it back. Works in other apps too")
						}
						row(act.what, desc, func() {
							b := ui.ButtonBase(c.Key("key-" + act.id)).FocusRing(false).Label("Edit" + act.what + " shortcuts")
							pill(b, a.bound(id).name, onOff(b.Hovered(), pal.accent, pal.hairline))
							if b.Clicked() {
								a.keyRec = &keyRecording{id: id, focus: true, other: actNone}
							}
						})
						continue
					}
					row(act.what, r.note, func() {
						// It holds the focus, so that Escape comes to it before 设置,
						// which would close.
						rec := ui.Row(c.Key("key-rec")).Gap(8).Focusable().FocusRing(false).Label("Record" + act.what + " shortcuts").ObserveInput(a.recordKey)
						rec.OnShortcut(0, ui.KeyEscape, func() { a.keyRec = nil })
						if r.focus {
							rec.Focus()
							r.focus = false
						} else if rec.FocusLeft() {
							a.keyRec = nil
						}
						if r.other == actNone {
							pill(rec, "Press a new shortcut; Esc cancels, ⌫ clears", pal.accent)
							return
						}
						rec.Children(func() {
							if ui.Button(c.Key("key-swap"), "Swap").Clicked() {
								a.bindKey(id, r.combo)
								a.keyRec = nil
							}
							if ui.Button(c.Key("key-cancel"), "Cancel").Clicked() {
								a.keyRec = nil
							}
						})
					})
				}
			})
		}
		group("", func() {
			row("Restore default shortcuts", "Return all shortcuts to their initial settings", func() {
				b := ui.Button(c.Key("keys-reset"), "Restore defaults")
				if a.keyOverrides == nil {
					b.Disabled(true)
				} else if b.Clicked() {
					a.resetKeys()
				}
			})
		})
	case settingsAccount:
		if a.mode == modeHongguo {
			group("", func() {
				a.hgAccountSettingsRow(c, row)
			})
			return
		}
		if a.mode == modeRenren {
			r := a.ensureRR()
			who := "Not logged in"
			if r.signedIn {
				who = rrFirstNonEmpty(r.account.Nickname, "Logged in")
				if r.account.IsVIP {
					who += " · VIP"
				}
			}
			group("", func() {
				row("Renren Video account", who, func() {
					if !r.signedIn {
						if ui.Button(c.Key("rr-settings-login"), "Log in to Renren Video").Clicked() {
							a.settingsOpen = false
							a.rrOpenLogin()
						}
					} else if ui.Button(c.Key("rr-settings-logout"), "Log out").Clicked() {
						a.settingsOpen = false
						a.rrLogout()
					}
				})
			})
			return
		}
		if a.mode == modeYouTube {
			y := a.ensureYT()
			who := "Not logged in"
			if y.signedIn {
				who = ytFirstNonEmpty(y.account.Name, y.account.Handle, "Logged in")
			}
			group("", func() {
				row("YouTube account", who, func() {
					if !y.signedIn {
						if ui.Button(c.Key("yt-settings-login"), "Log in to YouTube").Clicked() {
							a.settingsOpen = false
							a.ytOpenLogin()
						}
					} else if ui.Button(c.Key("yt-settings-logout"), "Log out").Clicked() {
						a.settingsOpen = false
						a.ytLogout()
					}
				})
			})
			group("Overseas network proxy (shared by TikTok / YouTube)", func() {
				row("Proxy", "Leave empty to auto-detect the system proxy; supports http:// and socks5://", func() {
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						ui.TextInput(c.Key("proxyUrl"), &a.proxyDraft).Width(176).Height(28).
							Placeholder("Auto (system proxy)").Label("Overseas network proxy")
						if ui.Button(c.Key("proxyApply"), "Apply").Clicked() {
							if err := a.applyProxySetting(a.proxyDraft); err != nil {
								a.toast = err.Error()
							} else if a.proxyURL == "" {
								a.toast = "Overseas proxy: back to automatic system proxy detection"
							} else {
								a.toast = "Overseas proxy applied: " + a.proxyURL
							}
						}
					})
				})
			})
			break
		}
		who := "Not logged in"
		if a.signedIn {
			who = a.me.Name
		}
		acctLabel := onOff(a.isTikTok(), "TikTok account", "Douyin account")
		group("", func() {
			row(acctLabel, who, func() {
				if !a.signedIn {
					loginLabel := onOff(a.isTikTok(), "Log in to TikTok", "Scan to log in")
					if ui.Button(c.Key("login"), loginLabel).Clicked() {
						a.settingsOpen = false
						if a.isTikTok() {
							a.openTikTokLogin()
						} else {
							a.openLogin()
						}
					}
				} else if ui.Button(c.Key("logout"), "Log out").Clicked() {
					a.settingsOpen = false
					if a.isTikTok() && a.tt != nil {
						_ = a.tt.Logout()
						clearTikTokWebCookies()
						a.signedIn = false
						a.me = dy.User{}
						a.mine = nil
						a.mineTab = ""
						a.ttFollows, a.ttFollowMsg = nil, ""
						a.ttWeb.destroy()
						a.toast = "Logged out of TikTok"
					} else {
						a.logout()
					}
				}
			})
		})
		if !a.isTikTok() { // the rest is TikTok's alone
			break
		}
		regionChoice := a.ttRegion
		if regionChoice == "" {
			regionChoice = "US"
		}
		regionChoices := []string{"US", "JP", "GB", "SG", "KR", "TW"}
		group("Overseas network (shared by TikTok / YouTube)", func() {
			row("Proxy", "Shared by TikTok / YouTube; leave empty to use the system proxy automatically; supports http:// and socks5://", func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.TextInput(c.Key("proxyUrl"), &a.proxyDraft).Width(176).Height(28).
						Placeholder("Auto (system proxy)").Label("TikTok proxy")
					if ui.Button(c.Key("proxyApply"), "Apply").Clicked() {
						if err := a.applyProxySetting(a.proxyDraft); err != nil {
							a.toast = err.Error()
						} else if a.proxyURL == "" {
							a.toast = "TikTok: back to automatic system proxy"
						} else {
							a.toast = "TikTok proxy applied: " + a.proxyURL
						}
					}
				})
			})
			row("TikTok region", "Request language and region hints", func() {
				if ui.Select(c.Key("ttRegion"), &regionChoice, regionChoices).Width(92).Label("TikTok region").Changed() {
					a.applyTikTokRegion(regionChoice)
					if a.isTikTok() && a.ttFeed != nil {
						a.refresh(a.ttFeed)
					}
				}
			})
		})
	case settingsUpdate:
		version := "Dev build"
		if v := mygo.App.Version(); v != "" {
			version = "Version " + v
		}
		// 诊断信息 is what a report needs, beside the version it starts with.
		diag := func() {
			row("Diagnostics", "When reporting an issue, include: version, OS, GPU, recent logs and crash records", func() {
				if ui.Button(c.Key("diag-folder"), "Open folder").Clicked() {
					if err := mygo.Shell.OpenPath(logDir()); err != nil {
						a.toast = "Cannot open the log folder: " + err.Error()
					}
				}
				if ui.Button(c.Key("diag-copy"), "Copy").Clicked() {
					a.copyDiagnostics()
				}
			})
		}
		u := &a.upd
		if u.check == nil {
			group("", func() {
				row(version, "This build is not an official package and can't auto-update", nil)
				diag()
			})
			return
		}
		status := ""
		switch {
		case u.checking:
			status = "Checking…"
		case u.busy && u.progress < 1:
			status = "Downloading " + percent(u.progress)
		case u.busy:
			status = "Installing"
		case u.ready:
			status = "v" + u.found.Version + " downloaded; takes effect after restart"
		case u.err != "":
			status = u.err
		case u.found != nil:
			status = "New version available v" + u.found.Version
		case u.checkErr != "":
			status = u.checkErr
		case u.latest:
			status = "Already up to date"
		}
		group("", func() {
			row(version, status, func() {
				if u.ready {
					if ui.Button(c.Key("relaunch"), "Restart now").Clicked() {
						a.relaunchUpdated()
					}
					return
				}
				if u.found != nil && !u.busy {
					if ui.Button(c.Key("install"), "View update").Clicked() {
						a.settingsOpen = false
						u.dialogOpen = true
					}
					return
				}
				b := ui.Button(c.Key("check"), "Check for updates")
				if u.checking || u.busy {
					b.Disabled(true)
				} else if b.Clicked() {
					a.checkUpdate(true)
				}
			})
			row("Check for updates automatically", "At startup and every 6 hours", func() { ui.Switch(c.Key("autoUpdate"), &u.auto).Label("Check for updates automatically") })
			diag()
		})
	}
}

// normSmart maps the "智能" an earlier Chinese build saved to the English name.
func normSmart(q string) string {
	if q == "智能" {
		return "Smart"
	}
	return q
}
