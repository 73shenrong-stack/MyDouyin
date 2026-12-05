package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	qrcode "github.com/skip2/go-qrcode"

	"douyin/internal/rr"
)

const (
	rrQRPollInterval       = 2 * time.Second
	rrCaptchaPollInterval  = 200 * time.Millisecond
	rrWebLoginPollInterval = 450 * time.Millisecond
	rrSMSCountdownSeconds  = 60
)

// rrCheckAuth validates any persisted Renren Video session on entry to MyRenren.
func (a *app) rrCheckAuth() {
	r := a.rr
	if r == nil || r.svc == nil || r.authChecked {
		return
	}
	r.authChecked = true
	r.signedIn = r.svc.LoggedIn()
	r.account = r.svc.CurrentAccount()

	svc := r.svc
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), rrRequestTimeout)
		acc, ok, err := svc.Profile(ctx)
		cancel()
		if err != nil {
			return
		}
		a.post(func() {
			if a.rr != r {
				return
			}
			r.signedIn = ok
			r.account = acc
			if ok && len(r.stack) == 0 && r.root == rrRootMine {
				a.rrEnsureMineLoaded()
			}
		})
	}()
}

// rrOpenLogin opens the Renren Video login modal on native SMS sign-in by default,
// with Android QR scan and automatic in-app WebView login as zero-copy-paste options.
func (a *app) rrOpenLogin() {
	r := a.ensureRR()
	if r == nil || r.svc == nil {
		return
	}
	a.rrStopQR()
	a.rrCloseCaptcha()
	a.rrCloseWebLogin()
	r.accountOpen = false
	r.loginOpen = true
	r.loginMode = rrLoginSMS
	r.smsErr = ""
	r.smsInfo = ""
	r.qrErr = ""
}

func (a *app) rrCloseLogin() {
	r := a.rr
	if r == nil {
		return
	}
	r.loginOpen = false
	a.rrStopQR()
	a.rrStopSMSCountdown()
	a.rrCloseCaptcha()
	a.rrCloseWebLogin()
	r.smsSending = false
	r.smsLoggingIn = false
}

func (a *app) rrStopQR() {
	r := a.rr
	if r == nil {
		return
	}
	r.qrGen++
	if r.qrCancel != nil {
		r.qrCancel()
		r.qrCancel = nil
	}
	r.qrLoading = false
}

func (a *app) rrStartQR() {
	r := a.rr
	if r == nil || r.svc == nil {
		return
	}
	a.rrStopQR()
	ctx, cancel := context.WithCancel(context.Background())
	r.qrCancel = cancel
	r.qrGen++
	gen := r.qrGen
	r.qrLoading = true
	r.qrErr = ""
	r.qrMark = ""
	r.qrBmp = nil
	r.qrStatus = rr.QRWaiting
	r.qrMsg = "Generating login QR code…"
	svc := r.svc
	overrideInterval := r.qrPollInterval

	go func() {
		gctx, gcancel := context.WithTimeout(ctx, rrRequestTimeout)
		qr, err := svc.QRStart(gctx)
		gcancel()
		var bmp *ui.Bitmap
		if err == nil && qr.Content != "" {
			if pngBytes, perr := qrcode.Encode(qr.Content, qrcode.High, 256); perr == nil {
				if decoded, derr := ui.DecodeBitmap(pngBytes); derr == nil {
					bmp = decoded
				}
			}
		}
		a.post(func() {
			if a.rr != r || r.qrGen != gen || !r.loginOpen {
				return
			}
			r.qrLoading = false
			if err != nil {
				r.qrErr = err.Error()
				r.qrMsg = ""
				return
			}
			r.qrMark = qr.Mark
			r.qrBmp = bmp
			r.qrStatus = rr.QRWaiting
			r.qrMsg = "Waiting for confirmation from the Renren Video Android app…"
		})
		if err != nil {
			return
		}

		pollInterval := overrideInterval
		if pollInterval <= 0 {
			pollInterval = rrQRPollInterval
		}
		tk := time.NewTicker(pollInterval)
		defer tk.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tk.C:
			}
			pctx, pcancel := context.WithTimeout(ctx, 12*time.Second)
			res, perr := svc.QRPoll(pctx, qr.Mark)
			pcancel()
			if ctx.Err() != nil {
				return
			}
			if perr != nil {
				if errors.Is(perr, rr.ErrQRExpired) {
					res = rr.QRPollResult{Status: rr.QRExpired, Message: "QR code expired. Click to refresh"}
				} else {
					continue
				}
			}
			done := res.Status == rr.QRExpired || res.Status == rr.QRSuccess
			a.post(func() {
				if a.rr != r || r.qrGen != gen || !r.loginOpen {
					return
				}
				r.qrStatus = res.Status
				if res.Message != "" {
					r.qrMsg = res.Message
				}
				if res.Status == rr.QRSuccess {
					a.rrOnLoginSuccess(res.Account)
				}
			})
			if done {
				return
			}
		}
	}()
}

// --- Native SMS login + embedded Shumei slider captcha ---

func rrCleanMobile(raw string) string {
	var b strings.Builder
	b.Grow(len(raw))
	for i := 0; i < len(raw); i++ {
		if ch := raw[i]; ch >= '0' && ch <= '9' {
			b.WriteByte(ch)
		}
	}
	s := b.String()
	if len(s) == 13 && strings.HasPrefix(s, "86") {
		s = s[2:]
	}
	return s
}

