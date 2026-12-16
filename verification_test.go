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
			if got := participates(entry, checks, now); got != test.want {
				t.Fatalf("participates = %v, want %v", got, test.want)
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
	for _, test := range []struct{ from, dir, destination string }{
		{"a", "next", "d"}, {"a", "prev", "d"}, {"d", "next", "a"}, {"d", "prev", "a"},
		{"b", "next", "d"}, {"b", "prev", "a"}, {"e", "next", "a"}, {"e", "prev", "d"},
	} {
		w := request(handler, "GET", "/redirect?from="+test.from+"&dir="+test.dir)
		if w.Code != http.StatusFound || w.Header().Get("Location") != "https://"+test.destination+".example/" {
			t.Errorf("%s %s returned %d %q", test.from, test.dir, w.Code, w.Header().Get("Location"))
		}
	}
	for range 50 {
		w := request(handler, "GET", "/random")
		if w.Code != http.StatusFound || (w.Header().Get("Location") != entries[0].Url && w.Header().Get("Location") != entries[3].Url) {
			t.Fatalf("random visited an unverified site: %d %q", w.Code, w.Header().Get("Location"))
		}
	}
	w := request(handler, "GET", "/webring/active")
	var active []WebringEntry
	if err := json.Unmarshal(w.Body.Bytes(), &active); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(active, []WebringEntry{entries[0], entries[3]}) {
		t.Fatalf("unexpected active list: %v", active)
	}
	index := request(handler, "GET", "/").Body.String()
	for _, entry := range entries {
		if !strings.Contains(index, `href="`+entry.Url+`"`) {
			t.Errorf("unverified site disappeared from the directory: %s", entry.Name)
		}
	}
}

func TestNoVerifiedSites(t *testing.T) {
	entries := []WebringEntry{{Name: "a", Url: "https://a.example/"}}
	handler := handlerFor(entries, nil)
	for _, path := range []string{"/random", "/redirect?from=a&dir=next", "/redirect?from=a&dir=prev"} {
		if w := request(handler, "GET", path); w.Code != http.StatusServiceUnavailable {
			t.Errorf("%s returned %d, want 503", path, w.Code)
		}
	}
	if body := request(handler, "GET", "/webring/active").Body.String(); strings.TrimSpace(body) != "[]" {
		t.Fatalf("empty active API = %q", body)
	}
	// With one verified participant, the ring safely wraps to that participant.
	handler = handlerFor(entries, verifiedChecks(entries))
	for _, path := range []string{"/random", "/redirect?from=a&dir=next", "/redirect?from=a&dir=prev"} {
		if w := request(handler, "GET", path); w.Code != http.StatusFound || w.Header().Get("Location") != entries[0].Url {
			t.Errorf("single-participant ring failed for %s", path)
		}
	}
}
