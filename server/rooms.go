package main

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/coder/websocket"
)

const (
	inviteCodeLength = 6
	inviteUpper      = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	inviteLower      = "abcdefghijklmnopqrstuvwxyz"
	inviteDigits     = "0123456789"
	inviteAlphabet   = inviteUpper + inviteLower + inviteDigits
	maxMessageBytes  = 8192
	maxRoomMessages  = 100
	maxRoomChatBytes = 64 * 1024
)

type member struct {
	id, browser, name string
	seen, joined      time.Time
	chatRevision      uint64
	left              bool
	call              *call
}
type room struct {
	id, code, owner              string
	creator, creatorSlot, origin string
	passwordHash                 string
	invitePassword               []byte
	idleTimeout                  time.Duration
	members                      map[string]*member
	direct                       bool
	created, expires, empty      time.Time
	messages                     []message
	chatBytes                    int
	conference                   *conference
}
type peer struct {
	room, a, b string
	expires    time.Time
	pending    map[string][]notice
	probe      bool
}
type message struct {
	From string    `json:"from"`
	Name string    `json:"name"`
	To   string    `json:"to"`
	Text string    `json:"text"`
	At   time.Time `json:"at"`
}
type notice struct {
	To    string          `json:"to,omitempty"`
	Name  string          `json:"name,omitempty"`
	Type  string          `json:"type"`
	From  string          `json:"from,omitempty"`
	Pair  string          `json:"pair,omitempty"`
	Probe bool            `json:"probe,omitempty"`
	Data  json.RawMessage `json:"data,omitempty"`
}

func (m *member) online(now time.Time) bool { return !m.left && now.Sub(m.seen) < 30*time.Second }
func (r *room) count(now time.Time) int {
	n := 0
	for _, m := range r.members {
		if m.online(now) {
			n++
		}
	}
	return n
}
func (r *room) limit() int {
	if r.direct {
		return 2
	}
	return 6
}
func (r *room) hasSeat(m *member, now time.Time) bool {
	if m != nil && m.online(now) {
		return true
	}
	limit := r.limit()
	if creator := r.members[r.creator]; creator != nil && !creator.online(now) && m != creator {
		limit--
	}
	return r.count(now) < limit
}
func (r *room) active(now time.Time) bool {
	return r.expires.After(now) && !r.emptyExpired(now)
}
func earlier(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}
func (r *room) deadline() time.Time {
	if idle := r.empty.Add(r.idleTimeout); r.idleTimeout > 0 && !r.empty.IsZero() && idle.Before(r.expires) {
		return idle
	}
	return r.expires
}
func (r *room) emptyExpired(now time.Time) bool {
	return r.idleExpired(now, r.idleTimeout)
}
func (r *room) idleExpired(now time.Time, timeout time.Duration) bool {
	return timeout > 0 && !r.empty.IsZero() && now.Sub(r.empty) >= timeout && r.count(now) == 0
}

func chooseOwner(r *room, now time.Time) {
	if creator := r.members[r.creator]; creator != nil && creator.online(now) {
		r.owner = creator.id
		return
	}
	current := r.members[r.owner]
	if current != nil && current.online(now) {
		return
	}
	options := []string{}
	for id, m := range r.members {
		if m.online(now) {
			options = append(options, id)
		}
	}
	if len(options) == 0 {
		r.owner = ""
		return
	}
	// Random selection without modulo bias.
	if len(options) == 1 {
		r.owner = options[0]
		return
	}
	r.owner = options[int(randomText("012345"[:len(options)], 1)[0]-'0')]
}
func cleanedName(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || utf8.RuneCountInString(s) > 32 {
		return ""
	}
	return s
}
func newInviteCode() string {
	for {
		code := randomText(inviteAlphabet, inviteCodeLength)
		if strings.ContainsAny(code, inviteUpper) && strings.ContainsAny(code, inviteLower) && strings.ContainsAny(code, inviteDigits) {
			return code
		}
	}
}

