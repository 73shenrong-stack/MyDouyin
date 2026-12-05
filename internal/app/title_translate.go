package app

import (
	"net/http"
	"path/filepath"
	"time"

	mygonetproxy "github.com/egoist/mygo/netproxy"

	"douyin/internal/titletr"
)

// trText is s as it is shown: its English translation when "Translate titles
// to English" is on and the translation has arrived, else s itself. It never
// blocks; a missing translation is fetched in the background and the window
// redraws once it is there.
func (a *app) trText(s string) string {
	if !a.translateTitles || s == "" {
		return s
	}
	if a.titleTr == nil {
		a.titleTr = a.newTitleTranslator()
	}
	if en := a.titleTr.Lookup(s); en != "" {
		return en
	}
	return s
}

func (a *app) newTitleTranslator() *titletr.Translator {
	client := &http.Client{Timeout: 15 * time.Second, Transport: mygonetproxy.Transport().Clone()}
	file := ""
	if f := settingsFile(); f != "" {
		file = filepath.Join(filepath.Dir(f), "title-translations.json")
	}
	return titletr.New(client, file, func() { a.post(func() { a.redraw() }) })
}
