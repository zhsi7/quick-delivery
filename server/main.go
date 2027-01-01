package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

const (
	mb               = 1_000_000
	gb               = 1_000_000_000
	fileLimit        = 40 * mb
	roomStorageLimit = 80 * mb
	totalLimit       = 20 * gb
	diskFloor        = 5 * gb
)

type app struct {
	browserKey        [32]byte
	turn              *turnConfig
	mu                sync.Mutex
	db                *sql.DB
	data              string
	primary           string
	slotDomain        string
	stunServer        string
	hosts             map[string]string
	dev               bool
	rooms             map[string]*room
	links             map[string]*peer
	files             map[string]*file
	jobs              map[string]*job
	live              map[string]map[chan []byte]roomSocket
	throttle          map[string]bucket
	config            settings
	billingTransition billingTransition
	dummyRoomHash     string
	roomPasswordSlots chan struct{}
	pages             *sitePages
	trustedProxies    []net.IP
	wsSlots           chan struct{}
	settlements       map[string]trafficSettlement
	settlementPrune   time.Time
}

type bucket struct {
	start time.Time
	hits  int
}
type apiError struct {
	Code string `json:"code"`
}

func reply(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(value)
}
func fail(w http.ResponseWriter, status int, code string) { reply(w, status, apiError{code}) }
func readJSON(w http.ResponseWriter, r *http.Request, value any) bool {
	mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mediaType != "application/json" {
		fail(w, 415, "invalid")
		return false
	}
	controller := http.NewResponseController(w)
	_ = controller.SetReadDeadline(time.Now().Add(20 * time.Second))
	r.Body = http.MaxBytesReader(w, r.Body, 64*1024)
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(value); err != nil {
		w.Header().Set("Connection", "close")
		fail(w, 400, "invalid")
		return false
	}
	if d.Decode(new(any)) != io.EOF {
		w.Header().Set("Connection", "close")
		fail(w, 400, "invalid")
		return false
	}
	_ = controller.SetReadDeadline(time.Time{})
	return true
}
func env(key, def string) string {
	if s := os.Getenv(key); s != "" {
		return s
	}
	return def
}
func token(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}
func randomText(alphabet string, n int) string {
	result := make([]byte, 0, n)
	var b [32]byte
	limit := 256 - (256 % len(alphabet))
	for len(result) < n {
		if _, err := rand.Read(b[:]); err != nil {
			panic(err)
		}
		for _, v := range b {
			if int(v) < limit {
				result = append(result, alphabet[int(v)%len(alphabet)])
				if len(result) == n {
					break
				}
			}
		}
	}
	return string(result)
}
func main() {
	if len(os.Args) == 2 && os.Args[1] == "healthcheck" {
		c := http.Client{Timeout: 3 * time.Second}
		target, err := healthURL(env("APP_LISTEN", ":8080"))
		if err != nil {
			os.Exit(1)
		}
		res, err := c.Get(target)
		if err != nil {
			os.Exit(1)
		}
		res.Body.Close()
		if res.StatusCode != 200 {
			os.Exit(1)
		}
		return
	}
	if len(os.Args) != 1 {
		log.Fatal("unsupported command")
	}
	a, err := newApp()
	if err != nil {
		log.Fatal(err)
	}
	defer a.db.Close()
	if err := a.recoverDisk(); err != nil {
		log.Fatal(err)
	}
	if err := a.loadPages(); err != nil {
		log.Fatal(err)
	}
	go func() {
		t := time.NewTicker(2 * time.Second)
		defer t.Stop()
		for now := range t.C {
			a.mu.Lock()
			a.sweep(now)
			a.mu.Unlock()
		}
	}()
	srv := &http.Server{Addr: env("APP_LISTEN", ":8080"), Handler: a.routes(), ReadHeaderTimeout: 8 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 45 * time.Second, IdleTimeout: 45 * time.Second, MaxHeaderBytes: 24 * 1024}
	log.Printf("Listening on %s", srv.Addr)
	log.Fatal(srv.ListenAndServe())
}

