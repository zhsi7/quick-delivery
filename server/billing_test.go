package main

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestBillingResetBeijingMidnight(t *testing.T) {
	boundary := time.Date(2026, time.January, 1, 0, 0, 0, 0, billingZone)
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
	a.enforceTraffic(time.Now())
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
	a.enforceTraffic(time.Now())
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

func TestConfiguredTrafficBudget(t *testing.T) {
	t.Setenv("APP_MONTHLY_TRAFFIC_GB", "1")
	t.Setenv("APP_TRAFFIC_RESET_DAY", "31")
	a, clientFor := fixture(t)
	client := clientFor("one.test")
	charge := func(n int64) {
		t.Helper()
		r, err := a.reserve(n)
		if err != nil || !a.settle(r, n) {
			t.Fatalf("could not charge %d bytes: %v", n, err)
		}
	}
	charge(800*mb - 1)
	if s := client.json(t, "GET", "/api/status", nil, 200); s["trafficReduced"] != false || s["limit"] != float64(40*mb) {
		t.Fatal("premature reduction", s)
	}
	charge(1)
	if s := client.json(t, "GET", "/api/status", nil, 200); s["trafficReduced"] != true || s["limit"] != float64(5*mb) {
		t.Fatal("missing reduction at 80 percent", s)
	}
	if _, err := a.reserve(200*mb + 1); !errors.Is(err, errBandwidth) {
		t.Fatal("reservation exceeded the configured quota", err)
	}
	charge(200 * mb)
	if a.trafficBlock(time.Now()) != "trafficExhausted" {
		t.Fatal("configured quota was not enforced")
	}
	if err := a.db.Close(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("APP_MONTHLY_TRAFFIC_GB", "2")
	restarted, err := newApp()
	if err != nil {
		t.Fatal(err)
	}
	defer restarted.db.Close()
	current, err := restarted.monthlyTraffic(time.Now())
	if err != nil || current.Used != gb || current.Remaining != gb || current.Reduced || current.Exhausted {
		t.Fatalf("quota edit changed usage: %+v %v", current, err)
	}
	reset := current.ResetAt.In(billingZone)
	if reset.AddDate(0, 0, 1).Day() != 1 || reset.Hour() != 0 || reset.Minute() != 0 {
		t.Fatalf("expected reset at local midnight on the last day: %v", reset)
	}
}

func TestBillingUpgradeAndRepeatedScheduleChanges(t *testing.T) {
	a, _ := fixture(t)
	// A day-4 installation still bills January 2 against December.
	_, err := a.db.Exec("DELETE FROM preferences WHERE name='traffic_schedule'; INSERT OR REPLACE INTO traffic VALUES('cycle:2030-12',500,23),('cycle:2031-01',900,0)")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2031, time.January, 2, 12, 0, 0, 0, billingZone)
	check := func(day int, reset time.Time) {
		t.Helper()
		a.config.Billing.ResetDay = day
		if err := a.migrateBilling(now); err != nil {
			t.Fatal(err)
		}
		state, err := a.monthlyTraffic(now)
		if err != nil || state.Used != 500 || state.Reserved != 23 || !state.ResetAt.Equal(reset) {
			t.Fatalf("lost current usage or wrong reset for day %d: %+v %v", day, state, err)
		}
	}
	check(1, time.Date(2031, time.February, 1, 0, 0, 0, 0, billingZone))
	check(12, time.Date(2031, time.January, 12, 0, 0, 0, 0, billingZone))
	reset := time.Date(2031, time.January, 7, 0, 0, 0, 0, billingZone)
	check(7, reset)
	check(7, reset)
	fresh, err := a.monthlyTraffic(reset)
	if err != nil || fresh.Used != 0 || fresh.Reserved != 0 || !fresh.ResetAt.Equal(reset.AddDate(0, 1, 0)) {
		t.Fatalf("expected a fresh window at the new boundary: %+v %v", fresh, err)
	}
	history, err := a.quotaUse("cycle:2031-01")
	if err != nil || history.Used != 900 {
		t.Fatal("schedule change overwrote history", history, err)
	}
}

func TestBillingConfigurationBounds(t *testing.T) {
	t.Setenv("APP_MONTHLY_TRAFFIC_GB", "9000000")
	t.Setenv("APP_TRAFFIC_RESET_DAY", "31")
	a, _ := fixture(t)
	state, err := a.monthlyTraffic(time.Now())
	if err != nil || state.Remaining != 9_000_000*gb || state.Reduced {
		t.Fatalf("invalid maximum quota: %+v %v", state, err)
	}
	for key, values := range map[string][]string{
		"APP_MONTHLY_TRAFFIC_GB": {"0", "-1", "9000001", "0.1", "10GB", "18446744073709551616"},
		"APP_TRAFFIC_RESET_DAY":  {"0", "-1", "32", "1.5", "abc"},
	} {
		for _, value := range values {
			t.Run(key+"="+value, func(t *testing.T) {
				t.Setenv(key, value)
				if err := a.initDB(); err == nil || !strings.Contains(err.Error(), key) {
					t.Fatalf("invalid setting should fail startup and identify its name: %v", err)
				}
			})
		}
	}
}
