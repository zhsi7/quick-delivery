package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

type file struct {
	id, room, from, to, name string
	size, written            int64
	expiry, readyAt          time.Time
	ready, deleted           bool
	users                    int
	credit                   reservation
}
type job struct {
	id, room, actor, browser, to, kind, state, name, reason string
	size                                                    int64
	created, until                                          time.Time
	fileMinutes                                             int
	file                                                    *file
	credit                                                  reservation
	fromFileCredit                                          bool
	cancel                                                  context.CancelFunc
}

var filePattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{22}\.part$`)

func cleanFileName(name string) string {
	name = strings.ReplaceAll(strings.ReplaceAll(name, "\\", "/"), "\x00", "")
	name = filepath.Base(name)
	name = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 || (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) {
			return -1
		}
		return r
	}, name)
	if name == "" || name == "/" || name == "." || name == ".." || len(name) > 550 {
		return "file"
	}
	return name
}
func (a *app) recoverDisk() error {
	dir := filepath.Join(a.data, "relay")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.Type().IsRegular() && filePattern.MatchString(entry.Name()) {
			if err = os.Remove(filepath.Join(dir, entry.Name())); err != nil {
				return err
			}
		}
	}
	_, err = a.db.Exec("UPDATE traffic SET used=used+reserved,reserved=0 WHERE reserved>0")
	return err
}
func (a *app) filePath(f *file) string { return filepath.Join(a.data, "relay", f.id+".part") }
func (a *app) storage() int64 {
	var n int64
	for _, f := range a.files {
		n += f.size
	}
	return n
}

// contentStorage includes retained chat and all file reservations, under a.mu.
func (a *app) contentStorage() int64 {
	return a.storage() + a.chatStorage()
}

func (a *app) chatStorage() int64 {
	var used int64
	for _, room := range a.rooms {
		used += int64(room.chatBytes)
	}
	return used
}

func (a *app) roomWriteBlock(direct bool) string {
	if why := a.trafficBlock(time.Now()); why != "" {
		return why
	}
	if a.contentStorage() >= a.config.StorageMax {
		return "siteCapacityFull"
	}
	if direct && !a.config.DirectEnabled {
		return "directDisabled"
	}
	return ""
}

func (a *app) unwritten() int64 {
	var n int64
	for _, f := range a.files {
		if !f.ready && f.size > f.written {
			n += f.size - f.written
		}
	}
	return n
}

type relayStorageUsage struct {
	Used      int64 `json:"used"`
	Remaining int64 `json:"remaining"`
	Limit     int64 `json:"limit"`
	FileLimit int64 `json:"fileLimit"`
}

func (a *app) relayStorage(room string) relayStorageUsage {
	usage := relayStorageUsage{Limit: a.config.RoomStorageMax, FileLimit: a.config.FileMax}
	if cycle, err := a.monthlyTraffic(time.Now()); err == nil && cycle.Reduced {
		usage.Limit, usage.FileLimit = cycle.ReducedRoomMax, cycle.ReducedFileMax
	}
	// Stored files and reserved uploads share the same room quota.
	for _, f := range a.files {
		if f.room == room {
			usage.Used += f.size
		}
	}
	usage.Remaining = max(0, usage.Limit-usage.Used)
	return usage
}

// The relay directory can be a separate mount. Include outstanding writes
// from all admitted uploads when checking the physical free-space floor.
func (a *app) relayHeadroom() int64 {
	free, err := available(filepath.Join(a.data, "relay"))
	if err != nil {
		return -1
	}
	return free - a.unwritten() - diskFloor
}
func (a *app) space(room string, size int64) string {
	if len(a.settlements) != 0 {
		return "trafficLedgerUnavailable"
	}
	if len(a.files) >= 2048 {
		return "rateLimited"
	}
	files := 0
	for _, f := range a.files {
		if f.room == room {
			files++
		}
	}
	if files >= 128 {
		return "rateLimited"
	}
	used := a.contentStorage()
	if used >= a.config.StorageMax {
		return "siteCapacityFull"
	}
	if size > a.config.StorageMax-used {
		return "storageFull"
	}
	usage := a.relayStorage(room)
	if size > usage.FileLimit {
		return "directOnly"
	}
	if usage.Used+size > usage.Limit {
		return "roomStorageFull"
	}
	if size > a.relayHeadroom() {
		return "storageFull"
	}
	return ""
}
func (a *app) status(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	capacityFull := a.contentStorage() >= a.config.StorageMax
	cycle, trafficErr := a.monthlyTraffic(time.Now())
	if trafficErr != nil {
		fail(w, 503, "unavailable")
		return
	}
	fileLimit := a.config.FileMax
	if cycle.Reduced {
		fileLimit = cycle.ReducedFileMax
	}
	reply(w, 200, map[string]any{
		"full":         capacityFull || a.relayHeadroom() <= 0,
		"capacityFull": capacityFull, "directEnabled": a.config.DirectEnabled,
		"paused": a.config.Paused, "limit": fileLimit,
		"trafficLedgerPaused": len(a.settlements) != 0, "trafficReduced": cycle.Reduced, "trafficExhausted": cycle.Exhausted, "trafficResetAt": cycle.ResetAt,
		"trafficReduceAt": cycle.ReduceAt, "trafficRoomLimit": cycle.ReducedRoomMax,
	})
}
func terminal(status string) bool {
	return status == "done" || status == "failed" || status == "cancelled"
}
func (a *app) queuedDownloads() int {
	count := 0
	for _, j := range a.jobs {
		if j.kind == "download" && j.state == "queued" {
			count++
		}
	}
	return count
}
func (a *app) stopJob(j *job, why string) {
	if terminal(j.state) {
		return
	}
	if j.state == "active" {
		j.reason = why
		if j.cancel != nil {
			j.cancel()
		}
		return
	}
	if j.credit.bytes != 0 {
		if j.kind == "download" && j.fromFileCredit && j.file != nil && !j.file.deleted {
			j.file.credit = j.credit
		} else {
			a.settle(j.credit, 0)
		}
		j.credit = reservation{}
	}
	if j.kind == "upload" && j.file != nil {
		a.removeFile(j.file)
	}
	j.state = "failed"
	j.reason = why
	j.until = time.Now().Add(time.Minute)
}
func (a *app) removeFile(f *file) {
	changed := !f.deleted
	if changed {
		f.deleted = true
		a.settle(f.credit, 0)
		f.credit = reservation{}
		for _, j := range a.jobs {
			if j.file == f && j.kind == "download" {
				a.stopJob(j, "expired")
			}
		}
	}
	if f.users == 0 {
		if err := os.Remove(a.filePath(f)); err == nil || errors.Is(err, os.ErrNotExist) {
			delete(a.files, f.id)
			changed = true
		}
	}
	if room := a.rooms[f.room]; changed && room != nil {
		a.notifyRoom(room)
	}
}

// Order queued work deterministically even when timestamps are equal.
func jobOrder(a, b *job) int {
	if diff := a.created.Compare(b.created); diff != 0 {
		return diff
	}
	return strings.Compare(a.id, b.id)
}

func (a *app) schedule(now time.Time) {
	if !a.enforceTraffic(now) || len(a.settlements) != 0 {
		return
	}
	day, cycle := a.periods(now)
	// Uploads have their own reservations and never occupy a download slot.
	count := 0
	list := []*job{}
	activeByBrowser := map[string]bool{}
	for _, j := range a.jobs {
		if j.kind == "download" && j.state == "queued" {
			list = append(list, j)
		}
		if j.kind == "download" && (j.state == "ready" || j.state == "active") {
			count++
			activeByBrowser[j.browser] = true
		}
	}
	slices.SortFunc(list, jobOrder)
	for _, j := range list {
		if count >= a.config.Slots {
			return
		}
		if activeByBrowser[j.browser] {
			continue
		}
		room := a.rooms[j.room]
		if room == nil || !room.active(now) || !j.until.After(now) {
			a.stopJob(j, "expired")
			continue
		}
		if j.file == nil || j.file.deleted || !j.file.expiry.After(now) {
			a.stopJob(j, "expired")
			continue
		}
		if j.file.credit.bytes != 0 && (j.file.credit.day != day || j.file.credit.month != cycle) {
			a.settle(j.file.credit, 0)
			j.file.credit = reservation{}
		}
		if j.file.credit.bytes != 0 && j.file.to == j.actor {
			j.credit = j.file.credit
			j.file.credit = reservation{}
			j.fromFileCredit = true
		} else {
			credit, err := a.reserve(j.size)
			if err != nil {
				a.stopJob(j, "bandwidth")
				continue
			}
			j.credit = credit
		}
		j.state = "ready"
		j.until = earlier(room.expires, now.Add(35*time.Second))
		count++
		activeByBrowser[j.browser] = true
	}
}
func (a *app) relayRequest(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Room, To, Name string
		Size           int64
	}
	if !readJSON(w, r, &body) {
		return
	}
	browser := a.browser(w, r)
	a.mu.Lock()
	defer a.mu.Unlock()

	room, m := a.access(w, r, body.Room, browser)
	if room == nil {
		return
	}
	if room.direct {
		fail(w, 409, "directOnly")
		return
	}
	if why := a.trafficBlock(time.Now()); why != "" {
		fail(w, 503, why)
		return
	}
	if body.Size > a.relayStorage(room.id).FileLimit || body.Size < 0 {
		fail(w, 413, "directOnly")
		return
	}
	target := room.members[body.To]
	if target == nil || target.id == m.id || !target.online(time.Now()) {
		fail(w, 409, "recipientUnavailable")
		return
	}
	if why := a.space(room.id, body.Size); why != "" {
		status := 507
		if why == "rateLimited" {
			status = 429
		}
		if why == "trafficLedgerUnavailable" {
			status = 503
		}
		fail(w, status, why)
		return
	}
	if a.config.Paused {
		fail(w, 503, "paused")
		return
	}
	if len(a.jobs) >= 4096 || !a.allow("relay:"+m.id, 25, time.Minute) {
		fail(w, 429, "rateLimited")
		return
	}
	// Reserve space and both traffic directions while still holding a.mu.
	// The next request observes this reservation even before the body arrives.
	credit, err := a.reserve(body.Size * 2)
	if err != nil {
		if errors.Is(err, errBandwidth) {
			fail(w, http.StatusTooManyRequests, "bandwidth")
		} else {
			fail(w, http.StatusServiceUnavailable, "trafficLedgerUnavailable")
		}
		return
	}
	now := time.Now()
	f := &file{id: token(16), room: room.id, from: m.id, to: target.id, size: body.Size, name: cleanFileName(body.Name)}
	j := &job{
		id: token(16), room: room.id, actor: m.id, browser: browser, to: target.id,
		kind: "upload", state: "ready", file: f, size: f.size, name: f.name, credit: credit,
		fileMinutes: a.config.FileMinutes, created: now, until: earlier(room.expires, now.Add(35*time.Second)),
	}
	a.files[f.id] = f
	a.jobs[j.id] = j
	a.notifyRoom(room)
	reply(w, 202, map[string]string{"id": j.id, "state": j.state})
}
func (a *app) jobStatus(w http.ResponseWriter, r *http.Request) {
	browser := a.browser(w, r)
	a.mu.Lock()
	defer a.mu.Unlock()
	j := a.jobs[r.PathValue("job")]
	if !a.authorizeJob(j, browser) {
		fail(w, 404, "expired")
		return
	}
	now := time.Now()
	if (j.state == "ready" || j.state == "queued") && !j.until.After(now) {
		a.stopJob(j, "expired")
	}
	if j.kind == "download" {
		a.schedule(now)
	}
	position := 0
	if j.kind == "download" && j.state == "queued" {
		position = 1
		for _, other := range a.jobs {
			if other.kind == "download" && other.state == "queued" && jobOrder(other, j) < 0 {
				position++
			}
		}
	}
	reply(w, 200, map[string]any{"state": j.state, "reason": j.reason, "position": position})
}
func (a *app) cancelJob(w http.ResponseWriter, r *http.Request) {
	browser := a.browser(w, r)
	a.mu.Lock()
	defer a.mu.Unlock()
	j := a.jobs[r.PathValue("job")]
	if !a.authorizeJob(j, browser) {
		fail(w, 404, "expired")
		return
	}
	a.stopJob(j, "cancelled")
	if j.kind == "direct" {
		delete(a.links, j.id)
	}
	a.schedule(time.Now())
	reply(w, 200, map[string]bool{"ok": true})
}

var ioLimiters sync.Map

type limitPair struct{ up, down *rate.Limiter }

func (a *app) limiter(upload bool) *rate.Limiter {
	a.mu.Lock()
	speed := a.config.Down
	if upload {
		speed = a.config.Up
	}
	a.mu.Unlock()
	v, ok := ioLimiters.Load(a)
	if !ok {
		v, _ = ioLimiters.LoadOrStore(a, &limitPair{rate.NewLimiter(rate.Limit(speed), 64*1024), rate.NewLimiter(rate.Limit(speed), 64*1024)})
	}
	p := v.(*limitPair)
	l := p.down
	if upload {
		l = p.up
	}
	if l.Limit() != rate.Limit(speed) {
		l.SetLimit(rate.Limit(speed))
	}
	return l
}

type observedReader struct {
	source io.Reader
	bytes  int64
}

func (r *observedReader) Read(p []byte) (int, error) {
	n, err := r.source.Read(p)
	r.bytes += int64(n)
	return n, err
}
func pump(ctx context.Context, dst io.Writer, src io.Reader, limit *rate.Limiter, max int64, progress func(int64)) (int64, error) {
	var n int64
	buf := make([]byte, 32*1024)
	for {
		if err := ctx.Err(); err != nil {
			return n, err
		}
		count, err := src.Read(buf)
		if count > 0 {
			if n+int64(count) > max {
				return n, errors.New("size")
			}
			if e := limit.WaitN(ctx, count); e != nil {
				return n, e
			}
			written, e := dst.Write(buf[:count])
			n += int64(written)
			if progress != nil {
				progress(int64(written))
			}
			if e != nil {
				return n, e
			}
			if written != count {
				return n, io.ErrShortWrite
			}
		}
		if err == io.EOF {
			return n, nil
		}
		if err != nil {
			return n, err
		}
	}
}
func (a *app) upload(w http.ResponseWriter, r *http.Request) {
	browser := a.browser(w, r)
	a.mu.Lock()
	j := a.jobs[r.PathValue("job")]
	if !a.authorizeJob(j, browser) || j.state != "ready" || j.kind != "upload" || j.file == nil {
		a.mu.Unlock()
		fail(w, 409, "expired")
		return
	}
	if !j.until.After(time.Now()) {
		a.stopJob(j, "expired")
		a.mu.Unlock()
		fail(w, 409, "expired")
		return
	}
	room, m := a.access(w, r, j.room, browser)
	if room == nil {
		a.mu.Unlock()
		return
	}
	if m.id != j.actor {
		a.mu.Unlock()
		fail(w, 403, "forbidden")
		return
	}
	if why := a.trafficBlock(time.Now()); why != "" {
		a.schedule(time.Now())
		a.mu.Unlock()
		fail(w, 503, why)
		return
	}
	usage := a.relayStorage(room.id)
	if j.size > usage.FileLimit || usage.Used > usage.Limit {
		why := "roomStorageFull"
		if j.size > usage.FileLimit {
			why = "directOnly"
		}
		a.stopJob(j, why)
		a.schedule(time.Now())
		a.mu.Unlock()
		fail(w, 413, why)
		return
	}
	// The admitted upload is already counted toward the site limit.
	if a.contentStorage() > a.config.StorageMax {
		a.stopJob(j, "siteCapacityFull")
		a.schedule(time.Now())
		a.mu.Unlock()
		fail(w, 507, "siteCapacityFull")
		return
	}
	// Free space can change between the reservation and the first byte.
	if a.relayHeadroom() < 0 {
		a.stopJob(j, "storageFull")
		a.schedule(time.Now())
		a.mu.Unlock()
		fail(w, 507, "storageFull")
		return
	}
	if r.ContentLength >= 0 && r.ContentLength != j.size {
		a.stopJob(j, "invalid")
		a.schedule(time.Now())
		a.mu.Unlock()
		fail(w, 400, "invalid")
		return
	}
	f := j.file
	f.users++
	j.until = earlier(room.expires, time.Now().Add(10*time.Minute))
	ctx, cancel := context.WithDeadline(r.Context(), j.until)
	j.cancel = cancel
	j.state = "active"
	a.mu.Unlock()
	defer cancel()
	readController := http.NewResponseController(w)
	// Long uploads use a sliding deadline, independent of the normal response timeout.
	_ = readController.SetWriteDeadline(time.Now().Add(45 * time.Second))
	_ = readController.SetReadDeadline(time.Now().Add(30 * time.Second))
	stopRead := context.AfterFunc(ctx, func() { _ = readController.SetReadDeadline(time.Now()) })
	defer stopRead()
	fd, err := os.OpenFile(a.filePath(f), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	var n int64
	observed := &observedReader{source: http.MaxBytesReader(w, r.Body, j.size)}
	if err == nil {
		n, err = pump(ctx, fd, observed, a.limiter(true), j.size, func(v int64) {
			_ = readController.SetWriteDeadline(time.Now().Add(45 * time.Second))
			_ = readController.SetReadDeadline(time.Now().Add(30 * time.Second))
			a.mu.Lock()
			f.written += v
			a.mu.Unlock()
		})
		if e := fd.Close(); err == nil {
			err = e
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	f.users--
	if err != nil || n != j.size || ctx.Err() != nil || f.deleted || a.rooms[j.room] != room || !room.active(time.Now()) {
		w.Header().Set("Connection", "close")
		a.settle(j.credit, observed.bytes)
		j.credit = reservation{}
		j.state = "failed"
		if j.reason == "" {
			j.reason = "uploadFailed"
		}
		j.until = time.Now().Add(time.Minute)
		a.removeFile(f)
		a.schedule(time.Now())
		fail(w, 409, j.reason)
		return
	}
	_ = readController.SetReadDeadline(time.Time{})
	hold := j.credit
	hold.bytes = j.size
	uploadCredit := hold
	uploadCredit.id += ":upload"
	j.credit = reservation{}
	if !a.settle(uploadCredit, n) {
		a.settle(hold, 0)
		j.state, j.reason, j.until = "failed", "trafficLedgerUnavailable", time.Now().Add(time.Minute)
		a.removeFile(f)
		fail(w, 503, j.reason)
		return
	}
	f.credit = hold
	f.ready = true
	f.readyAt = time.Now()
	f.expiry = earlier(room.expires, f.readyAt.Add(time.Duration(j.fileMinutes)*time.Minute))
	j.state = "done"
	j.until = time.Now().Add(time.Minute)
	a.notifyRoom(room)
	a.schedule(time.Now())
	reply(w, 201, map[string]string{"id": f.id})
}
func (a *app) downloadRequest(w http.ResponseWriter, r *http.Request) {
	browser := a.browser(w, r)
	a.mu.Lock()
	defer a.mu.Unlock()
	f := a.files[r.PathValue("file")]
	if f == nil || f.deleted || !f.ready || !f.expiry.After(time.Now()) {
		fail(w, 404, "expired")
		return
	}
	room, m := a.access(w, r, f.room, browser)
	if room == nil {
		return
	}
	if m.id != f.to && m.id != f.from {
		fail(w, 403, "forbidden")
		return
	}
	if len(a.settlements) != 0 {
		fail(w, 503, "trafficLedgerUnavailable")
		return
	}
	if len(a.jobs) >= 4096 || a.queuedDownloads() >= 128 || !a.allow("get:"+m.id, 30, time.Minute) {
		fail(w, 429, "rateLimited")
		return
	}
	j := &job{id: token(16), browser: browser, room: room.id, actor: m.id, file: f, kind: "download", state: "queued", size: f.size, created: time.Now(), until: time.Now().Add(2 * time.Minute)}
	a.jobs[j.id] = j
	a.schedule(time.Now())
	reply(w, 202, map[string]string{"id": j.id})
}
func (a *app) download(w http.ResponseWriter, r *http.Request) {
	browser := a.browser(w, r)
	a.mu.Lock()
	j := a.jobs[r.PathValue("job")]
	if !a.authorizeJob(j, browser) || j.kind != "download" || j.state != "ready" || j.file == nil || j.file.deleted || !j.file.expiry.After(time.Now()) {
		a.mu.Unlock()
		fail(w, 404, "expired")
		return
	}
	now := time.Now()
	if !j.until.After(now) {
		a.stopJob(j, "expired")
		a.schedule(now)
		a.mu.Unlock()
		fail(w, 404, "expired")
		return
	}
	room, m := a.access(w, r, j.room, browser)
	if room == nil {
		a.mu.Unlock()
		return
	}
	if m.id != j.actor {
		a.mu.Unlock()
		fail(w, 403, "forbidden")
		return
	}
	f := j.file
	fd, err := os.Open(a.filePath(f))
	if err != nil {
		a.stopJob(j, "expired")
		a.mu.Unlock()
		fail(w, 404, "expired")
		return
	}
	f.users++
	ctx, cancel := context.WithDeadline(r.Context(), f.expiry)
	j.cancel = cancel
	j.state = "active"
	j.until = f.expiry
	a.mu.Unlock()
	defer cancel()
	controller := http.NewResponseController(w)
	_ = controller.SetWriteDeadline(time.Now().Add(15 * time.Second))
	defer controller.SetWriteDeadline(time.Time{})
	stopWrite := context.AfterFunc(ctx, func() { _ = controller.SetWriteDeadline(time.Now()) })
	defer stopWrite()
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": f.name}))
	w.Header().Set("Content-Length", fmt.Sprint(f.size))
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(200)
	n, err := pump(ctx, w, fd, a.limiter(false), f.size, func(int64) { controller.SetWriteDeadline(time.Now().Add(15 * time.Second)) })
	fd.Close()
	a.mu.Lock()
	defer a.mu.Unlock()
	f.users--
	accounted := a.settle(j.credit, n)
	j.credit = reservation{}
	j.state = "done"
	if !accounted {
		j.reason = "trafficLedgerUnavailable"
	}
	if !accounted || err != nil || ctx.Err() != nil {
		j.state = "failed"
		if j.reason == "" {
			j.reason = "downloadFailed"
		}
	}
	j.until = time.Now().Add(time.Minute)
	if f.deleted {
		a.removeFile(f)
	}
	a.schedule(time.Now())
}
func (a *app) deleteFile(w http.ResponseWriter, r *http.Request) {
	browser := a.browser(w, r)
	a.mu.Lock()
	defer a.mu.Unlock()
	f := a.files[r.PathValue("file")]
	if f == nil || f.deleted {
		fail(w, 404, "expired")
		return
	}
	room, m := a.access(w, r, f.room, browser)
	if room == nil {
		return
	}
	if m.id != f.from {
		fail(w, 403, "forbidden")
		return
	}
	a.removeFile(f)
	a.schedule(time.Now())
	reply(w, 200, map[string]bool{"ok": true})
}
