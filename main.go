package main

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"html"
	"log/slog"
	"math/rand"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/yuin/goldmark"
)

type WebringEntry struct {
	Name string `json:"name"`
	Url  string `json:"url"`
	Gh   string `json:"gh"`
}

type BlogPost struct {
	Slug     string
	Title    string
	Date     string
	Content  string
	External string
}

//go:embed webring.json
var webringRaw []byte

//go:embed verification.json
var verificationRaw []byte

//go:embed index.html
var indexHTML []byte

//go:embed blog.html
var blogHTML []byte

//go:embed post.html
var postHTML []byte

//go:embed posts/*.md
var postsFS embed.FS

//go:embed style.css webring.js assets/*
var staticFS embed.FS

var hostsToIgnore = []string{"ring.seggs.lol", "seggs.lol", "www.seggs.lol", "links.seggs.lol"}

// host strips the scheme and a leading "www." from a url for display.
func host(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return raw
	}
	return strings.TrimPrefix(u.Host, "www.")
}

// favicons maps a hostname to its file in assets/favicons, whatever the format.
var favicons = loadFavicons()

func loadFavicons() map[string]string {
	files, err := staticFS.ReadDir("assets/favicons")
	if err != nil {
		slog.Error("failed to read favicons directory", "error", err)
		os.Exit(1)
	}
	icons := make(map[string]string, len(files))
	for _, f := range files {
		icons[strings.TrimSuffix(f.Name(), path.Ext(f.Name()))] = f.Name()
	}
	return icons
}

// favicon returns the path of a site's icon, or of the generic link icon.
func favicon(raw string) string {
	if u, err := url.Parse(raw); err == nil {
		if name, ok := favicons[strings.ToLower(u.Hostname())]; ok {
			return "/assets/favicons/" + name
		}
	}
	return "/assets/favicons/link.svg"
}

func buildMembers(entries []WebringEntry, checks map[string]Verification, now time.Time) string {
	var b strings.Builder
	for _, e := range entries {
		name := html.EscapeString(e.Name)
		b.WriteString(`<li data-name="` + name + `">`)
		b.WriteString(`<a href="` + html.EscapeString(e.Url) + `">`)
		b.WriteString(`<img class="link-icon" src="` + html.EscapeString(favicon(e.Url)) + `" width="16" height="16" alt="" loading="lazy" decoding="async">`)
		b.WriteString(html.EscapeString(host(e.Url)) + `</a>`)
		if !hasVerifiedRingLink(e, checks, now) {
			b.WriteString(` <span class="ring-status">(ring link not updated)</span>`)
		}
		b.WriteString("</li>\n")
	}
	return b.String()
}

func renderIndex(members []WebringEntry, checks map[string]Verification, now time.Time) []byte {
	return []byte(strings.Replace(string(indexHTML), "<!--MEMBERS-->", buildMembers(members, checks, now), 1))
}

func parsePost(data []byte) (BlogPost, error) {
	parts := bytes.SplitN(data, []byte("---\n"), 3)
	if len(parts) < 3 {
		return BlogPost{}, fmt.Errorf("invalid frontmatter")
	}
	var p BlogPost
	for _, line := range bytes.Split(parts[1], []byte("\n")) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		kv := bytes.SplitN(line, []byte(": "), 2)
		if len(kv) != 2 {
			continue
		}
		key := string(bytes.TrimSpace(kv[0]))
		val := string(bytes.TrimSpace(kv[1]))
		switch key {
		case "title":
			p.Title = val
		case "date":
			p.Date = val
		case "slug":
			p.Slug = val
		case "external":
			p.External = val
		}
	}
	if p.Title == "" {
		return BlogPost{}, fmt.Errorf("missing title in frontmatter")
	}
	if p.Slug == "" {
		if p.External != "" {
			p.Slug = strings.ToLower(strings.ReplaceAll(p.Title, " ", "-"))
		} else {
			return BlogPost{}, fmt.Errorf("missing slug in frontmatter")
		}
	}
	p.Content = string(parts[2])
	return p, nil
}

