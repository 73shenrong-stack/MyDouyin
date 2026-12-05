package hg

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/beilunyang/openhongguo/sdk"
)

type ErrorKind int

const (
	ErrKindNone ErrorKind = iota
	ErrKindAnonymousLimited
	ErrKindDeviceRejected
	ErrKindSignerUnavailable
	ErrKindRateLimited
	ErrKindContentUnavailable
	ErrKindCodecUnsupported
	ErrKindNetwork
	ErrKindOther
)

type ErrorInfo struct {
	Kind            ErrorKind
	Message         string
	Retryable       bool
	CanResetDevice  bool
	CanOpenSettings bool
	// CanInstallCodec offers the one-click install of Microsoft's free HEVC
	// Video Extension: Hongguo serves every quality as HEVC only.
	CanInstallCodec bool
	// Code is Media Foundation's HRESULT where it found no decoder: what to
	// go on when the extension is in and the episode still fails (#52).
	Code uint32
	// CodecUnlicensed: the installed HEVC extension failed Windows' license
	// check, so the install first removes it (#84).
	CodecUnlicensed bool
}

func ClassifyError(err error) ErrorInfo {
	if err == nil {
		return ErrorInfo{Kind: ErrKindNone}
	}
	mf, isMF := parseMFFailure(err)
	var gw *PlaybackGatewayError
	isGatewayErr := errors.As(err, &gw)

	switch {
	case errors.Is(err, sdk.ErrSignerUnavailable):
		return ErrorInfo{
			Kind:            ErrKindSignerUnavailable,
			Message:         "The signing service is unavailable. Check the Hongguo signing settings or retry later",
			Retryable:       true,
			CanOpenSettings: true,
		}
	case errors.Is(err, sdk.ErrSignatureRejected):
		return ErrorInfo{
			Kind:            ErrKindSignerUnavailable,
			Message:         "The request signature was rejected. Check the signing service settings",
			Retryable:       false,
			CanOpenSettings: true,
		}
	case errors.Is(err, sdk.ErrDeviceRejected):
		return ErrorInfo{
			Kind:           ErrKindDeviceRejected,
			Message:        "The anonymous device was rejected. Reset the device and retry",
			Retryable:      true,
			CanResetDevice: true,
		}
	case isGatewayErr:
		msg := "Anonymous access restricted. Try resetting the device or configuring the signing service"
		if logID := gw.LastLogID(); logID != "" {
			msg = "Anonymous access restricted (the playback gateway returned an empty response, logid: " + logID + "). Try resetting the device or configuring the signing service"
		}
		return ErrorInfo{
			Kind:            ErrKindAnonymousLimited,
			Message:         msg,
			Retryable:       true,
			CanResetDevice:  true,
			CanOpenSettings: true,
		}
	case errors.Is(err, sdk.ErrAnonymousLimited):
		return ErrorInfo{
			Kind:            ErrKindAnonymousLimited,
			Message:         "Anonymous access restricted. Try resetting the device or configuring the signing service",
			Retryable:       true,
			CanResetDevice:  true,
			CanOpenSettings: true,
		}
	case errors.Is(err, sdk.ErrAuthenticationRequired), errors.Is(err, sdk.ErrChallengeRequired):
		return ErrorInfo{
			Kind:            ErrKindAnonymousLimited,
			Message:         "This content requires verification or login; not accessible in anonymous mode",
			Retryable:       false,
			CanResetDevice:  true,
			CanOpenSettings: true,
		}
	case errors.Is(err, sdk.ErrRateLimited):
		return ErrorInfo{
			Kind:      ErrKindRateLimited,
			Message:   "Too many requests. Please try again later",
			Retryable: true,
		}
	case errors.Is(err, sdk.ErrContentUnavailable), errors.Is(err, sdk.ErrAlbumUnavailable):
		return ErrorInfo{
			Kind:      ErrKindContentUnavailable,
			Message:   "Content doesn't exist, was taken down, or isn't available to watch yet",
			Retryable: false,
		}
	case errors.Is(err, sdk.ErrDRMProtected):
		return ErrorInfo{
			Kind:      ErrKindContentUnavailable,
			Message:   "This episode is encrypted; the playback key can't be resolved for now",
			Retryable: false,
		}
	case isMediaFoundationMissing(err):
		return ErrorInfo{
			Kind:      ErrKindCodecUnsupported,
			Message:   "The system lacks the media playback component (Media Foundation). On Windows N/KN editions install the Media Feature Pack",
			Retryable: false,
		}
	case isMF && mf.httpStatus() != 0:
		return ErrorInfo{
			Kind:            ErrKindNetwork,
			Message:         fmt.Sprintf("Video address request failed (CDN returned HTTP %d). Please retry", mf.httpStatus()),
			Retryable:       true,
			CanOpenSettings: true,
		}
	case isMF && mf.codecMissing():
		return ErrorInfo{
			Kind:            ErrKindCodecUnsupported,
			Message:         fmt.Sprintf("Windows cannot decode this HEVC episode (%#x). If the HEVC Video Extensions aren't installed yet, click \"One-click install\". If it still fails after installing, follow the project README's Windows Hongguo diagnostic steps to collect logs", mf.hr),
			Retryable:       true,
			CanInstallCodec: true,
			Code:            mf.hr,
		}
	case isMF && mf.extensionUnlicensed():
		return ErrorInfo{
			Kind:            ErrKindCodecUnsupported,
			Message:         fmt.Sprintf("The installed HEVC Video Extensions failed Windows' license check (%#x); most likely a paid version downloaded from a third-party site. Click \"One-click fix\" to remove it and install Microsoft's free device-manufacturer version; playback resumes automatically", mf.hr),
			Retryable:       true,
			CanInstallCodec: true,
			CodecUnlicensed: true,
			Code:            mf.hr,
		}
	case isMF && mf.appRepositoryUnreadable():
		return ErrorInfo{
			Kind:      ErrKindCodecUnsupported,
			Message:   fmt.Sprintf("Windows cannot read the HEVC Video Extensions registration (%#x). Go to Settings › Apps › HEVC Video Extensions › Advanced options and click \"Repair\" or \"Reset\", then restart MyDouyin; if that doesn't help, uninstall and reinstall the extension, or run sfc /scannow as administrator", mf.hr),
			Retryable: true,
		}
	case isMF && (mf.code == mfErrAborted || mf.code == mfErrNetwork), isNoPictureStall(err):
		return ErrorInfo{
			Kind:            ErrKindNetwork,
			Message:         "The video stream was interrupted or showed no picture for a long time. Please retry; if Windows keeps showing a black screen, check whether the \"HEVC Video Extensions\" are installed",
			Retryable:       true,
			CanOpenSettings: true,
		}
	case isMF:
		return ErrorInfo{
			Kind:      ErrKindOther,
			Message:   fmt.Sprintf("Video playback failed (Media Foundation error %d, %#x). Please retry", mf.code, mf.hr),
			Retryable: true,
		}
	case isNetworkError(err):
		return ErrorInfo{
			Kind:            ErrKindNetwork,
			Message:         "Network connection failed or timed out. Check your network or direct-connection proxy settings",
			Retryable:       true,
			CanOpenSettings: true,
		}
	case errors.Is(err, context.Canceled):
		return ErrorInfo{
			Kind:      ErrKindNetwork,
			Message:   "Request cancelled",
			Retryable: true,
		}
	default:
		return ErrorInfo{
			Kind:      ErrKindOther,
			Message:   err.Error(),
			Retryable: sdk.Retryable(err),
		}
	}
}

