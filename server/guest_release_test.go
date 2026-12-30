package main

import (
	"encoding/json"
	"errors"
	"maps"
	"testing"
	"time"
)

func TestInviteCodeCollisionAndRelease(t *testing.T) {
	a, clientFor := fixture(t)
	host := clientFor("one.test")
	for _, direct := range []bool{false, true} {
		created := host.json(t, "POST", "/api/rooms", map[string]any{
			"name": "Host", "direct": direct, "password": "八个字符正好足够",
		}, 201)
		id, code := created["id"].(string), created["code"].(string)
		collision := func() string { return code }
		other := "Ab3xY9"
		if code == other {
			other = "Xd1jZ2"
		}
		tries := 0
		result := a.unusedInviteCode(func() string {
			tries++
			if tries == 1 {
				return code
			}
			return other
		})
		if result != other || tries != 2 || a.unusedInviteCode(collision) != "" {
			t.Fatal("a collision must trigger a retry, never reassign an occupied code")
		}
		if direct {
			a.rooms[id].expires = time.Now().Add(-time.Second)
			if a.unusedInviteCode(collision) != "" {
				t.Fatal("released before room cleanup")
			}
			a.sweep(time.Now())
		} else {
			host.json(t, "DELETE", "/api/rooms/"+id, nil, 200)
		}
		if a.rooms[id] != nil || a.unusedInviteCode(collision) != code {
			t.Fatal("room cleanup did not free the code")
		}
	}
}

func TestConcurrentUploadsIgnoreDownloadSlotsAndEnforceRoomReservations(t *testing.T) {
	a, newClient := fixture(t)
	a.config.Slots = 1
	host, guest := newClient("one.test"), newClient("two.test")
	room := host.json(t, "POST", "/api/rooms", map[string]string{"name": "one", "password": testRoomPassword}, 201)
	joined := guest.json(t, "POST", "/api/join", map[string]any{"name": "two", "code": room["code"], "password": testRoomPassword}, 200)
	initial := host.json(t, "POST", "/api/relay", map[string]any{"room": room["id"], "to": joined["member"], "name": "a.txt", "size": 1}, 202)
	w := host.call("PUT", "/api/jobs/"+initial["id"].(string)+"/upload", []byte("a"))
	var file struct{ ID string }
	if w.Code != 201 || json.Unmarshal(w.Body.Bytes(), &file) != nil || file.ID == "" {
		t.Fatalf("upload failed: %d", w.Code)
	}
	for _, state := range []string{"ready", "queued"} {
		response := guest.json(t, "POST", "/api/files/"+file.ID+"/download", nil, 202)
		if a.jobs[response["id"].(string)].state != state {
			t.Fatal("download limit no longer enforced")
		}
	}
	// Same browser, different HTTP requests. Exactly four reservations fit.
	a.config.RoomStorageMax = 4*mb + 1
	a.config.FileMax = mb
	payload, _ := json.Marshal(map[string]any{"room": room["id"], "to": room["member"], "name": "test.bin", "size": mb})
	type response struct {
		Status          int
		ID, State, Code string
	}
	results := make(chan response, 6)
	for range 6 {
		peer := *guest
		peer.cookie = maps.Clone(guest.cookie)
		go func() {
			w := peer.call("POST", "/api/relay", payload)
			var r response
			_ = json.Unmarshal(w.Body.Bytes(), &r)
			r.Status = w.Code
			results <- r
		}()
	}
	var ids []string
	for range 6 {
		next := <-results
		switch {
		case next.Status == 202 && next.ID != "" && next.State == "ready":
			ids = append(ids, next.ID)
		case next.Status == 507 && next.Code == "roomStorageFull":
		default:
			t.Fatalf("unexpected upload result: %+v", next)
		}
	}
	if len(ids) != 4 || a.storage() != 4*mb+1 || a.usage().Month != 8*mb+2 || a.queuedDownloads() != 1 {
		t.Fatalf("invalid concurrent reservations, %d accepted, storage=%d traffic=%d", len(ids), a.storage(), a.usage().Month)
	}
	for _, id := range ids {
		guest.json(t, "DELETE", "/api/jobs/"+id, nil, 200)
	}
	if a.storage() != 1 || a.usage().Month != 2 {
		t.Fatal("cancel did not return upload reservations")
	}
	host.json(t, "DELETE", "/api/rooms/"+room["id"].(string), nil, 200)
	if a.storage() != 0 || a.usage().Month != 1 {
		t.Fatal("room cleanup lost actual traffic or held pending reservations")
	}
}

