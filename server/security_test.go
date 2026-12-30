package main

import (
	"encoding/json"
	"testing"
	"time"
)

func TestTransferAuthorizationEndsWhenMemberLeaves(t *testing.T) {
	_, makeClient := fixture(t)
	owner, guest := makeClient("one.test"), makeClient("two.test")
	room := owner.json(t, "POST", "/api/rooms", map[string]string{"name": "Owner", "password": testRoomPassword}, 201)
	peer := guest.json(t, "POST", "/api/join", map[string]any{"code": room["code"], "name": "Guest", "password": testRoomPassword}, 200)
	job := guest.json(t, "POST", "/api/relay", map[string]any{"room": room["id"], "to": room["member"], "name": "proof.txt", "size": 4}, 202)["id"].(string)
	guest.json(t, "POST", "/api/rooms/"+room["id"].(string)+"/leave", nil, 200)
	guest.json(t, "GET", "/api/jobs/"+job, nil, 404)
	if w := guest.call("PUT", "/api/jobs/"+job+"/upload", []byte("test")); w.Code != 409 {
		t.Fatal(w.Code)
	}
	owner.json(t, "GET", "/api/rooms/"+room["id"].(string), nil, 200)
	owner.json(t, "GET", "/room/"+room["id"].(string)+"/extra", nil, 404)
	if peer["member"] == "" {
		t.Fatal("fixture peer identity missing")
	}
}

func TestTrafficSettlementFailurePausesAndRetriesOnce(t *testing.T) {
	a, makeClient := fixture(t)
	owner, guest := makeClient("one.test"), makeClient("two.test")
	room := owner.json(t, "POST", "/api/rooms", map[string]string{"name": "Owner", "password": testRoomPassword}, 201)
	member := guest.json(t, "POST", "/api/join", map[string]any{"code": room["code"], "name": "Guest", "password": testRoomPassword}, 200)["member"]
	request := map[string]any{"room": room["id"], "to": member, "name": "proof.txt", "size": 4}
	job := owner.json(t, "POST", "/api/relay", request, 202)["id"].(string)
	if _, err := a.db.Exec("CREATE TRIGGER test_unavailable BEFORE INSERT ON traffic_settlements BEGIN SELECT RAISE(ABORT,'controlled failure'); END"); err != nil {
		t.Fatal(err)
	}
	response := owner.call("PUT", "/api/jobs/"+job+"/upload", []byte("test"))
	var failBody apiError
	if response.Code != 503 || json.Unmarshal(response.Body.Bytes(), &failBody) != nil || failBody.Code != "trafficLedgerUnavailable" {
		t.Fatal(response.Code)
	}
	if len(a.files) != 0 || len(a.settlements) != 2 || a.usage().Day != 8 {
		t.Fatal("upload or traffic reservation was lost")
	}
	owner.json(t, "POST", "/api/relay", request, 503)
	if _, err := a.db.Exec("DROP TRIGGER test_unavailable"); err != nil {
		t.Fatal(err)
	}
	var event trafficSettlement
	for _, event = range a.settlements {
		if event.used > 0 {
			break
		}
	}
	a.sweep(time.Now())
	if len(a.settlements) != 0 || a.usage().Day != 4 {
		t.Fatal("traffic did not reconcile")
	}
	if err := a.commitSettlement(event); err != nil || a.usage().Day != 4 {
		t.Fatal("retry charged traffic twice", err)
	}
	owner.json(t, "POST", "/api/relay", request, 202)
}
