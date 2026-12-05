// Package titletr translates Chinese texts (drama titles, synopses, comments)
// to English for display, using Google's free web translate endpoints. Lookup
// never blocks: it returns a cached translation or "" and queues the text.
// Queued texts are translated in batches and onChange runs (at most a few
// times a second) once new translations have arrived, so the UI can redraw.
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
	"sync/atomic"
	"time"
	"unicode"
)

const (
	clients5URL = "https://clients5.google.com/translate_a/t"
	gtxURL      = "https://translate.googleapis.com/translate_a/single"

	cacheLimit    = 6000
	persistLimit  = 4000 // entries kept on disk
	persistMaxLen = 120  // runes: longer texts (comments, synopses) stay in memory only
	maxTextRunes  = 600
	batchSize     = 25
	batchWait     = 120 * time.Millisecond
	cooldown      = 3 * time.Minute
	redrawEvery   = 250 * time.Millisecond
)

// Translator keeps a cache of text -> English.
type Translator struct {
	client     *http.Client
	clients5   string
	gtx        string
	file       string
	onChange   func()
	redrawing  atomic.Bool
	mu         sync.Mutex
	cache      map[string]string
	order      []string // insertion order, for eviction
	pending    map[string]bool
	queue      chan string
	coolClient time.Time // per-provider cooldowns
	coolGTX    time.Time
	dirty      bool
	saving     bool
}

// New returns a Translator. file may be "" to skip persistence; onChange may be nil.
func New(client *http.Client, file string, onChange func()) *Translator {
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	t := &Translator{
		client:   client,
		clients5: clients5URL,
		gtx:      gtxURL,
		file:     file,
		onChange: onChange,
		cache:    map[string]string{},
		pending:  map[string]bool{},
		queue:    make(chan string, 1024),
	}
	t.load()
	go t.loop()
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
	if t.pending[s] {
		return ""
	}
	now := time.Now()
	if now.Before(t.coolClient) && now.Before(t.coolGTX) {
		return "" // every provider is cooling down
	}
	select {
	case t.queue <- s:
		t.pending[s] = true
	default: // queue full: it is asked for again on a later frame
	}
	return ""
}

// loop gathers queued texts into batches and translates them.
func (t *Translator) loop() {
	for first := range t.queue {
		batch := []string{first}
		timer := time.NewTimer(batchWait)
	gather:
		for len(batch) < batchSize {
			select {
			case s := <-t.queue:
				batch = append(batch, s)
			case <-timer.C:
				break gather
			}
		}
		timer.Stop()
		t.run(batch)
	}
}

func (t *Translator) run(batch []string) {
	out := t.translateBatch(batch)
	t.mu.Lock()
	for _, s := range batch {
		delete(t.pending, s)
	}
	changed := false
	for i, s := range batch {
		if out[i] == "" {
			continue
		}
		t.put(s, out[i])
		changed = true
	}
	if changed {
		t.dirty = true
	}
	t.mu.Unlock()
	if changed {
		t.scheduleSave()
		t.notify()
	}
}

// put stores one translation, evicting the oldest entries past the limit.
// The caller holds t.mu.
func (t *Translator) put(s, en string) {
	if _, ok := t.cache[s]; !ok {
		t.order = append(t.order, s)
	}
	t.cache[s] = en
	if len(t.order) > cacheLimit {
		drop := len(t.order) - cacheLimit*9/10
		for _, old := range t.order[:drop] {
			delete(t.cache, old)
		}
		t.order = append([]string(nil), t.order[drop:]...)
	}
}

// notify runs onChange at most once per redrawEvery.
func (t *Translator) notify() {
	if t.onChange == nil || !t.redrawing.CompareAndSwap(false, true) {
		return
	}
	time.AfterFunc(redrawEvery, func() {
		t.redrawing.Store(false)
		t.onChange()
	})
}

// translateBatch returns one English text per input ("" where it failed).
func (t *Translator) translateBatch(batch []string) []string {
	out := make([]string, len(batch))
	now := time.Now()
	if !now.Before(t.coolClient) {
		res, err := t.callClients5(batch)
		if err == nil {
			return res
		}
		t.mu.Lock()
		t.coolClient = time.Now().Add(cooldown)
		t.mu.Unlock()
	}
	if time.Now().Before(t.coolGTX) {
		return out
	}
	// google single: one text per request, a few at a time
	var wg sync.WaitGroup
	sem := make(chan struct{}, 3)
	var failed atomic.Bool
	for i, s := range batch {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, s string) {
			defer wg.Done()
			defer func() { <-sem }()
			if r, err := t.callGTX(s); err == nil {
				out[i] = r
			} else {
				failed.Store(true)
			}
		}(i, s)
	}
	wg.Wait()
	if failed.Load() {
		allBad := true
		for _, r := range out {
			if r != "" {
				allBad = false
			}
		}
		if allBad {
			t.mu.Lock()
			t.coolGTX = time.Now().Add(cooldown)
			t.mu.Unlock()
		}
	}
	return out
}

func (t *Translator) callClients5(batch []string) ([]string, error) {
	form := url.Values{}
	for _, s := range batch {
		form.Add("q", s)
	}
	req, err := http.NewRequest(http.MethodPost, t.clients5+"?client=dict-chrome-ex&sl=auto&tl=en", strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=UTF-8")
	body, err := t.do(req)
	if err != nil {
		return nil, err
	}
	return parseClients5(body, len(batch))
}

func (t *Translator) callGTX(s string) (string, error) {
	q := url.Values{}
	q.Set("client", "gtx")
	q.Set("sl", "auto")
	q.Set("tl", "en")
	q.Set("dt", "t")
	q.Set("q", s)
	req, err := http.NewRequest(http.MethodGet, t.gtx+"?"+q.Encode(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0")
	body, err := t.do(req)
	if err != nil {
		return "", err
	}
	return parseGTX(body)
}

func (t *Translator) do(req *http.Request) ([]byte, error) {
	resp, err := t.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("titletr: HTTP %d", resp.StatusCode)
	}
	return body, nil
}

// parseClients5 decodes `[["translated","srcLang"], ...]` or `["translated", ...]`.
func parseClients5(body []byte, want int) ([]string, error) {
	var raw []any
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, err
	}
	if want == 1 && len(raw) > 0 {
		if s, ok := raw[0].(string); ok {
			return []string{strings.TrimSpace(s)}, nil
		}
	}
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		switch v := item.(type) {
		case []any:
			if len(v) > 0 {
				if s, ok := v[0].(string); ok {
					out = append(out, strings.TrimSpace(s))
				}
			}
		case string:
			out = append(out, strings.TrimSpace(v))
		}
	}
	if len(out) != want {
		return nil, fmt.Errorf("titletr: clients5 returned %d items for %d inputs", len(out), want)
	}
	return out, nil
}

func parseGTX(body []byte) (string, error) {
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
	if json.Unmarshal(b, &m) != nil {
		return
	}
	for k, v := range m {
		t.put(k, v)
	}
}

// scheduleSave writes the short entries a little after the last change.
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
		keep := map[string]string{}
		// newest first, so the limit drops the oldest
		for i := len(t.order) - 1; i >= 0 && len(keep) < persistLimit; i-- {
			k := t.order[i]
			if v, ok := t.cache[k]; ok && len([]rune(k)) <= persistMaxLen {
				keep[k] = v
			}
		}
		b, err := json.Marshal(keep)
		t.mu.Unlock()
		if err != nil {
			return
		}
		if os.MkdirAll(filepath.Dir(t.file), 0o755) == nil {
			_ = os.WriteFile(t.file, b, 0o644)
		}
	})
}
