package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"time"
)

// Decimal TB. Count relay bytes in both directions against one monthly budget.
const monthlyTrafficLimit int64 = 2_000 * gb

var billingZone = time.FixedZone("UTC+8", 8*60*60)

type billingPolicy struct {
	ResetDay       int    `json:"resetDay"`
	ResetTime      string `json:"resetTime"`
	ReduceAt       int    `json:"reduceAt"`
	ReducedFileMax int64  `json:"reducedFileMax"`
	ReducedRoomMax int64  `json:"reducedRoomMax"`
}

func defaultBillingPolicy() billingPolicy {
	return billingPolicy{ResetDay: 4, ResetTime: "00:00", ReduceAt: 80, ReducedFileMax: 5 * mb, ReducedRoomMax: 10 * mb}
}

func (p billingPolicy) valid() bool {
	clock, err := time.Parse("15:04", p.ResetTime)
	return err == nil && clock.Format("15:04") == p.ResetTime &&
		p.ResetDay >= 1 && p.ResetDay <= 31 && p.ReduceAt >= 1 && p.ReduceAt <= 100 &&
		p.ReducedFileMax >= mb && p.ReducedFileMax <= fileLimit &&
		p.ReducedRoomMax >= p.ReducedFileMax && p.ReducedRoomMax <= roomStorageLimit
}

func (p billingPolicy) period(now time.Time) (start, reset time.Time) {
	local := now.In(billingZone)
	month := time.Date(local.Year(), local.Month(), 1, 0, 0, 0, 0, billingZone)
	clock, _ := time.Parse("15:04", p.ResetTime)
	at := func(month time.Time) time.Time {
		last := month.AddDate(0, 1, -1).Day()
		return time.Date(month.Year(), month.Month(), min(p.ResetDay, last), clock.Hour(), clock.Minute(), 0, 0, billingZone)
	}
	start = at(month)
	if now.Before(start) {
		return at(month.AddDate(0, -1, 0)), start
	}
	return start, at(month.AddDate(0, 1, 0))
}

// A schedule change carries the active ledger forward to its next reset.
// A new key series after that reset prevents reusing any earlier month's ledger.
type billingTransition struct {
	CurrentKey string    `json:"currentKey"`
	ResetAt    time.Time `json:"resetAt"`
	Generation int64     `json:"generation"`
}

func (a *app) billingWindow(now time.Time) (string, time.Time) {
	transition := a.billingTransition
	if transition.Generation != 0 && now.Before(transition.ResetAt) {
		return transition.CurrentKey, transition.ResetAt
	}
	start, reset := a.config.Billing.period(now)
	key := billingKey(start)
	if transition.Generation != 0 {
		key += ":" + strconv.FormatInt(transition.Generation, 10)
	}
	return key, reset
}

func (a *app) loadBillingTransition() error {
	var raw string
	err := a.db.QueryRow("SELECT value FROM preferences WHERE name='traffic_schedule'").Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		a.billingTransition = billingTransition{}
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal([]byte(raw), &a.billingTransition)
}

func billingKey(start time.Time) string { return "cycle:" + start.Format("2006-01") }

// Legacy traffic is aggregated by UTC day. Include the boundary day to avoid
// losing any usage when moving an existing installation to the new cycle.
func (a *app) migrateBilling(now time.Time) error {
	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var version string
	err = tx.QueryRow("SELECT value FROM preferences WHERE name='traffic_cycle_v1'").Scan(&version)
	if err == nil {
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	start, _ := defaultBillingPolicy().period(now)
	if _, err = tx.Exec(`INSERT OR IGNORE INTO traffic(period,used,reserved)
		SELECT ?, COALESCE(SUM(used+reserved),0), 0 FROM traffic
		WHERE length(period)=10 AND period>=? AND period<=?`,
		billingKey(start), start.UTC().Format("2006-01-02"), now.UTC().Format("2006-01-02")); err != nil {
		return err
	}
	if _, err = tx.Exec("INSERT INTO preferences(name,value) VALUES('traffic_cycle_v1','1')"); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	return nil
}

type monthlyTraffic struct {
	quotaUse
	Limit          int64     `json:"limit"`
	Remaining      int64     `json:"remaining"`
	ResetAt        time.Time `json:"resetAt"`
	Reduced        bool      `json:"reduced"`
	Exhausted      bool      `json:"exhausted"`
	ReduceAt       int       `json:"reduceAt"`
	ReducedFileMax int64     `json:"reducedFileMax"`
	ReducedRoomMax int64     `json:"reducedRoomMax"`
}

func (a *app) monthlyTraffic(now time.Time) (monthlyTraffic, error) {
	key, reset := a.billingWindow(now)
	use, err := a.quotaUse(key)
	limit, rule := monthlyTrafficLimit, a.config.Billing
	fileMax, roomMax := a.reducedRelayLimits()
	return monthlyTraffic{
		quotaUse: use, Limit: limit, ResetAt: reset, Remaining: max(0, limit-use.Used-use.Reserved),
		Reduced: use.Used >= (limit*int64(rule.ReduceAt)+99)/100, Exhausted: use.Used >= limit,
		ReduceAt: rule.ReduceAt, ReducedFileMax: fileMax, ReducedRoomMax: roomMax,
	}, err
}

func (a *app) reducedRelayLimits() (fileMax, roomMax int64) {
	return min(a.config.FileMax, a.config.Billing.ReducedFileMax), min(a.config.RoomStorageMax, a.config.Billing.ReducedRoomMax)
}

func (a *app) trafficBlock(now time.Time) string {
	state, err := a.monthlyTraffic(now)
	if err != nil {
		return "unavailable"
	}
	if state.Exhausted {
		return "trafficExhausted"
	}
	return ""
}

func (a *app) enforceTraffic(now time.Time) bool {
	if why := a.trafficBlock(now); why != "" {
		if why == "trafficExhausted" {
			for id := range a.rooms {
				a.destroyRoom(id)
			}
			clear(a.links)
			for id, job := range a.jobs {
				if job.kind == "direct" {
					delete(a.jobs, id)
				}
			}
		}
		return false
	}
	return true
}
