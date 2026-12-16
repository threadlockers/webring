package main

import "time"

type Verification struct {
	URL        string `json:"url"`
	Status     string `json:"status"`
	ValidUntil string `json:"valid_until"`
}

type VerificationSnapshot struct {
	Sites map[string]Verification `json:"sites"`
}

func hasVerifiedRingLink(entry WebringEntry, checks map[string]Verification, now time.Time) bool {
	check, ok := checks[entry.Name]
	if !ok || check.URL != entry.Url || (check.Status != "verified" && check.Status != "unreachable") {
		return false
	}
	expires, err := time.Parse(time.RFC3339, check.ValidUntil)
	return err == nil && expires.After(now)
}

func activeEntries(entries []WebringEntry, checks map[string]Verification, now time.Time) []WebringEntry {
	active := make([]WebringEntry, 0, len(entries))
	for _, entry := range entries {
		if hasVerifiedRingLink(entry, checks, now) {
			active = append(active, entry)
		}
	}
	return active
}
