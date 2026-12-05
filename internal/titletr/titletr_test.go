package titletr

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func waitChanged(t *testing.T, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(3 * time.Second):
		t.Fatal("onChange was not called")
	}
}

func TestBatchTranslatesManyTextsInOneRequest(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_ = r.ParseForm()
		qs := r.PostForm["q"]
		if len(qs) != 2 {
			t.Errorf("batch carried %d texts, want 2", len(qs))
		}
		_, _ = w.Write([]byte(`[["Gone for ten years","zh-CN"],["The Immortal Boss","zh-CN"]]`))
	}))
	defer srv.Close()

	changed := make(chan struct{}, 4)
	tr := New(srv.Client(), "", func() { changed <- struct{}{} })
	tr.clients5 = srv.URL

	if got := tr.Lookup("消失十年"); got != "" {
		t.Fatalf("first lookup = %q, want empty while pending", got)
	}
	tr.Lookup("我是修仙大佬")
	waitChanged(t, changed)
	if got := tr.Lookup("消失十年"); got != "Gone for ten years" {
		t.Fatalf("lookup after translation = %q", got)
	}
	if got := tr.Lookup("我是修仙大佬"); got != "The Immortal Boss" {
		t.Fatalf("second = %q", got)
	}
	if calls.Load() != 1 {
		t.Fatalf("server called %d times, want 1", calls.Load())
	}
}

func TestFallsBackToSingleEndpointWhenBatchFails(t *testing.T) {
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "no", http.StatusTooManyRequests)
	}))
	defer bad.Close()
	good := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[[["Hello","你好",null,null,10]],null,"zh-CN"]`))
	}))
	defer good.Close()

	changed := make(chan struct{}, 4)
	tr := New(good.Client(), "", func() { changed <- struct{}{} })
	tr.clients5 = bad.URL
	tr.gtx = good.URL
	tr.Lookup("你好")
	waitChanged(t, changed)
	if got := tr.Lookup("你好"); got != "Hello" {
		t.Fatalf("got %q", got)
	}
}

func TestLookupSkipsTextWithoutChinese(t *testing.T) {
	tr := New(nil, "", nil)
	if got := tr.Lookup("Already English 123"); got != "" {
		t.Fatalf("got %q", got)
	}
	if got := tr.Lookup("  "); got != "" {
		t.Fatalf("got %q", got)
	}
}

func TestCacheEvictsOldest(t *testing.T) {
	tr := New(nil, "", nil)
	tr.mu.Lock()
	for i := 0; i < cacheLimit+50; i++ {
		tr.put(string(rune('a'+i%26))+string(rune(0x4e00+i)), "x")
	}
	n := len(tr.cache)
	tr.mu.Unlock()
	if n > cacheLimit {
		t.Fatalf("cache holds %d entries, limit %d", n, cacheLimit)
	}
}
