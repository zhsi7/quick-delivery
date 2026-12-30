package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type client struct {
	host    string
	cookie  map[string]*http.Cookie
	handler http.Handler
}

func (c *client) call(method, path string, body []byte) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://"+c.host+path, bytes.NewReader(body))
	r.Header.Set("Origin", "http://"+c.host)
	if len(body) > 0 && !strings.Contains(path, "/upload") {
		r.Header.Set("Content-Type", "application/json")
	}
	for _, v := range c.cookie {
		r.AddCookie(v)
	}
	w := httptest.NewRecorder()
	c.handler.ServeHTTP(w, r)
	for _, v := range w.Result().Cookies() {
		if v.MaxAge < 0 {
			delete(c.cookie, v.Name)
		} else {
			c.cookie[v.Name] = v
		}
	}
	return w
}
func (c *client) json(t *testing.T, method, path string, value any, status int) map[string]any {
	t.Helper()
	var payload []byte
	if value != nil {
		payload, _ = json.Marshal(value)
	}
	w := c.call(method, path, payload)
	if w.Code != status {
		t.Fatalf("%s %s returned %d, want %d: %s", method, path, w.Code, status, w.Body.String())
	}
	result := map[string]any{}
	json.Unmarshal(w.Body.Bytes(), &result)
	return result
}
func fixture(t *testing.T) (*app, func(string) *client) {
	t.Helper()
	t.Setenv("APP_DATA", t.TempDir())
	t.Setenv("APP_ORIGINS", "http://one.test,http://two.test")
	t.Setenv("APP_MODE", "development")
	a, err := newApp()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.db.Close(); ioLimiters.Delete(a) })
	h := a.routes()
	return a, func(host string) *client { return &client{host: host, cookie: map[string]*http.Cookie{}, handler: h} }
}

// The fixture has no relationship to any deployed room or account.
var testRoomPassword = token(18)

func TestRoomPasswordLifecycle(t *testing.T) {
	a, newClient := fixture(t)
	host, guest := newClient("one.test"), newClient("two.test")
	host.json(t, "POST", "/api/rooms", map[string]string{"name": "Host"}, 400)
	short := host.json(t, "POST", "/api/rooms", map[string]string{"name": "Host", "password": "abcdefg"}, 400)
	if short["code"] != "roomPasswordLength" {
		t.Fatal("short room password did not get a validation error")
	}
	created := host.json(t, "POST", "/api/rooms", map[string]string{"name": "Host", "password": testRoomPassword}, 201)
	id, code := created["id"].(string), created["code"].(string)
	room := a.rooms[id]
	if room.passwordHash == testRoomPassword || !passwordOK(room.passwordHash, testRoomPassword) {
		t.Fatal("room password was not stored as a hash")
	}
	wrong := guest.json(t, "POST", "/api/join", map[string]string{"name": "Guest", "code": code, "password": "WrongPass!"}, 403)
	if wrong["code"] != "roomAccessDenied" || len(room.members) != 1 {
		t.Fatal("incorrect password granted membership")
	}
	guest.json(t, "GET", "/api/rooms/"+id, nil, 403)
	guest.json(t, "POST", "/api/join", map[string]string{"name": "Guest", "code": code, "password": testRoomPassword}, 200)
	result := host.call("GET", "/api/rooms/"+id, nil)
	if result.Code != 200 || strings.Contains(result.Body.String(), testRoomPassword) || strings.Contains(result.Body.String(), room.passwordHash) {
		t.Fatal("room state disclosed a password")
	}
	host.json(t, "DELETE", "/api/rooms/"+id, nil, 200)
	if room.passwordHash != "" {
		t.Fatal("closed room retained its password hash")
	}
	if got := guest.json(t, "POST", "/api/join", map[string]string{"name": "Guest", "code": code, "password": testRoomPassword}, 403); got["code"] != wrong["code"] {
		t.Fatal("expired and incorrect room credentials must return the same response")
	}
	next := host.json(t, "POST", "/api/rooms", map[string]any{"name": "Host", "direct": true, "password": testRoomPassword}, 201)
	guest.json(t, "POST", "/api/join", map[string]any{"name": "Guest", "code": next["code"], "password": testRoomPassword}, 200)
}