func isNetworkError(err error) bool {
	if errors.Is(err, sdk.ErrTransport) || errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return true
	}
	var urlErr *url.Error
	return errors.As(err, &urlErr)
}

// isMediaFoundationMissing matches mygo's video.ErrUnsupported by its text,
// as hg does not import the UI: mygo wraps it around every way Windows lacks
// a media framework (no mfplat.dll on an N edition, MFStartup failing, no
// media engine registered).
func isMediaFoundationMissing(err error) bool {
	return strings.Contains(err.Error(), "the system has no media framework that plays video")
}

func isNoPictureStall(err error) bool {
	return strings.Contains(err.Error(), "the stream sent no picture for")
}

// MF_MEDIA_ENGINE_ERR codes.
const (
	mfErrAborted = 1
	mfErrNetwork = 2
)

// mfFailure is a failure Media Foundation reported while playing, which mygo
// words as "could not play the video (error <code>, <hresult>)": code is the
// MF_MEDIA_ENGINE_ERR (1 aborted, 2 network, 3 decode, 4 source not
// supported) and hr the HRESULT behind it, which tells the cause.
type mfFailure struct {
	code int
	hr   uint32
}

var mfFailurePattern = regexp.MustCompile(`could not play the video \(error (\d+), 0x([0-9a-fA-F]{1,8})\)`)

func parseMFFailure(err error) (mfFailure, bool) {
	m := mfFailurePattern.FindStringSubmatch(err.Error())
	if m == nil {
		return mfFailure{}, false
	}
	code, _ := strconv.Atoi(m[1])
	hr, _ := strconv.ParseUint(m[2], 16, 32)
	return mfFailure{code: code, hr: uint32(hr)}, true
}

// httpStatus is the status an HRESULT of FACILITY_HTTP (0x8019xxxx) carries,
// as the 403 or 404 of an expired CDN address; 0 for any other HRESULT.
func (f mfFailure) httpStatus() int {
	if f.hr&0xffff0000 == 0x80190000 {
		return int(f.hr & 0xffff)
	}
	return 0
}

// appRepositoryUnreadable reports an HRESULT of FACILITY_SQLITE (0x87AFxxxx,
// as 0x87af010a SQLITE_IOERR_READ in #66): Windows failed reading the SQLite
// store where it keeps the HEVC extension's package registration, so a retry
// or the one-click install, which skips a package already there, cannot help.
func (f mfFailure) appRepositoryUnreadable() bool {
	return f.hr&0xffff0000 == 0x87af0000
}

// extensionUnlicensed reports that Windows refused the codec extension's
// package: MF_E_MEDIA_EXTENSION_PACKAGE_LICENSE_INVALID, as the paid HEVC
// extension sideloaded without a purchase gives (#84), or its integrity check
// failing. A retry cannot help; replacing the package can.
func (f mfFailure) extensionUnlicensed() bool {
	const (
		integrityCheckFailed = 0xc00db3b2 // MF_E_MEDIA_EXTENSION_PACKAGE_INTEGRITY_CHECK_FAILED
		licenseInvalid       = 0xc00db3b3 // MF_E_MEDIA_EXTENSION_PACKAGE_LICENSE_INVALID
	)
	return f.hr == integrityCheckFailed || f.hr == licenseInvalid
}

// codecMissing reports that no decoder took the stream on: Windows found no
// MFT for its format, or the one it found refused the format.
func (f mfFailure) codecMissing() bool {
	const (
		topoCodecNotFound = 0xc00d5212 // MF_E_TOPO_CODEC_NOT_FOUND
		invalidMediaType  = 0xc00d36b4 // MF_E_INVALIDMEDIATYPE
	)
	return f.hr == topoCodecNotFound || f.hr == invalidMediaType
}