func rrValidMobile(mobile string) bool {
	return len(mobile) == 11 && mobile[0] == '1'
}

func rrCleanSMSCode(raw string) string {
	var b strings.Builder
	b.Grow(len(raw))
	for i := 0; i < len(raw); i++ {
		if ch := raw[i]; ch >= '0' && ch <= '9' {
			b.WriteByte(ch)
		}
	}
	return b.String()
}

func (a *app) rrStopSMSCountdown() {
	r := a.rr
	if r == nil {
		return
	}
	r.smsTimerGen++
	if r.smsTimer != nil {
		r.smsTimer.Stop()
		r.smsTimer = nil
	}
	r.smsCountdown = 0
}

func (a *app) rrStartSMSCountdown(sec int) {
	r := a.rr
	if r == nil || sec <= 0 {
		return
	}
	a.rrStopSMSCountdown()
	r.smsCountdown = sec
	gen := r.smsTimerGen
	var schedule func()
	schedule = func() {
		r.smsTimer = time.AfterFunc(time.Second, func() {
			a.post(func() {
				if a.rr != r || r.smsTimerGen != gen || !r.loginOpen {
					return
				}
				r.smsCountdown--
				if r.smsCountdown <= 0 {
					r.smsCountdown = 0
					r.smsTimer = nil
					return
				}
				schedule()
			})
		})
	}
	schedule()
}

func (a *app) rrSendSMS(rid string) {
	r := a.rr
	if r == nil || r.svc == nil || r.smsSending {
		return
	}
	if rid == "" && r.smsCountdown > 0 {
		return
	}
	mobile := rrCleanMobile(r.mobileDraft)
	if !rrValidMobile(mobile) {
		r.smsErr = "Enter a valid 11-digit mainland China phone number"
		r.smsInfo = ""
		return
	}
	r.mobileDraft = mobile
	r.smsSending = true
	r.smsErr = ""
	if rid != "" {
		r.smsInfo = "Slider passed. Sending code…"
	} else {
		r.smsInfo = "Sending SMS code…"
	}
	svc := r.svc

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), rrRequestTimeout)
		err := svc.SendSMSCode(ctx, mobile, rid)
		cancel()
		a.post(func() {
			if a.rr != r || !r.loginOpen {
				return
			}
			r.smsSending = false
			switch {
			case err == nil:
				a.rrCloseCaptcha()
				r.smsErr = ""
				r.smsInfo = "Code sent. Check your SMS"
				a.rrStartSMSCountdown(rrSMSCountdownSeconds)
				a.toast = "SMS code sent"
			case errors.Is(err, rr.ErrCaptchaRequired):
				r.smsErr = ""
				r.smsInfo = "Finish the security slider below; the SMS is sent automatically once passed"
				a.rrOpenCaptcha()
			case errors.Is(err, rr.ErrCaptchaInvalid):
				r.smsErr = "Security check failed. Please slide to verify again"
				r.smsInfo = ""
				a.rrOpenCaptcha()
			default:
				r.smsErr = err.Error()
				r.smsInfo = ""
			}
		})
	}()
}

func (a *app) rrSubmitSMSLogin() {
	r := a.rr
	if r == nil || r.svc == nil || r.smsLoggingIn {
		return
	}
	mobile := rrCleanMobile(r.mobileDraft)
	if !rrValidMobile(mobile) {
		r.smsErr = "Enter a valid 11-digit mainland China phone number"
		return
	}
	code := rrCleanSMSCode(r.smsCodeDraft)
	if len(code) < 4 || len(code) > 8 {
		r.smsErr = "Enter the SMS code"
		return
	}
	r.mobileDraft = mobile
	r.smsCodeDraft = code
	r.smsLoggingIn = true
	r.smsErr = ""
	svc := r.svc

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), rrRequestTimeout)
		acc, err := svc.LoginWithSMS(ctx, mobile, code)
		cancel()
		a.post(func() {
			if a.rr != r {
				return
			}
			r.smsLoggingIn = false
			if err != nil {
				r.smsErr = err.Error()
				return
			}
			r.mobileDraft = ""
			r.smsCodeDraft = ""
			r.smsErr = ""
			r.smsInfo = ""
			a.rrOnLoginSuccess(acc)
		})
	}()
}

func rrWebViewPageOptions() mygo.PageOptions {
	opts := mygo.PageOptions{}
	if runtime.GOOS == "darwin" {
		opts.UserAgentSuffix = safariUA
	}
	return opts
}

