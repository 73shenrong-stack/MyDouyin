package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"
	mygonetproxy "github.com/egoist/mygo/netproxy"
	"github.com/egoist/mygo/ui"

	"douyin/internal/aisub"
)

// A settings backup (#189) is settings.json in an envelope that says what it
// is, so 导入设置 and 从云端恢复 refuse any other file and a newer format.
// MyDouyin on Windows, macOS and Linux writes and reads the same one.
const (
	settingsBackupFormat  = "mydouyin-settings"
	settingsBackupVersion = 1
	webdavBackupName      = "mydouyin-settings.json"
	webdavTimeout         = 30 * time.Second
)

type backupFile struct {
	Format     string          `json:"format"`
	Version    int             `json:"version"`
	ExportedAt time.Time       `json:"exportedAt"`
	Platform   string          `json:"platform"` // GOOS/GOARCH of the computer it came from
	AppVersion string          `json:"appVersion"`
	Settings   json.RawMessage `json:"settings"`
}

// keepLocal puts into s from's fields that belong to one computer: secrets,
// the mode it is in, and what fits only its network, GPU and LAN. A backup
// takes them from the zero settings, so it carries none of them; a restore
// takes them from this computer's, so it changes none of them.
func (s *settings) keepLocal(from settings) {
	s.Mode = from.Mode
	s.HGSignerToken = from.HGSignerToken
	s.HGSourceReader = from.HGSourceReader
	s.ExtPlayerPath = from.ExtPlayerPath
	s.ProxyURL = from.ProxyURL
	s.Companion = from.Companion
	var cfg, local aisub.Config
	if s.AISub != nil {
		cfg = *s.AISub
	}
	if from.AISub != nil {
		local = *from.AISub
	}
	cfg.APIKey, cfg.LLMAPIKey = local.APIKey, local.LLMAPIKey
	s.AISub = nil
	if !cfg.IsZero() {
		s.AISub = &cfg
	}
}

// settingsBackupJSON is the settings as they are now, as a backup.
func (a *app) settingsBackupJSON(now time.Time) ([]byte, error) {
	s := a.current()
	s.keepLocal(settings{})
	raw, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}
	return json.MarshalIndent(backupFile{
		Format:     settingsBackupFormat,
		Version:    settingsBackupVersion,
		ExportedAt: now,
		Platform:   runtime.GOOS + "/" + runtime.GOARCH,
		AppVersion: appVersion(),
		Settings:   raw,
	}, "", "  ")
}

// parseSettingsBackup reads a backup: its settings over the defaults, so a
// setting newer than the backup starts as on a first launch.
func parseSettingsBackup(b []byte) (backupFile, settings, error) {
	var bk backupFile
	if err := json.Unmarshal(b, &bk); err != nil || bk.Format != settingsBackupFormat || bk.Version < 1 {
		return bk, settings{}, errors.New("This is not a MyDouyin settings backup")
	}
	if bk.Version > settingsBackupVersion {
		return bk, settings{}, errors.New("The backup comes from a newer MyDouyin; update before restoring")
	}
	s := defaultSettings
	if len(bk.Settings) == 0 || string(bk.Settings) == "null" || json.Unmarshal(bk.Settings, &s) != nil {
		return bk, settings{}, errors.New("The settings in the backup cannot be read; the file may be damaged")
	}
	return bk, s, nil
}

// restoreSettings replaces the settings with backup b's, but for this
// computer's own (keepLocal), and puts them in place.
func (a *app) restoreSettings(b []byte) (backupFile, error) {
	bk, s, err := parseSettingsBackup(b)
	if err != nil {
		return bk, err
	}
	if a.settingsFile == "" {
		return bk, errors.New("Settings folder not found")
	}
	s.keepLocal(a.current())
	// A write queued for the settings before must not land over the restored.
	if err := a.flushSettings(); err != nil {
		return bk, err
	}
	if err := writeSettings(a.settingsFile, &s); err != nil {
		return bk, err
	}
	page := a.backup // the WebDAV fields as typed, not as last saved
	a.loadSettings(a.settingsFile)
	a.backup = page
	return bk, nil
}

