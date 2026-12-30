package main

import (
	"encoding/xml"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func publicFixture(t *testing.T) (*app, func(string) *client) {
	t.Helper()
	t.Setenv("APP_WEB", "../web")
	t.Setenv("APP_CONTENT", "../web/content.json")
	t.Setenv("APP_CANONICAL", "http://one.test")
	a, makeClient := fixture(t)
	if err := a.loadPages(); err != nil {
		t.Fatal(err)
	}
	return a, makeClient
}

func TestGuestOnlySurface(t *testing.T) {
	a, makeClient := publicFixture(t)
	c := makeClient("one.test")
	for _, p := range []string{"/login", "/login/bridge", "/login/callback", "/login/authorize", "/admin", "/admin/login", "/admin/dashboard", "/admin/rooms/new", "/user", "/user/profile", "/api/admin/status", "/api/admin/overview", "/api/user/rooms", "/api/user/status", "/api/admin/csrf", "/api/admin/mfa", "/api/admin/seo", "/api/admin/audit"} {
		w := c.call("GET", p, nil)
		if w.Code != 404 || w.Header().Get("Location") != "" || len(w.Result().Cookies()) != 0 {
			t.Errorf("unexpected page %s: HTTP %d", p, w.Code)
		}
	}
	for _, ep := range []struct{ method, path string }{
		{"POST", "/api/login"}, {"POST", "/api/logout"}, {"POST", "/api/login/mfa"},
		{"POST", "/api/user/password"}, {"PUT", "/api/admin/settings"}, {"PUT", "/api/admin/seo"},
		{"DELETE", "/api/admin/rooms/" + token(12)}, {"POST", "/api/admin/users/action"},
	} {
		if w := c.call(ep.method, ep.path, []byte("{}")); w.Code != 404 {
			t.Errorf("%s %s HTTP %d", ep.method, ep.path, w.Code)
		}
	}
	var n int
	if err := a.db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='table' AND name NOT IN ('traffic','traffic_settlements','preferences')").Scan(&n); err != nil || n != 0 {
		t.Fatal("unexpected tables", n, err)
	}
	c.json(t, "POST", "/api/rooms", map[string]any{"name": "A", "password": testRoomPassword, "lifetime": map[string]any{"maxMinutes": 60, "idleMinutes": 0}}, 400)
	if len(a.rooms) != 0 {
		t.Fatal("unexpected room created")
	}
}

func TestGuestPagesAndSitemap(t *testing.T) {
	t.Setenv("APP_SITE_DOMAIN", "")
	a, makeClient := publicFixture(t)
	c := makeClient("two.test")
	var sitemap seoSitemap
	w := c.call("GET", "/sitemap.xml", nil)
	if err := xml.Unmarshal(w.Body.Bytes(), &sitemap); err != nil || len(sitemap.URLs) != len(langs) {
		t.Fatal("sitemap", err)
	}
	listed := map[string]bool{}
	for _, item := range sitemap.URLs {
		listed[item.Loc] = true
	}
	for _, lang := range langs {
		path := localPath(lang)
		res := c.call("GET", path, nil)
		page := res.Body.String()
		if res.Code != 200 || res.Header().Get("Content-Language") != lang || !listed[a.primary+path] ||
			!strings.Contains(page, "</html>") || !strings.Contains(page, "hreflang=") ||
			!strings.Contains(page, "site-settings") || !strings.Contains(page, a.pages.content[lang]["homeLabel"]) {
			t.Errorf("missing content on %s", path)
		}
		for _, marker := range []string{"/login", "/user/", "/admin", "sign-in", "dashboard", "current-password", "<no value>", "<footer"} {
			if strings.Contains(page, marker) {
				t.Errorf("%s unexpectedly contains %q", path, marker)
			}
		}
		if resp := c.call("GET", path+"extra/", nil); resp.Code != http.StatusNotFound {
			t.Errorf("unexpected nested page at %s", path)
		}
	}
}