// Caller holds a.mu from selection through insertion. Only destroyRoom
// releases a code, including rooms awaiting the next expiry sweep.
func (a *app) unusedInviteCode(generate func() string) string {
	for attempt := 0; attempt < 16; attempt++ {
		if code := generate(); a.byCode(code) == nil {
			return code
		}
	}
	return ""
}

func normalizeInviteCode(code string) string {
	if len(code) > 128 {
		return ""
	}
	var canonical strings.Builder
	for _, char := range code {
		if char == '-' || unicode.IsSpace(char) {
			continue
		}
		if !strings.ContainsRune(inviteAlphabet, char) || canonical.Len() == inviteCodeLength {
			return ""
		}
		canonical.WriteRune(char)
	}
	if canonical.Len() != inviteCodeLength || !strings.ContainsAny(canonical.String(), inviteDigits) || !strings.ContainsAny(canonical.String(), inviteUpper+inviteLower) {
		return ""
	}
	return canonical.String()
}

func validRoomPassword(password string) bool {
	return len(password) <= 1024 && utf8.RuneCountInString(password) >= 8 && strings.TrimSpace(password) != ""
}

func (a *app) beginRoomPasswordWork(w http.ResponseWriter, r *http.Request) bool {
	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	select {
	case a.roomPasswordSlots <- struct{}{}:
		return true
	case <-r.Context().Done():
		return false
	case <-timer.C:
		fail(w, 429, "rateLimited")
		return false
	}
}

const (
	defaultRoomIdleMinutes = 5
	defaultRoomMinutes     = 10
	minRoomMinutes         = 1
	maxRoomMinutes         = 60
)

func failRoomWrite(w http.ResponseWriter, why string) {
	if why == "siteCapacityFull" {
		fail(w, 507, why)
		return
	}
	fail(w, 503, why)
}

func (a *app) createRoom(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name, Password  string
		Direct          bool
		DurationMinutes json.RawMessage
	}
	if !readJSON(w, r, &body) {
		return
	}
	// Omitting the field keeps older clients working. Reject null and non-integers.
	minutes := defaultRoomMinutes
	if body.DurationMinutes != nil {
		var selected int
		if json.Unmarshal(body.DurationMinutes, &selected) != nil || selected < minRoomMinutes || selected > maxRoomMinutes {
			fail(w, 400, "invalidRoomDuration")
			return
		}
		minutes = selected
	}
	body.Name = cleanedName(body.Name)
	if body.Name == "" {
		fail(w, 400, "nameRequired")
		return
	}
	if !validRoomPassword(body.Password) {
		fail(w, 400, "roomPasswordLength")
		return
	}
	browser := a.browser(w, r)
	slot := a.roomSlot(w, r, browser)
	a.mu.Lock()
	if why := a.roomWriteBlock(body.Direct); why != "" {
		a.mu.Unlock()
		failRoomWrite(w, why)
		return
	}
	allowed := len(a.rooms) < 256 && a.allow("create:"+a.clientIP(r), 18, time.Minute)
	a.mu.Unlock()
	if !allowed {
		fail(w, 429, "rateLimited")
		return
	}
	if !a.beginRoomPasswordWork(w, r) {
		return
	}
	hash := passwordHash(body.Password)
	<-a.roomPasswordSlots
	if r.Context().Err() != nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if why := a.roomWriteBlock(body.Direct); why != "" {
		failRoomWrite(w, why)
		return
	}
	now := time.Now()
	for _, room := range a.rooms {
		creator := room.members[room.creator]
		if room.active(now) && (room.creatorSlot == slot || (creator != nil && creator.browser == browser)) {
			fail(w, 409, "oneRoomOnly")
			return
		}
	}
	if len(a.rooms) >= 256 {
		fail(w, 429, "rateLimited")
		return
	}
	created := &member{id: token(12), name: body.Name, browser: browser, seen: now, joined: now}
	code := a.unusedInviteCode(newInviteCode)
	if code == "" {
		fail(w, http.StatusServiceUnavailable, "unavailable")
		return
	}
	room := &room{
		id: token(12), code: code, passwordHash: hash, invitePassword: []byte(body.Password),
		owner: created.id, creator: created.id, creatorSlot: slot, origin: a.origin(r), direct: body.Direct,
		created: now, expires: now.Add(time.Duration(minutes) * time.Minute),
		idleTimeout: defaultRoomIdleMinutes * time.Minute,
		members:     map[string]*member{created.id: created},
	}
	a.rooms[room.id] = room
	reply(w, 201, map[string]any{"id": room.id, "member": created.id, "code": room.code, "direct": room.direct, "expires": room.expires})
}