// webdavConfig is the WebDAV folder 云备份 goes to and its account. It is
// kept in a file of its own, readable by this user only, and never in
// settings.json, so no backup carries it.
type webdavConfig struct {
	URL      string `json:"url"` // the folder, as https://dav.jianguoyun.com/dav/MyDouyin/
	User     string `json:"user"`
	Password string `json:"password"`
}

func webdavFile(settingsFile string) string {
	if settingsFile == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(settingsFile), "webdav.json")
}

func loadWebDAV(path string) webdavConfig {
	var cfg webdavConfig
	if b, err := os.ReadFile(path); err == nil {
		json.Unmarshal(b, &cfg) // a damaged file leaves the fields empty
	}
	return cfg
}

func saveWebDAV(path string, cfg webdavConfig) error {
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o600); err != nil { // WriteFile keeps a leftover tmp's mode
		return err
	}
	return os.Rename(tmp, path)
}

// davClient talks to the WebDAV folder of cfg; http nil uses the system proxy.
type davClient struct {
	cfg  webdavConfig
	http *http.Client
}

func (d davClient) folder() (*url.URL, error) {
	raw := strings.TrimSpace(d.cfg.URL)
	if raw == "" {
		return nil, errors.New("Enter the WebDAV address first")
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, errors.New("The WebDAV address must start with http:// or https://")
	}
	if !strings.HasSuffix(u.Path, "/") {
		u.Path += "/"
		u.RawPath = ""
	}
	return u, nil
}

func (d davClient) do(ctx context.Context, method string, u *url.URL, body []byte, header http.Header) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, u.String(), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	for k, v := range header {
		req.Header[k] = v
	}
	if d.cfg.User != "" || d.cfg.Password != "" {
		req.SetBasicAuth(d.cfg.User, d.cfg.Password)
	}
	client := d.http
	if client == nil {
		client = &http.Client{Transport: mygonetproxy.Transport().Clone()}
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Cannot reach the WebDAV server: %w", err)
	}
	return resp, nil
}

func davError(op string, code int) error {
	switch code {
	case http.StatusUnauthorized:
		return errors.New("Wrong WebDAV username or password")
	case http.StatusForbidden:
		return errors.New("WebDAV denied access; check that this account has permission for the folder")
	case http.StatusConflict:
		return errors.New("The WebDAV parent folder does not exist; create it in the drive first")
	case http.StatusInsufficientStorage:
		return errors.New("WebDAV storage is full")
	}
	return fmt.Errorf("WebDAV %s failed (HTTP %d)", op, code)
}

const propfindBody = `<?xml version="1.0" encoding="utf-8"?><d:propfind xmlns:d="DAV:"><d:prop><d:resourcetype/></d:prop></d:propfind>`

// ensureFolder checks the account on the folder, and makes the folder when
// it is not there.
func (d davClient) ensureFolder(ctx context.Context) (*url.URL, error) {
	dir, err := d.folder()
	if err != nil {
		return nil, err
	}
	resp, err := d.do(ctx, "PROPFIND", dir, []byte(propfindBody), http.Header{
		"Depth":        {"0"},
		"Content-Type": {"application/xml; charset=utf-8"},
	})
	if err != nil {
		return nil, err
	}
	resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusMultiStatus, http.StatusOK:
		return dir, nil
	case http.StatusNotFound:
	default:
		return nil, davError("connect", resp.StatusCode)
	}
	resp, err = d.do(ctx, "MKCOL", dir, nil, nil)
	if err != nil {
		return nil, err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusMethodNotAllowed { // 405: there already
		return nil, davError("create folder", resp.StatusCode)
	}
	return dir, nil
}

