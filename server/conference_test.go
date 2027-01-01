package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

type conferenceEvent struct {
	Type, Pair, From string
	Data             struct {
		Kind, Mode, SDP string
		Joined          *bool
		People          []conferencePerson
		Candidate       json.RawMessage
	}
}

func conferenceDialer(t *testing.T, ctx context.Context, clients []*client, id string) func(int) *websocket.Conn {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Host = "one.test"
		clients[0].handler.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return func(i int) *websocket.Conn {
		t.Helper()
		req, _ := http.NewRequest("GET", srv.URL, nil)
		req.Header.Set("Origin", "http://one.test")
		for _, cookie := range clients[i].cookie {
			req.AddCookie(cookie)
		}
		ws, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/api/socket?room="+id, &websocket.DialOptions{HTTPHeader: req.Header})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { ws.CloseNow() })
		return ws
	}
}

func TestConferenceDirectRoomExcluded(t *testing.T) {
	_, makeClient := fixture(t)
	owner := makeClient("one.test")
	r := owner.json(t, "POST", "/api/rooms", map[string]any{"name": "Owner", "password": testRoomPassword, "direct": true}, 201)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	open := conferenceDialer(t, ctx, []*client{owner}, r["id"].(string))
	ws := open(0)
	if err := wsjson.Write(ctx, ws, map[string]any{"type": "conference", "pair": token(16), "data": callData{Kind: "start", Mode: "audio"}}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ws.Read(ctx); websocket.CloseStatus(err) != websocket.StatusNormalClosure {
		t.Fatalf("direct room failed to reject conference signaling: %v", err)
	}
}

func TestConferenceSixMembersAndSocketOwnership(t *testing.T) {
	_, makeClient := fixture(t)
	names := []string{"Alice", "Bob", "Chen", "Dina", "Eve", "Fred"}
	clients := make([]*client, len(names))
	for i := range clients {
		clients[i] = makeClient("one.test")
	}
	room := clients[0].json(t, "POST", "/api/rooms", map[string]string{"name": names[0], "password": testRoomPassword}, 201)
	id := room["id"].(string)
	ids := []string{room["member"].(string)}
	for i := 1; i < len(clients); i++ {
		member := clients[i].json(t, "POST", "/api/join", map[string]any{"name": names[i], "code": room["code"], "password": testRoomPassword}, 200)
		ids = append(ids, member["member"].(string))
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	open := conferenceDialer(t, ctx, clients, id)
	pair, other := token(16), token(16)
	send := func(ws *websocket.Conn, typ, key, to string, data any) {
		t.Helper()
		if err := wsjson.Write(ctx, ws, map[string]any{"type": typ, "pair": key, "to": to, "from": ids[5], "data": data}); err != nil {
			t.Fatal(err)
		}
	}
	expect := func(ws *websocket.Conn, typ, key, kind string) conferenceEvent {
		t.Helper()
		for {
			var event conferenceEvent
			if err := wsjson.Read(ctx, ws, &event); err != nil {
				t.Fatalf("waiting for %s %s: %v", typ, kind, err)
			}
			if event.Type == "state" {
				continue
			}
			if event.Type != typ || event.Pair != key || event.Data.Kind != kind {
				t.Fatalf("expected %s %s for %s, got %+v", typ, kind, key, event)
			}
			return event
		}
	}
	state := func(ws *websocket.Conn, joined bool, first, end int) []conferencePerson {
		t.Helper()
		data := expect(ws, "conference", pair, "state").Data
		if data.Joined == nil || *data.Joined != joined || data.Mode != "video" || len(data.People) != end-first {
			t.Fatalf("expected joined=%t, members [%d,%d), got %+v", joined, first, end, data)
		}
		for i, p := range data.People {
			if p.ID != ids[first+i] || p.Name != names[first+i] {
				t.Fatalf("wrong member order: %+v", data.People)
			}
		}
		return data.People
	}

	alice, bob, chen := open(0), open(1), open(2)
	start := callData{Kind: "start", Mode: "video"}
	join := callData{Kind: "join"}
	invite := callData{Kind: "invite", Mode: "audio"}
	send(alice, "conference", pair, "", start)
	state(alice, true, 0, 1)
	state(bob, false, 0, 1)
	state(chen, false, 0, 1)
	send(bob, "conference", pair, ids[0], callData{Kind: "offer", SDP: "unjoined"})
	send(alice, "conference", pair, ids[1], callData{Kind: "offer", SDP: "unjoined target"})
	send(bob, "conference", other, "", start)
	expect(bob, "conference", other, "busy")
	send(alice, "call", other, ids[1], invite)
	expect(alice, "call", other, "busy")
	send(bob, "call", other, ids[0], invite)
	expect(bob, "call", other, "busy")
	send(bob, "call", other, ids[2], invite)
	expect(chen, "call", other, "invite")
	send(chen, "conference", pair, "", join)
	expect(chen, "conference", pair, "busy")
	send(chen, "call", other, ids[1], callData{Kind: "decline"})
	expect(bob, "call", other, "decline")
	expect(chen, "call", other, "decline")

	peers := []*websocket.Conn{alice, bob, chen, open(3), open(4), open(5)}
	for _, ws := range peers[3:] {
		state(ws, false, 0, 1)
	}
	for i := 1; i < len(peers); i++ {
		send(peers[i], "conference", pair, "", join)
		for k, ws := range peers {
			state(ws, k <= i, 0, i+1)
		}
	}
	tab := open(1)
	state(tab, false, 0, 6)
	send(tab, "conference", pair, ids[0], callData{Kind: "offer", SDP: "wrong tab"})
	send(tab, "conference", pair, "", callData{Kind: "leave"})
	send(tab, "conference", pair, "", join)
	expect(tab, "conference", pair, "busy")
	send(bob, "conference", other, ids[0], callData{Kind: "offer", SDP: "wrong conference"})
	send(bob, "conference", pair, ids[0], callData{Kind: "offer", SDP: "v=0"})
	if e := expect(alice, "conference", pair, "offer"); e.From != ids[1] || e.Data.SDP != "v=0" {
		t.Fatal("unauthorized offer", e)
	}
	send(alice, "conference", pair, ids[1], callData{Kind: "answer", SDP: "v=0"})
	if e := expect(bob, "conference", pair, "answer"); e.From != ids[0] {
		t.Fatal("wrong answering socket", e)
	}
	ice := callData{Kind: "ice", Candidate: json.RawMessage(`{"candidate":"candidate:1","sdpMid":"0"}`)}
	for i, ws := range peers[1:] {
		for range 50 {
			send(alice, "conference", pair, ids[i+1], ice)
			if e := expect(ws, "conference", pair, "ice"); e.From != ids[0] || string(e.Data.Candidate) != string(ice.Candidate) {
				t.Fatal("wrong ICE delivery", e)
			}
		}
	}
	send(bob, "conference", pair, "", map[string]any{"kind": "media", "muted": true, "cameraOff": true})
	for i, ws := range append(peers, tab) {
		p := state(ws, i < len(peers), 0, 6)[1]
		if !p.Muted || !p.CameraOff {
			t.Fatal("member media flags missing")
		}
	}
	alice.CloseNow()
	state(tab, false, 1, 6)
	for _, ws := range peers[1:] {
		state(ws, true, 1, 6)
	}
	clients[1].json(t, "POST", "/api/rooms/"+id+"/leave", nil, 200)
	for _, ws := range peers[2:] {
		state(ws, true, 2, 6)
	}
	for i := 2; i < 5; i++ {
		send(peers[i], "conference", pair, "", callData{Kind: "leave"})
		for k := 2; k < 6; k++ {
			state(peers[k], k > i, i+1, 6)
		}
	}
	send(peers[5], "conference", pair, "", callData{Kind: "leave"})
	for _, ws := range peers[2:] {
		expect(ws, "conference", pair, "ended")
	}
	send(chen, "conference", other, "", callData{Kind: "start", Mode: "audio"})
	if e := expect(chen, "conference", other, "state"); e.Data.Mode != "audio" || len(e.Data.People) != 1 || !e.Data.People[0].CameraOff {
		t.Fatal("audio conference did not start with camera disabled", e)
	}
}

func TestConferenceRejectsInvalidSignals(t *testing.T) {
	key, id := token(16), token(12)
	for _, tc := range []struct{ pair, to, data string }{
		{"invalid", "", "{\"kind\":\"join\"}"},
		{key, "", `{"kind":"start","mode":"screen"}`},
		{key, "", `{"kind":"media","muted":false}`},
		{key, "", `{"kind":"join","people":[]}`},
		{key, "", `{"kind":"offer","sdp":"v=0"}`},
		{key, id, `{"kind":"media","muted":true,"cameraOff":true}`},
		{key, id, `{"kind":"ice","candidate":{"sdpMLineIndex":-5}}`},
		{key, id, `{"kind":"answer","sdp":""}`},
	} {
		if _, ok := parseConference(notice{Pair: tc.pair, To: tc.to, Data: json.RawMessage(tc.data)}); ok {
			t.Errorf("invalid conference message accepted: %+v", tc)
		}
	}
}