func newApp() (*app, error) {
	origins, dev, err := deploymentOrigins()
	if err != nil {
		return nil, err
	}
	a := &app{data: env("APP_DATA", "data"), dev: dev,
		hosts: map[string]string{}, rooms: map[string]*room{}, links: map[string]*peer{}, files: map[string]*file{}, jobs: map[string]*job{},
		live: map[string]map[chan []byte]roomSocket{}, throttle: map[string]bucket{}, roomPasswordSlots: make(chan struct{}, 1)}
	// Rooms and their browser identities expire together on restart.
	if _, err = rand.Read(a.browserKey[:]); err != nil {
		return nil, err
	}
	a.turn, err = loadTURN()
	if err != nil {
		return nil, err
	}
	proxies, err := loadTrustedProxies()
	if err != nil {
		return nil, err
	}
	a.trustedProxies = proxies
	a.dummyRoomHash = token(18) + "." + token(32)
	a.wsSlots = make(chan struct{}, 256)
	a.settlements = make(map[string]trafficSettlement)
	for i, s := range strings.Split(origins, ",") {
		u, err := url.Parse(strings.TrimSpace(s))
		if err != nil || u.Hostname() == "" || a.hosts[strings.ToLower(u.Host)] != "" || u.ForceQuery || strings.Contains(s, "#") || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "https" && (!a.dev || u.Scheme != "http")) {
			return nil, errors.New("invalid APP_ORIGINS")
		}
		a.hosts[strings.ToLower(u.Host)] = u.String()
		if i == 0 {
			a.primary = u.String()
		}
	}
	if err := a.configureSite(); err != nil {
		return nil, err
	}
	permissions := env("APP_DATA_PERMISSIONS", "private")
	for _, dir := range []string{"state", "relay"} {
		if err := prepareDataDir(filepath.Join(a.data, dir), permissions); err != nil {
			return nil, err
		}
	}
	db, err := sql.Open("sqlite", filepath.Join(a.data, "state", "app.db"))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	a.db = db
	if err := a.initDB(); err != nil {
		db.Close()
		return nil, err
	}
	return a, nil
}