func (d davClient) upload(ctx context.Context, data []byte) error {
	dir, err := d.ensureFolder(ctx)
	if err != nil {
		return err
	}
	resp, err := d.do(ctx, http.MethodPut, dir.JoinPath(webdavBackupName), data, http.Header{"Content-Type": {"application/json"}})
	if err != nil {
		return err
	}
	resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK, http.StatusCreated, http.StatusNoContent:
		return nil
	}
	return davError("upload", resp.StatusCode)
}

func (d davClient) download(ctx context.Context) ([]byte, error) {
	dir, err := d.folder()
	if err != nil {
		return nil, err
	}
	resp, err := d.do(ctx, http.MethodGet, dir.JoinPath(webdavBackupName), nil, nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return nil, errors.New("There is no backup in the cloud yet; use \"Upload backup\" on a computer first")
	default:
		return nil, davError("download", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("The backup download did not finish: %w", err)
	}
	return b, nil
}

// backupState is the settings' 备份 page: the WebDAV fields being edited,
// and the action running.
type backupState struct {
	dav, saved               webdavConfig
	urlBox, userBox, passBox ui.Handle
	busy                     string // the key of the action running; "" for none
}

// saveWebDAV keeps the WebDAV fields as typed, when they changed.
func (a *app) saveWebDAV() error {
	b := &a.backup
	path := webdavFile(a.settingsFile)
	if path == "" || b.dav == b.saved {
		return nil
	}
	if err := saveWebDAV(path, b.dav); err != nil {
		return fmt.Errorf("WebDAV settings were not saved: %w", err)
	}
	b.saved = b.dav
	return nil
}

func restoredNote(bk backupFile) string {
	return fmt.Sprintf(" (backed up at %s, from %s)", bk.ExportedAt.Local().Format("2006-01-02 15:04"), bk.Platform)
}

var backupFilters = []mygo.FileFilter{{Name: "MyDouyin settings backup", Extensions: []string{"json"}}}

func (a *app) exportSettings() {
	now := time.Now()
	data, err := a.settingsBackupJSON(now)
	if err != nil {
		a.backup.busy, a.toast = "", "Export failed: "+err.Error()
		return
	}
	win := a.win
	go func() {
		dest, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent:      win,
			Title:       "Export settings",
			DefaultPath: "MyDouyin-settings-backup-" + now.Format("20060102-1504") + ".json",
			Filters:     backupFilters,
		})
		if err == nil && dest != "" {
			err = os.WriteFile(dest, data, 0o644)
		}
		a.post(func() {
			a.backup.busy = ""
			switch {
			case err != nil:
				a.toast = "Export failed: " + err.Error()
			case dest != "":
				a.toast = "Settings exported"
			}
		})
	}()
}

func (a *app) importSettings() {
	win := a.win
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: win, Title: "Import settings", Filters: backupFilters})
		var data []byte
		if err == nil && len(paths) > 0 {
			data, err = os.ReadFile(paths[0])
		}
		a.post(func() {
			a.backup.busy = ""
			if err == nil && data != nil {
				var bk backupFile
				if bk, err = a.restoreSettings(data); err == nil {
					a.toast = "Settings imported" + restoredNote(bk)
				}
			}
			if err != nil {
				a.toast = "Import failed: " + err.Error()
			}
		})
	}()
}

// webdavRun saves the WebDAV fields and runs work on the folder off the UI
// goroutine, then done with its outcome on it.
func (a *app) webdavRun(work func(context.Context, davClient) ([]byte, error), done func([]byte, error)) {
	if err := a.saveWebDAV(); err != nil {
		a.backup.busy, a.toast = "", err.Error()
		return
	}
	d := davClient{cfg: a.backup.dav}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), webdavTimeout)
		b, err := work(ctx, d)
		cancel()
		a.post(func() {
			a.backup.busy = ""
			done(b, err)
		})
	}()
}

func (a *app) webdavTest() {
	a.webdavRun(func(ctx context.Context, d davClient) ([]byte, error) {
		_, err := d.ensureFolder(ctx)
		return nil, err
	}, func(_ []byte, err error) {
		a.toast = "WebDAV connection OK"
		if err != nil {
			a.toast = "Connection failed: " + err.Error()
		}
	})
}

