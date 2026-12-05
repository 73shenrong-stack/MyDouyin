package app

import (
	"context"
	"net/url"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	qrcode "github.com/skip2/go-qrcode"

	"douyin/internal/yt"
)

const ytDefaultPollInterval = 5 * time.Second

// openExternalBrowser opens rawURL in the user's default browser. On macOS it
// invokes /usr/bin/open so LaunchServices launch errors (such as a disabled
// default Safari in a sandboxed session) are detected and automatically fall
// back to installed Chromium/Firefox browsers instead of failing silently.
func openExternalBrowser(rawURL string) error {
	if runtime.GOOS != "darwin" {
		return mygo.Shell.OpenExternal(rawURL)
	}
	if _, err := exec.Command("/usr/bin/open", rawURL).CombinedOutput(); err == nil {
		return nil
	}
	for _, appName := range []string{"Google Chrome", "Arc", "Microsoft Edge", "Brave Browser", "Firefox", "ego lite"} {
		if _, err := exec.Command("/usr/bin/open", "-a", appName, rawURL).CombinedOutput(); err == nil {
			return nil
		}
	}
	return mygo.Shell.OpenExternal(rawURL)
}

// ytOpenLogin opens the zero-friction YouTube OAuth2 login modal (one-click
// browser activation + phone QR code) and requests a fresh device code.
func (a *app) ytOpenLogin() {
	y := a.ensureYT()
	if y == nil || y.svc == nil {
		return
	}
	y.accountOpen = false
	y.loginOpen = true
	a.ytStartDeviceAuth()
}

func (a *app) ytCloseLogin() {
	y := a.yt
	if y == nil {
		return
	}
	y.loginOpen = false
	y.authGen++
	if y.authCancel != nil {
		y.authCancel()
		y.authCancel = nil
	}
	y.authLoading = false
}

func (a *app) ytStartDeviceAuth() {
	y := a.yt
	if y == nil || y.svc == nil {
		return
	}
	if y.authCancel != nil {
		y.authCancel()
		y.authCancel = nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	y.authCancel = cancel
	y.authGen++
	gen := y.authGen
	y.authLoading = true
	y.authErr = ""
	y.authDeviceCode = ""
	y.authUserCode = ""
	y.authActivateURL = ""
	y.authQRBmp = nil
	y.authStatus = yt.DeviceAuthWaiting
	y.authMsg = "Requesting secure login authorization from Google…"
	y.authBrowserOpened = false
	svc := y.svc
	overrideInterval := y.authPollInterval

	go func() {
		gctx, gcancel := context.WithTimeout(ctx, ytRequestTimeout)
		code, err := svc.StartDeviceLogin(gctx)
		gcancel()
		var bmp *ui.Bitmap
		if err == nil && code.ActivateURL != "" {
			if pngBytes, perr := qrcode.Encode(code.ActivateURL, qrcode.Medium, 256); perr == nil {
				if decoded, derr := ui.DecodeBitmap(pngBytes); derr == nil {
					bmp = decoded
				}
			}
		}
		a.post(func() {
			if a.yt != y || y.authGen != gen || !y.loginOpen {
				return
			}
			y.authLoading = false
			if err != nil {
				y.authErr = err.Error()
				y.authMsg = ""
				return
			}
			y.authDeviceCode = code.DeviceCode
			y.authUserCode = code.UserCode
			y.authActivateURL = code.ActivateURL
			y.authQRBmp = bmp
			y.authStatus = yt.DeviceAuthWaiting
			y.authMsg = "Click the button above to confirm in the browser in one click, or scan with your phone to authorize"
		})
		if err != nil {
			return
		}

		interval := time.Duration(code.Interval) * time.Second
		if interval <= 0 {
			interval = ytDefaultPollInterval
		}
		if overrideInterval > 0 {
			interval = overrideInterval
		}
		a.ytPollDeviceAuth(ctx, y, gen, code.DeviceCode, interval)
	}()
}

func (a *app) ytPollDeviceAuth(ctx context.Context, y *ytApp, gen int, deviceCode string, interval time.Duration) {
	svc := y.svc
	if svc == nil {
		return
	}
	timer := time.NewTimer(interval)
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}

		pctx, pcancel := context.WithTimeout(ctx, 15*time.Second)
		res, err := svc.PollDeviceLogin(pctx, deviceCode)
		pcancel()
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			// Transient network glitch: keep polling until user cancels or expires.
			timer.Reset(interval)
			continue
		}

		stop := false
		a.post(func() {
			if a.yt != y || y.authGen != gen || !y.loginOpen {
				stop = true
				return
			}
			y.authStatus = res.Status
			switch res.Status {
			case yt.DeviceAuthWaiting, yt.DeviceAuthSlowDown:
				if y.authBrowserOpened {
					y.authMsg = "Authorization page opened in the browser. Logs in automatically after you click \"Continue → Allow\"…"
				} else if res.Message != "" {
					y.authMsg = res.Message
				}
			case yt.DeviceAuthExpired, yt.DeviceAuthDenied:
				y.authMsg = res.Message
				stop = true
			case yt.DeviceAuthSuccess:
				y.signedIn = true
				y.account = res.Account
				a.ytCloseLogin()
				a.toast = "YouTube logged in: " + ytFirstNonEmpty(res.Account.Name, "Ready")
				a.ytLoadHome(true)
				if y.root == ytRootSubs {
					a.ytLoadSubs(true)
				} else if y.root == ytRootMine {
					a.ytLoadMine(y.mineTab, true)
				}
				stop = true
			}
		})
		if stop || res.Status == yt.DeviceAuthSuccess || res.Status == yt.DeviceAuthExpired || res.Status == yt.DeviceAuthDenied {
			return
		}
		if res.Status == yt.DeviceAuthSlowDown {
			interval += 5 * time.Second
		}
		timer.Reset(interval)
	}
}

