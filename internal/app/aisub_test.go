package app

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"douyin/internal/aisub"
	"douyin/internal/dy"
)

type fakeAISubEngine struct {
	mu       sync.Mutex
	starts   []aisub.StreamSource
	lastCfg  aisub.Config
	testMsg  string
	testErr  error
	sessions []*fakeAISubSession
	cue      aisub.Cue
	hasCue   bool
	status   aisub.Status
}

func (e *fakeAISubEngine) Start(_ context.Context, cfg aisub.Config, src aisub.StreamSource, _ func()) (aisub.Session, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.lastCfg = cfg
	e.starts = append(e.starts, src)
	s := &fakeAISubSession{
		status: e.status,
		cue:    e.cue,
		hasCue: e.hasCue,
	}
	e.sessions = append(e.sessions, s)
	return s, nil
}

func (e *fakeAISubEngine) TestConfig(_ context.Context, cfg aisub.Config) (string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.lastCfg = cfg
	return e.testMsg, e.testErr
}

type fakeAISubSession struct {
	mu        sync.Mutex
	lastAt    time.Duration
	lastPause bool
	closed    bool
	status    aisub.Status
	cue       aisub.Cue
	hasCue    bool
}

func (s *fakeAISubSession) UpdatePlayhead(at time.Duration, paused bool) {
	s.mu.Lock()
	s.lastAt = at
	s.lastPause = paused
	s.mu.Unlock()
}

func (s *fakeAISubSession) Snapshot(time.Duration) (aisub.Status, aisub.Cue, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.status, s.cue, s.hasCue
}

func (s *fakeAISubSession) Cues() []aisub.Cue {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.hasCue {
		return nil
	}
	return []aisub.Cue{s.cue}
}

func (s *fakeAISubSession) Close() {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
}

func TestAISubSettingsPresetPersistAndTestConnection(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "settings.json")
	eng := &fakeAISubEngine{testMsg: "Groq 接口正常"}

	a := withRoots(&app{pages: []*page{stub("推荐", 1)}, posted: make(chan func(), 16)})
	a.aiSub.engine = eng
	a.loadSettings(file)

	tt := newTester(a)
	if err := tt.Click("Settings"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("AI subtitles"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	// Clicking a preset fills BaseURL and Model without downloading anything.
	if err := tt.Click("Fill in Groq template"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.aiSub.cfg.BaseURL != "https://api.groq.com/openai/v1" || a.aiSub.cfg.Model != "whisper-large-v3-turbo" {
		t.Fatalf("preset not applied: %+v", a.aiSub.cfg)
	}
	if a.aiSub.cfg.APIKey != "" {
		t.Fatalf("preset must not ship an API key: %q", a.aiSub.cfg.APIKey)
	}

	a.aiSub.cfg.APIKey = "sk-test-key"
	tt.Scroll(650, 300, 0, 420)
	tt.Frame()
	if err := tt.Click("AI subtitles bilingual toggle"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Auto-enable AI subtitles when there are none"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	// Switch to custom LLM translation and verify conditional LLM fields appear.
	if err := tt.Click("Subtitle translation method"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Custom AI translation"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Custom AI translation endpoint (OpenAI-compatible Chat Completions)") {
		t.Fatalf("LLM translation card did not appear: %q", tt.Texts())
	}
	a.aiSub.cfg.LLMBaseURL = "https://api.openai.com/v1"
	a.aiSub.cfg.LLMModel = "gpt-4o-mini"

	if err := tt.Click("Test connection"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, a, tt, "test connection finished", func() bool {
		return !a.aiSub.testBusy && tt.HasText("Available: Groq 接口正常")
	})

	flushTestSettings(t, a)
	next := &app{}
	next.loadSettings(file)
	if next.aiSub.cfg.BaseURL != "https://api.groq.com/openai/v1" ||
		next.aiSub.cfg.APIKey != "sk-test-key" ||
		next.aiSub.cfg.Model != "whisper-large-v3-turbo" ||
		next.aiSub.cfg.TranslateMode != aisub.TranslateLLM ||
		next.aiSub.cfg.LLMBaseURL != "https://api.openai.com/v1" ||
		next.aiSub.cfg.LLMModel != "gpt-4o-mini" ||
		!next.aiSub.cfg.Bilingual ||
		!next.aiSub.autoEnable {
		t.Fatalf("AI subtitle settings did not round-trip: cfg=%+v auto=%v", next.aiSub.cfg, next.aiSub.autoEnable)
	}
}

func TestAISubPlayerMenuRedirectAndBilingualOverlay(t *testing.T) {
	t.Parallel()
	p := stub("推荐", 1)
	s := p.list[0]
	s.v = dy.Video{ID: "vid-foreign-1", PlayURL: "https://example.com/movie.mp4", Duration: 2 * time.Minute}
	ready(t, s)

	eng := &fakeAISubEngine{
		status: aisub.Status{Kind: aisub.StatusRunning, CueCount: 1},
		cue: aisub.Cue{
			Start:      0,
			End:        10 * time.Second,
			Text:       "May the force be with you",
			Translated: "愿原力与你同在",
		},
		hasCue: true,
	}
	a := withRoots(&app{pages: []*page{p}})
	a.aiSub.engine = eng
	tt := newTesterSized(a, 1400, 820)
	tt.Frame()

	// Unconfigured click on AI live subtitles opens Settings -> AI subtitles instead of failing silently.
	if err := tt.Click("Subtitles: Subtitles"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("AI live subtitles (not configured)"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.settingsOpen || a.settingsPage != settingsAISub {
		t.Fatalf("expected settings dialog on AI subtitles page, open=%v page=%v", a.settingsOpen, a.settingsPage)
	}

	// Configure endpoint + bilingual display, close settings, and enable AI subtitles.
	a.aiSub.cfg = aisub.Config{
		BaseURL:   "http://127.0.0.1:8080/v1",
		Model:     "whisper-1",
		Bilingual: true,
	}
	a.settingsOpen = false
	tt.Frame()

	if err := tt.Click("Subtitles: Subtitles"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("AI live subtitles"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	if !a.aiSub.on {
		t.Fatal("AI subtitles should be enabled")
	}
	if !tt.HasText("愿原力与你同在") || !tt.HasText("May the force be with you") {
		t.Fatalf("expected bilingual AI subtitle cue on stage, texts=%q", tt.Texts())
	}
	eng.mu.Lock()
	started := len(eng.starts)
	var sess *fakeAISubSession
	if len(eng.sessions) > 0 {
		sess = eng.sessions[0]
	}
	eng.mu.Unlock()
	if started != 1 || sess == nil {
		t.Fatalf("expected 1 started session, got %d", started)
	}

	// Turning off closes the session and hides the overlay.
	if err := tt.Click("Subtitles: AI subtitles"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Turn off subtitles"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	sess.mu.Lock()
	closed := sess.closed
	sess.mu.Unlock()
	if a.aiSub.on || !closed {
		t.Fatalf("expected AI subtitles off and session closed, on=%v closed=%v", a.aiSub.on, closed)
	}
	if tt.HasText("愿原力与你同在") {
		t.Fatal("AI subtitle cue should disappear after turning off")
	}
}