func TestGuestUpgradeKeepsTrafficButRemovesOldDailyAndMonthlyLimits(t *testing.T) {
	a, _ := fixture(t)
	now := time.Now()
	day, month := a.periods(now)
	_, err := a.db.Exec("INSERT OR REPLACE INTO preferences(name,value) VALUES('settings',?)", `{"day":10000000000,"month":300000000000,"billing":{"resetDay":10,"reduceAt":20},"slots":2}`)
	if err != nil {
		t.Fatal(err)
	}
	for period, used := range map[string]int64{day: 12 * gb, month: 350 * gb} {
		if _, err := a.db.Exec("INSERT OR REPLACE INTO traffic(period,used,reserved) VALUES(?,?,?)", period, used, 23); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.db.Close(); err != nil {
		t.Fatal(err)
	}
	upgraded, err := newApp()
	if err != nil {
		t.Fatal(err)
	}
	defer upgraded.db.Close()
	if err = upgraded.recoverDisk(); err != nil {
		t.Fatal(err)
	}
	current, err := upgraded.monthlyTraffic(now)
	if err != nil || current.Used != 350*gb+23 || current.Reserved != 0 || current.Limit != 2_000_000_000_000 || current.Reduced || current.Exhausted || upgraded.config.Slots != 2 || upgraded.config.Billing != defaultBillingPolicy() {
		t.Fatalf("legacy limits overridden incorrectly: %+v %v", current, err)
	}
	credit, err := upgraded.reserve(2 * mb)
	if err != nil || !upgraded.settle(credit, mb) || upgraded.usage().Day != 12*gb+23+mb || upgraded.usage().Month != 350*gb+23+mb {
		t.Fatalf("daily limit still applied or ledger not carried: %+v %v", upgraded.usage(), err)
	}
	if _, err = upgraded.db.Exec("UPDATE traffic SET used=? WHERE period=?", monthlyTrafficLimit-1, month); err != nil {
		t.Fatal(err)
	}
	if _, err = upgraded.reserve(2); !errors.Is(err, errBandwidth) || upgraded.usage().Month != monthlyTrafficLimit-1 {
		t.Fatalf("unfunded reservation: %v", err)
	}
	last, err := upgraded.reserve(1)
	if err != nil || !upgraded.settle(last, 1) || upgraded.trafficBlock(now) != "trafficExhausted" {
		t.Fatal("incorrect stop boundary")
	}
	fresh, err := upgraded.monthlyTraffic(current.ResetAt)
	reset := current.ResetAt.In(billingZone)
	if err != nil || fresh.Exhausted || fresh.Reduced || fresh.Used != 0 || fresh.Remaining != monthlyTrafficLimit || reset.Day() != 4 || reset.Hour() != 0 || reset.Minute() != 0 {
		t.Fatalf("incorrect reset: %v %+v %v", reset, fresh, err)
	}
}

func TestRelayLeaseExpiryBeforePeriodicSweep(t *testing.T) {
	a, newClient := fixture(t)
	from, to := newClient("one.test"), newClient("two.test")
	room := from.json(t, "POST", "/api/rooms", map[string]string{"name": "owner", "password": testRoomPassword}, 201)
	peer := to.json(t, "POST", "/api/join", map[string]any{"name": "guest", "code": room["code"], "password": testRoomPassword}, 200)
	offer := func() string {
		return from.json(t, "POST", "/api/relay", map[string]any{
			"room": room["id"], "to": peer["member"], "name": "test.txt", "size": 1,
		}, 202)["id"].(string)
	}
	late := offer()
	a.jobs[late].until = time.Now().Add(-time.Second)
	if w := from.call("PUT", "/api/jobs/"+late+"/upload", []byte("x")); w.Code != 409 || a.storage() != 0 || a.usage().Month != 0 {
		t.Fatal("an expired admission must reject the upload and release the reservation")
	}
	w := from.call("PUT", "/api/jobs/"+offer()+"/upload", []byte("x"))
	var f struct{ ID string }
	if w.Code != 201 || json.Unmarshal(w.Body.Bytes(), &f) != nil || f.ID == "" {
		t.Fatal("upload failed")
	}
	download := func() string {
		return to.json(t, "POST", "/api/files/"+f.ID+"/download", nil, 202)["id"].(string)
	}
	first, second := download(), download()
	a.jobs[first].until = time.Now().Add(-time.Second)
	to.json(t, "GET", "/api/jobs/"+first+"/download", nil, 404)
	if a.jobs[second].state != "ready" || a.usage().Month != 2 {
		t.Fatal("a missed download lease must pass credit and the available slot to the next request")
	}
	a.jobs[second].until = time.Now().Add(-time.Second)
	status := to.json(t, "GET", "/api/jobs/"+second, nil, 200)
	if status["reason"] != "expired" || status["state"] != "failed" {
		t.Fatal("expired reservation advertised as available")
	}
	if result := to.call("GET", "/api/jobs/"+download()+"/download", nil); result.Code != 200 || result.Body.String() != "x" || a.usage().Month != 2 {
		t.Fatal("fresh request could not use the existing file credit")
	}
}