// ytLoginDialog renders the zero-friction YouTube OAuth2 login modal:
// one-click system browser activation (with pre-filled user_code) + phone QR scan.
func (a *app) ytLoginDialog(c *ui.Context) {
	y := a.yt
	if a.mode != modeYouTube || y == nil || !y.loginOpen {
		return
	}
	open := y.loginOpen
	ui.DialogBase(c.Key("yt-login-dlg"), &open, func(back, card ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, 0.56))
		card.Width(388).Padding(22, 24).Gap(14).Radius(18).
			AlignItems(ui.Center).Background(pal.popover).Border(1, pal.popoverBd).
			Shadow(0, 20, 48, -12, pal.cardShadow).Label("Log in to YouTube")
		dlgTheme := *c.Theme()
		dlgTheme.Background = pal.popover
		ui.Themed(c, &dlgTheme).FillWidth().AlignItems(ui.Center).Gap(14).Background(ui.Transparent).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Grow(1).Children(func() {
					if youtubeLogo != nil {
						ui.Image(c, youtubeLogo).Size(24, 24).Radius(6).Fit(ui.Cover)
					}
					ui.Text(c, "Log in to YouTube").FontSize(15.5).FontWeight(700).TextColor(pal.strong)
				})
				if iconButton(c.Key("yt-login-close"), iconClose, 16, pal.muted, "Close").Clicked() {
					open = false
				}
			})

			ui.Text(c, "After login, the personalized home page, channel subscriptions, watch history, Watch Later and likes sync automatically").
				FontSize(12).TextColor(pal.muted).TextAlign(ui.Center)

			// Primary one-click browser login button (opens pre-filled youtube.com/activate)
			ready := !y.authLoading && y.authErr == "" && y.authActivateURL != "" &&
				y.authStatus != yt.DeviceAuthExpired && y.authStatus != yt.DeviceAuthDenied
			openBtn := ui.ButtonBase(c.Key("yt-auth-open-browser")).FillWidth().Height(40).Radius(20).
				Center().Gap(8).FocusRing(false).Disabled(!ready).Label("Log in via browser in one click")
			if !ready {
				openBtn.Background(pal.pillBg)
			} else {
				openBtn.Background(onOff(openBtn.Hovered(), pal.accent.Alpha(0.88), pal.accent))
			}
			openBtn.Children(func() {
				ui.Icon(c, iconGlobe).Size(15, 15).TextColor(onOff(ready, white, pal.faint))
				ui.Text(c, onOff(y.authBrowserOpened, "Open the browser authorization page again", "Log in via browser in one click")).
					FontSize(13.5).FontWeight(600).TextColor(onOff(ready, white, pal.faint))
			})
			if openBtn.Clicked() && ready {
				urlToOpen := y.authActivateURL
				userCode := y.authUserCode
				if userCode != "" && a.win != nil {
					mygo.Clipboard.WriteText(userCode)
				}
				y.authBrowserOpened = true
				y.authMsg = "Opening the system browser. Click \"Continue → Allow\" on the page…"
				openFn := a.openExternalURL
				if openFn == nil {
					openFn = openExternalBrowser
				}
				go func() {
					err := openFn(urlToOpen)
					a.post(func() {
						if a.yt != y || !y.loginOpen {
							return
						}
						if err != nil {
							if a.win != nil {
								mygo.Clipboard.WriteText(urlToOpen)
							}
							y.authBrowserOpened = false
							y.authMsg = "Could not launch the browser automatically. The authorization link was copied to the clipboard; paste it into a browser or scan with your phone"
							a.toast = "Authorization link copied to clipboard"
							return
						}
						y.authMsg = "Authorization page opened in the browser. Logs in automatically after you click \"Continue → Allow\"…"
					})
				}()
			}

			// Crisp QR code with pure white quiet zone (scans straight to pre-filled activation URL)
			ui.Box(c.Key("yt-qr-frame")).Size(196, 196).Padding(12).Radius(14).
				Background(white).Border(1, pal.hairline).Center().Children(func() {
				switch {
				case y.authLoading:
					ui.Text(c, "Generating authorization code…").FontSize(12.5).TextColor(ui.Hex("#555a66"))
				case y.authErr != "":
					ui.Column(c).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Text(c, y.authErr).FontSize(12).TextColor(youtubeAccent).TextAlign(ui.Center).MaxLines(3)
						if ui.Button(c.Key("yt-auth-retry"), "Get again").Clicked() {
							a.ytStartDeviceAuth()
						}
					})
				case y.authQRBmp != nil:
					ui.Image(c, y.authQRBmp).Size(172, 172).Fit(ui.Contain)
					if y.authStatus == yt.DeviceAuthExpired || y.authStatus == yt.DeviceAuthDenied {
						ui.Column(c.Key("yt-qr-expired")).Absolute().Top(0).Left(0).Right(0).Bottom(0).
							Background(ui.RGBA(0, 0, 0, 0.76)).Center().Gap(10).Children(func() {
							lbl := onOff(y.authStatus == yt.DeviceAuthDenied, "Authorization cancelled", "Authorization code expired")
							ui.Text(c, lbl).FontSize(13).FontWeight(600).TextColor(white)
							if ui.Button(c.Key("yt-qr-refresh"), "Click to refresh").Clicked() {
								a.ytStartDeviceAuth()
							}
						})
					}
				default:
					ui.Text(c, "Authorization code preparing…").FontSize(12.5).TextColor(ui.Hex("#555a66"))
				}
			})

			// Clean verification code badge with one-click copy (auto-filled by link, shown for reassurance)
			if y.authUserCode != "" && y.authErr == "" {
				ui.Row(c.Key("yt-code-pill")).Padding(6, 12).Gap(10).Radius(10).AlignItems(ui.Center).
					Background(pal.hover).Border(1, pal.hairline).Children(func() {
					ui.Text(c, "Authorization code").FontSize(11.5).TextColor(pal.faint)
					ui.Text(c, strings.TrimSpace(y.authUserCode)).FontSize(14).FontWeight(700).TextColor(pal.strong)
					if iconButton(c.Key("yt-code-copy"), iconCopy, 13, pal.muted, "Copy code").Clicked() {
						if a.win != nil {
							mygo.Clipboard.WriteText(y.authUserCode)
						}
						a.toast = "Code copied " + y.authUserCode
					}
				})
			}

			if y.authMsg != "" {
				col := pal.muted
				weight := 500
				if y.authBrowserOpened {
					col = pal.accent
					weight = 600
				} else if y.authStatus == yt.DeviceAuthExpired || y.authStatus == yt.DeviceAuthDenied {
					col = ui.Hex("#ff9f43")
				}
				ui.Text(c, y.authMsg).FontSize(12.5).FontWeight(weight).TextColor(col).TextAlign(ui.Center)
			}

			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				if ui.Button(c.Key("yt-auth-reload"), "Refresh code").Disabled(y.authLoading).Clicked() {
					a.ytStartDeviceAuth()
				}
				if ui.Button(c.Key("yt-auth-proxy"), "Proxy settings").Clicked() {
					open = false
					a.openSettings(settingsAccount)
				}
				if ui.Button(c.Key("yt-auth-cancel"), "Cancel").Clicked() {
					open = false
				}
			})
		})
	})
	if !open {
		a.ytCloseLogin()
	}
}

