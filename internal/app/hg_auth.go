package app

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"douyin/internal/hg"
)

// hgAccountCapsule is the top-right 登录 pill, or the signed-in account's.
func (a *app) hgAccountCapsule(c *ui.Context, nameW float32) {
	h := a.hg
	if a.hgAccount() == nil {
		return
	}
	au := &h.auth
	if au.signedIn {
		name := hgFirstNonEmpty(au.account.Name, "Hongguo account")
		btn := ui.ButtonBase(c.Key("hg-account")).Height(32).Padding(0, 11, 0, 5).Gap(7).Radius(16).
			AlignItems(ui.Center).FocusRing(false).Label(name)
		on := au.accountOpen
		btn.Background(onOff(on || btn.Hovered(), pal.pillHoverBg, pal.pillBg)).
			Border(1, onOff(on, pal.accent.Alpha(0.5), pal.pillBorder)).Children(func() {
			a.hgAvatar(c, h, au.account.AvatarURL, name, 22)
			ui.Text(c, name).FontSize(12.5).FontWeight(onOff(on, 600, 500)).TextColor(pal.text).SingleLine().MaxWidth(nameW)
		})
		if btn.Clicked() {
			au.accountOpen = !au.accountOpen
		}
		return
	}
	btn := ui.ButtonBase(c.Key("hg-login")).Height(32).PaddingX(12).Gap(6).Radius(16).
		AlignItems(ui.Center).FocusRing(false).Label("Log in")
	btn.Background(onOff(btn.Hovered(), pal.pillHoverBg, pal.pillBg)).Border(1, pal.pillBorder).Children(func() {
		ui.Icon(c, iconUser).Size(14, 14).TextColor(pal.text)
		ui.Text(c, "Log in").FontSize(12.5).FontWeight(500).TextColor(pal.text)
	})
	if btn.Clicked() {
		a.hgOpenLogin()
	}
}

// hgLoginDialog offers native QR login and the official web login.
func (a *app) hgLoginDialog(c *ui.Context) {
	h := a.hg
	if h == nil || !h.auth.loginOpen {
		return
	}
	au := &h.auth
	dlg := ui.DialogBase(c.Key("hg-login"), &au.loginOpen, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, 0.56))
		panel.Background(pal.popover).Border(1, pal.popoverBd).
			Shadow(0, 20, 48, -12, pal.cardShadow).Label("Log in to Hongguo Short Dramas")
		ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Grow(1).Children(func() {
				if hongguoLogo != nil {
					ui.Image(c, hongguoLogo).Size(22, 22).Radius(6).Fit(ui.Cover)
				}
				ui.Text(c, "Log in to Hongguo Short Dramas").FontSize(15.5).FontWeight(700).TextColor(pal.strong)
			})
			if iconButton(c.Key("hg-login-close"), iconClose, 16, pal.muted, "Close").Clicked() {
				a.hgCloseLogin()
			}
		})
		ui.Row(c.Key("hg-login-tabs")).FillWidth().Padding(3).Gap(4).Radius(10).
			Background(pal.hover).Border(1, pal.hairline).Children(func() {
			seg := func(key, label string, tab hgLoginMode) {
				active := au.loginMode == tab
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
				if btn.Clicked() {
					a.hgSwitchLoginMode(tab)
				}
			}
			seg("hg-login-tab-qr", "Scan to log in", hgLoginQR)
			seg("hg-login-tab-web", "Phone number / web login", hgLoginWeb)
		})
		if !au.loginOpen {
			return
		}
		if au.loginMode == hgLoginWeb {
			w, h := c.Size()
			panel.Width(min(920, max(360, w-48))).Height(min(720, max(420, h-48))).
				Padding(14, 16).Gap(10).Radius(16).Clip()
			a.hgWebLoginBody(c, au)
		} else {
			panel.Width(356).Padding(22, 24).Gap(14).Radius(18).AlignItems(ui.Center)
			a.hgQRLoginBody(c, au)
		}
	})
	if dlg.Dismissed() {
		a.hgCloseLogin()
	}
}

func (a *app) hgWebLoginBody(c *ui.Context, au *hgAuth) {
	ui.Text(c, "Supports SMS codes by phone number (including overseas codes such as +60 / +852) and slider verification; closes automatically after login").
		FontSize(12).TextColor(pal.muted)
	ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
		if au.webView != nil {
			ui.Text(c, au.webStatus).FontSize(12.5).TextColor(pal.muted).Grow(1).Shrink(1).MinWidth(0)
		} else {
			ui.Box(c).Grow(1)
		}
		busy := au.webPhase == hgWebPreparing || au.webPhase == hgWebVerifying
		if ui.Button(c.Key("hg-web-login-reload"), "Refresh").Disabled(busy).Clicked() {
			a.hgReloadWebLogin()
		}
	})
	if au.webErr != "" {
		ui.Text(c, au.webErr).FontSize(12).TextColor(pal.accent).MaxLines(3)
	}
	if au.webView != nil {
		ui.WebView(c.Key("hg-web-login-view"), au.webView).FillWidth().Grow(1)
	} else {
		ui.Column(c).FillWidth().Grow(1).Center().Padding(24).Radius(10).Background(pal.hover).Children(func() {
			ui.Text(c, au.webStatus).FontSize(13).TextColor(pal.muted).TextAlign(ui.Center)
		})
	}
}

