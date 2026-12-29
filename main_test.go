package main

import (
	"encoding/json"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

func ringEntries(t *testing.T) []WebringEntry {
	t.Helper()
	var entries []WebringEntry
	if err := json.Unmarshal(webringRaw, &entries); err != nil {
		t.Fatal(err)
	}
	return entries
}

func request(handler http.Handler, method, target string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(method, target, nil))
	return w
}

func TestRingNavigation(t *testing.T) {
	entries := ringEntries(t)
	handler := handlerFor(entries, verifiedChecks(entries))
	if len(entries) == 0 {
		t.Fatal("the published ring must have members")
	}
	for i, entry := range entries {
		for _, direction := range []struct {
			name   string
			offset int
		}{{"prev", -1}, {"next", 1}} {
			t.Run(entry.Name+"/"+direction.name, func(t *testing.T) {
				target := "/redirect?from=" + url.QueryEscape(entry.Name) + "&dir=" + direction.name
				w := request(handler, "GET", target)
				want := entries[(i+direction.offset+len(entries))%len(entries)].Url
				if w.Code != http.StatusFound || w.Header().Get("Location") != want {
					t.Fatalf("got %d %q; want 302 %q", w.Code, w.Header().Get("Location"), want)
				}
			})
		}
	}
	for _, target := range []string{
		"/redirect", "/redirect?from=mukesh", "/redirect?dir=next",
		"/redirect?from=missing&dir=next", "/redirect?from=mukesh&dir=other",
	} {
		w := request(handler, "GET", target)
		if w.Code != http.StatusBadRequest || w.Header().Get("Access-Control-Allow-Origin") != "*" {
			t.Errorf("%s: got %d, expected a CORS-enabled 400", target, w.Code)
		}
	}
}

func TestMemberAPIAndAliases(t *testing.T) {
	entries := ringEntries(t)
	handler := handlerFor(entries, verifiedChecks(entries))
	w := request(handler, "GET", "/webring")
	var got []WebringEntry
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if w.Code != http.StatusOK || !reflect.DeepEqual(got, entries) {
		t.Fatal("member API changed the ring's entries or order")
	}
	for _, entry := range entries {
		for _, hostname := range []string{
			strings.ToLower(entry.Name) + ".seggs.lol",
			strings.ToUpper(entry.Name) + ".SEGGS.LOL",
		} {
			w := request(handler, "GET", "https://"+hostname+"/")
			if w.Code != http.StatusFound || w.Header().Get("Location") != entry.Url {
				t.Errorf("alias %s: got %d %q", hostname, w.Code, w.Header().Get("Location"))
			}
		}
	}
	for _, path := range []string{"/webring", "/redirect", "/random"} {
		w := request(handler, "OPTIONS", path)
		if w.Code != http.StatusNoContent || w.Header().Get("Access-Control-Allow-Origin") != "*" {
			t.Errorf("OPTIONS %s: got %d without expected CORS response", path, w.Code)
		}
	}
}

func TestRandomSite(t *testing.T) {
	entries := ringEntries(t)
	handler := handlerFor(entries, verifiedChecks(entries))
	valid := make(map[string]bool)
	for _, entry := range ringEntries(t) {
		valid[entry.Url] = true
	}
	for range 20 {
		w := request(handler, "GET", "/random")
		if w.Code != http.StatusFound || !valid[w.Header().Get("Location")] {
			t.Fatalf("random site returned %d %q", w.Code, w.Header().Get("Location"))
		}
	}
}

func TestEmptyRingRandom(t *testing.T) {
	original := webringRaw
	t.Cleanup(func() { webringRaw = original })
	webringRaw = []byte("[]")
	w := request(newHandler(), "GET", "/random")
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("empty ring returned %d", w.Code)
	}
}