func (a *app) ytAccountDialog(c *ui.Context) {
	y := a.yt
	if a.mode != modeYouTube || y == nil || !y.accountOpen {
		return
	}
	acc := y.account
	ui.DialogBase(c.Key("yt-acc-dlg"), &y.accountOpen, func(back, card ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, 0.45))
		card.Width(320).Padding(20, 22).Gap(14).Radius(16).
			AlignItems(ui.Stretch).Background(pal.popover).Border(1, pal.popoverBd).
			Shadow(0, 18, 44, -10, pal.cardShadow).Label("YouTube account")
		dlgTheme := *c.Theme()
		dlgTheme.Background = pal.popover
		ui.Themed(c, &dlgTheme).FillWidth().AlignItems(ui.Stretch).Gap(14).Background(ui.Transparent).Children(func() {
			ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
				a.ytAvatar(c, y, acc.Avatar, acc.Name, 48)
				ui.Column(c).Gap(3).Grow(1).Shrink(1).MinWidth(0).Children(func() {
					ui.Text(c, ytFirstNonEmpty(acc.Name, "YouTube account")).FontSize(15.5).FontWeight(700).TextColor(pal.strong).SingleLine()
					if acc.Handle != "" {
						ui.Text(c, acc.Handle).FontSize(12).TextColor(pal.muted).SingleLine()
					}
				})
				if iconButton(c.Key("yt-acc-close"), iconClose, 16, pal.muted, "Close").Clicked() {
					y.accountOpen = false
				}
			})

			ui.Box(c).Height(1).Background(pal.hairline)

			ui.Row(c).Gap(8).Justify(ui.End).AlignItems(ui.Center).Children(func() {
				if ui.Button(c.Key("yt-acc-proxy"), "Overseas proxy settings").Clicked() {
					y.accountOpen = false
					a.openSettings(settingsAccount)
				}
				if ui.Button(c.Key("yt-acc-logout"), onOff(y.logoutBusy, "Logging out…", "Log out")).Disabled(y.logoutBusy).Clicked() {
					a.ytLogout()
				}
			})
		})
	})
}

