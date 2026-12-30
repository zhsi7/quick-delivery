package main

import (
	"os"
	"testing"
	"time"
)

func TestGuestDurationAndImmutableDeadlines(t *testing.T) {
	a, client := fixture(t)
	if a.config.StorageMax != 20_000_000_000 {
		t.Fatal("wrong site limit")
	}
	// Old operator settings must not restore a 12-hour room or the old site limit.
	if _, err := a.db.Exec(`INSERT INTO preferences(name,value) VALUES('settings','{"roomMaxMinutes":720,"roomIdleMinutes":0,"storageMax":4000000000}')`); err != nil {
		t.Fatal(err)
	}
	if err := a.initDB(); err != nil || a.config.StorageMax != 20_000_000_000 {
		t.Fatal("upgrade", err)
	}
	host, other := client("one.test"), client("two.test")
	input := map[string]any{"name": "Owner", "password": testRoomPassword}
	for _, v := range []any{nil, 0, -1, 61, 720, 1.1, "60", true, []int{60}, 1e30} {
		input["durationMinutes"] = v
		got := host.json(t, "POST", "/api/rooms", input, 400)
		if got["code"] != "invalidRoomDuration" || len(a.rooms) != 0 {
			t.Fatalf("unexpected result for %v", v)
		}
	}
	for _, direct := range []bool{false, true} {
		input["direct"] = direct
		for _, minutes := range []int{0, 1, 17, 60} {
			input["durationMinutes"] = minutes
			want := minutes
			if minutes == 0 {
				delete(input, "durationMinutes")
				want = 10
			}
			result := host.json(t, "POST", "/api/rooms", input, 201)
			id := result["id"].(string)
			r := a.rooms[id]
			path := "/api/rooms/" + id
			deadline := r.created.Add(time.Duration(want) * time.Minute)
			if !r.expires.Equal(deadline) || r.idleTimeout != 5*time.Minute || !r.active(deadline.Add(-1)) || r.active(deadline) {
				t.Fatalf("duration %d (direct=%t)", minutes, direct)
			}
			other.json(t, "POST", "/api/join", map[string]any{"name": "Peer", "code": result["code"], "password": testRoomPassword}, 200)
			host.json(t, "POST", path+"/leave", nil, 200)
			host.json(t, "POST", path+"/resume", nil, 200)
			state := host.json(t, "GET", path, nil, 200)
			if !r.expires.Equal(deadline) || result["expires"] != state["expires"] || state["now"] == nil {
				t.Fatal("changed or missing deadline")
			}
			for _, m := range r.members {
				m.seen = deadline.Add(-time.Second)
			}
			a.sweep(deadline.Add(-1))
			if a.rooms[id] == nil {
				t.Fatal("premature expiration")
			}
			a.sweep(deadline)
			if len(a.rooms) != 0 || len(r.invitePassword) != 0 {
				t.Fatal("online members kept room active")
			}
			other.json(t, "POST", path+"/resume", nil, 404)
		}
	}
}

func TestGuestExpiryCleansRelayAndDirectWork(t *testing.T) {
	for _, direct := range []bool{false, true} {
		a, client := fixture(t)
		host, peer := client("one.test"), client("two.test")
		data := host.json(t, "POST", "/api/rooms", map[string]any{"name": "Owner", "password": testRoomPassword, "durationMinutes": 1, "direct": direct}, 201)
		id := data["id"].(string)
		r := a.rooms[id]
		m := peer.json(t, "POST", "/api/join", map[string]any{"name": "Peer", "code": data["code"], "password": testRoomPassword}, 200)
		msg := map[string]any{"room": id, "to": m["member"], "name": "test.bin", "size": 5}
		var filePath string
		if direct {
			task := host.json(t, "POST", "/api/direct", msg, 201)["id"].(string)
			host.json(t, "POST", "/api/direct/"+task+"/activate", nil, 200)
			if !a.links[task].expires.Equal(r.expires) || !a.jobs[task].until.Equal(r.expires) {
				t.Fatal("direct session not bound to room")
			}
		} else {
			host.json(t, "POST", "/api/rooms/"+id+"/text", map[string]any{"to": m["member"], "text": "hello"}, 200)
			task := host.json(t, "POST", "/api/relay", msg, 202)["id"].(string)
			file := a.jobs[task].file
			filePath = a.filePath(file)
			if res := host.call("PUT", "/api/jobs/"+task+"/upload", []byte("hello")); res.Code != 201 {
				t.Fatal(res.Code)
			}
			if !file.expiry.Equal(r.expires) {
				t.Fatal("relay file outlives room")
			}
			host.json(t, "POST", "/api/relay", msg, 202)
			if a.storage() != 10 || a.chatStorage() == 0 {
				t.Fatal("expected stored content and reservation")
			}
		}
		a.sweep(r.expires)
		if len(a.jobs)+len(a.files)+len(a.links)+len(a.rooms)+len(r.messages) != 0 || a.contentStorage() != 0 {
			t.Fatal("expired room retained state")
		}
		if filePath != "" {
			if _, err := os.Stat(filePath); !os.IsNotExist(err) {
				t.Fatal("relay file remained on disk")
			}
		}
		peer.json(t, "GET", "/api/rooms/"+id, nil, 404)
		host.json(t, "POST", "/api/rooms/"+id+"/password", nil, 404)
	}
}

func TestTemporaryStorageBoundary(t *testing.T) {
	a, client := fixture(t)
	host := client("one.test")
	// Model the existing payload without writing a 20 GB fixture to disk.
	a.files["occupied"] = &file{room: "another", size: 20_000_000_000 - 1, ready: true}
	if got := a.space("next", 2); got != "storageFull" {
		t.Fatal(got)
	}
	a.files["occupied"].size++
	if got := a.space("next", 1); got != "siteCapacityFull" {
		t.Fatal(got)
	}
	if got := host.json(t, "GET", "/api/status", nil, 200); got["capacityFull"] != true {
		t.Fatal("missing notice")
	}
	for _, direct := range []bool{false, true} {
		host.json(t, "POST", "/api/rooms", map[string]any{"name": "Owner", "password": testRoomPassword, "durationMinutes": 1, "direct": direct}, 507)
	}
	delete(a.files, "occupied")
	host.json(t, "POST", "/api/rooms", map[string]any{"name": "Owner", "password": testRoomPassword, "durationMinutes": 1}, 201)
}

func TestUnavailableRelayMountReleasesReservedUpload(t *testing.T) {
	a, client := fixture(t)
	owner, peer := client("one.test"), client("two.test")
	r := owner.json(t, "POST", "/api/rooms", map[string]any{"name": "Owner", "password": testRoomPassword}, 201)
	invite := peer.json(t, "POST", "/api/join", map[string]any{"name": "Peer", "password": testRoomPassword, "code": r["code"]}, 200)
	job := owner.json(t, "POST", "/api/relay", map[string]any{"room": r["id"], "to": invite["member"], "name": "test.bin", "size": 1}, 202)["id"].(string)
	if a.storage() != 1 || a.usage().Day != 2 {
		t.Fatal("missing reservation")
	}
	// Parent exists, but this new directory has no relay mount.
	a.data = t.TempDir()
	if got := owner.json(t, "GET", "/api/status", nil, 200); got["full"] != true {
		t.Fatal("missing disk warning")
	}
	if got := owner.call("PUT", "/api/jobs/"+job+"/upload", []byte("X")); got.Code != 507 {
		t.Fatalf("got %d", got.Code)
	}
	if a.storage() != 0 || a.usage().Day != 0 {
		t.Fatal("failed upload did not release storage and traffic")
	}
}