func TestInviteCodesAreSixCharactersAndCaseSensitive(t *testing.T) {
	_, newClient := fixture(t)
	host, guest := newClient("one.test"), newClient("two.test")
	result := host.json(t, "POST", "/api/rooms", map[string]string{"password": testRoomPassword, "name": "Host"}, 201)
	code := result["code"].(string)
	if len(code) != 6 || !strings.ContainsAny(code, inviteUpper) || !strings.ContainsAny(code, inviteLower) || !strings.ContainsAny(code, inviteDigits) {
		t.Fatal("invite lacks the required length or character classes")
	}
	retry := func(value string, status int) {
		guest.json(t, "POST", "/api/join", map[string]string{"password": testRoomPassword, "name": "Guest", "code": value}, status)
	}
	retry(code[:5], 400)
	retry(code+"1", 400)
	retry(strings.Repeat(code, 4), 400)
	retry("123456", 400)
	retry("abcdef", 400)
	retry(strings.ToUpper(code), 403)
	retry(code[:3]+"- "+code[3:], 200)
}

func TestRoomsAndFileAuthorization(t *testing.T) {
	a, newClient := fixture(t)
	one, two, third := newClient("one.test"), newClient("two.test"), newClient("one.test")
	room := one.json(t, "POST", "/api/rooms", map[string]any{"password": testRoomPassword, "name": "Sender"}, 201)
	id, code := room["id"].(string), room["code"].(string)
	guest := two.json(t, "POST", "/api/join", map[string]string{"password": testRoomPassword, "name": "Receiver", "code": code}, 200)
	third.json(t, "POST", "/api/join", map[string]string{"password": testRoomPassword, "name": "Other", "code": code}, 200)
	payload := []byte("private transfer")
	target := guest["member"].(string)
	upload := one.json(t, "POST", "/api/relay", map[string]any{"room": id, "to": target, "name": "test.txt", "size": len(payload)}, 202)["id"].(string)
	w := one.call("PUT", "/api/jobs/"+upload+"/upload", payload)
	if w.Code != 201 {
		t.Fatal(w.Code, w.Body.String())
	}
	f := map[string]string{}
	json.Unmarshal(w.Body.Bytes(), &f)
	fileID := f["id"]
	other := third.json(t, "GET", "/api/rooms/"+id, nil, 200)
	if len(other["files"].([]any)) != 0 {
		t.Fatal("private filename exposed")
	}
	third.json(t, "POST", "/api/files/"+fileID+"/download", nil, 403)
	two.json(t, "DELETE", "/api/files/"+fileID, nil, 403)
	download := two.json(t, "POST", "/api/files/"+fileID+"/download", nil, 202)["id"].(string)
	result := two.call("GET", "/api/jobs/"+download+"/download", nil)
	got, _ := io.ReadAll(result.Body)
	if result.Code != 200 || !bytes.Equal(got, payload) {
		t.Fatal("download mismatch", result.Code)
	}
	one.json(t, "DELETE", "/api/files/"+fileID, nil, 200)
	if len(a.files) != 0 || a.usage().Day != int64(len(payload)*2) {
		t.Fatalf("storage or accounting mismatch: %d %+v", len(a.files), a.usage())
	}
	one.json(t, "POST", "/api/rooms/"+id+"/leave", nil, 200)
	if a.rooms[id].owner == "" || a.rooms[id].owner == room["member"].(string) {
		t.Fatal("owner was not reassigned")
	}
}
func TestRoomCapacityAndExpiry(t *testing.T) {
	a, newClient := fixture(t)
	one := newClient("one.test")
	data := one.json(t, "POST", "/api/rooms", map[string]any{"password": testRoomPassword, "name": "Host"}, 201)
	id, code := data["id"].(string), data["code"].(string)
	for i := 0; i < 5; i++ {
		newClient("one.test").json(t, "POST", "/api/join", map[string]string{"password": testRoomPassword, "name": "Guest", "code": code}, 200)
	}
	newClient("one.test").json(t, "POST", "/api/join", map[string]string{"password": testRoomPassword, "name": "Seventh", "code": code}, 409)
	now := time.Now()
	for _, m := range a.rooms[id].members {
		m.seen = now.Add(-time.Minute)
	}
	a.sweep(now)
	if a.rooms[id] == nil || a.rooms[id].empty.IsZero() {
		t.Fatal("room did not enter grace period")
	}
	one.json(t, "GET", "/api/rooms/"+id, nil, 200)
	if !a.rooms[id].empty.IsZero() {
		t.Fatal("room did not cancel empty expiry")
	}
	a.rooms[id].expires = now.Add(-time.Second)
	a.sweep(now)
	if a.rooms[id] != nil {
		t.Fatal("room did not hit absolute expiry")
	}
}

