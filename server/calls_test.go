package main

import (
	"context"
	"encoding/json"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestCallSignalingAndTabOwnership(t *testing.T) {
	a, makeClient := fixture(t)
	alice, bob, eve := makeClient("one.test"), makeClient("one.test"), makeClient("one.test")
	room := alice.json(t, "POST", "/api/rooms", map[string]string{"password": testRoomPassword, "name": "Alice"}, 201)
	id := room["id"].(string)
	join := func(c *client, name string) string {
		return c.json(t, "POST", "/api/join", map[string]any{"password": testRoomPassword, "code": room["code"], "name": name}, 200)["member"].(string)
	}
	aid, bid, eid := room["member"].(string), join(bob, "Bob"), join(eve, "Eve")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Host = "one.test"
		alice.handler.ServeHTTP(w, r)
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	open := func(c *client) *websocket.Conn {
		req, _ := http.NewRequest("GET", srv.URL, nil)
		for _, cookie := range c.cookie {
			req.AddCookie(cookie)
		}
		req.Header.Set("Origin", "http://one.test")
		ws, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/api/socket?room="+id, &websocket.DialOptions{HTTPHeader: req.Header})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { ws.CloseNow() })
		return ws
	}
	from, to, tab, other := open(alice), open(bob), open(bob), open(eve)
	pair := token(16)
	send := func(ws *websocket.Conn, dest string, data callData) {
		t.Helper()
		if err := wsjson.Write(ctx, ws, map[string]any{"type": "call", "pair": pair, "from": eid, "name": "forged", "to": dest, "data": data}); err != nil {
			t.Fatal(err)
		}
	}
	expect := func(ws *websocket.Conn, source, kind string) {
		t.Helper()
		var msg struct {
			Type, From, Name, Pair string
			Data                   callData
		}
		if err := wsjson.Read(ctx, ws, &msg); err != nil {
			t.Fatal(err)
		}
		if msg.Type != "call" || msg.Pair != pair || msg.From != source || msg.Name == "forged" || msg.Data.Kind != kind {
			t.Fatalf("got %+v, want %s from %s", msg, kind, source)
		}
	}
	invite := callData{Kind: "invite", Mode: "video"}
	send(from, bid, invite)
	expect(to, aid, "invite")
	expect(tab, aid, "invite")
	send(other, aid, callData{Kind: "end"})
	send(other, bid, invite)
	expect(other, bid, "busy")
	send(from, bid, callData{Kind: "offer", SDP: "too early"})
	send(from, eid, invite)
	expect(from, eid, "busy")
	send(to, aid, callData{Kind: "accept"})
	expect(from, bid, "accept")
	expect(tab, aid, "end")
	send(tab, aid, callData{Kind: "end"})
	send(from, bid, callData{Kind: "offer", SDP: "v=0"})
	expect(to, aid, "offer")
	send(to, aid, callData{Kind: "answer", SDP: "v=0"})
	expect(from, bid, "answer")
	to.CloseNow()
	expect(from, bid, "end")
	pair = token(16)
	send(from, bid, invite)
	expect(tab, aid, "invite")
	a.mu.Lock()
	a.rooms[id].members[aid].call.deadline = time.Now().Add(-time.Second)
	a.sweep(time.Now())
	a.mu.Unlock()
	expect(tab, aid, "timeout")
	expect(from, bid, "timeout")
	pair = token(16)
	send(tab, aid, invite)
	expect(from, bid, "invite")
	send(from, bid, callData{Kind: "decline"})
	expect(tab, aid, "decline")
}

func TestCallServerConfiguration(t *testing.T) {
	t.Setenv("APP_TURN_URLS", "turn:relay.example:3478?transport=udp,turns:relay.example:5349?transport=tcp")
	secret := token(32)
	t.Setenv("APP_TURN_SECRET", secret)
	t.Setenv("APP_STUN_SERVER", "")
	_, makeClient := publicFixture(t)
	c := makeClient("one.test")
	room := c.json(t, "POST", "/api/rooms", map[string]string{"name": "A", "password": testRoomPassword}, 201)
	path := "/room/" + room["id"].(string)
	if policy := c.call("GET", path, nil).Header().Get("Permissions-Policy"); !strings.Contains(policy, "camera=(self), microphone=(self)") {
		t.Fatal(policy)
	}
	w := c.call("GET", "/api/rooms/"+room["id"].(string), nil)
	if w.Code != 200 || strings.Contains(w.Body.String(), secret) || !strings.Contains(w.Body.String(), "credential") || !strings.Contains(w.Body.String(), room["member"].(string)) || !strings.Contains(w.Body.String(), "stun:stun.cloudflare.com:3478") {
		t.Fatal("invalid TURN credential response")
	}
	t.Setenv("APP_TURN_URLS", "turn:user:pass@relay.example:3478")
	if _, err := loadTURN(); err == nil {
		t.Fatal("embedded TURN credentials accepted")
	}
}

func TestCallRenegotiationAndIceRestart(t *testing.T) {
	a, makeClient := fixture(t)
	alice, bob := makeClient("one.test"), makeClient("one.test")
	room := alice.json(t, "POST", "/api/rooms", map[string]string{"password": testRoomPassword, "name": "Alice"}, 201)
	id := room["id"].(string)
	aid := room["member"].(string)
	bid := bob.json(t, "POST", "/api/join", map[string]any{"password": testRoomPassword, "code": room["code"], "name": "Bob"}, 200)["member"].(string)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Host = "one.test"
		alice.handler.ServeHTTP(w, r)
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	open := func(c *client) *websocket.Conn {
		req, _ := http.NewRequest("GET", srv.URL, nil)
		for _, cookie := range c.cookie {
			req.AddCookie(cookie)
		}
		req.Header.Set("Origin", "http://one.test")
		ws, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/api/socket?room="+id, &websocket.DialOptions{HTTPHeader: req.Header})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { ws.CloseNow() })
		return ws
	}
	from, to := open(alice), open(bob)
	pair := token(16)
	send := func(ws *websocket.Conn, dest string, data callData) {
		t.Helper()
		if err := wsjson.Write(ctx, ws, map[string]any{"type": "call", "pair": pair, "to": dest, "data": data}); err != nil {
			t.Fatal(err)
		}
	}
	expectKind := func(ws *websocket.Conn, source, kind, sdp string) {
		t.Helper()
		var msg struct {
			Type, From, Pair string
			Data             callData
		}
		if err := wsjson.Read(ctx, ws, &msg); err != nil {
			t.Fatal(err)
		}
		if msg.Type != "call" || msg.Pair != pair || msg.From != source || msg.Data.Kind != kind || (kind != "ice" && msg.Data.SDP != sdp) {
			t.Fatalf("got %+v sdp=%q, want %s from %s sdp=%q", msg, msg.Data.SDP, kind, source, sdp)
		}
	}
	checkConnectedDeadline := func() {
		t.Helper()
		a.mu.Lock()
		defer a.mu.Unlock()
		c := a.rooms[id].members[aid].call
		if c == nil || c.phase != connected || !c.deadline.Equal(a.rooms[id].expires) {
			t.Fatal("connected call must stay connected with deadline equal to room expiry")
		}
	}

	send(from, bid, callData{Kind: "invite", Mode: "video"})
	expectKind(to, aid, "invite", "")
	send(to, aid, callData{Kind: "accept"})
	expectKind(from, bid, "accept", "")
	send(from, bid, callData{Kind: "offer", SDP: "v=0 initial"})
	expectKind(to, aid, "offer", "v=0 initial")
	send(to, aid, callData{Kind: "answer", SDP: "v=0 initial-answer"})
	expectKind(from, bid, "answer", "v=0 initial-answer")
	checkConnectedDeadline()

	// Caller ICE restart re-offer after connected must be forwarded without shrinking deadline.
	send(from, bid, callData{Kind: "offer", SDP: "v=0 ice-restart-offer"})
	expectKind(to, aid, "offer", "v=0 ice-restart-offer")
	send(to, aid, callData{Kind: "answer", SDP: "v=0 ice-restart-answer"})
	expectKind(from, bid, "answer", "v=0 ice-restart-answer")
	checkConnectedDeadline()

	// Trickle ICE continues to flow in both directions after renegotiation.
	send(from, bid, callData{Kind: "ice", Candidate: json.RawMessage(`{"candidate":"candidate:1 1 udp 1 1.2.3.4 1234 typ relay"}`)})
	expectKind(to, aid, "ice", "")
	send(to, aid, callData{Kind: "ice", Candidate: json.RawMessage(`{"candidate":"candidate:2 1 udp 1 5.6.7.8 4321 typ relay"}`)})
	expectKind(from, bid, "ice", "")

	// Only caller offers: callee offer is dropped, and a subsequent callee ICE arrives alone.
	send(to, aid, callData{Kind: "offer", SDP: "v=0 forbidden-callee-offer"})
	send(to, aid, callData{Kind: "ice", Candidate: json.RawMessage(`{"candidate":"candidate:3 1 udp 1 5.6.7.8 4322 typ relay"}`)})
	expectKind(from, bid, "ice", "")
	checkConnectedDeadline()

	send(from, bid, callData{Kind: "end"})
	expectKind(to, aid, "end", "")
}