// rrShumeiHTML hosts Shumei's official interactive embed slider inside the login
// dialog so the human user completes verification directly when SMS requires it.
func rrShumeiHTML(dark bool) string {
	bg := "#ffffff"
	fg := "#555a66"
	if dark {
		bg = "#1b1c23"
		fg = "#b2b6c2"
	}
	return `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<style>
  html, body {
    margin: 0;
    padding: 0;
    width: 100%;
    height: 100%;
    overflow: hidden;
    background: ` + bg + `;
    color: ` + fg + `;
    font-family: -apple-system, BlinkMacSystemFont, "PingFang SC", "Microsoft YaHei", sans-serif;
    display: flex;
    align-items: center;
    justify-content: center;
  }
  #wrap {
    width: 300px;
    min-height: 210px;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
  }
  #hint {
    font-size: 12px;
    opacity: 0.78;
    text-align: center;
    padding: 12px 0;
  }
  #shumeis {
    width: 300px;
  }
</style>
</head>
<body>
<div id="wrap">
  <div id="hint">Loading security slider…</div>
  <div id="shumeis"></div>
</div>
<script>
(function () {
  window.__rrCaptchaResult = "";
  function report(obj) {
    try { window.__rrCaptchaResult = JSON.stringify(obj); } catch (e) {}
  }
  function makeUUID() {
    var chars = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz";
    var out = "";
    var arr = new Uint8Array(32);
    if (window.crypto && window.crypto.getRandomValues) {
      window.crypto.getRandomValues(arr);
      for (var i = 0; i < 32; i++) out += chars[arr[i] % chars.length];
    } else {
      for (var i = 0; i < 32; i++) out += chars[Math.floor(Math.random() * chars.length)];
    }
    return out;
  }
  function mount() {
    if (typeof window.initSMCaptcha !== "function") {
      report({ err: "Security check component failed to load. You can use in-app web login instead" });
      return;
    }
    try {
      window.initSMCaptcha({
        organization: "j3f8txRjLqjmexEDzGph",
        appId: "web_applet",
        product: "embed",
        appendTo: "shumeis",
        width: 300,
        captchaUuid: makeUUID()
      }, function (instance) {
        if (!instance) {
          report({ err: "Security check failed to initialize. Click refresh to retry" });
          return;
        }
        if (typeof instance.onReady === "function") {
          instance.onReady(function () {
            var h = document.getElementById("hint");
            if (h) h.style.display = "none";
          });
        }
        if (typeof instance.onSuccess === "function") {
          instance.onSuccess(function (data) {
            if (data && data.pass && data.rid) {
              report({ rid: String(data.rid) });
            }
          });
        }
        if (typeof instance.onError === "function") {
          instance.onError(function (err) {
            var msg = (err && (err.message || err.msg)) ? String(err.message || err.msg) : "Security check failed to load";
            report({ err: msg });
          });
        }
      });
    } catch (e) {
      report({ err: (e && e.message) ? String(e.message) : "Security check initialization error" });
    }
  }
  var s = document.createElement("script");
  s.src = "https://castatic.fengkongcloud.cn/pr/v1.0.4/smcp.min.js";
  s.async = true;
  s.onload = mount;
  s.onerror = function () {
    report({ err: "Cannot load the security check component. Check your network or use in-app web login" });
  };
  document.head.appendChild(s);
})();
</script>
</body>
</html>`
}

func (a *app) rrCloseCaptcha() {
	r := a.rr
	if r == nil {
		return
	}
	r.captchaOpen = false
	r.captchaErr = ""
	r.captchaGen++
	if r.captchaCancel != nil {
		r.captchaCancel()
		r.captchaCancel = nil
	}
	if r.captchaWeb != nil {
		r.captchaWeb.Destroy()
		r.captchaWeb = nil
	}
}

func (a *app) rrOpenCaptcha() {
	r := a.rr
	if r == nil {
		return
	}
	a.rrCloseCaptcha()
	r.captchaOpen = true
	r.captchaErr = ""
	if a.win == nil {
		return
	}
	v, err := a.win.NewWebView(mygo.WebViewOptions{
		URL:  "about:blank",
		Page: rrWebViewPageOptions(),
	})
	if err != nil {
		r.captchaErr = "Cannot open the security slider: " + err.Error()
		return
	}
	v.Page().SetAudioMuted(true)
	_ = v.SetBackgroundColor(onOff(pal.dark, "#1b1c23", "#ffffff"))
	v.Page().LoadHTML(rrShumeiHTML(pal.dark), rr.DefaultWebReferer)

	ctx, cancel := context.WithCancel(context.Background())
	r.captchaWeb = v
	r.captchaCancel = cancel
	r.captchaGen++
	gen := r.captchaGen

	go func() {
		tk := time.NewTicker(rrCaptchaPollInterval)
		defer tk.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tk.C:
			}
			if v.IsDestroyed() {
				return
			}
			ectx, ecancel := context.WithTimeout(ctx, 2*time.Second)
			val, eerr := v.Page().EvalContext(ectx, `return window.__rrCaptchaResult || ""`)
			ecancel()
			if ctx.Err() != nil {
				return
			}
			if eerr != nil {
				continue
			}
			raw, _ := val.(string)
			raw = strings.TrimSpace(raw)
			if raw == "" {
				continue
			}
			var res struct {
				RID string `json:"rid"`
				Err string `json:"err"`
			}
			if json.Unmarshal([]byte(raw), &res) != nil {
				continue
			}
			if res.RID != "" {
				rid := strings.TrimSpace(res.RID)
				a.post(func() {
					if a.rr != r || r.captchaGen != gen || !r.loginOpen {
						return
					}
					a.rrCloseCaptcha()
					a.rrSendSMS(rid)
				})
				return
			}
			if res.Err != "" {
				errMsg := res.Err
				a.post(func() {
					if a.rr != r || r.captchaGen != gen || !r.loginOpen {
						return
					}
					r.captchaErr = errMsg
				})
				return
			}
		}
	}()
}