func TestGuestRoomPageAndCookie(t *testing.T) {
	a, makeClient := publicFixture(t)
	c, other := makeClient("one.test"), makeClient("one.test")
	room := c.json(t, "POST", "/api/rooms", map[string]any{"name": "A", "password": testRoomPassword}, 201)
	id := room["id"].(string)
	path := "/room/" + id
	if w := c.call("GET", path, nil); w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("member page unavailable")
	}
	if w := other.call("GET", path, nil); w.Code != 404 {
		t.Fatal("unexpected room page for stranger")
	}
	spoofed := *c.cookie["qd_browser"]
	spoofed.Value += "x"
	other.cookie[spoofed.Name] = &spoofed
	other.json(t, "POST", "/api/rooms/"+id+"/resume", nil, 403)
	c.json(t, "POST", "/api/rooms/"+id+"/leave", nil, 200)
	if w := c.call("GET", path, nil); w.Code != 404 {
		t.Fatal("room page accessible after leaving")
	}
	c.json(t, "POST", "/api/rooms/"+id+"/resume", nil, 200)
	if d := a.rooms[id].expires.Sub(a.rooms[id].created); d != 10*time.Minute {
		t.Fatal("lifetime", d)
	}
	c.json(t, "POST", "/api/rooms/"+id+"/leave", nil, 200)
	a.sweep(time.Now().Add(5 * time.Minute))
	if len(a.rooms) != 0 {
		t.Fatal("empty room retained")
	}
}

func TestGuestOriginAndBrowserBinding(t *testing.T) {
	a, _ := fixture(t)
	a.dev = false
	a.hosts = map[string]string{"one.test": "https://one.test"}
	h := a.routes()
	req := httptest.NewRequest(http.MethodGet, "https://one.test/api/me/rooms", nil)
	resp := httptest.NewRecorder()
	h.ServeHTTP(resp, req)
	cookies := resp.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatal("cookie count", len(cookies))
	}
	c := cookies[0]
	if c.Name != "__Host-qd_browser" || !c.HttpOnly || !c.Secure || c.Domain != "" || c.Path != "/" || c.SameSite != http.SameSiteLaxMode || c.MaxAge != 0 || !c.Expires.IsZero() {
		t.Fatal("insecure guest identifier")
	}
	for _, kind := range []string{"wrong origin", "missing origin", "cross site", "duplicate origin"} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "https://one.test/api/rooms", strings.NewReader("{}"))
		r.Header.Set("Content-Type", "application/json")
		switch kind {
		case "wrong origin":
			r.Header.Set("Origin", "https://other.test")
		case "cross site":
			r.Header.Set("Origin", "https://one.test")
			r.Header.Set("Sec-Fetch-Site", "cross-site")
		case "duplicate origin":
			r.Header.Add("Origin", "https://one.test")
			r.Header.Add("Origin", "https://other.test")
		}
		h.ServeHTTP(w, r)
		if w.Code != 403 {
			t.Errorf("did not reject %s", kind)
		}
	}
	for _, path := range []string{"/api/rooms//extra", "/room/invalid", "/assets/../index.html", "/assets/x%2Fy.js", "/assets/%2e%2e", "/data/state/app.db"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "https://one.test"+path, nil))
		if w.Code != 404 || w.Header().Get("Location") != "" {
			t.Errorf("unexpected path result %s: %d", path, w.Code)
		}
	}
}

func TestDualDomainRouting(t *testing.T) {
	const siteDomain = "site.test"
	const primaryURL = "https://a." + siteDomain
	const alternateURL = "https://b." + siteDomain
	t.Setenv("APP_SITE_DOMAIN", siteDomain)
	t.Setenv("APP_WEB", "../web")
	t.Setenv("APP_CONTENT", "../web/content.json")
	t.Setenv("APP_DATA", t.TempDir())
	t.Setenv("APP_MODE", "production")
	t.Setenv("APP_ORIGINS", primaryURL+","+alternateURL)
	t.Setenv("APP_CANONICAL", "")
	a, err := newApp()
	if err != nil {
		t.Fatal(err)
	}
	defer a.db.Close()
	if err := a.loadPages(); err != nil {
		t.Fatal(err)
	}
	handler := a.routes()
	for _, origin := range []string{primaryURL, alternateURL} {
		for _, path := range []string{"/", "/zh/"} {
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, httptest.NewRequest("GET", origin+path, nil))
			if w.Code != 200 || !strings.Contains(w.Body.String(), `rel="canonical" href="`+primaryURL+path+`"`) {
				t.Fatalf("wrong canonical URL for %s%s", origin, path)
			}
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest("GET", origin+"/api/me/rooms", nil))
		cookies := map[string]*http.Cookie{}
		for _, c := range w.Result().Cookies() {
			cookies[c.Name] = c
		}
		slot, visitor := cookies["qd_room_slot"], cookies["__Host-qd_browser"]
		if w.Code != 200 || slot == nil || slot.Domain != siteDomain || !slot.Secure || !slot.HttpOnly ||
			visitor == nil || visitor.Domain != "" || !visitor.Secure || !visitor.HttpOnly {
			t.Fatalf("unexpected cookie scope for %s", origin)
		}
	}
}
