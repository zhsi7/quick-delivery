package main

import (
	"bytes"
	"encoding/json"
	"slices"
	"time"
)

type conference struct {
	id, mode string
	people   []conferencePerson
}

type conferencePerson struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Muted     bool   `json:"muted"`
	CameraOff bool   `json:"cameraOff"`
	socket    chan []byte
}

type conferenceData struct {
	callData
	Muted     *bool `json:"muted"`
	CameraOff *bool `json:"cameraOff"`
}

func parseConference(msg notice) (conferenceData, bool) {
	var d conferenceData
	dec := json.NewDecoder(bytes.NewReader(msg.Data))
	dec.DisallowUnknownFields()
	if !validOpaque(msg.Pair, 16) || dec.Decode(&d) != nil {
		return d, false
	}
	if msg.To != "" {
		return d, validOpaque(msg.To, 12) && d.Muted == nil && d.CameraOff == nil && d.validPeerSignal()
	}
	if d.SDP != "" || d.Candidate != nil {
		return d, false
	}
	switch d.Kind {
	case "start":
		return d, (d.Mode == "audio" || d.Mode == "video") && d.Muted == nil && d.CameraOff == nil
	case "join", "leave":
		return d, d.Mode == "" && d.Muted == nil && d.CameraOff == nil
	case "media":
		return d, d.Mode == "" && d.Muted != nil && d.CameraOff != nil
	}
	return d, false
}

func (c *conference) person(id string) *conferencePerson {
	if c != nil {
		for i := range c.people {
			if c.people[i].ID == id {
				return &c.people[i]
			}
		}
	}
	return nil
}

func sendConference(ch chan []byte, pair, from string, data any) bool {
	return sendCallNotice(ch, notice{Type: "conference", Pair: pair, From: from}, data)
}

func (c *conference) sendState(ch chan []byte) bool {
	if len(c.people) == 0 {
		return sendConference(ch, c.id, "", callData{Kind: "ended"})
	}
	joined := slices.ContainsFunc(c.people, func(p conferencePerson) bool { return p.socket == ch })
	return sendConference(ch, c.id, "", map[string]any{
		"kind": "state", "mode": c.mode, "people": c.people, "joined": joined,
	})
}

func (a *app) broadcastConference(r *room) {
	c := r.conference
	for id, m := range r.members {
		if m.left {
			continue
		}
		for ch, socket := range a.live[id] {
			if !c.sendState(ch) {
				socket.cancel()
			}
		}
	}
	if len(c.people) == 0 {
		r.conference = nil
	}
}

func (a *app) leaveConference(r *room, id string, ch chan []byte) {
	c := r.conference
	if c == nil {
		return
	}
	for i, p := range c.people {
		if p.ID == id && (ch == nil || ch == p.socket) {
			c.people = slices.Delete(c.people, i, i+1)
			a.broadcastConference(r)
			return
		}
	}
}

func (a *app) handleConference(r *room, m *member, ch chan []byte, msg notice, d conferenceData, now time.Time) {
	c := r.conference
	if d.Kind == "start" || d.Kind == "join" {
		canStart := d.Kind == "start" && c == nil
		canJoin := d.Kind == "join" && c != nil && c.id == msg.Pair && len(c.people) < r.limit()
		if (!canStart && !canJoin) || m.call != nil || !m.online(now) || c.person(m.id) != nil ||
			!a.allow("join-conference:"+m.id, 20, time.Minute) {
			sendConference(ch, msg.Pair, "", callData{Kind: "busy"})
			return
		}
		if canStart {
			c = &conference{id: msg.Pair, mode: d.Mode}
			r.conference = c
		}
		c.people = append(c.people, conferencePerson{ID: m.id, Name: m.name, CameraOff: c.mode == "audio", socket: ch})
		a.broadcastConference(r)
		return
	}
	if c == nil || c.id != msg.Pair {
		return
	}
	p := c.person(m.id)
	if p == nil || p.socket != ch {
		return
	}
	switch d.Kind {
	case "leave":
		a.leaveConference(r, m.id, ch)
	case "media":
		if !a.allow("media-conference:"+m.id, 90, time.Minute) {
			return
		}
		p.Muted, p.CameraOff = *d.Muted, c.mode == "audio" || *d.CameraOff
		a.broadcastConference(r)
	case "offer", "answer", "ice":
		target := c.person(msg.To)
		if target != nil && target != p && !sendConference(target.socket, c.id, m.id, d.callData) {
			a.live[target.ID][target.socket].cancel()
		}
	}
}
