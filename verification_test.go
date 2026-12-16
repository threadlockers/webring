package main

import (
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"
)

func verifiedChecks(entries []WebringEntry) map[string]Verification {
	checks := make(map[string]Verification)
	for _, entry := range entries {
		checks[entry.Name] = Verification{URL: entry.Url, Status: "verified", ValidUntil: time.Now().Add(time.Hour).Format(time.RFC3339)}
	}
	return checks
}

func TestVerificationExpiry(t *testing.T) {
	now := time.Now()
	entry := WebringEntry{Name: "member", Url: "https://member.example/"}
	for _, test := range []struct {
		name, status, url, until string
		want                     bool
	}{
		{"verified", "verified", entry.Url, now.Add(time.Hour).Format(time.RFC3339), true},
		{"temporary outage", "unreachable", entry.Url, now.Add(time.Hour).Format(time.RFC3339), true},
		{"removed link", "missing", entry.Url, now.Add(time.Hour).Format(time.RFC3339), false},
		{"expired", "verified", entry.Url, now.Add(-time.Second).Format(time.RFC3339), false},
		{"changed destination", "verified", "https://old.example/", now.Add(time.Hour).Format(time.RFC3339), false},
		{"never verified", "unreachable", entry.Url, "", false},
		{"bad expiry", "verified", entry.Url, "invalid", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			checks := map[string]Verification{entry.Name: {URL: test.url, Status: test.status, ValidUntil: test.until}}
			if got := hasVerifiedRingLink(entry, checks, now); got != test.want {
				t.Fatalf("hasVerifiedRingLink = %v, want %v", got, test.want)
			}
		})
	}
}

func TestNavigationSkipsUnverifiedSites(t *testing.T) {
	entries := []WebringEntry{
		{Name: "a", Url: "https://a.example/"},
		{Name: "b", Url: "https://b.example/"},
		{Name: "c", Url: "https://c.example/"},
		{Name: "d", Url: "https://d.example/"},
		{Name: "e", Url: "https://e.example/"},
	}
	checks := verifiedChecks([]WebringEntry{entries[0], entries[3]})
	handler := handlerFor(entries, checks)
	for i, entry := range entries {
		for _, direction := range []struct {
			name string
			step int
		}{{"next", 1}, {"prev", -1}} {
			w := request(handler, "GET", "/redirect?from="+entry.Name+"&dir="+direction.name)
			candidate := (i + direction.step + len(entries)) % len(entries)
			for candidate != 0 && candidate != 3 {
				candidate = (candidate + direction.step + len(entries)) % len(entries)
			}
			want := entries[candidate].Url
			if w.Code != http.StatusFound || w.Header().Get("Location") != want {
				t.Errorf("%s %s returned %d %q, want %q", entry.Name, direction.name, w.Code, w.Header().Get("Location"), want)
			}
		}
	}
	for _, path := range []string{"/webring", "/webring/active"} {
		w := request(handler, "GET", path)
		var active []WebringEntry
		if err := json.Unmarshal(w.Body.Bytes(), &active); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(active, []WebringEntry{entries[0], entries[3]}) {
			t.Fatalf("%s included unverified sites or changed order: %v", path, active)
		}
	}
	for range 30 {
		w := request(handler, "GET", "/random")
		if w.Code != http.StatusFound || (w.Header().Get("Location") != entries[0].Url && w.Header().Get("Location") != entries[3].Url) {
			t.Fatalf("random visited an unverified site: %d %q", w.Code, w.Header().Get("Location"))
		}
	}
	for _, entry := range entries {
		w := request(handler, "GET", "https://"+entry.Name+".seggs.lol/")
		want := http.StatusNotFound
		if entry.Name == "a" || entry.Name == "d" {
			want = http.StatusFound
		}
		if w.Code != want {
			t.Errorf("alias %s returned %d, want %d", entry.Name, w.Code, want)
		}
	}
	index := request(handler, "GET", "/").Body.String()
	for _, entry := range entries {
		if !strings.Contains(index, `href="`+entry.Url+`"`) {
			t.Errorf("site disappeared from the directory: %s", entry.Name)
		}
		marked := strings.Contains(index, `href="`+entry.Url+`">`+host(entry.Url)+`</a> <span class="ring-status">(ring link not updated)</span>`)
		if want := entry.Name != "a" && entry.Name != "d"; marked != want {
			t.Errorf("%s warning = %v, want %v", entry.Name, marked, want)
		}
	}
}