func (a *app) hgQRLoginBody(c *ui.Context, au *hgAuth) {
	ui.Text(c, "Log in to sync follows, watch progress and reservations from your phone").FontSize(12).TextColor(pal.muted).TextAlign(ui.Center)
	ui.Box(c.Key("hg-qr-frame")).Size(216, 216).Padding(12).Radius(14).
		Background(white).Border(1, pal.hairline).Center().Children(func() {
		switch {
		case au.qrLoading:
			ui.Text(c, "Generating QR code…").FontSize(12.5).TextColor(ui.Hex("#555a66"))
		case au.qrErr != "" && au.qrBmp == nil:
			ui.Column(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, au.qrErr).FontSize(12).TextColor(pal.accent).TextAlign(ui.Center).MaxLines(3)
				if ui.Button(c.Key("hg-qr-retry"), "Get again").Clicked() {
					a.hgStartQR()
				}
			})
		case au.qrBmp != nil:
			ui.Image(c, au.qrBmp).Size(192, 192).Fit(ui.Contain)
			if au.qrStatus == hg.QRExpired {
				ui.Column(c.Key("hg-qr-expired")).Absolute().Top(0).Left(0).Right(0).Bottom(0).
					Background(ui.RGBA(0, 0, 0, 0.74)).Center().Gap(10).Padding(12).Children(func() {
					ui.Text(c, hgFirstNonEmpty(au.qrErr, "QR code expired")).FontSize(13).FontWeight(600).TextColor(white).TextAlign(ui.Center).MaxLines(4)
					if ui.Button(c.Key("hg-qr-refresh"), "Refresh QR code").Clicked() {
						a.hgStartQR()
					}
				})
			}
		}
	})
	if au.qrMsg != "" {
		col := pal.muted
		switch au.qrStatus {
		case hg.QRScanned, hg.QRConfirmed:
			col = pal.accent
		case hg.QRExpired:
			col = ui.Hex("#ff9f43")
		}
		ui.Text(c, au.qrMsg).FontSize(13).FontWeight(onOff(au.qrStatus == hg.QRScanned, 600, 500)).TextColor(col).TextAlign(ui.Center)
	}
	ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
		if ui.Button(c.Key("hg-qr-reload"), "Refresh QR code").Disabled(au.qrLoading || au.qrStatus == hg.QRConfirmed).Clicked() {
			a.hgStartQR()
		}
		if ui.Button(c.Key("hg-qr-cancel"), "Cancel").Clicked() {
			a.hgCloseLogin()
		}
	})
}

// hgAccountDialog shows the signed-in account with refresh and logout.
func (a *app) hgAccountDialog(c *ui.Context) {
	h := a.hg
	if h == nil || !h.auth.accountOpen {
		return
	}
	au := &h.auth
	ui.DialogBase(c.Key("hg-acc"), &au.accountOpen, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, 0.45))
		panel.Width(320).Padding(20, 22).Gap(14).Radius(16).
			AlignItems(ui.Stretch).Background(pal.popover).Border(1, pal.popoverBd).
			Shadow(0, 18, 44, -10, pal.cardShadow).Label("Hongguo account")
		name := hgFirstNonEmpty(au.account.Name, "Hongguo user")
		ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
			a.hgAvatar(c, h, au.account.AvatarURL, name, 48)
			ui.Column(c).Gap(4).Grow(1).Shrink(1).MinWidth(0).Children(func() {
				ui.Text(c, name).FontSize(15.5).FontWeight(700).TextColor(pal.strong).SingleLine()
				ui.Text(c, hgCloudSummary(au)).FontSize(12).TextColor(pal.faint).SingleLine()
			})
			if iconButton(c.Key("hg-acc-close"), iconClose, 16, pal.muted, "Close").Clicked() {
				au.accountOpen = false
			}
		})
		if msg := hgFirstNonEmpty(au.profileErr, au.histErr, au.favErr, au.resvErr); msg != "" {
			ui.Text(c, msg).FontSize(12).TextColor(ui.Hex("#ff9f43")).MaxLines(3)
		}
		ui.Box(c).Height(1).Background(pal.hairline)
		ui.Row(c).Gap(10).Justify(ui.End).AlignItems(ui.Center).Children(func() {
			busy := au.histLoading || au.favLoading || au.resvLoading || au.profileLoading
			if ui.Button(c.Key("hg-acc-refresh"), onOff(busy, "Syncing…", "Refresh cloud data")).Disabled(busy).Clicked() {
				a.hgRefreshCloud()
			}
			if ui.Button(c.Key("hg-acc-logout"), "Log out").Clicked() {
				a.hgLogout()
			}
		})
	})
}

func hgCloudSummary(au *hgAuth) string {
	if !au.histLoaded && !au.favLoaded {
		return onOff(au.histLoading || au.favLoading, "Syncing cloud data…", "Cloud data not synced")
	}
	return fmt.Sprintf("Cloud follows %d · Watch records %d · Reservations %d", len(au.favs), len(au.hist), len(au.resvUpcoming)+len(au.resvOnline))
}

// hgAccountSettingsRow is the 红果账号 row of the settings.
func (a *app) hgAccountSettingsRow(c *ui.Context, row func(label, note string, control func())) {
	if a.hg == nil {
		row("Hongguo account", "After entering MyHongguo you can log in by QR code or phone number", func() {})
		return
	}
	if a.hgAccount() == nil {
		row("Hongguo account", "A writable config directory is required", func() {})
		return
	}
	au := &a.hg.auth
	who := "Not logged in; using an anonymous device"
	if au.signedIn {
		who = hgFirstNonEmpty(au.account.Name, "Logged in")
	}
	row("Hongguo account", who, func() {
		if !au.signedIn {
			if ui.Button(c.Key("hg-settings-login"), "Log in").Clicked() {
				a.settingsOpen = false
				a.hgOpenLogin()
			}
		} else if ui.Button(c.Key("hg-settings-logout"), "Log out").Clicked() {
			a.hgLogout()
		}
	})
}