func renderBlogIndex(posts []BlogPost) []byte {
	var b strings.Builder
	for _, p := range posts {
		href := "/blog/" + url.PathEscape(p.Slug)
		if p.External != "" {
			href = p.External
		}
		b.WriteString(`<article><h2><a href="` + html.EscapeString(href) + `">`)
		b.WriteString(html.EscapeString(p.Title) + `</a></h2>`)
		b.WriteString(`<p class="article-date"><time datetime="` + html.EscapeString(p.Date) + `">`)
		b.WriteString(html.EscapeString(p.Date) + `</time></p></article>`)
	}
	if len(posts) == 0 {
		b.WriteString(`<p>No updates yet.</p>`)
	}
	return []byte(strings.Replace(string(blogHTML), "<!--POSTS-->", b.String(), 1))
}

func renderPostPage(p BlogPost) []byte {
	return []byte(strings.NewReplacer(
		"<!--TITLE-->", html.EscapeString(p.Title),
		"<!--DATE-->", html.EscapeString(p.Date),
		"<!--CONTENT-->", p.Content,
	).Replace(string(postHTML)))
}

func newHandler() http.Handler {
	var webring []WebringEntry
	if err := json.Unmarshal(webringRaw, &webring); err != nil {
		slog.Error("failed to unmarshal webring json file", "error", err)
		os.Exit(1)
	}
	var snapshot VerificationSnapshot
	if err := json.Unmarshal(verificationRaw, &snapshot); err != nil {
		slog.Error("failed to read backlink verification", "error", err)
		os.Exit(1)
	}
	return handlerFor(webring, snapshot.Sites)
}