// --- Zero-copy-paste in-app WebView login fallback ---

// rrExtractWebToken extracts the raw auth token from mh.yichengwlkj.com's
// localStorage "token" value (JSON {"value": "...", "exp": <ms>} or raw string).
func rrExtractWebToken(raw string) string {
	return rrExtractWebTokenAt(raw, time.Now())
}

func rrExtractWebTokenAt(raw string, now time.Time) string {
	s := strings.TrimSpace(raw)
	if s == "" || s == "null" || s == "undefined" {
		return ""
	}
	if strings.HasPrefix(s, "{") {
		var box struct {
			Value string `json:"value"`
			Token string `json:"token"`
			Exp   int64  `json:"exp"`
		}
		if json.Unmarshal([]byte(s), &box) == nil {
			if box.Exp > 0 && now.UnixMilli() > box.Exp {
				return ""
			}
			s = rrFirstNonEmpty(box.Value, box.Token)
		}
	}
	s = strings.Trim(strings.TrimSpace(s), `"'`)
	if len(s) > 7 && strings.EqualFold(s[:7], "bearer ") {
		s = strings.TrimSpace(s[7:])
	}
	return strings.Trim(strings.TrimSpace(s), `"'`)
}

func (a *app) rrCloseWebLogin() {
	r := a.rr
	if r == nil {
		return
	}
	r.webLoginGen++
	if r.webLoginCancel != nil {
		r.webLoginCancel()
		r.webLoginCancel = nil
	}
	if r.webLogin != nil {
		r.webLogin.Destroy()
		r.webLogin = nil
	}
	r.webLoginSaving = false
	r.webLoginErr = ""
	r.webLoginStatus = ""
}

func (a *app) rrOpenWebLogin() {
	r := a.rr
	if r == nil || r.svc == nil {
		return
	}
	a.rrStopQR()
	a.rrCloseCaptcha()
	a.rrCloseWebLogin()
	r.loginMode = rrLoginWeb
	r.webLoginStatus = "Finish logging in on the page below; it saves automatically on success"
	r.webLoginErr = ""
	if a.win == nil {
		return
	}
	v, err := a.win.NewWebView(mygo.WebViewOptions{
		URL:  rr.WebLoginURL,
		Page: rrWebViewPageOptions(),
	})
	if err != nil {
		r.webLoginErr = "Cannot open the in-app login page: " + err.Error()
		return
	}
	v.Page().SetAudioMuted(true)
	_ = v.SetBackgroundColor(onOff(pal.dark, "#1b1c23", "#ffffff"))

	ctx, cancel := context.WithCancel(context.Background())
	r.webLogin = v
	r.webLoginCancel = cancel
	r.webLoginGen++
	gen := r.webLoginGen
	svc := r.svc
	interval := r.webLoginPollInterval
	if interval <= 0 {
		interval = rrWebLoginPollInterval
	}

	go func() {
		tk := time.NewTicker(interval)
		defer tk.Stop()
		clearedStale := false
		lastFailedTok := ""
		for {
			select {
			case <-ctx.Done():
				return
			case <-tk.C:
			}
			if v.IsDestroyed() {
				return
			}
			p := v.Page()
			curURL := p.URL()
			if !strings.HasPrefix(curURL, "https://mh.yichengwlkj.com") || p.IsLoading() {
				continue
			}
			if !clearedStale {
				ectx, ecancel := context.WithTimeout(ctx, 2*time.Second)
				val, eerr := p.EvalContext(ectx, `
if (localStorage.getItem("token") || sessionStorage.getItem("token")) {
  localStorage.removeItem("token");
  sessionStorage.removeItem("token");
  location.reload();
  return "reloaded";
}
return "clean";`)
				ecancel()
				if ctx.Err() != nil {
					return
				}
				if eerr != nil {
					continue
				}
				clearedStale = true
				if s, _ := val.(string); s == "reloaded" {
					continue
				}
			}

			ectx, ecancel := context.WithTimeout(ctx, 2*time.Second)
			val, eerr := p.EvalContext(ectx, `return localStorage.getItem("token") || sessionStorage.getItem("token") || ""`)
			ecancel()
			if ctx.Err() != nil {
				return
			}
			if eerr != nil {
				continue
			}
			raw, _ := val.(string)
			tok := rrExtractWebToken(raw)
			if tok == "" || tok == lastFailedTok {
				continue
			}

			a.post(func() {
				if a.rr != r || r.webLoginGen != gen || !r.loginOpen {
					return
				}
				r.webLoginSaving = true
				r.webLoginErr = ""
				r.webLoginStatus = "Login detected. Syncing account…"
			})

			sctx, scancel := context.WithTimeout(ctx, rrRequestTimeout)
			acc, serr := svc.SaveToken(sctx, tok)
			scancel()
			if ctx.Err() != nil {
				return
			}
			if serr != nil {
				lastFailedTok = tok
				cctx, ccancel := context.WithTimeout(ctx, 2*time.Second)
				_, _ = p.EvalContext(cctx, `localStorage.removeItem("token"); sessionStorage.removeItem("token"); return ""`)
				ccancel()
				errMsg := serr.Error()
				a.post(func() {
					if a.rr != r || r.webLoginGen != gen || !r.loginOpen {
						return
					}
					r.webLoginSaving = false
					r.webLoginErr = errMsg
					r.webLoginStatus = "Sync failed. Please log in again below"
				})
				continue
			}

			a.post(func() {
				if a.rr != r || r.webLoginGen != gen || !r.loginOpen {
					return
				}
				a.rrOnLoginSuccess(acc)
			})
			return
		}
	}()
}