func TestNoVerifiedSitesDoNotNavigate(t *testing.T) {
	entries := []WebringEntry{{Name: "a", Url: "https://a.example/"}}
	handler := handlerFor(entries, nil)
	for _, path := range []string{"/random", "/redirect?from=a&dir=next", "/redirect?from=a&dir=prev"} {
		if w := request(handler, "GET", path); w.Code != http.StatusServiceUnavailable || w.Header().Get("Location") != "" {
			t.Errorf("unverified single-site ring allowed navigation for %s: %d %q", path, w.Code, w.Header().Get("Location"))
		}
	}
	index := request(handler, "GET", "/").Body.String()
	if strings.Count(index, "(ring link not updated)") != 1 {
		t.Fatal("unverified site needs one note")
	}
	for _, path := range []string{"/webring", "/webring/active"} {
		w := request(handler, "GET", path)
		if w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != "[]" {
			t.Fatalf("empty participants must return an empty JSON array: %s", w.Body.String())
		}
	}
}

func TestSingleVerifiedSiteWraps(t *testing.T) {
	entries := []WebringEntry{{Name: "a", Url: "https://a.example/"}, {Name: "b", Url: "https://b.example/"}}
	handler := handlerFor(entries, verifiedChecks(entries[:1]))
	for _, path := range []string{"/random", "/redirect?from=a&dir=prev", "/redirect?from=a&dir=next", "/redirect?from=b&dir=next"} {
		w := request(handler, "GET", path)
		if w.Code != http.StatusFound || w.Header().Get("Location") != entries[0].Url {
			t.Fatalf("single participant failed for %s: %d %q", path, w.Code, w.Header().Get("Location"))
		}
	}
}

func TestExpiryExcludesSitesOnEachRequest(t *testing.T) {
	entries := []WebringEntry{{Name: "a", Url: "https://a.example/"}}
	checks := verifiedChecks(entries)
	handler := handlerFor(entries, checks)
	if request(handler, "GET", "/random").Code != http.StatusFound {
		t.Fatal("verified site should participate")
	}
	check := checks["a"]
	check.ValidUntil = time.Now().Add(-time.Second).Format(time.RFC3339)
	checks["a"] = check
	for _, path := range []string{"/random", "/redirect?from=a&dir=next"} {
		if request(handler, "GET", path).Code != http.StatusServiceUnavailable {
			t.Fatalf("expired site still participates: %s", path)
		}
	}
	for _, path := range []string{"/webring", "/webring/active"} {
		if strings.TrimSpace(request(handler, "GET", path).Body.String()) != "[]" {
			t.Fatalf("expired site still in API: %s", path)
		}
	}
	if request(handler, "GET", "https://a.seggs.lol/").Code != http.StatusNotFound {
		t.Fatal("expired site alias still redirects")
	}
}

func TestWarningAppearsWhenVerificationExpires(t *testing.T) {
	entries := []WebringEntry{{Name: "a", Url: "https://a.example/"}}
	now := time.Now()
	checks := map[string]Verification{"a": {URL: entries[0].Url, Status: "verified", ValidUntil: now.Add(time.Hour).Format(time.RFC3339)}}
	before := string(renderIndex(entries, checks, now))
	after := string(renderIndex(entries, checks, now.Add(2*time.Hour)))
	if strings.Contains(before, "(ring link not updated)") || !strings.Contains(after, "(ring link not updated)") {
		t.Fatal("warning must follow current verification, including expiry")
	}
	if !strings.Contains(after, `href="https://a.example/"`) {
		t.Fatal("expiry removed the site")
	}
}