type roomSummary struct {
	ID      string    `json:"id"`
	Direct  bool      `json:"direct"`
	Created bool      `json:"created"`
	Expires time.Time `json:"expires"`
	Joined  time.Time `json:"joined"`
}

func (a *app) myRooms(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	browser := a.browser(w, r)
	slot := a.roomSlot(w, r, browser)
	now := time.Now()
	items := []roomSummary{}
	otherOrigin := ""
	for _, room := range a.rooms {
		if !room.active(now) {
			continue
		}
		if m := room.guestMember(browser); m != nil {
			created := m.id == room.creator
			items = append(items, roomSummary{
				ID: room.id, Direct: room.direct, Created: created, Expires: room.deadline(),
				Joined: m.joined,
			})
		} else if creator := room.members[room.creator]; creator != nil && room.creatorSlot == slot && room.origin != a.origin(r) {
			otherOrigin = room.origin
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Joined.After(items[j].Joined) })
	reply(w, 200, map[string]any{"rooms": items, "otherOrigin": otherOrigin, "now": now})
}

func (a *app) resumeRoom(w http.ResponseWriter, r *http.Request) {
	if r.ContentLength != 0 {
		fail(w, 400, "invalid")
		return
	}
	browser := a.browser(w, r)
	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now()
	room := a.rooms[r.PathValue("room")]
	if room == nil || !room.active(now) {
		fail(w, 404, "expired")
		return
	}
	m := room.guestMember(browser)
	if m == nil {
		fail(w, 403, "forbidden")
		return
	}
	if !room.hasSeat(m, now) {
		fail(w, 409, "roomFull")
		return
	}
	a.enterRoom(room, m, now)
	reply(w, 200, map[string]any{"id": room.id, "direct": room.direct})
}

func (a *app) enterRoom(room *room, m *member, now time.Time) {
	m.seen, m.joined, m.left = now, now, false
	room.empty = time.Time{}
	chooseOwner(room, now)
	a.notifyRoom(room)
}

