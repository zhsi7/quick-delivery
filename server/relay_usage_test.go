package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

func TestRoomRelayStorageUsesUploadQuota(t *testing.T) {
	a, newClient := fixture(t)
	mine, peer, host, stranger := newClient("one.test"), newClient("two.test"), newClient("two.test"), newClient("one.test")
	first := mine.json(t, "POST", "/api/rooms", map[string]string{"name": "Sender", "password": testRoomPassword}, 201)
	second := host.json(t, "POST", "/api/rooms", map[string]string{"name": "Host", "password": testRoomPassword}, 201)
	id, secondID := first["id"].(string), second["id"].(string)
	mine.json(t, "POST", "/api/join", map[string]any{"name": "Sender", "password": testRoomPassword, "code": second["code"]}, 200)
	recipient := peer.json(t, "POST", "/api/join", map[string]any{"name": "Peer", "password": testRoomPassword, "code": first["code"]}, 200)
	a.config.FileMax, a.config.RoomStorageMax = 2*mb, 3*mb

	request := func(c *client, room string, to any, size int64, status int) map[string]any {
		t.Helper()
		return c.json(t, "POST", "/api/relay", map[string]any{"room": room, "to": to, "name": "part.bin", "size": size}, status)
	}
	verify := func(room string, c *client, used, remaining, limit int64) {
		t.Helper()
		state := c.json(t, "GET", "/api/rooms/"+room+"?chatRevision=0", nil, 200)
		usage := state["relayStorage"].(map[string]any)
		if usage["used"] != float64(used) || usage["remaining"] != float64(remaining) ||
			usage["limit"] != float64(limit) || usage["fileLimit"] != float64(2*mb) {
			t.Fatalf("unexpected usage for room %s: %v", room, usage)
		}
	}

	firstUpload := request(mine, id, recipient["member"], 2*mb, 202)["id"].(string)
	verify(id, peer, 2*mb, mb, 3*mb)
	peerUpload := request(peer, id, first["member"], mb, 202)["id"].(string)
	verify(id, mine, 3*mb, 0, 3*mb)
	if got := request(peer, id, first["member"], 1, 507)["code"]; got != "roomStorageFull" {
		t.Fatal("combined uploads did not exhaust the room quota:", got)
	}

	secondUpload := request(mine, secondID, second["member"], 2*mb, 202)["id"].(string)
	verify(secondID, mine, 2*mb, mb, 3*mb)
	w := mine.call("PUT", "/api/jobs/"+firstUpload+"/upload", bytes.Repeat([]byte{'a'}, 2*mb))
	file := map[string]string{}
	if w.Code != 201 || json.Unmarshal(w.Body.Bytes(), &file) != nil || file["id"] == "" {
		t.Fatalf("upload failed: %d %s", w.Code, w.Body.String())
	}
	verify(id, peer, 3*mb, 0, 3*mb)
	verify(secondID, mine, 2*mb, mb, 3*mb)
	verify(secondID, host, 2*mb, mb, 3*mb)
	stranger.json(t, "GET", "/api/rooms/"+id, nil, 403)

	a.config.RoomStorageMax = 2 * mb
	verify(id, mine, 3*mb, 0, 2*mb)
	mine.json(t, "DELETE", "/api/files/"+file["id"], nil, 200)
	verify(id, peer, mb, mb, 2*mb)
	verify(secondID, mine, 2*mb, 0, 2*mb)
	peer.json(t, "DELETE", "/api/jobs/"+peerUpload, nil, 200)
	mine.json(t, "DELETE", "/api/jobs/"+secondUpload, nil, 200)
	verify(id, mine, 0, 2*mb, 2*mb)
	verify(secondID, mine, 0, 2*mb, 2*mb)
}

type heldDownload struct {
	*httptest.ResponseRecorder
	started chan int
	release <-chan struct{}
}

func (w heldDownload) WriteHeader(code int) {
	w.ResponseRecorder.WriteHeader(code)
	w.started <- code
	<-w.release
}

func TestParallelDownloadsFromSameBrowser(t *testing.T) {
	a, newClient := fixture(t)
	host, peer := newClient("one.test"), newClient("two.test")
	room := host.json(t, "POST", "/api/rooms", map[string]string{"name": "Host", "password": testRoomPassword}, 201)
	guest := peer.json(t, "POST", "/api/join", map[string]any{"name": "Peer", "code": room["code"], "password": testRoomPassword}, 200)

	const parallel = 4
	body := []byte("shared file")
	a.config.Billing.Limit = (1 + parallel) * int64(len(body))
	offer := host.json(t, "POST", "/api/relay", map[string]any{
		"room": room["id"], "to": guest["member"], "name": "test.txt", "size": len(body),
	}, 202)
	w := host.call("PUT", "/api/jobs/"+offer["id"].(string)+"/upload", body)
	var f struct{ ID string }
	if w.Code != 201 || json.Unmarshal(w.Body.Bytes(), &f) != nil || f.ID == "" {
		t.Fatalf("upload failed: %d %s", w.Code, w.Body)
	}
	path := "/api/files/" + f.ID + "/download"

	// Keep all responses open until the last download has started.
	release := make(chan struct{})
	var requests sync.WaitGroup
	finish := sync.OnceFunc(func() {
		close(release)
		requests.Wait()
	})
	defer finish()
	var results []*httptest.ResponseRecorder
	for range parallel {
		task := peer.json(t, "POST", path, nil, 202)
		if task["state"] != "ready" {
			t.Fatalf("download %d not immediately ready: %v", len(results)+1, task)
		}
		r := httptest.NewRequest("GET", "http://"+peer.host+"/api/jobs/"+task["id"].(string)+"/download", nil)
		for _, cookie := range peer.cookie {
			r.AddCookie(cookie)
		}
		out := heldDownload{httptest.NewRecorder(), make(chan int, 1), release}
		results = append(results, out.ResponseRecorder)
		requests.Go(func() { peer.handler.ServeHTTP(out, r) })
		select {
		case code := <-out.started:
			if code != 200 {
				t.Fatalf("download %d returned %d", len(results), code)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("download %d waited for an earlier transfer", len(results))
		}
	}
	if got := peer.json(t, "POST", path, nil, 429)["code"]; got != "bandwidth" {
		t.Fatalf("unfunded download returned %v", got)
	}
	finish()
	for _, result := range results {
		if !bytes.Equal(result.Body.Bytes(), body) {
			t.Fatalf("bad concurrent download: %q", result.Body)
		}
	}
	usage, err := a.monthlyTraffic(time.Now())
	if err != nil || usage.Reserved != 0 || usage.Used != a.config.Billing.Limit {
		t.Fatalf("incorrect transfer charges: %+v %v", usage, err)
	}
}