// --- Shared login completion & logout ---

func (a *app) rrOnLoginSuccess(acc rr.Account) {
	r := a.rr
	if r == nil {
		return
	}
	r.authChecked = true
	r.signedIn = true
	r.account = acc
	a.rrCloseLogin()
	name := rrFirstNonEmpty(acc.Nickname, "Ready")
	a.toast = "Logged in to Renren Video: " + name
	r.resetMine()
	if len(r.stack) == 0 && r.root == rrRootMine {
		a.rrEnsureMineLoaded()
	}
	if top := r.top(); top != nil && top.kind == rrPagePlayer && r.player != nil {
		rp := r.player
		a.rrOpenDramaAt(rp.drama, rp.currentEpisodeSID(), rp.currentEpisodeNo(), rp.currentPos())
	}
}

func (a *app) rrLogout() {
	r := a.rr
	if r == nil || r.svc == nil || r.logoutBusy {
		return
	}
	r.logoutBusy = true
	svc := r.svc
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), rrRequestTimeout)
		_ = svc.Logout(ctx)
		cancel()
		a.post(func() {
			if a.rr != r {
				return
			}
			r.logoutBusy = false
			r.signedIn = false
			r.account = rr.Account{}
			r.accountOpen = false
			r.resetMine()
			a.toast = "Logged out of Renren Video account"
		})
	}()
}

func (a *app) rrModalOpen() bool {
	if a.mode != modeRenren || a.rr == nil {
		return false
	}
	return a.rr.loginOpen || a.rr.accountOpen
}

// --- Login & account modal views ---

// rrLoginDialog renders the Renren Video login modal: native SMS verification
// (with inline Shumei slider when triggered), Android App QR scan, and an
// automatic in-app WebView login fallback with zero copy-paste.
func (a *app) rrLoginDialog(c *ui.Context) {
	r := a.rr
	if a.mode != modeRenren || r == nil || !r.loginOpen {
		return
	}
	open := r.loginOpen
	ui.DialogBase(c.Key("rr-login"), &open, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, 0.56))
		if r.loginMode == rrLoginWeb {
			w, h := c.Size()
			panel.Width(min(880, w-48)).Height(min(640, h-48)).Radius(16).Clip().
				Background(pal.popover).Border(1, pal.popoverBd).
				Shadow(0, 20, 48, -12, pal.cardShadow).Label("Log in to Renren Video")
			dlgTheme := *c.Theme()
			dlgTheme.Background = pal.popover
			ui.Themed(c, &dlgTheme).Fill().Background(ui.Transparent).Children(func() {
				ui.Row(c.Key("rr-weblogin-bar")).FillWidth().Height(52).PaddingX(16).Gap(10).AlignItems(ui.Center).Children(func() {
					backBtn := ui.ButtonBase(c.Key("rr-weblogin-back")).Height(30).PaddingX(10).Radius(8).
						Center().Gap(4).FocusRing(false).Label("Back to phone login")
					backBtn.Background(onOff(backBtn.Hovered(), pal.pillHoverBg, pal.pillBg)).Border(1, pal.pillBorder)
					backBtn.Children(func() {
						ui.Icon(c, iconBack).Size(13, 13).TextColor(pal.text)
						ui.Text(c, "Back").FontSize(12).FontWeight(500).TextColor(pal.text).SingleLine()
					})
					if backBtn.Clicked() {
						a.rrCloseWebLogin()
						r.loginMode = rrLoginSMS
					}

					status := r.webLoginStatus
					statusColor := pal.strong
					if r.webLoginErr != "" {
						status = r.webLoginErr
						statusColor = pal.accent
					} else if status == "" {
						status = "Finish logging in on the page below; it saves automatically on success"
					}
					ui.Text(c, status).FontSize(13).FontWeight(600).TextColor(statusColor).SingleLine().Grow(1).Shrink(1).MinWidth(0)

					if r.webLogin != nil && ui.Button(c.Key("rr-weblogin-reload"), "Refresh").Disabled(r.webLoginSaving).Clicked() {
						r.webLoginErr = ""
						r.webLogin.Page().Reload()
					}
					if iconButton(c.Key("rr-weblogin-close"), iconClose, 16, pal.muted, "Close").Clicked() {
						open = false
					}
				})
				ui.Box(c).FillWidth().Height(1).Background(pal.hairline)
				if r.webLogin != nil {
					ui.WebView(c.Key("rr-web-login-view"), r.webLogin).Grow(1)
				} else {
					ui.Column(c).Grow(1).Center().Padding(24).Gap(8).Children(func() {
						msg := rrFirstNonEmpty(r.webLoginErr, "Preparing the in-app login page…")
						ui.Text(c, msg).FontSize(13).TextColor(pal.muted).TextAlign(ui.Center)
					})
				}
			})
			return
		}

		panel.Width(404).Padding(22, 24).Gap(14).Radius(18).
			AlignItems(ui.Center).Background(pal.popover).Border(1, pal.popoverBd).
			Shadow(0, 20, 48, -12, pal.cardShadow).Label("Log in to Renren Video")
		dlgTheme := *c.Theme()
		dlgTheme.Background = pal.popover
		ui.Themed(c, &dlgTheme).FillWidth().AlignItems(ui.Center).Gap(14).Background(ui.Transparent).Children(func() {
			// Header
			ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Grow(1).Children(func() {
					if bmp := a.brandLogo(); bmp != nil {
						ui.Image(c, bmp).Size(22, 22).Radius(6).Fit(ui.Cover)
					}
					ui.Text(c, "Log in to Renren Video").FontSize(15.5).FontWeight(700).TextColor(pal.strong)
				})
				if iconButton(c.Key("rr-login-close"), iconClose, 16, pal.muted, "Close").Clicked() {
					open = false
				}
			})

			// Mode switcher: native SMS login (default) vs Android QR scan
			ui.Row(c.Key("rr-login-tabs")).FillWidth().Padding(3).Gap(4).Radius(10).
				Background(pal.hover).Border(1, pal.hairline).Children(func() {
				seg := func(key, label string, active bool) bool {
					btn := ui.ButtonBase(c.Key(key)).Grow(1).Basis(0).Height(30).Radius(8).
						Center().FocusRing(false).Label(label)
					if active {
						btn.Background(pal.popover).Border(1, pal.hairline)
					} else if btn.Hovered() {
						btn.Background(pal.press)
					}
					btn.Children(func() {
						ui.Text(c, label).FontSize(12.5).FontWeight(onOff(active, 600, 500)).
							TextColor(onOff(active, pal.accent, pal.muted)).SingleLine()
					})
					return btn.Clicked()
				}
				if seg("rr-tab-sms", "Phone login", r.loginMode == rrLoginSMS) && r.loginMode != rrLoginSMS {
					a.rrStopQR()
					r.loginMode = rrLoginSMS
					r.smsErr = ""
				}
				if seg("rr-tab-qr", "Android QR login", r.loginMode == rrLoginQR) && r.loginMode != rrLoginQR {
					a.rrCloseCaptcha()
					r.loginMode = rrLoginQR
					if (r.qrBmp == nil && !r.qrLoading) || r.qrStatus == rr.QRExpired {
						a.rrStartQR()
					}
				}
			})

			if r.loginMode == rrLoginQR {
				a.rrLoginQRBody(c, r, &open)
				return
			}
			a.rrLoginSMSBody(c, r)
		})
	})
	if !open {
		a.rrCloseLogin()
	}
}

