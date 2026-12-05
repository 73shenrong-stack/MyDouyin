package app

import (
	"context"
	"fmt"
	"time"

	"douyin/internal/hg"
	"douyin/internal/media"

	"github.com/egoist/mygo/ui"
)

// hevcStoreURL opens the free "HEVC Video Extensions from Device Manufacturer"
// listing as the Store's compact install dialog.
const hevcStoreURL = "ms-windows-store://pdp/?ProductId=9N4WGH0Z6VHQ&mode=mini"

type hevcFixState int

const (
	hevcFixIdle hevcFixState = iota
	hevcFixInstalling
	hevcFixInstalled // the extension is present, so a decode failure now has another cause
	hevcFixFailed    // the Store page was opened for a manual install
)

type hevcFix struct {
	state   hevcFixState
	percent int
}

// installHEVC installs Microsoft's free HEVC Video Extension, replacing the
// one there when Windows refused it, and calls onInstalled, the player's
// retry, once it is in place.
func (a *app) installHEVC(replace bool, onInstalled func()) {
	if a.hevc.state == hevcFixInstalling {
		return
	}
	a.hevc = hevcFix{state: hevcFixInstalling}
	install := a.installHEVCExt
	if install == nil {
		install = media.InstallHEVC
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 11*time.Minute)
		defer cancel()
		_, err := install(ctx, replace, func(pct int) {
			a.post(func() {
				if a.hevc.state == hevcFixInstalling {
					a.hevc.percent = pct
				}
			})
		})
		a.post(func() {
			switch {
			case err == nil:
				a.hevc = hevcFix{state: hevcFixInstalled}
				if onInstalled != nil {
					onInstalled()
				}
			default:
				a.hevc = hevcFix{state: hevcFixFailed}
				_ = openExternalBrowser(hevcStoreURL)
			}
		})
	}()
}

// hevcFixMessage words a missing-decoder error, msg before an install, for
// where the install stands; code is Media Foundation's HRESULT, 0 if unknown.
func (a *app) hevcFixMessage(msg string, code uint32) string {
	switch a.hevc.state {
	case hevcFixInstalling:
		return fmt.Sprintf("Downloading and installing the free HEVC Video Extensions from Microsoft… %d%%", a.hevc.percent)
	case hevcFixInstalled:
		reason := ""
		if code != 0 {
			reason = fmt.Sprintf("(error code %#x)", code)
		}
		return "The HEVC Video Extensions are installed, but Windows still can't decode this episode" + reason + ". If the error persists after a restart, go to \"Settings → Updates\", click \"Copy\" under \"Diagnostics\" and paste it into a GitHub issue"
	case hevcFixFailed:
		return "Automatic install failed (probably can't reach Microsoft's download server). Microsoft Store has been opened. Click \"Get\" there, or check your network and click \"One-click install\" again"
	}
	return msg
}

// hevcFixButtons offers the install, a replacing one for an extension Windows
// refused, and the Store where it failed; onInstalled plays again once it is
// in.
func (a *app) hevcFixButtons(c *ui.Context, key string, info hg.ErrorInfo, onInstalled func()) {
	switch {
	case a.hevc.state == hevcFixInstalling:
		ui.Button(c.Key("hevc:"+key), "Installing…").Disabled(true)
	case info.CodecUnlicensed:
		// An unlicensed extension fails the same way after any install,
		// so the offer stays: the replace removes it first.
		if ui.Button(c.Key("hevc:"+key), "One-click fix").Clicked() {
			a.installHEVC(true, onInstalled)
		}
	case a.hevc.state == hevcFixIdle, a.hevc.state == hevcFixFailed:
		if ui.Button(c.Key("hevc:"+key), "One-click install").Clicked() {
			a.installHEVC(false, onInstalled)
		}
	}
	if a.hevc.state == hevcFixFailed && ui.Button(c.Key("store:"+key), "Open Microsoft Store").Clicked() {
		_ = openExternalBrowser(hevcStoreURL)
	}
}