func TestRelayUploadAdmissionAndExpiry(t *testing.T) {
	a, newClient := fixture(t)
	a.config.Slots = 1
	one, two := newClient("one.test"), newClient("two.test")
	room := one.json(t, "POST", "/api/rooms", map[string]string{"password": testRoomPassword, "name": "Sender"}, 201)
	guest := two.json(t, "POST", "/api/join", map[string]string{"password": testRoomPassword, "code": room["code"].(string), "name": "Receiver"}, 200)
	initiate := func(name string) string {
		return one.json(t, "POST", "/api/relay", map[string]any{"room": room["id"], "to": guest["member"], "name": name, "size": 1000}, 202)["id"].(string)
	}
	first, second := initiate("first.txt"), initiate("second.txt")
	if got := one.json(t, "GET", "/api/jobs/"+first, nil, 200)["state"]; got != "ready" {
		t.Fatal("first upload was not admitted", got)
	}
	if got := one.json(t, "GET", "/api/jobs/"+second, nil, 200)["state"]; got != "ready" {
		t.Fatal("another upload from the same browser must start immediately", got)
	}
	if a.storage() != 2000 || a.usage().Day != 4000 {
		t.Fatal("concurrent transfers did not reserve capacity")
	}
	one.json(t, "DELETE", "/api/jobs/"+first, nil, 200)
	if got := one.json(t, "GET", "/api/jobs/"+second, nil, 200)["state"]; got != "ready" {
		t.Fatal("cancelling another upload changed the active reservation", got)
	}
	a.jobs[second].until = time.Now().Add(-time.Second)
	a.sweep(time.Now())
	if a.storage() != 0 || a.usage().Day != 0 {
		t.Fatal("expired lease did not give back storage and bandwidth")
	}
}

func TestRelayChatAndStrictFileLimit(t *testing.T) {
	_, newClient := fixture(t)
	host, peer, third := newClient("one.test"), newClient("two.test"), newClient("one.test")
	room := host.json(t, "POST", "/api/rooms", map[string]any{"password": testRoomPassword, "name": "Host"}, 201)
	path := "/api/rooms/" + room["id"].(string)
	to := peer.json(t, "POST", "/api/join", map[string]any{"password": testRoomPassword, "name": "Peer", "code": room["code"]}, 200)["member"]
	text := map[string]any{"to": to, "text": "Temporary chat"}
	third.json(t, "POST", "/api/join", map[string]any{"password": testRoomPassword, "name": "Third", "code": room["code"]}, 200)
	host.json(t, "POST", path+"/text", text, 200)

	if got := peer.json(t, "GET", path, nil, 200)["messages"].([]any); len(got) != 1 || got[0].(map[string]any)["name"] != "Host" {
		t.Fatalf("expected private chat with sender name, got %v", got)
	}
	if got := third.json(t, "GET", path, nil, 200)["messages"].([]any); len(got) != 0 {
		t.Fatalf("chat exposed to another participant: %v", got)
	}

	host.json(t, "POST", "/api/direct", map[string]any{"room": room["id"], "to": to, "probe": true}, 409)

	if cached := peer.json(t, "GET", path+"?chatRevision=1", nil, 200); cached["messages"] != nil {
		t.Fatalf("unchanged chat history was downloaded again: %v", cached)
	}
	if unchanged := third.json(t, "GET", path+"?chatRevision=0", nil, 200); unchanged["messages"] != nil || unchanged["chatRevision"] != float64(0) {
		t.Fatalf("private chat activity exposed to another participant: %v", unchanged)
	}

	host.json(t, "POST", "/api/direct", map[string]any{"room": room["id"], "to": to, "size": 1}, 409)
	host.json(t, "POST", path+"/text", text, 200)
	relay := map[string]any{"room": room["id"], "to": to, "name": "small.txt", "size": fileLimit + 1}
	host.json(t, "POST", "/api/relay", relay, 413)
	relay["size"] = 3
	job := host.json(t, "POST", "/api/relay", relay, 202)["id"].(string)
	if w := host.call("PUT", "/api/jobs/"+job+"/upload", []byte("abc")); w.Code != 201 {
		t.Fatalf("manual relay upload failed: %d %s", w.Code, w.Body.String())
	}
	host.json(t, "DELETE", path, nil, 200)
	peer.json(t, "GET", path, nil, 404)
}