func (a *app) webdavUpload() {
	data, err := a.settingsBackupJSON(time.Now())
	if err != nil {
		a.backup.busy, a.toast = "", "Upload failed: "+err.Error()
		return
	}
	a.webdavRun(func(ctx context.Context, d davClient) ([]byte, error) {
		return nil, d.upload(ctx, data)
	}, func(_ []byte, err error) {
		a.toast = "Settings backup uploaded to WebDAV"
		if err != nil {
			a.toast = "Upload failed: " + err.Error()
		}
	})
}

func (a *app) webdavRestore() {
	win := a.win
	go func() {
		r, err := mygo.Dialog.Message(mygo.MessageOptions{
			Parent:       win,
			Type:         mygo.MessageWarning,
			Message:      "Replace the current settings with the cloud backup?",
			Detail:       "Logins, keys, proxy and settings specific to this computer will not change.",
			Buttons:      []string{"Restore", "Cancel"},
			CancelButton: 1,
		})
		a.post(func() {
			if err != nil || r.Button != 0 {
				a.backup.busy = ""
				return
			}
			a.webdavRun(func(ctx context.Context, d davClient) ([]byte, error) {
				return d.download(ctx)
			}, func(b []byte, err error) {
				var bk backupFile
				if err == nil {
					bk, err = a.restoreSettings(b)
				}
				if err != nil {
					a.toast = "Restore failed: " + err.Error()
					return
				}
				a.toast = "Settings restored from the cloud" + restoredNote(bk)
			})
		})
	}()
}

// backupSettings is the settings' 备份 page (#189).
func (a *app) backupSettings(c *ui.Context, group func(string, func()), row func(string, string, func())) {
	b := &a.backup
	button := func(key, label, doing string, run func()) {
		btn := ui.Button(c.Key(key), onOff(b.busy == key, doing, label))
		if b.busy != "" {
			btn.Disabled(true)
		} else if btn.Clicked() {
			b.busy = key
			run()
		}
	}
	input := func(key string, box *ui.Handle, text *string, placeholder, label string, password bool) {
		ui.Row(c.Key(key+"-wrap")).Width(230).Height(32).PaddingX(10).Radius(8).AlignItems(ui.Center).
			Background(pal.searchTint).Border(1, onOff(c.Focused(*box), pal.focusBorder, pal.searchBorder)).Children(func() {
			in := ui.TextInputBase(c.Key(key), text).Bind(box).Grow(1).Placeholder(placeholder).FontSize(12.5).Label(label)
			if password {
				in.Password()
			}
		})
	}
	group("Local file", func() {
		row("Export settings", "Save as a file that MyDouyin on Windows, macOS and Linux can import; it does not include logins, keys or proxy", func() {
			button("export", "Export", "Exporting…", a.exportSettings)
		})
		row("Import settings", "Replace the current settings with those in a backup file", func() {
			button("import", "Import", "Importing…", a.importSettings)
		})
	})
	group("WebDAV cloud backup", func() {
		row("Address", "A folder on your cloud drive, e.g. https://dav.jianguoyun.com/dav/MyDouyin/", func() {
			input("davURL", &b.urlBox, &b.dav.URL, "https://...", "WebDAV address", false)
		})
		row("Username", "", func() {
			input("davUser", &b.userBox, &b.dav.User, "Username", "WebDAV username", false)
		})
		row("Password", "For Jianguoyun use the third-party app password; stored only on this computer, not in backups", func() {
			input("davPass", &b.passBox, &b.dav.Password, "Password", "WebDAV password", true)
		})
		row("Backup", webdavBackupName, func() {
			ui.Row(c).Gap(8).Children(func() {
				button("davTest", "Test connection", "Connecting…", a.webdavTest)
				button("davUpload", "Upload backup", "Uploading…", a.webdavUpload)
				button("davRestore", "Restore from cloud", "Restoring…", a.webdavRestore)
			})
		})
	})
}
