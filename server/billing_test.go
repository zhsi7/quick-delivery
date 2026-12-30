package main

import (
	"testing"
	"time"
)

func TestBillingResetBeijingMidnight(t *testing.T) {
	boundary := time.Date(2026, time.January, 4, 0, 0, 0, 0, billingZone)
	for _, tc := range []struct {
		now   time.Time
		key   string
		reset time.Time
	}{
		{boundary.Add(-time.Nanosecond), "cycle:2025-12", boundary},
		{boundary.UTC(), "cycle:2026-01", boundary.AddDate(0, 1, 0)},
	} {
		start, reset := defaultBillingPolicy().period(tc.now)
		if billingKey(start) != tc.key || !reset.Equal(tc.reset) {
			t.Fatalf("bad billing window at %v: %s to %v", tc.now, billingKey(start), reset)
		}
	}
}

func TestTrafficThresholdsAndForcedRoomClosure(t *testing.T) {
	a, newClient := fixture(t)
	owner, guest, other := newClient("one.test"), newClient("two.test"), newClient("two.test")
	relay := owner.json(t, "POST", "/api/rooms", map[string]any{"name": "Owner", "password": testRoomPassword}, 201)
	direct := other.json(t, "POST", "/api/rooms", map[string]any{"name": "Direct", "password": testRoomPassword, "direct": true}, 201)
	id := relay["id"].(string)
	member := guest.json(t, "POST", "/api/join", map[string]any{"name": "Guest", "code": relay["code"], "password": testRoomPassword}, 200)["member"]
	if monthlyTrafficLimit != 2_000_000_000_000 {
		t.Fatal("unexpected default monthly quota")
	}
	_, key := a.periods(time.Now())
	seed := func(used, reserved int64) {
		t.Helper()
		if _, err := a.db.Exec(`INSERT INTO traffic(period,used,reserved) VALUES(?,?,?)
		  ON CONFLICT(period) DO UPDATE SET used=excluded.used,reserved=excluded.reserved`, key, used, reserved); err != nil {
			t.Fatal(err)
		}
	}
	assertLimits := func(fileLimit, roomLimit int, reduced bool) {
		t.Helper()
		state := owner.json(t, "GET", "/api/status", nil, 200)
		room := owner.json(t, "GET", "/api/rooms/"+id, nil, 200)["relayStorage"].(map[string]any)
		if state["trafficReduced"] != reduced || room["fileLimit"] != float64(fileLimit) || room["limit"] != float64(roomLimit) {
			t.Fatalf("wrong relay limits: status %v, room %v", state, room)
		}
	}
	seed(1600*gb-1, 400*gb+1)
	assertLimits(40*mb, 80*mb, false)
	a.schedule(time.Now())
	if len(a.rooms) != 2 {
		t.Fatal("traffic reservations alone closed rooms")
	}
	seed(1600*gb, 0)
	assertLimits(5*mb, 10*mb, true)
	request := func(c *client, to any, size int, status int) map[string]any {
		t.Helper()
		return c.json(t, "POST", "/api/relay", map[string]any{"room": id, "to": to, "name": "traffic.bin", "size": size}, status)
	}
	request(owner, member, 5*mb+1, 413)
	request(owner, member, 5*mb, 202)
	request(guest, relay["member"], 5*mb, 202)
	if got := request(guest, relay["member"], 1, 507)["code"]; got != "roomStorageFull" {
		t.Fatal("10 MB combined cap not enforced", got)
	}
	seed(2000*gb, 10*mb)
	a.schedule(time.Now())
	if len(a.rooms) != 0 || len(a.files) != 0 {
		t.Fatal("exhausting traffic did not clear rooms and files")
	}
	for _, room := range []string{id, direct["id"].(string)} {
		if got := owner.json(t, "GET", "/api/rooms/"+room, nil, 503)["code"]; got != "trafficExhausted" {
			t.Fatal("room did not report traffic shutdown", got)
		}
	}
	for _, mode := range []bool{false, true} {
		if got := owner.json(t, "POST", "/api/rooms", map[string]any{"name": "New", "password": testRoomPassword, "direct": mode}, 503)["code"]; got != "trafficExhausted" {
			t.Fatal("room creation not blocked", got)
		}
	}
}

func TestBillingShortMonths(t *testing.T) {
	policy := billingPolicy{ResetDay: 31, ResetTime: "18:30"}
	feb := time.Date(2027, time.February, 28, 18, 30, 0, 0, billingZone)
	jan := time.Date(2027, time.January, 31, 18, 30, 0, 0, billingZone)
	mar := time.Date(2027, time.March, 31, 18, 30, 0, 0, billingZone)
	if start, reset := policy.period(feb.Add(-time.Second)); !start.Equal(jan) || !reset.Equal(feb) {
		t.Fatalf("incorrect shorter-month window %v -> %v", start, reset)
	}
	if start, reset := policy.period(feb); !start.Equal(feb) || !reset.Equal(mar) {
		t.Fatalf("incorrect window after shorter-month reset %v -> %v", start, reset)
	}
}