func (a *app) byCode(code string) *room {
	for _, r := range a.rooms {
		if r.code == code {
			return r
		}
	}
	return nil
}
func (a *app) joinRoom(w http.ResponseWriter, r *http.Request) {
	var body struct{ Name, Code, Password string }
	if !readJSON(w, r, &body) {
		return
	}
	body.Name = cleanedName(body.Name)
	body.Code = normalizeInviteCode(body.Code)
	if body.Name == "" {
		fail(w, 400, "nameRequired")
		return
	}
	if body.Code == "" {
		fail(w, 400, "invalidInviteCode")
		return
	}
	if !validRoomPassword(body.Password) {
		fail(w, 400, "roomPasswordLength")
		return
	}
	browser := a.browser(w, r)
	ip := a.clientIP(r)
	a.mu.Lock()
	// Bound password verification even for codes that do not exist.
	if !a.allow("join:"+ip, 30, time.Minute) || !a.allow("join:global", 180, time.Minute) {
		a.mu.Unlock()
		fail(w, 429, "rateLimited")
		return
	}
	room := a.byCode(body.Code)
	// The placeholder has the same salt and digest lengths as a real entry.
	// Missing, closed and throttled rooms take the same password-check path.
	hash := a.dummyRoomHash
	if room != nil && room.active(time.Now()) && a.allow("join-room:"+room.id, 24, time.Minute) {
		hash = room.passwordHash
	} else {
		room = nil
	}
	a.mu.Unlock()

	if !a.beginRoomPasswordWork(w, r) {
		return
	}
	matches := passwordOK(hash, body.Password)
	<-a.roomPasswordSlots
	if r.Context().Err() != nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now()
	// A code may have been released and reassigned while Argon2 ran.
	if !matches || room == nil || a.rooms[room.id] != room || !room.active(now) {
		fail(w, http.StatusForbidden, "roomAccessDenied")
		return
	}
	m := room.guestMember(browser)
	if !room.hasSeat(m, now) {
		fail(w, 409, "roomFull")
		return
	}
	if room.direct && m == nil && len(room.members) >= 2 {
		fail(w, 409, "roomFull")
		return
	}
	if m == nil {
		if len(room.members) >= 96 {
			fail(w, 409, "roomFull")
			return
		}
		m = &member{id: token(12), browser: browser}
		room.members[m.id] = m
	}
	m.name = body.Name
	a.enterRoom(room, m, now)
	reply(w, 200, map[string]any{"id": room.id, "member": m.id, "direct": room.direct})
}
func (a *app) access(w http.ResponseWriter, r *http.Request, id, browser string) (*room, *member) {
	room := a.rooms[id]
	if room == nil || !room.active(time.Now()) {
		fail(w, 404, "expired")
		return nil, nil
	}
	m := room.guestMember(browser)
	if m == nil {
		fail(w, 403, "forbidden")
		return nil, nil
	}
	if m.left {
		fail(w, 403, "forbidden")
		return nil, nil
	}
	return room, m
}
func (a *app) roomState(w http.ResponseWriter, r *http.Request) {
	browser := a.browser(w, r)
	a.mu.Lock()
	defer a.mu.Unlock()
	if why := a.trafficBlock(time.Now()); why == "trafficExhausted" {
		fail(w, 503, why)
		return
	}
	room, m := a.access(w, r, r.PathValue("room"), browser)
	if room == nil {
		return
	}
	now := time.Now()
	if !room.hasSeat(m, now) {
		fail(w, 409, "roomFull")
		return
	}
	m.seen = now
	room.empty = time.Time{}
	previousOwner := room.owner
	chooseOwner(room, now)
	if room.owner != previousOwner {
		a.notifyRoom(room)
	}
	members := []map[string]any{}
	for _, p := range room.members {
		if p.online(now) {
			members = append(members, map[string]any{"id": p.id, "name": p.name, "online": true})
		}
	}
	files := []map[string]any{}
	contacts := make(map[string]string)
	if !room.direct {
		for _, f := range a.files {
			if f.room != room.id || !f.ready || f.deleted || !f.expiry.After(now) || (f.from != m.id && f.to != m.id) {
				continue
			}
			contacts[f.from], contacts[f.to] = room.members[f.from].name, room.members[f.to].name
			files = append(files, map[string]any{"id": f.id, "name": f.name, "size": f.size, "from": f.from, "to": f.to, "expires": f.expiry, "at": f.readyAt, "fromName": contacts[f.from]})
		}
		for _, msg := range room.messages {
			if msg.To == m.id {
				contacts[msg.From] = room.members[msg.From].name
			}
			if msg.From == m.id {
				contacts[msg.To] = room.members[msg.To].name
			}
		}
		delete(contacts, m.id)
	}
	state := map[string]any{"id": room.id, "member": m.id, "owner": room.owner, "creator": room.creator, "code": room.code, "direct": room.direct, "expires": room.expires, "now": now, "members": members, "files": files, "chatRevision": m.chatRevision, "contacts": contacts}
	if !room.direct {
		state["relayStorage"] = a.relayStorage(room.id)
		state["iceServers"] = a.callServers(room, m)
	}
	if room.direct {
		state["messages"] = []message{}
	} else if r.URL.Query().Get("chatRevision") != strconv.FormatUint(m.chatRevision, 10) {
		messages := []message{}
		for _, msg := range room.messages {
			if msg.To == m.id || msg.From == m.id {
				messages = append(messages, msg)
			}
		}
		state["messages"] = messages
	}
	reply(w, 200, state)
}
func (a *app) revealRoomPassword(w http.ResponseWriter, r *http.Request) {
	browser := a.browser(w, r)
	a.mu.Lock()
	defer a.mu.Unlock()
	room, member := a.access(w, r, r.PathValue("room"), browser)
	if room == nil {
		return
	}
	if !member.online(time.Now()) {
		fail(w, 403, "forbidden")
		return
	}
	if !a.allow("reveal:"+member.id, 12, time.Minute) {
		fail(w, 429, "rateLimited")
		return
	}
	if !room.hasSeat(member, time.Now()) {
		fail(w, 409, "roomFull")
		return
	}
	reply(w, 200, map[string]string{"password": string(room.invitePassword)})
}