func (a *app) rrLoginSMSBody(c *ui.Context, r *rrApp) {
	ui.Text(c, "Log in to unlock HD quality, sync cloud watch history and favorites").
		FontSize(12).TextColor(pal.muted).TextAlign(ui.Center)

	ui.Column(c.Key("rr-sms-form")).FillWidth().Gap(10).Children(func() {
		// Mobile row
		ui.Row(c.Key("rr-sms-mobile-row")).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Row(c).Height(38).PaddingX(11).Radius(8).Center().
				Background(pal.hover).Border(1, pal.hairline).Children(func() {
				ui.Text(c, "+86").FontSize(13).FontWeight(600).TextColor(pal.text)
			})
			in := ui.TextInput(c.Key("rr-sms-mobile"), &r.mobileDraft).Bind(&r.mobileBox).
				Grow(1).Height(38).Placeholder("Enter an 11-digit phone number").Label("Phone number")
			if in.Submitted() {
				if strings.TrimSpace(r.smsCodeDraft) != "" {
					a.rrSubmitSMSLogin()
				} else {
					a.rrSendSMS("")
				}
			}
		})

		// Code row + send button
		ui.Row(c.Key("rr-sms-code-row")).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			in := ui.TextInput(c.Key("rr-sms-code"), &r.smsCodeDraft).Bind(&r.smsCodeBox).
				Grow(1).Height(38).Placeholder("Enter the SMS code").Label("SMS code")
			if in.Submitted() {
				a.rrSubmitSMSLogin()
			}
			sendLabel := "Get code"
			if r.smsSending {
				sendLabel = "Sending…"
			} else if r.smsCountdown > 0 {
				sendLabel = fmt.Sprintf("Retry in %ds", r.smsCountdown)
			}
			sendDisabled := r.smsSending || r.smsCountdown > 0 || r.smsLoggingIn
			sendBtn := ui.ButtonBase(c.Key("rr-sms-send")).Width(112).Height(38).Radius(8).
				Center().FocusRing(false).Disabled(sendDisabled).Label(sendLabel)
			sendBtn.Background(onOff(sendBtn.Hovered() && !sendDisabled, pal.pillHoverBg, pal.pillBg)).
				Border(1, pal.pillBorder)
			sendBtn.Children(func() {
				col := onOff(sendDisabled, pal.faint, pal.accent)
				ui.Text(c, sendLabel).FontSize(12.5).FontWeight(600).TextColor(col).SingleLine()
			})
			if sendBtn.Clicked() {
				a.rrSendSMS("")
			}
		})

		// Inline Shumei slider verification (appears only when server requests it)
		if r.captchaOpen {
			ui.Column(c.Key("rr-captcha-box")).FillWidth().Padding(10).Gap(8).Radius(12).
				AlignItems(ui.Center).Background(pal.hover).Border(1, pal.hairline).Children(func() {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
					ui.Text(c, "Security slider verification").FontSize(12).FontWeight(600).TextColor(pal.text).Grow(1)
					reloadBtn := ui.ButtonBase(c.Key("rr-captcha-reload")).Height(24).PaddingX(8).Radius(6).
						Center().FocusRing(false).Label("Refresh slider")
					reloadBtn.Background(onOff(reloadBtn.Hovered(), pal.press, ui.Transparent))
					reloadBtn.Children(func() {
						ui.Text(c, "Refresh slider").FontSize(11.5).FontWeight(500).TextColor(pal.accent)
					})
					if reloadBtn.Clicked() {
						a.rrOpenCaptcha()
					}
				})
				switch {
				case r.captchaErr != "":
					ui.Column(c).FillWidth().Padding(14, 8).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Text(c, r.captchaErr).FontSize(12).TextColor(pal.accent).TextAlign(ui.Center).MaxLines(3)
						if ui.Button(c.Key("rr-captcha-retry"), "Reload slider").Clicked() {
							a.rrOpenCaptcha()
						}
					})
				case r.captchaWeb != nil:
					ui.WebView(c.Key("rr-captcha-web"), r.captchaWeb).Size(328, 248).Radius(8)
				default:
					ui.Text(c, "Please complete the security slider…").FontSize(12).TextColor(pal.muted).TextAlign(ui.Center)
				}
			})
		}

		if r.smsErr != "" {
			ui.Text(c, r.smsErr).FontSize(12).TextColor(pal.accent).MaxLines(3)
		} else if r.smsInfo != "" {
			ui.Text(c, r.smsInfo).FontSize(12).TextColor(pal.muted).MaxLines(2)
		}

		submitLabel := onOff(r.smsLoggingIn, "Logging in…", "Log in")
		submitBtn := ui.ButtonBase(c.Key("rr-sms-submit")).FillWidth().Height(40).Radius(10).
			Center().FocusRing(false).Disabled(r.smsLoggingIn).Label(submitLabel)
		submitBtn.Background(onOff(submitBtn.Hovered() && !r.smsLoggingIn, pal.accent.Alpha(0.88), pal.accent))
		submitBtn.Children(func() {
			ui.Text(c, submitLabel).FontSize(13.5).FontWeight(600).TextColor(white)
		})
		if submitBtn.Clicked() {
			a.rrSubmitSMSLogin()
		}
	})

	ui.Row(c.Key("rr-web-fallback-row")).Gap(4).AlignItems(ui.Center).Children(func() {
		ui.Text(c, "Not receiving SMS or slider acting up?").FontSize(11.5).TextColor(pal.faint)
		link := ui.ButtonBase(c.Key("rr-open-weblogin")).Padding(2, 4).Radius(6).FocusRing(false).Label("In-app web login")
		if link.Hovered() {
			link.Background(pal.hover)
		}
		link.Children(func() {
			ui.Text(c, "In-app web login").FontSize(11.5).FontWeight(600).TextColor(pal.accent)
		})
		if link.Clicked() {
			a.rrOpenWebLogin()
		}
	})
}