func (a *app) routes() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if a.db.PingContext(ctx) != nil {
			fail(w, 503, "unavailable")
			return
		}
		reply(w, 200, map[string]bool{"ok": true})
	})
	m.HandleFunc("GET /api/status", a.status)
	m.HandleFunc("GET /api/me/rooms", a.myRooms)
	m.HandleFunc("POST /api/rooms", a.createRoom)
	m.HandleFunc("POST /api/join", a.joinRoom)
	m.HandleFunc("GET /api/rooms/{room}", a.roomState)
	m.HandleFunc("POST /api/rooms/{room}/leave", a.leaveRoom)
	m.HandleFunc("DELETE /api/rooms/{room}", a.closeRoom)
	m.HandleFunc("POST /api/rooms/{room}/text", a.sendText)
	m.HandleFunc("POST /api/rooms/{room}/resume", a.resumeRoom)
	m.HandleFunc("POST /api/rooms/{room}/password", a.revealRoomPassword)
	m.HandleFunc("GET /api/socket", a.socket)
	m.HandleFunc("POST /api/direct", a.directStart)
	m.HandleFunc("POST /api/direct/{job}/activate", a.directActivate)
	m.HandleFunc("POST /api/relay", a.relayRequest)
	m.HandleFunc("GET /api/jobs/{job}", a.jobStatus)
	m.HandleFunc("DELETE /api/jobs/{job}", a.cancelJob)
	m.HandleFunc("PUT /api/jobs/{job}/upload", a.upload)
	m.HandleFunc("POST /api/files/{file}/download", a.downloadRequest)
	m.HandleFunc("GET /api/jobs/{job}/download", a.download)
	m.HandleFunc("DELETE /api/files/{file}", a.deleteFile)
	m.HandleFunc("/", http.NotFound)
	m.HandleFunc("GET /", a.page)
	// Bound request bodies waiting on the room lock. WebSockets have their own slots.
	requests := make(chan struct{}, 96)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := a.hosts[strings.ToLower(r.Host)]
		if origin == "" && r.URL.Path != "/healthz" {
			fail(w, 421, "invalid")
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		policy := "camera=(), microphone=(), geolocation=(), payment=()"
		if strings.HasPrefix(r.URL.Path, "/room/") {
			policy = "camera=(self), microphone=(self), geolocation=(), payment=()"
		}
		w.Header().Set("Permissions-Policy", policy)
		w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; media-src 'self' blob:; connect-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
		w.Header().Set("Cache-Control", "no-store")
		if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/room/") || strings.HasPrefix(r.URL.Path, "/direct/") {
			w.Header().Set("X-Robots-Tag", "noindex, nofollow")
			if source := r.Header.Get("Sec-Fetch-Site"); strings.HasPrefix(r.URL.Path, "/api/") && source != "" && source != "same-origin" && source != "none" {
				fail(w, 403, "forbidden")
				return
			}
		}
		if r.Method == http.MethodHead && strings.HasPrefix(r.URL.Path, "/api/") {
			http.NotFound(w, r)
			return
		}
		if r.Method != "GET" && r.Method != "HEAD" {
			if origin == "" || len(r.Header.Values("Origin")) != 1 || r.Header.Get("Origin") != origin {
				fail(w, 403, "forbidden")
				return
			}
		}
		// Routes have only literal ASCII segments and URL-safe opaque IDs.
		path := r.URL.Path
		if r.URL.EscapedPath() != path || strings.Contains(path, "//") || strings.Contains(path, "/.") || !validResourcePath(path) {
			fail(w, 404, "expired")
			return
		}
		if path != "/healthz" && path != "/api/socket" {
			select {
			case requests <- struct{}{}:
				defer func() { <-requests }()
			default:
				fail(w, 429, "rateLimited")
				return
			}
		}
		m.ServeHTTP(w, r)
	})
}
func (a *app) origins() []string {
	values := []string{}
	for _, x := range a.hosts {
		values = append(values, x)
	}
	return values
}
func (a *app) origin(r *http.Request) string { return a.hosts[strings.ToLower(r.Host)] }
func (a *app) setCookie(w http.ResponseWriter, name, value string, seconds int) {
	http.SetCookie(w, &http.Cookie{Name: a.cookieName(name), Value: value, Path: "/", HttpOnly: true, Secure: !a.dev, SameSite: http.SameSiteLaxMode, MaxAge: seconds})
}
func cookie(r *http.Request, name string) string {
	v, err := r.Cookie(name)
	if err != nil {
		return ""
	}
	return v.Value
}
func (a *app) readBrowser(r *http.Request) string {
	parts := strings.Split(a.readCookie(r, "__Host-qd_browser"), ".")
	if len(parts) == 2 && validOpaque(parts[0], 18) && a.checkBrowser(parts[0], parts[1]) {
		return parts[0]
	}
	return ""
}
func (a *app) browser(w http.ResponseWriter, r *http.Request) string {
	if id := a.readBrowser(r); id != "" {
		return id
	}
	id := token(18)
	a.setCookie(w, "__Host-qd_browser", id+"."+a.signBrowser(id), 0)
	return id
}
func (a *app) roomSlot(w http.ResponseWriter, r *http.Request, browser string) string {
	if a.slotDomain == "" || a.origin(r) == "" {
		return browser
	}
	// This shared token limits creation. The origin-scoped visitor cookie still authorizes room access.
	parts := strings.Split(cookie(r, "qd_room_slot"), ".")
	if len(parts) == 2 && len(parts[0]) == 24 && a.checkBrowser("room-slot:"+parts[0], parts[1]) {
		return parts[0]
	}
	id := token(18)
	http.SetCookie(w, &http.Cookie{Name: "qd_room_slot", Value: id + "." + a.signBrowser("room-slot:"+id), Domain: a.slotDomain, Path: "/", HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode, MaxAge: 0})
	return id
}

func (a *app) allow(key string, hits int, interval time.Duration) bool {
	now := time.Now()
	b := a.throttle[key]
	if b.start.IsZero() && len(a.throttle) >= 8192 {
		return false
	}
	if now.Sub(b.start) >= interval {
		b = bucket{start: now}
	}
	if b.hits >= hits {
		return false
	}
	b.hits++
	a.throttle[key] = b
	return true
}
func (a *app) clientIP(r *http.Request) string {
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	if peer := net.ParseIP(host); !a.dev && peer != nil {
		for _, proxy := range a.trustedProxies {
			if peer.Equal(proxy) {
				if ip := net.ParseIP(r.Header.Get("X-Real-IP")); ip != nil {
					return ip.String()
				}
				break
			}
		}
	}
	return host
}
