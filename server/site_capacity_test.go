package main

import (
	"encoding/json"
	"testing"
)

func TestSiteCapacityIncludesChatAndBlocksNewWrites(t *testing.T) {
	a, newClient := fixture(t)
	type siteStorageUsage struct{ Chat, Files, Reserved, Used, Remaining, Limit int64 }
	verifyStorage := func(want siteStorageUsage) {
		t.Helper()
		got := siteStorageUsage{Chat: a.chatStorage(), Used: a.contentStorage(), Limit: a.config.StorageMax, Remaining: max(0, a.config.StorageMax-a.contentStorage())}
		for _, f := range a.files {
			if f.ready {
				got.Files += f.size
			} else {
				got.Reserved += f.size
			}
		}
		if got != want {
			t.Fatalf("unexpected capacity %+v want %+v", got, want)
		}
	}
	sender, peer := newClient("one.test"), newClient("two.test")
	direct, partner, newcomer := newClient("two.test"), newClient("one.test"), newClient("one.test")
	create := func(c *client, direct bool, status int) map[string]any {
		t.Helper()
		return c.json(t, "POST", "/api/rooms", map[string]any{"name": "Owner", "password": testRoomPassword, "direct": direct}, status)
	}
	join := func(c *client, room map[string]any) any {
		t.Helper()
		return c.json(t, "POST", "/api/join", map[string]any{"name": "Peer", "code": room["code"], "password": testRoomPassword}, 200)["member"]
	}
	relayRoom, directRoom := create(sender, false, 201), create(direct, true, 201)
	to, directTo := join(peer, relayRoom), join(partner, directRoom)
	id := relayRoom["id"].(string)
	write := func(text string, status int) map[string]any {
		t.Helper()
		return sender.json(t, "POST", "/api/rooms/"+id+"/text", map[string]any{"to": to, "text": text}, status)
	}
	request := func(size int, status int) map[string]any {
		t.Helper()
		return sender.json(t, "POST", "/api/relay", map[string]any{"room": id, "to": to, "size": size, "name": "test.txt"}, status)
	}
	directArgs := map[string]any{"room": directRoom["id"], "to": directTo, "size": 1, "name": "direct.txt"}
	pending := direct.json(t, "POST", "/api/direct", directArgs, 201)["id"].(string)
	if a.config.StorageMax != totalLimit {
		t.Fatal("unexpected default site capacity")
	}

	verifyStorage(siteStorageUsage{Remaining: totalLimit, Limit: totalLimit})
	payload := []byte("file bytes")
	const text = "聊天"
	a.config.StorageMax = int64(len(payload) + len(text) + len("Owner"))
	if got := write("This message would exceed the available capacity.", 507)["code"]; got != "storageFull" {
		t.Fatal("oversized message did not respect remaining capacity:", got)
	}
	write(text, 200)
	if got := request(len(payload)+1, 507)["code"]; got != "storageFull" {
		t.Fatal("upload did not account for retained chat:", got)
	}
	job := request(len(payload), 202)["id"].(string)
	chatBytes := int64(len(text) + len("Owner"))
	fileBytes := int64(len(payload))
	snapshot := siteStorageUsage{Chat: chatBytes, Reserved: fileBytes, Used: chatBytes + fileBytes, Limit: a.config.StorageMax}
	verifyStorage(snapshot)
	for _, c := range []*client{sender, peer} {
		if got := c.json(t, "GET", "/api/status", nil, 200)["capacityFull"]; got != true {
			t.Fatal("site status did not include chat and reserved upload", got)
		}
	}
	blocked := []map[string]any{
		create(newcomer, false, 507),
		create(newcomer, true, 507),
		write("More", 507),
		request(0, 507),
		direct.json(t, "POST", "/api/direct", directArgs, 507),
		direct.json(t, "POST", "/api/direct/"+pending+"/activate", nil, 507),
	}
	for _, response := range blocked {
		if response["code"] != "siteCapacityFull" {
			t.Fatal("expected site-wide capacity error:", response)
		}
	}
	w := sender.call("PUT", "/api/jobs/"+job+"/upload", payload)
	file := map[string]string{}
	if w.Code != 201 || json.Unmarshal(w.Body.Bytes(), &file) != nil || file["id"] == "" {
		t.Fatalf("upload that reserved the final bytes failed: %d %s", w.Code, w.Body.String())
	}
	snapshot.Files, snapshot.Reserved = fileBytes, 0
	verifyStorage(snapshot)
	// Lowering capacity keeps usage accurate, with no negative available space.
	a.config.StorageMax--
	snapshot.Limit--
	verifyStorage(snapshot)
	a.config.StorageMax++
	peer.json(t, "DELETE", "/api/files/"+file["id"], nil, 403)
	sender.json(t, "DELETE", "/api/files/"+file["id"], nil, 200)
	verifyStorage(siteStorageUsage{Chat: chatBytes, Used: chatBytes, Remaining: fileBytes, Limit: a.config.StorageMax})
	if got := sender.json(t, "GET", "/api/status", nil, 200)["capacityFull"]; got != false {
		t.Fatal("site status did not recover after deletion", got)
	}
	direct.json(t, "POST", "/api/direct/"+pending+"/activate", nil, 200)
	create(newcomer, true, 201)
	write("OK", 200)
	sender.json(t, "DELETE", "/api/rooms/"+id, nil, 200)
	if a.contentStorage() != 0 {
		t.Fatal("dissolved room retained capacity for its chat")
	}
}

func TestDirectSwitchPersistsAndDefaultsToEnabled(t *testing.T) {
	a, newClient := fixture(t)
	host, peer, guest := newClient("one.test"), newClient("two.test"), newClient("two.test")

	if _, err := a.db.Exec("INSERT INTO preferences(name,value) VALUES('settings','{\"paused\":false}')"); err != nil {
		t.Fatal(err)
	}
	if err := a.initDB(); err != nil || !a.config.DirectEnabled {
		t.Fatal("existing settings should default to enabled", err)
	}
	input := map[string]any{"name": "Host", "password": testRoomPassword, "direct": true}
	room := host.json(t, "POST", "/api/rooms", input, 201)
	member := peer.json(t, "POST", "/api/join", map[string]any{"name": "Peer", "password": testRoomPassword, "code": room["code"]}, 200)
	probe := map[string]any{"room": room["id"], "to": member["member"], "probe": true}
	next := a.config
	next.DirectEnabled = false
	raw, _ := json.Marshal(next)
	if _, err := a.db.Exec("UPDATE preferences SET value=? WHERE name='settings'", string(raw)); err != nil {
		t.Fatal(err)
	}
	if err := a.initDB(); err != nil || a.config.DirectEnabled {
		t.Fatal("disabled state should survive loading from SQLite", err)
	}
	if got := host.json(t, "GET", "/api/status", nil, 200)["directEnabled"]; got != false {
		t.Fatal("public status did not report the disabled mode", got)
	}
	guest.json(t, "POST", "/api/rooms", input, 503)
	host.json(t, "POST", "/api/direct", probe, 503)
	input["direct"] = false
	guest.json(t, "POST", "/api/rooms", input, 201)
	next = a.config
	next.DirectEnabled = true
	raw, _ = json.Marshal(next)
	if _, err := a.db.Exec("UPDATE preferences SET value=? WHERE name='settings'", string(raw)); err != nil {
		t.Fatal(err)
	}
	if err := a.initDB(); err != nil {
		t.Fatal(err)
	}
	host.json(t, "POST", "/api/direct", probe, 201)
}