func TestDirectRoomOnlyAllowsDeviceTransfer(t *testing.T) {
	a, newClient := fixture(t)
	one, two := newClient("one.test"), newClient("two.test")
	room := one.json(t, "POST", "/api/rooms", map[string]any{"password": testRoomPassword, "name": "First", "direct": true}, 201)
	path := "/api/rooms/" + room["id"].(string)
	to := two.json(t, "POST", "/api/join", map[string]any{"password": testRoomPassword, "name": "Second", "code": room["code"]}, 200)["member"]
	newClient("one.test").json(t, "POST", "/api/join", map[string]any{"password": testRoomPassword, "name": "Third", "code": room["code"]}, 409)
	one.json(t, "POST", path+"/text", map[string]any{"to": to, "text": "Hello"}, 409)
	one.json(t, "POST", "/api/relay", map[string]any{"room": room["id"], "to": to, "name": "small.txt", "size": 3}, 409)
	probe := one.json(t, "POST", "/api/direct", map[string]any{"room": room["id"], "to": to, "probe": true}, 201)["id"].(string)
	if !a.links[probe].probe || a.jobs[probe] != nil {
		t.Fatal("connectivity probe unexpectedly created a transfer job")
	}
	transfer := one.json(t, "POST", "/api/direct", map[string]any{"room": room["id"], "to": to, "name": "large.bin", "size": fileLimit + 1}, 201)["id"].(string)
	one.json(t, "POST", "/api/direct/"+transfer+"/activate", nil, 200)
}

func TestRoomHistoryAndOriginalOwnerReturns(t *testing.T) {
	a, newClient := fixture(t)
	host := newClient("one.test")
	room := host.json(t, "POST", "/api/rooms", map[string]any{"password": testRoomPassword, "name": "Host"}, 201)
	id := room["id"].(string)
	path := "/api/rooms/" + id
	host.json(t, "POST", "/api/rooms", map[string]any{"password": testRoomPassword, "name": "Host", "direct": true}, 409)
	hostRooms := host.json(t, "GET", "/api/me/rooms", nil, 200)["rooms"].([]any)
	if len(hostRooms) != 1 || hostRooms[0].(map[string]any)["created"] != true {
		t.Fatal("creator history missing")
	}
	guest := newClient("two.test")
	guestID := guest.json(t, "POST", "/api/join", map[string]any{"password": testRoomPassword, "name": "Guest", "code": room["code"]}, 200)["member"]
	guestRooms := guest.json(t, "GET", "/api/me/rooms", nil, 200)["rooms"].([]any)
	if len(guestRooms) != 1 || guestRooms[0].(map[string]any)["created"] != false {
		t.Fatal("joined room history missing")
	}
	host.json(t, "POST", path+"/leave", nil, 200)
	if got := guest.json(t, "GET", path, nil, 200); got["owner"] != guestID || got["code"] != room["code"] {
		t.Fatal("temporary owner has no invite")
	}
	for range 4 {
		newClient("one.test").json(t, "POST", "/api/join", map[string]any{"password": testRoomPassword, "name": "Guest", "code": room["code"]}, 200)
	}
	outsider := newClient("two.test")
	outsider.json(t, "POST", path+"/resume", nil, 403)
	outsider.json(t, "POST", "/api/join", map[string]any{"password": testRoomPassword, "name": "Blocked", "code": room["code"]}, 409)
	host.json(t, "POST", path+"/resume", nil, 200)
	if got := host.json(t, "GET", path, nil, 200); got["owner"] != room["member"] || got["code"] != room["code"] {
		t.Fatal("original owner did not regain privileges")
	}
	a.rooms[id].expires = time.Now().Add(-time.Second)
	if got := host.json(t, "GET", "/api/me/rooms", nil, 200)["rooms"].([]any); len(got) != 0 {
		t.Fatal("expired room exposed in history")
	}
	host.json(t, "POST", "/api/rooms", map[string]any{"password": testRoomPassword, "name": "Host", "direct": true}, 201)
}