func (a *app) leaveRoom(w http.ResponseWriter, r *http.Request) {
	browser := a.browser(w, r)
	a.mu.Lock()
	defer a.mu.Unlock()
	room, m := a.access(w, r, r.PathValue("room"), browser)
	if room == nil {
		return
	}
	now := time.Now()
	m.left = true
	a.finishCall(m.call, "end")
	a.leaveConference(room, m.id, nil)
	for id, pair := range a.links {
		if pair.room == room.id && (pair.a == m.id || pair.b == m.id) {
			a.endDirectPair(id)
		}
	}
	for _, socket := range a.live[m.id] {
		socket.cancel()
	}
	for _, task := range a.jobs {
		if task.room == room.id && task.actor == m.id && task.kind != "direct" {
			a.stopJob(task, "forbidden")
		}
	}
	a.enforceTraffic(now)
	if room.count(now) == 0 {
		room.empty = now
	}
	chooseOwner(room, now)
	a.notifyRoom(room)
	reply(w, 200, map[string]bool{"ok": true})
}
func (a *app) closeRoom(w http.ResponseWriter, r *http.Request) {
	browser := a.browser(w, r)
	a.mu.Lock()
	defer a.mu.Unlock()
	room, m := a.access(w, r, r.PathValue("room"), browser)
	if room == nil {
		return
	}
	if room.owner != m.id || !m.online(time.Now()) {
		fail(w, 403, "forbidden")
		return
	}
	a.destroyRoom(room.id)
	reply(w, 200, map[string]bool{"ok": true})
}
func (a *app) destroyRoom(id string) bool {
	room := a.rooms[id]
	if room == nil {
		return false
	}
	delete(a.rooms, id)
	room.conference = nil
	for pairID, pair := range a.links {
		if pair.room == id {
			a.endDirectPair(pairID)
		}
	}
	room.code, room.passwordHash = "", ""
	clear(room.messages)
	room.messages = nil
	room.chatBytes = 0
	clear(room.invitePassword)
	room.invitePassword = nil
	for _, f := range a.files {
		if f.room == id {
			a.removeFile(f)
		}
	}
	for jobID, j := range a.jobs {
		if j.room == id {
			a.stopJob(j, "expired")
			delete(a.jobs, jobID)
		}
	}
	for mid := range room.members {
		// Closing the socket makes clients refresh even if their send queue is full.
		for _, socket := range a.live[mid] {
			socket.cancel()
		}
	}
	return true
}
func (a *app) sendText(w http.ResponseWriter, r *http.Request) {
	var body struct{ To, Text string }
	if !readJSON(w, r, &body) {
		return
	}
	browser := a.browser(w, r)
	a.mu.Lock()
	defer a.mu.Unlock()
	room, m := a.access(w, r, r.PathValue("room"), browser)
	if room == nil {
		return
	}
	target := room.members[body.To]
	if room.direct {
		fail(w, 409, "chatRelayOnly")
		return
	}
	if target == nil || target.id == m.id || !target.online(time.Now()) {
		fail(w, 409, "recipientUnavailable")
		return
	}
	if len(body.Text) > maxMessageBytes || strings.TrimSpace(body.Text) == "" {
		fail(w, 400, "invalid")
		return
	}
	remaining := a.config.StorageMax - a.contentStorage()
	if remaining <= 0 {
		fail(w, 507, "siteCapacityFull")
		return
	}
	if !a.allow("text:"+m.id, 50, time.Minute) {
		fail(w, 429, "rateLimited")
		return
	}
	nextBytes := room.chatBytes + len(body.Text) + len(m.name)
	drop := 0
	for len(room.messages)-drop >= maxRoomMessages || nextBytes > maxRoomChatBytes {
		oldest := room.messages[drop]
		nextBytes -= len(oldest.Text) + len(oldest.Name)
		drop++
	}
	if int64(nextBytes-room.chatBytes) > remaining {
		fail(w, 507, "storageFull")
		return
	}
	for _, oldest := range room.messages[:drop] {
		for _, id := range []string{oldest.From, oldest.To} {
			room.members[id].chatRevision++
			a.push(id, notice{Type: "state"})
		}
	}
	clear(room.messages[:drop])
	room.messages = append(room.messages[drop:], message{From: m.id, Name: m.name, To: body.To, Text: body.Text, At: time.Now()})
	room.chatBytes = nextBytes
	m.chatRevision++
	target.chatRevision++
	a.push(body.To, notice{Type: "state"})
	a.push(m.id, notice{Type: "state"})
	reply(w, 200, map[string]bool{"ok": true})
}
func (a *app) push(id string, n notice) bool {
	data, err := json.Marshal(n)
	if err != nil {
		return false
	}
	delivered := false
	for ch := range a.live[id] {
		select {
		case ch <- data:
			delivered = true
		default:
		}
	}
	return delivered
}
func (a *app) notifyRoom(room *room) {
	for id := range room.members {
		a.push(id, notice{Type: "state"})
	}
}
func (a *app) socket(w http.ResponseWriter, r *http.Request) {
	if len(r.Header.Values("Origin")) != 1 || r.Header.Get("Origin") != a.origin(r) {
		fail(w, 403, "forbidden")
		return
	}
	browser := a.browser(w, r)
	a.mu.Lock()
	room, m := a.access(w, r, r.URL.Query().Get("room"), browser)
	if room == nil {
		a.mu.Unlock()
		return
	}
	if !room.hasSeat(m, time.Now()) {
		a.mu.Unlock()
		fail(w, 409, "roomFull")
		return
	}
	m.seen = time.Now()
	room.empty = time.Time{}
	if len(a.live[m.id]) >= 4 || !a.allow("socket:"+m.id, 30, time.Minute) {
		a.mu.Unlock()
		fail(w, 429, "rateLimited")
		return
	}
	validMember := func() bool { return !m.left && m.browser == browser }
	a.mu.Unlock()
	select {
	case a.wsSlots <- struct{}{}:
		defer func() { <-a.wsSlots }()
	default:
		fail(w, 429, "rateLimited")
		return
	}
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{CompressionMode: websocket.CompressionDisabled})
	if err != nil {
		return
	}
	defer conn.Close(websocket.StatusNormalClosure, "")
	conn.SetReadLimit(48 * 1024)
	ctx, cancel := context.WithDeadline(r.Context(), room.expires)
	defer cancel()
	queueSize := 32
	if !room.direct {
		queueSize = 128 // A six-person call can deliver ICE candidates from five peers at once.
	}
	messages := make(chan []byte, queueSize)
	a.mu.Lock()
	if a.rooms[room.id] != room || !room.active(time.Now()) || !validMember() || len(a.live[m.id]) >= 4 {
		a.mu.Unlock()
		return
	}
	if a.live[m.id] == nil {
		a.live[m.id] = map[chan []byte]roomSocket{}
	}
	a.live[m.id][messages] = roomSocket{cancel: cancel}
	if c := room.conference; c != nil {
		c.sendState(messages)
	}
	for _, pair := range a.links {
		if pair.room == room.id && pair.expires.After(time.Now()) {
			queued := pair.pending[m.id]
			for len(queued) > 0 && a.push(m.id, queued[0]) {
				queued = queued[1:]
			}
			if len(queued) == 0 {
				delete(pair.pending, m.id)
			} else {
				pair.pending[m.id] = queued
			}
		}
	}
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		delete(a.live[m.id], messages)
		a.leaveConference(room, m.id, messages)
		if c := m.call; c != nil && (c.outgoing == messages || c.incoming == messages || len(a.live[m.id]) == 0) {
			a.finishCall(c, "end")
		}
		if len(a.live[m.id]) == 0 {
			delete(a.live, m.id)
		}
		a.mu.Unlock()
	}()
	go func() {
		ping := time.NewTicker(20 * time.Second)
		defer ping.Stop()
		defer cancel()
		for {
			select {
			case <-ctx.Done():
				return
			case data := <-messages:
				a.mu.Lock()
				allowed := validMember()
				a.mu.Unlock()
				if !allowed {
					return
				}
				c, done := context.WithTimeout(ctx, 6*time.Second)
				err := conn.Write(c, websocket.MessageText, data)
				done()
				if err != nil {
					return
				}
			case <-ping.C:
				a.mu.Lock()
				allowed := validMember() && a.rooms[room.id] == room && room.active(time.Now())
				a.mu.Unlock()
				if !allowed {
					return
				}
				c, done := context.WithTimeout(ctx, 6*time.Second)
				err := conn.Ping(c)
				done()
				if err != nil {
					return
				}
				a.mu.Lock()
				if a.rooms[room.id] == room && validMember() && room.hasSeat(m, time.Now()) {
					m.seen = time.Now()
					room.empty = time.Time{}
				}
				a.mu.Unlock()
			}
		}
	}()
	for {
		kind, body, err := conn.Read(ctx)
		if err != nil {
			return
		}
		var msg notice
		if kind != websocket.MessageText || json.Unmarshal(body, &msg) != nil {
			return
		}
		if !room.direct && msg.Type == "conference" {
			d, ok := parseConference(msg)
			if !ok {
				return
			}
			key, limit := "conference:"+m.id, callSignalsPerMinute
			if d.Kind == "ice" {
				key, limit = "conference-ice:"+m.id, callSignalsPerMinute*(room.limit()-1)
			}
			a.mu.Lock()
			now := time.Now()
			if a.rooms[room.id] != room || !room.active(now) || !validMember() || ctx.Err() != nil || !a.allow(key, limit, time.Minute) {
				a.mu.Unlock()
				return
			}
			a.handleConference(room, m, messages, msg, d, now)
			a.mu.Unlock()
			continue
		}
		if !room.direct && msg.Type == "call" {
			d, ok := parseCall(msg.Data)
			if !ok || !validOpaque(msg.Pair, 16) || !validOpaque(msg.To, 12) {
				return
			}
			a.mu.Lock()
			now := time.Now()
			if a.rooms[room.id] != room || !room.active(now) || !validMember() || !a.allow("call:"+m.id, callSignalsPerMinute, time.Minute) {
				a.mu.Unlock()
				return
			}
			a.handleCall(room, m, messages, msg, d, now)
			a.mu.Unlock()
			continue
		}
		if !room.direct || msg.Type != "signal" || !validOpaque(msg.Pair, 16) || len(msg.Data) > 12*1024 || !validSignal(msg.Data) {
			return
		}
		a.mu.Lock()
		if a.rooms[room.id] != room || !room.active(time.Now()) || !validMember() || !a.allow("signal:"+m.id, 180, time.Minute) {
			a.mu.Unlock()
			return
		}
		pair := a.links[msg.Pair]
		if pair != nil && pair.room == room.id && pair.expires.After(time.Now()) {
			other := ""
			if pair.a == m.id {
				other = pair.b
			} else if pair.b == m.id {
				other = pair.a
			}
			if other != "" {
				n := notice{Type: "signal", From: m.id, Pair: msg.Pair, Probe: pair.probe, Data: msg.Data}
				if !a.push(other, n) && len(pair.pending[other]) < 8 {
					if pair.pending == nil {
						pair.pending = make(map[string][]notice)
					}
					pair.pending[other] = append(pair.pending[other], n)
				}
			}
		}
		a.mu.Unlock()
	}
}
func (a *app) directStart(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Room, To, Name string
		Size           int64
		Probe          bool
	}
	if !readJSON(w, r, &body) {
		return
	}
	browser := a.browser(w, r)
	a.mu.Lock()
	defer a.mu.Unlock()
	room, m := a.access(w, r, body.Room, browser)
	if room == nil {
		return
	}
	target := room.members[body.To]
	if target == nil || target.id == m.id || !target.online(time.Now()) || body.Size < 0 || len(body.Name) > 550 {
		fail(w, 400, "recipientUnavailable")
		return
	}
	if !room.direct {
		fail(w, 409, "directUnavailable")
		return
	}
	if why := a.roomWriteBlock(true); why != "" {
		failRoomWrite(w, why)
		return
	}
	if len(a.jobs) >= 4096 || len(a.links) >= 384 || !a.allow("direct:"+m.id, 32, time.Minute) {
		fail(w, 429, "rateLimited")
		return
	}
	id := token(16)
	if body.Probe {
		a.links[id] = &peer{room: room.id, a: m.id, b: target.id, expires: earlier(room.expires, time.Now().Add(22*time.Second)), probe: true}
		reply(w, 201, map[string]string{"id": id})
		return
	}
	a.links[id] = &peer{room: room.id, a: m.id, b: target.id, expires: room.expires}
	task := &job{id: id, room: room.id, actor: m.id, browser: m.browser, to: target.id, kind: "direct", state: "pending", name: cleanFileName(body.Name), size: body.Size, until: room.expires}
	a.jobs[id] = task
	reply(w, 201, map[string]string{"id": id})
}
func (a *app) directActivate(w http.ResponseWriter, r *http.Request) {
	browser := a.browser(w, r)
	a.mu.Lock()
	defer a.mu.Unlock()
	j := a.jobs[r.PathValue("job")]
	if !a.authorizeJob(j, browser) || j.kind != "direct" || j.state != "pending" {
		fail(w, 409, "invalid")
		return
	}
	if why := a.roomWriteBlock(true); why != "" {
		failRoomWrite(w, why)
		return
	}
	j.state = "direct"
	reply(w, 200, map[string]bool{"ok": true})
}
func (a *app) sweep(now time.Time) {
	a.retrySettlements()
	if len(a.settlements) == 0 && now.Sub(a.settlementPrune) >= time.Hour {
		if _, err := a.db.Exec("DELETE FROM traffic_settlements WHERE created<?", now.Add(-24*time.Hour).Unix()); err == nil {
			a.settlementPrune = now
		}
	}
	for id, room := range a.rooms {
		if !room.expires.After(now) {
			a.destroyRoom(id)
			continue
		}
		for _, m := range room.members {
			if c := m.call; c != nil && !now.Before(c.deadline) {
				a.finishCall(c, "timeout")
			}
		}
		if room.count(now) == 0 {
			if room.empty.IsZero() {
				room.empty = now
			}
			if room.emptyExpired(now) {
				a.destroyRoom(id)
				continue
			}
		} else {
			room.empty = time.Time{}
		}
		chooseOwner(room, now)
	}
	for id, p := range a.links {
		if !p.expires.After(now) {
			delete(a.links, id)
		}
	}
	for key, v := range a.throttle {
		if now.Sub(v.start) > 16*time.Minute {
			delete(a.throttle, key)
		}
	}
	for _, f := range a.files {
		if f.deleted || (f.ready && !f.expiry.After(now)) {
			a.removeFile(f)
		}
	}
	for key, j := range a.jobs {
		if !j.until.After(now) {
			if j.kind == "direct" || terminal(j.state) {
				delete(a.jobs, key)
			} else {
				a.stopJob(j, "expired")
			}
		}
	}
	a.enforceTraffic(now)
}
