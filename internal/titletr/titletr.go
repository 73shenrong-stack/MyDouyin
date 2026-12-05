// Package titletr translates short Chinese texts (drama titles, synopses) to
// English for display, using Google's free web translate endpoint. Lookups
// never block: Lookup returns a cached translation or "" and queues the text,
// and onChange runs once new translations have arrived so the UI can redraw.
package titletr

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"
)

const (
	endpoint     = "https://translate.googleapis.com/translate_a/single"
	cacheLimit   = 6000
	maxTextRunes = 600
	workers      = 3
	cooldown     = 3 * time.Minute
)

// Translator keeps a persistent cache of text -> English.
type Translator struct {
	client   *http.Client
	endpoint string
	file     string
	onChange func()

	mu       sync.Mutex
	cache    map[string]string
	pending  map[string]bool
	queue    chan string
	coolTill time.Time
	dirty    bool
	saving   bool
}

// New returns a Translator. file may be "" to skip persistence; onChange may be nil.
func New(client *http.Client, file string, onChange func()) *Translator {
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	t := &Translator{
		client:   client,
		endpoint: endpoint,
		file:     file,
		onChange: onChange,
		cache:    map[string]string{},
		pending:  map[string]bool{},
		queue:    make(chan string, 512),
	}
	t.load()
	for i := 0; i < workers; i++ {
		go t.worker()
	}
	return t
}

// HasHan reports whether s contains any Chinese character.
func HasHan(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

// Lookup returns the cached English text for s, or "" while it is unknown (or
// not worth translating). Unknown texts are queued for translation.
func (t *Translator) Lookup(s string) string {
	if t == nil {
		return ""
	}
	s = strings.TrimSpace(s)
	if s == "" || !HasHan(s) {
		return ""
	}
	if r := []rune(s); len(r) > maxTextRunes {
		s = string(r[:maxTextRunes])
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if v, ok := t.cache[s]; ok {
		return v
	}
	if t.pending[s] || time.Now().Before(t.coolTill) {
		return ""
	}
	select {
	case t.queue <- s:
		t.pending[s] = true
	default: // queue full: it will be asked for again on a later frame
	}
	return ""
}

func (t *Translator) worker() {
	for s := range t.queue {
		out, err := t.translate(s)
		t.mu.Lock()
		delete(t.pending, s)
		if err != nil {
			t.coolTill = time.Now().Add(cooldown)
			t.mu.Unlock()
			continue
		}
		if len(t.cache) >= cacheLimit {
			t.cache = map[string]string{}
		}
		t.cache[s] = out
		t.dirty = true
		cb := t.onChange
		t.mu.Unlock()
		t.scheduleSave()
		if cb != nil {
			cb()
		}
	}
}

func (t *Translator) translate(s string) (string, error) {
	q := url.Values{}
	q.Set("client", "gtx")
	q.Set("sl", "zh-CN")
	q.Set("tl", "en")
	q.Set("dt", "t")
	q.Set("q", s)
	req, err := http.NewRequest(http.MethodGet, t.endpoint+"?"+q.Encode(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0")
	resp, err := t.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("titletr: HTTP %d", resp.StatusCode)
	}
	return parse(body)
}

func parse(body []byte) (string, error) {
	var top []any
	if err := json.Unmarshal(body, &top); err != nil {
		return "", err
	}
	if len(top) == 0 {
		return "", fmt.Errorf("titletr: empty response")
	}
	sentences, ok := top[0].([]any)
	if !ok {
		return "", fmt.Errorf("titletr: unexpected payload")
	}
	var b strings.Builder
	for _, item := range sentences {
		seg, ok := item.([]any)
		if !ok || len(seg) == 0 {
			continue
		}
		if part, ok := seg[0].(string); ok {
			b.WriteString(part)
		}
	}
	out := strings.TrimSpace(b.String())
	if out == "" {
		return "", fmt.Errorf("titletr: empty translation")
	}
	return out, nil
}

func (t *Translator) load() {
	if t.file == "" {
		return
	}
	b, err := os.ReadFile(t.file)
	if err != nil {
		return
	}
	var m map[string]string
	if json.Unmarshal(b, &m) == nil && len(m) <= cacheLimit {
		t.cache = m
	}
}

// scheduleSave writes the cache a little after the last change.
func (t *Translator) scheduleSave() {
	if t.file == "" {
		return
	}
	t.mu.Lock()
	if t.saving {
		t.mu.Unlock()
		return
	}
	t.saving = true
	t.mu.Unlock()
	time.AfterFunc(5*time.Second, func() {
		t.mu.Lock()
		t.saving = false
		if !t.dirty {
			t.mu.Unlock()
			return
		}
		t.dirty = false
		b, err := json.Marshal(t.cache)
		t.mu.Unlock()
		if err != nil {
			return
		}
		if os.MkdirAll(filepath.Dir(t.file), 0o755) == nil {
			_ = os.WriteFile(t.file, b, 0o644)
		}
	})
}
