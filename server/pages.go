package main

import (
	"encoding/json"
	"html/template"
	"io/fs"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"filetransfer/web"
)

type sitePages struct {
	assets  fs.FS
	content map[string]map[string]string
	html    *template.Template
	origin  string
}
type alt struct{ Lang, URL string }
type pageData struct {
	Lang, Canonical, Title, Description string
	Copy                                map[string]string
	Alternate, LanguageLinks            []alt
	Workspace, STUN, SocialLocale       string
	Landing, Index                      bool
	Schema                              template.JS
}

var langs = []string{"zh", "en", "ru", "ja", "fr"}

func language(s string) string {
	for _, l := range langs {
		if s == l {
			return l
		}
	}
	return ""
}
func (a *app) loadPages() error {
	public, raw, err := web.Load()
	if err != nil {
		return err
	}
	a.pages = &sitePages{assets: public}
	if err = json.Unmarshal(raw, &a.pages.content); err != nil {
		return err
	}
	a.pages.html, err = template.ParseFS(public, "index.html")
	if err != nil {
		return err
	}
	a.pages.origin = a.canonicalOrigin()
	return nil
}
func detectedLanguage(h string) string {
	type preference struct {
		name string
		q    float64
	}
	list := []preference{}
	for _, entry := range strings.Split(h, ",") {
		parts := strings.Split(strings.TrimSpace(entry), ";")
		q := 1.0
		if len(parts) > 1 {
			q, _ = strconv.ParseFloat(strings.TrimPrefix(strings.TrimSpace(parts[1]), "q="), 64)
		}
		l := language(strings.Split(strings.ToLower(parts[0]), "-")[0])
		if l != "" && q > 0 && q <= 1 {
			list = append(list, preference{l, q})
		}
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].q > list[j].q })
	if len(list) > 0 {
		return list[0].name
	}
	return "fr"
}
func localPath(lang string) string { return "/" + lang + "/" }

func (a *app) page(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	switch path {
	case "/robots.txt":
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		robots := "User-agent: *\nDisallow: /api/\nSitemap: " + a.pages.origin + "/sitemap.xml\n"
		w.Write([]byte(robots))
		return
	case "/sitemap.xml":
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Write([]byte(sitemapXML(a.pages.origin)))
		return
	case "/favicon.ico":
		http.Redirect(w, r, "/favicon.svg", http.StatusPermanentRedirect)
		return
	case "/favicon.svg":
		w.Header().Set("Content-Type", "image/svg+xml")
		w.Header().Set("Cache-Control", "public, max-age=86400")
		http.ServeFileFS(w, r, a.pages.assets, "favicon.svg")
		return
	}
	if strings.HasPrefix(path, "/assets/") {
		if strings.Count(path, "/") != 2 || !validAssetName(strings.TrimPrefix(path, "/assets/")) {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		http.ServeFileFS(w, r, a.pages.assets, strings.TrimPrefix(path, "/"))
		return
	}
	root := path == "/"
	lang := language(strings.Trim(path, "/"))
	landing := root || lang != ""
	if lang != "" && !strings.HasSuffix(path, "/") {
		to := path + "/"
		if r.URL.RawQuery != "" {
			to += "?" + r.URL.RawQuery
		}
		http.Redirect(w, r, to, http.StatusPermanentRedirect)
		return
	}
	roomPage := strings.HasPrefix(path, "/room/") || strings.HasPrefix(path, "/direct/")
	if !landing && !roomPage {
		http.NotFound(w, r)
		return
	}
	if roomPage {
		_, roomID, _ := strings.Cut(strings.TrimPrefix(path, "/"), "/")
		if roomID == "" || strings.Contains(roomID, "/") {
			http.NotFound(w, r)
			return
		}
		browser := a.readBrowser(r)
		a.mu.Lock()
		room := a.rooms[roomID]
		want := ""
		if room != nil && room.active(time.Now()) {
			if m := room.guestMember(browser); m != nil && !m.left {
				want = "/room/" + roomID
				if room.direct {
					want = "/direct/" + roomID
				}
			}
		}
		a.mu.Unlock()
		if want == "" {
			http.NotFound(w, r)
			return
		}
		if path != want {
			http.Redirect(w, r, want, http.StatusSeeOther)
			return
		}
	}
	if lang == "" {
		lang = language(cookie(r, "qd_language"))
		if lang == "" {
			lang = detectedLanguage(r.Header.Get("Accept-Language"))
		}
	}
	primary := a.pages.origin
	index := landing && !r.URL.Query().Has("code")
	if index {
		w.Header().Set("Cache-Control", "private, no-cache")
	} else {
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	}
	translated := a.pages.content[lang]
	data := pageData{
		Lang: lang, Copy: translated, Canonical: primary + localPath(lang),
		Landing: landing, Index: index, Title: translated["seoTitle"],
		Description: translated["desc"], Workspace: "room",
	}
	if root {
		data.Canonical = primary + "/"
	}
	if strings.HasPrefix(path, "/direct/") {
		data.Workspace = "direct"
		data.STUN = a.stunServer
	}
	data.SocialLocale = map[string]string{"zh": "zh_CN", "en": "en_US", "fr": "fr_FR", "ru": "ru_RU", "ja": "ja_JP"}[lang]
	labels := map[string]string{"zh": "中文", "en": "English", "fr": "Français", "ru": "Русский", "ja": "日本語"}
	for _, l := range langs {
		url := localPath(l)
		data.LanguageLinks = append(data.LanguageLinks, alt{labels[l], url})
		if index {
			tag := l
			if l == "zh" {
				tag = "zh-Hans"
			}
			data.Alternate = append(data.Alternate, alt{tag, primary + url})
		}
	}
	if index {
		data.Alternate = append(data.Alternate, alt{"x-default", primary + "/"})
		payload, _ := json.Marshal(map[string]string{
			"@context": "https://schema.org", "@type": "WebApplication",
			"name": translated["homeLabel"], "description": data.Description,
			"applicationCategory": "UtilitiesApplication", "operatingSystem": "Web browser",
			"url": data.Canonical, "inLanguage": lang,
		})
		data.Schema = template.JS(payload)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Language", lang)
	w.Header().Set("Vary", "Accept-Language, Cookie")
	a.pages.html.Execute(w, data)
}