func handlerFor(webring []WebringEntry, checks map[string]Verification) http.Handler {
	md := goldmark.New()

	entries, err := postsFS.ReadDir("posts")
	if err != nil {
		slog.Error("failed to read posts directory", "error", err)
		os.Exit(1)
	}

	var blogPosts []BlogPost
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		data, err := postsFS.ReadFile("posts/" + entry.Name())
		if err != nil {
			slog.Warn("failed to read post file", "file", entry.Name(), "error", err)
			continue
		}
		p, err := parsePost(data)
		if err != nil {
			slog.Warn("skipping post", "file", entry.Name(), "error", err)
			continue
		}
		var buf bytes.Buffer
		if err := md.Convert([]byte(p.Content), &buf); err != nil {
			slog.Warn("failed to render markdown", "file", entry.Name(), "error", err)
			continue
		}
		p.Content = buf.String()
		blogPosts = append(blogPosts, p)
	}

	sort.Slice(blogPosts, func(i, j int) bool {
		return blogPosts[i].Date > blogPosts[j].Date
	})

	blogIndex := renderBlogIndex(blogPosts)

	blogPostMap := make(map[string]BlogPost, len(blogPosts))
	blogPostPages := make(map[string][]byte, len(blogPosts))
	for _, p := range blogPosts {
		blogPostMap[p.Slug] = p
		if p.External == "" {
			blogPostPages[p.Slug] = renderPostPage(p)
		}
	}

	mux := http.NewServeMux()
	files := http.FileServer(http.FS(staticFS))
	for _, path := range []string{"style.css", "webring.js", "assets/threadlocked-mark.png", "assets/badge-light.png", "assets/badge-dark.png"} {
		mux.Handle("GET /"+path, files)
	}
	for _, name := range favicons {
		mux.Handle("GET /assets/favicons/"+name, files)
	}
	for _, path := range []string{"/webring", "/webring/active", "/redirect", "/random"} {
		mux.HandleFunc("OPTIONS "+path, func(w http.ResponseWriter, r *http.Request) {
			setCorsHeaders(w)
			w.WriteHeader(http.StatusNoContent)
		})
	}

	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		reqHost := r.Host
		if hostname, _, err := net.SplitHostPort(reqHost); err == nil {
			reqHost = hostname
		}
		reqHost = strings.TrimSuffix(strings.ToLower(reqHost), ".")

		if strings.HasSuffix(reqHost, ".seggs.lol") && !slices.Contains(hostsToIgnore, reqHost) {
			w.Header().Set("Cache-Control", "no-store")
			sub := strings.TrimSuffix(reqHost, ".seggs.lol")
			for _, entry := range webring {
				if strings.EqualFold(entry.Name, sub) && hasVerifiedRingLink(entry, checks, time.Now()) {
					http.Redirect(w, r, entry.Url, http.StatusFound)
					return
				}
			}

			http.Error(w, "not found", http.StatusNotFound)
			return
		}

		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}

		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(renderIndex(webring, checks, time.Now()))
	})

	mux.HandleFunc("GET /webring", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		buildJsonResponse(w, http.StatusOK, activeEntries(webring, checks, time.Now()))
	})

	mux.HandleFunc("GET /webring/active", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		buildJsonResponse(w, http.StatusOK, activeEntries(webring, checks, time.Now()))
	})

	mux.HandleFunc("GET /redirect", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		from := r.URL.Query().Get("from")
		if from == "" {
			buildJsonResponse(w, http.StatusBadRequest, map[string]string{
				"error": "missing `from` query parameter",
			})
			return
		}

		dir := r.URL.Query().Get("dir")
		if dir == "" {
			buildJsonResponse(w, http.StatusBadRequest, map[string]string{
				"error": "missing `dir` query parameter",
			})
			return
		}

		if dir != "next" && dir != "prev" {
			buildJsonResponse(w, http.StatusBadRequest, map[string]string{
				"error": "invalid `dir` query parameter. it can be either `next` or `prev` only",
			})
			return
		}

		index := -1
		for i, v := range webring {
			if v.Name == from {
				index = i
				break
			}
		}

		if index == -1 {
			buildJsonResponse(w, http.StatusBadRequest, map[string]string{
				"error": "invalid `from` query parameter. can't find any webring entry's name as `from`",
			})
			return
		}

		step := 1
		if dir == "prev" {
			step = -1
		}
		now := time.Now()
		for distance := 1; distance <= len(webring); distance++ {
			candidate := webring[(index+step*distance+len(webring))%len(webring)]
			if hasVerifiedRingLink(candidate, checks, now) {
				setCorsHeaders(w)
				http.Redirect(w, r, candidate.Url, http.StatusFound)
				return
			}
		}
		buildJsonResponse(w, http.StatusServiceUnavailable, map[string]string{"error": "no sites currently have a verified webring backlink"})
	})

	mux.HandleFunc("GET /random", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		setCorsHeaders(w)
		active := activeEntries(webring, checks, time.Now())
		if len(active) == 0 {
			buildJsonResponse(w, http.StatusServiceUnavailable, map[string]string{"error": "no sites currently have a verified webring backlink"})
			return
		}
		index := rand.Intn(len(active))
		http.Redirect(w, r, active[index].Url, http.StatusFound)
	})

	mux.HandleFunc("GET /blog/", func(w http.ResponseWriter, r *http.Request) {
		slug := strings.TrimPrefix(r.URL.Path, "/blog/")
		slug = strings.Trim(slug, "/")
		if slug == "" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Write(blogIndex)
			return
		}
		post, ok := blogPostMap[slug]
		if !ok {
			http.NotFound(w, r)
			return
		}
		if post.External != "" {
			http.Redirect(w, r, post.External, http.StatusFound)
			return
		}
		postPage, ok := blogPostPages[slug]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(postPage)
	})

	return mux
}

func setCorsHeaders(w http.ResponseWriter) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
}

func buildJsonResponse(w http.ResponseWriter, statusCode int, v any) {
	setCorsHeaders(w)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	json.NewEncoder(w).Encode(v)
}
