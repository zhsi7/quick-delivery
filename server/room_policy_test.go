package main

import (
	"testing"
)

func TestRoomInvitationDetailsRequireMembership(t *testing.T) {
	a, newClient := fixture(t)
	owner, member, stranger := newClient("one.test"), newClient("two.test"), newClient("one.test")
	created := owner.json(t, "POST", "/api/rooms", map[string]string{"name": "Owner", "password": testRoomPassword}, 201)
	id := created["id"].(string)
	path := "/api/rooms/" + id
	stranger.json(t, "POST", path+"/password", nil, 403)
	member.json(t, "POST", "/api/join", map[string]any{"name": "Member", "code": created["code"], "password": testRoomPassword}, 200)
	state := member.json(t, "GET", path, nil, 200)
	if state["code"] != created["code"] || state["password"] != nil {
		t.Fatal("invalid member invitation response")
	}
	for _, c := range []*client{owner, member} {
		if got := c.json(t, "POST", path+"/password", nil, 200); got["password"] != testRoomPassword {
			t.Fatal("member cannot retrieve room password")
		}
		w := c.call("POST", path+"/password", nil)
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("password endpoint can be cached")
		}
	}
	member.json(t, "DELETE", path, nil, 403)
	member.json(t, "POST", path+"/leave", nil, 200)
	member.json(t, "POST", path+"/password", nil, 403)
	r := a.rooms[id]
	owner.json(t, "DELETE", path, nil, 200)
	owner.json(t, "POST", path+"/password", nil, 404)
	if len(r.invitePassword) != 0 || r.passwordHash != "" {
		t.Fatal("closed room retained password")
	}
}
