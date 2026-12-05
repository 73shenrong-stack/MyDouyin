package titletr

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestLookupTranslatesInBackgroundAndCaches(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Query().Get("q") != "消失十年" || r.URL.Query().Get("tl") != "en" {
			t.Errorf("unexpected query %v", r.URL.RawQuery)
		}
		_, _ = w.Write([]byte(`[[["Gone for ten years","消失十年",null,null,10]],null,"zh-CN"]`))
	}))
	defer srv.Close()

	changed := make(chan struct{}, 4)
	tr := New(srv.Client(), "", func() { changed <- struct{}{} })
	tr.endpoint = srv.URL

	if got := tr.Lookup("消失十年"); got != "" {
		t.Fatalf("first lookup = %q, want empty while pending", got)
	}
	select {
	case <-changed:
	case <-time.After(2 * time.Second):
		t.Fatal("onChange was not called")
	}
	if got := tr.Lookup("消失十年"); got != "Gone for ten years" {
		t.Fatalf("lookup after translation = %q", got)
	}
	if calls != 1 {
		t.Fatalf("server called %d times, want 1", calls)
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