// ytWebSignIn is the Cookie header of the YouTube sign-in made in the verify
// page, "" without one. The TV login cannot pass YouTube's bot check of a
// flagged proxy exit: its token is refused by the web player (2026-11-30).
func ytWebSignIn() string {
	cs, err := siteCookies("youtube.com")
	if err != nil || !slices.ContainsFunc(cs, func(k mygo.Cookie) bool {
		return k.Name == "SAPISID" || k.Name == "__Secure-3PSID"
	}) {
		return ""
	}
	parts := make([]string, len(cs))
	for i, k := range cs {
		parts[i] = k.Name + "=" + k.Value
	}
	return strings.Join(parts, "; ")
}

// ytOpenVerify shows Google's sign-in for YouTube in a page over the app,
// and plays yp again once the page is back on YouTube signed in.
func (a *app) ytOpenVerify(yp *ytPlayer) {
	y := a.yt
	if y == nil || yp == nil || y.verify != nil || a.win == nil {
		return
	}
	watch := "https://www.youtube.com/watch?v=" + yp.video.ID
	pageOpts := mygo.PageOptions{}
	if runtime.GOOS == "darwin" {
		pageOpts.UserAgentSuffix = safariUA
	}
	v, err := a.win.NewWebView(mygo.WebViewOptions{
		URL:  "https://accounts.google.com/ServiceLogin?service=youtube&hl=zh-CN&continue=" + url.QueryEscape(watch),
		Page: pageOpts,
	})
	if err != nil {
		a.toast = "Verification page can't be opened: " + err.Error()
		return
	}
	v.Page().SetAudioMuted(true)
	y.verify = v
	go func() {
		for {
			time.Sleep(1500 * time.Millisecond)
			var open bool
			var at string
			a.call(func() {
				open = a.yt == y && y.verify == v
				if open {
					at = v.Page().URL()
				}
			})
			if !open {
				return
			}
			if !strings.HasPrefix(at, "https://www.youtube.com/") || ytWebSignIn() == "" {
				continue
			}
			a.post(func() {
				if a.yt != y || y.verify != v {
					return
				}
				a.ytCloseVerify()
				a.toast = "Logged in to YouTube; reloading"
				if y.player == yp {
					a.ytLoadWatchAndPlay(yp, yp.resume)
				}
			})
			return
		}
	}()
}

func (a *app) ytCloseVerify() {
	if y := a.yt; y != nil && y.verify != nil {
		y.verify.Destroy()
		y.verify = nil
	}
}

func (a *app) ytVerifyDialog(c *ui.Context) {
	y := a.yt
	if a.mode != modeYouTube || y == nil || y.verify == nil {
		return
	}
	open := true
	ui.DialogBase(c.Key("yt-verify-dlg"), &open, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, 0.55))
		w, h := c.Size()
		panel.Width(min(560, w-48)).Height(min(720, h-48)).Radius(16).Clip().
			Background(pal.popover).Border(1, pal.popoverBd).
			Shadow(0, 10, 30, -6, pal.cardShadow).Label("Log in to YouTube to verify")
		ui.Row(c).Height(52).PaddingX(18).Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "Log in to your YouTube account to verify; playback continues automatically after login").FontSize(14).FontWeight(600).TextColor(pal.strong).Grow(1)
			if ui.Button(c.Key("yt-verify-close"), "Later").Clicked() {
				open = false
			}
		})
		ui.WebView(c, y.verify).Grow(1)
	})
	if !open {
		a.ytCloseVerify()
	}
}