func TestPagesAndAssets(t *testing.T) {
	handler := newHandler()
	for _, path := range []string{"/", "/blog/", "/blog/welcome"} {
		w := request(handler, "GET", path)
		if w.Code != http.StatusOK || !strings.Contains(w.Header().Get("Content-Type"), "text/html") {
			t.Fatalf("%s: got %d %s", path, w.Code, w.Header().Get("Content-Type"))
		}
		body := w.Body.String()
		if !strings.Contains(body, `href="/style.css"`) || !strings.Contains(body, `href="/assets/threadlocked-mark.png"`) {
			t.Errorf("%s is missing the shared style or favicon", path)
		}
		if strings.Contains(body, "<!--") {
			t.Errorf("%s has an unfilled template placeholder", path)
		}
	}
	for _, asset := range []struct{ path, kind string }{
		{"/style.css", "text/css"}, {"/webring.js", "javascript"},
		{"/assets/threadlocked-mark.png", "image/png"},
		{"/assets/badge-light.png", "image/png"}, {"/assets/badge-dark.png", "image/png"},
	} {
		w := request(handler, "GET", asset.path)
		if w.Code != http.StatusOK || !strings.Contains(w.Header().Get("Content-Type"), asset.kind) || w.Body.Len() == 0 {
			t.Errorf("asset %s: got %d %q", asset.path, w.Code, w.Header().Get("Content-Type"))
		}
	}
	for _, path := range []string{"/missing", "/blog/missing", "/assets/missing.png"} {
		if w := request(handler, "GET", path); w.Code != http.StatusNotFound {
			t.Errorf("%s: got %d instead of 404", path, w.Code)
		}
	}
	w := request(handler, "GET", "/blog/welcome")
	if !strings.Contains(w.Body.String(), "<h1>Welcome</h1>") || !strings.Contains(w.Body.String(), `<time datetime="2026-06-30">2026-06-30</time>`) {
		t.Fatal("post title or visible date is missing")
	}
	index := request(handler, "GET", "/").Body.String()
	if strings.Count(index, `class="member-list"`) != 1 || strings.Contains(strings.ToLower(index), "founder") {
		t.Fatal("all members must share one directory list without a founders section")
	}
	for _, entry := range ringEntries(t) {
		if !strings.Contains(index, `data-name="`+html.EscapeString(entry.Name)+`"`) {
			t.Errorf("member %s is absent from the directory", entry.Name)
		}
	}
}

func TestMemberIcons(t *testing.T) {
	if got := favicon("https://no-icon.example/"); got != "/assets/favicons/link.svg" {
		t.Errorf("unknown site: got %q, want the generic icon", got)
	}
	handler := newHandler()
	index := request(handler, "GET", "/").Body.String()
	for _, entry := range ringEntries(t) {
		icon := favicon(entry.Url)
		if !strings.Contains(index, `<a href="`+html.EscapeString(entry.Url)+`"><img class="link-icon" src="`+icon+`"`) {
			t.Errorf("%s is listed without its icon", entry.Name)
		}
		if w := request(handler, "GET", icon); w.Code != http.StatusOK || !strings.HasPrefix(w.Header().Get("Content-Type"), "image/") {
			t.Errorf("%s: got %d %q", icon, w.Code, w.Header().Get("Content-Type"))
		}
	}
	if w := request(handler, "GET", "/assets/favicons/"); w.Code != http.StatusNotFound {
		t.Errorf("icon directory listing: got %d instead of 404", w.Code)
	}
}

func TestPostMetadataIsEscaped(t *testing.T) {
	page := string(renderPostPage(BlogPost{
		Title: `A <test> & "title"`, Date: `2026-12-16`, Content: `<p>Body</p>`,
	}))
	if strings.Count(page, "A &lt;test&gt; &amp; &#34;title&#34;") != 2 || strings.Count(page, "2026-12-16") != 2 {
		t.Fatal("metadata must be escaped and appear in both the head and article")
	}
	if !strings.Contains(page, "<p>Body</p>") {
		t.Fatal("rendered Markdown must remain HTML")
	}
}
