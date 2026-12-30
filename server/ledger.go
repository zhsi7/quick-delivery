package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

var errBandwidth = errors.New("bandwidth")

type settings struct {
	Paused        bool          `json:"paused"`
	DirectEnabled bool          `json:"directEnabled"`
	Up            int64         `json:"up"`
	Down          int64         `json:"down"`
	Billing       billingPolicy `json:"-"`     // Fixed policy, including when upgrading an older volume.
	Slots         int           `json:"slots"` // Downloads only. Preserve the SQLite settings key.
	FileMax       int64         `json:"fileMax"`
	// Keep the existing settings key so persisted SQLite settings still load.
	RoomStorageMax int64 `json:"browserMax"`
	StorageMax     int64 `json:"-"` // Site capacity is fixed by the build, including for upgraded volumes.
	FileMinutes    int   `json:"fileMinutes"`
}
type quota struct{ Day, Month int64 }
type reservation struct {
	day, month string
	bytes      int64
	id         string
}

func (a *app) initDB() error {
	_, err := a.db.Exec(`
 PRAGMA journal_mode=WAL;
 PRAGMA synchronous=FULL;
 PRAGMA busy_timeout=5000;
 PRAGMA foreign_keys=ON;
 CREATE TABLE IF NOT EXISTS preferences(name TEXT PRIMARY KEY, value TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS traffic(period TEXT PRIMARY KEY, used INTEGER NOT NULL, reserved INTEGER NOT NULL);
 CREATE TABLE IF NOT EXISTS traffic_settlements(id TEXT PRIMARY KEY, created INTEGER NOT NULL);
 `)
	if err != nil {
		return err
	}
	a.config = settings{
		DirectEnabled: true, Up: mb, Down: mb,
		Billing: defaultBillingPolicy(), Slots: 3,
		FileMax: fileLimit, RoomStorageMax: roomStorageLimit, StorageMax: totalLimit, FileMinutes: 10,
	}
	// Honor limits when reusing a volume. No HTTP endpoint writes configuration.
	var raw string
	err = a.db.QueryRow("SELECT value FROM preferences WHERE name='settings'").Scan(&raw)
	if err == nil {
		if err = json.Unmarshal([]byte(raw), &a.config); err != nil {
			return err
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	c := a.config
	if !c.Billing.valid() || c.Up < 64*1024 || c.Up > 100*mb || c.Down < 64*1024 || c.Down > 100*mb ||
		c.Slots < 1 || c.Slots > 12 || c.FileMax < mb || c.FileMax > fileLimit ||
		c.RoomStorageMax < c.FileMax || c.RoomStorageMax > roomStorageLimit ||
		c.StorageMax < c.RoomStorageMax || c.StorageMax > totalLimit || c.FileMinutes < 1 || c.FileMinutes > 10 {
		return errors.New("invalid saved transfer limits")
	}
	if err := a.migrateBilling(time.Now()); err != nil {
		return err
	}
	return a.loadBillingTransition()
}

type quotaUse struct {
	Used     int64 `json:"used"`
	Reserved int64 `json:"reserved"`
}

func (a *app) quotaUse(period string) (quotaUse, error) {
	var use quotaUse
	err := a.db.QueryRow("SELECT used,reserved FROM traffic WHERE period=?", period).Scan(&use.Used, &use.Reserved)
	if err == sql.ErrNoRows {
		err = nil
	}
	return use, err
}

func (a *app) periods(now time.Time) (string, string) {
	key, _ := a.billingWindow(now)
	return now.UTC().Format("2006-01-02"), key
}
func (a *app) usage() quota {
	day, month := a.periods(time.Now())
	var q quota
	a.db.QueryRow("SELECT used+reserved FROM traffic WHERE period=?", day).Scan(&q.Day)
	a.db.QueryRow("SELECT used+reserved FROM traffic WHERE period=?", month).Scan(&q.Month)
	return q
}
func (a *app) reserve(size int64) (reservation, error) {
	day, month := a.periods(time.Now())
	r := reservation{day: day, month: month, bytes: size, id: token(16)}
	tx, err := a.db.Begin()
	if err != nil {
		return r, err
	}
	defer tx.Rollback()
	var committed int64
	err = tx.QueryRow("SELECT used+reserved FROM traffic WHERE period=?", month).Scan(&committed)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return r, err
	}
	if size > monthlyTrafficLimit-committed {
		return r, errBandwidth
	}
	// Daily buckets are kept for accounting only. They never block a transfer.
	for _, p := range []string{day, month} {
		if _, err := tx.Exec("INSERT INTO traffic(period,used,reserved) VALUES(?,0,?) ON CONFLICT(period) DO UPDATE SET reserved=reserved+excluded.reserved", p, size); err != nil {
			return r, err
		}
	}
	return r, tx.Commit()
}

type trafficSettlement struct {
	credit reservation
	used   int64
}

func (a *app) commitSettlement(event trafficSettlement) error {
	r := event.credit
	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.Exec("INSERT OR IGNORE INTO traffic_settlements(id,created) VALUES(?,?)", r.id, time.Now().Unix())
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 1 {
		for _, p := range []string{r.day, r.month} {
			if _, err = tx.Exec("UPDATE traffic SET reserved=MAX(0,reserved-?),used=used+? WHERE period=?", r.bytes, event.used, p); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

func (a *app) settle(r reservation, used int64) bool {
	if r.bytes == 0 {
		return true
	}
	event := trafficSettlement{r, used}
	if err := a.commitSettlement(event); err != nil {
		// Stop admitting transfers until the pending charge is persisted.
		a.settlements[r.id] = event
		return false
	}
	delete(a.settlements, r.id)
	return true
}

func (a *app) retrySettlements() {
	for key, event := range a.settlements {
		if a.commitSettlement(event) != nil {
			return
		}
		delete(a.settlements, key)
	}
}