func (a *app) rrLoginQRBody(c *ui.Context, r *rrApp, open *bool) {
	ui.Text(c, "Scan with the Renren Video Android app on the \"Me\" page to log in").
		FontSize(13).FontWeight(600).TextColor(pal.text).TextAlign(ui.Center)
	ui.Text(c, "Log in to unlock higher quality, sync cloud watch history and favorites").
		FontSize(11.5).TextColor(pal.muted).TextAlign(ui.Center)

	// Crisp white QR frame with quiet zone
	ui.Box(c.Key("rr-qr-frame")).Size(216, 216).Padding(12).Radius(14).
		Background(white).Border(1, pal.hairline).Center().Children(func() {
		switch {
		case r.qrLoading:
			ui.Text(c, "Generating QR code…").FontSize(12.5).TextColor(ui.Hex("#555a66"))
		case r.qrErr != "":
			ui.Column(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, r.qrErr).FontSize(12).TextColor(pal.accent).TextAlign(ui.Center).MaxLines(3)
				if ui.Button(c.Key("rr-qr-retry"), "Get again").Clicked() {
					a.rrStartQR()
				}
			})
		case r.qrBmp != nil:
			ui.Image(c, r.qrBmp).Size(192, 192).Fit(ui.Contain)
			if r.qrStatus == rr.QRExpired {
				ui.Column(c.Key("rr-qr-expired")).Absolute().Top(0).Left(0).Right(0).Bottom(0).
					Background(ui.RGBA(0, 0, 0, 0.74)).Center().Gap(10).Children(func() {
					ui.Text(c, "QR code expired").FontSize(13).FontWeight(600).TextColor(white)
					if ui.Button(c.Key("rr-qr-refresh"), "Click to refresh").Clicked() {
						a.rrStartQR()
					}
				})
			}
		default:
			ui.Text(c, "QR code preparing…").FontSize(12.5).TextColor(ui.Hex("#555a66"))
		}
	})

	if r.qrMsg != "" {
		col := pal.muted
		weight := 500
		if r.qrStatus == rr.QRExpired {
			col = ui.Hex("#ff9f43")
			weight = 600
		}
		ui.Text(c, r.qrMsg).FontSize(12.5).FontWeight(weight).TextColor(col).TextAlign(ui.Center)
	}

	ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
		if ui.Button(c.Key("rr-qr-reload"), "Refresh QR code").Disabled(r.qrLoading).Clicked() {
			a.rrStartQR()
		}
		if ui.Button(c.Key("rr-qr-cancel"), "Cancel").Clicked() {
			*open = false
		}
	})

	ui.Text(c, "On iOS or without the Android app? Switch to \"Phone login\" above").
		FontSize(11).TextColor(pal.faint).TextAlign(ui.Center)
}

// rrAccountDialog shows the signed-in Renren Video profile, VIP status, library
// shortcuts, and logout action.
func (a *app) rrAccountDialog(c *ui.Context) {
	r := a.rr
	if a.mode != modeRenren || r == nil || !r.accountOpen {
		return
	}
	acc := r.account
	ui.DialogBase(c.Key("rr-acc"), &r.accountOpen, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, 0.45))
		panel.Width(332).Padding(20, 22).Gap(14).Radius(16).
			AlignItems(ui.Stretch).Background(pal.popover).Border(1, pal.popoverBd).
			Shadow(0, 18, 44, -10, pal.cardShadow).Label("Renren Video account")
		dlgTheme := *c.Theme()
		dlgTheme.Background = pal.popover
		ui.Themed(c, &dlgTheme).FillWidth().AlignItems(ui.Stretch).Gap(14).Background(ui.Transparent).Children(func() {
			ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
				a.rrAvatar(c, r, acc.Avatar, acc.Nickname, 48)
				ui.Column(c).Gap(4).Grow(1).Shrink(1).MinWidth(0).Children(func() {
					ui.Text(c, rrFirstNonEmpty(acc.Nickname, "Renren Video user")).FontSize(15.5).FontWeight(700).TextColor(pal.strong).SingleLine()
					ui.Row(c).Wrap().Gap(6).AlignItems(ui.Center).Children(func() {
						if acc.Level > 0 {
							ui.Row(c).Height(18).PaddingX(6).Radius(4).AlignItems(ui.Center).Background(pal.hover).Children(func() {
								ui.Text(c, fmt.Sprintf("LV%d", acc.Level)).FontSize(10.5).FontWeight(700).TextColor(pal.text)
							})
						}
						if acc.IsVIP {
							vipTxt := "VIP member"
							if !acc.VIPEndAt.IsZero() {
								vipTxt = "VIP · until " + acc.VIPEndAt.Format("2006-01-02")
							}
							ui.Row(c).Height(18).PaddingX(6).Radius(4).AlignItems(ui.Center).Background(pal.accent.Alpha(0.16)).Children(func() {
								ui.Text(c, vipTxt).FontSize(10.5).FontWeight(600).TextColor(pal.accent).SingleLine()
							})
						} else {
							ui.Row(c).Height(18).PaddingX(6).Radius(4).AlignItems(ui.Center).Background(pal.hover).Children(func() {
								ui.Text(c, "Regular user").FontSize(10.5).FontWeight(500).TextColor(pal.muted).SingleLine()
							})
						}
					})
				})
				if iconButton(c.Key("rr-acc-close"), iconClose, 16, pal.muted, "Close").Clicked() {
					r.accountOpen = false
				}
			})

			if acc.ID != "" || acc.Mobile != "" {
				var meta []string
				if acc.ID != "" {
					meta = append(meta, "ID "+acc.ID)
				}
				if acc.Mobile != "" {
					meta = append(meta, acc.Mobile)
				}
				ui.Text(c, strings.Join(meta, " · ")).FontSize(12).TextColor(pal.faint).SingleLine()
			}

			ui.Box(c).Height(1).Background(pal.hairline)

			// Quick links to watch history & favorites
			ui.Row(c.Key("rr-acc-links")).Gap(8).Children(func() {
				quickBtn := func(key string, icon *ui.SVG, label string) bool {
					b := ui.ButtonBase(c.Key(key)).Grow(1).Basis(0).Height(36).Radius(10).
						Center().Gap(6).FocusRing(false).Label(label)
					b.Background(onOff(b.Hovered(), pal.pillHoverBg, pal.pillBg)).Border(1, pal.pillBorder)
					b.Children(func() {
						ui.Icon(c, icon).Size(14, 14).TextColor(onOff(b.Hovered(), pal.accent, pal.text))
						ui.Text(c, label).FontSize(12.5).FontWeight(600).TextColor(onOff(b.Hovered(), pal.accent, pal.text)).SingleLine()
					})
					return b.Clicked()
				}
				if quickBtn("rr-acc-hist", iconHistory, "Watch History") {
					r.accountOpen = false
					a.rrOpenMineTab(0)
				}
				if quickBtn("rr-acc-fav", iconHeart, "My favorites") {
					r.accountOpen = false
					a.rrOpenMineTab(1)
				}
			})

			ui.Row(c).Gap(10).Justify(ui.End).AlignItems(ui.Center).Children(func() {
				if ui.Button(c.Key("rr-acc-logout"), onOff(r.logoutBusy, "Logging out…", "Log out")).Disabled(r.logoutBusy).Clicked() {
					a.rrLogout()
				}
			})
		})
	})
}
