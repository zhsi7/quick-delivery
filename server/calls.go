package main

import (
	"bytes"
	"encoding/json"
	"time"
)

const callSignalsPerMinute = 240

type callPhase uint8

const (
	ringing callPhase = iota
	accepted
	offered
	connected
)

// Both members reference one call under app.mu. Only the answering tab
// receives media negotiation, even when several tabs heard the invitation.
type call struct {
	id                 string
	caller, callee     *member
	outgoing, incoming chan []byte
	phase              callPhase
	deadline           time.Time
}

type callData struct {
	Kind      string          `json:"kind"`
	Mode      string          `json:"mode,omitempty"`
	SDP       string          `json:"sdp,omitempty"`
	Candidate json.RawMessage `json:"candidate,omitempty"`
}

func parseCall(raw json.RawMessage) (callData, bool) {
	var d callData
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&d) != nil {
		return d, false
	}
	switch d.Kind {
	case "invite":
		return d, (d.Mode == "audio" || d.Mode == "video") && d.SDP == "" && d.Candidate == nil
	case "accept", "decline", "end", "busy", "timeout":
		return d, d.Mode == "" && d.SDP == "" && d.Candidate == nil
	}
	return d, d.validPeerSignal()
}

func (d callData) validPeerSignal() bool {
	switch d.Kind {
	case "offer", "answer":
		return d.Mode == "" && d.Candidate == nil && len(d.SDP) > 0 && len(d.SDP) <= 32*1024
	case "ice":
		if d.Mode != "" || d.SDP != "" || len(d.Candidate) > 4096 || len(d.Candidate) == 0 {
			return false
		}
		return validSignal(append(append([]byte(`{"candidate":`), d.Candidate...), '}'))
	}
	return false
}

func sendCall(ch chan []byte, from *member, pair string, data callData) bool {
	return sendCallNotice(ch, notice{Type: "call", From: from.id, Name: from.name, Pair: pair}, data)
}

func sendCallNotice(ch chan []byte, n notice, data any) bool {
	payload, err := json.Marshal(data)
	if err != nil {
		return false
	}
	n.Data = payload
	raw, err := json.Marshal(n)
	if err != nil {
		return false
	}
	select {
	case ch <- raw:
		return true
	default:
		return false
	}
}

func (a *app) finishCall(c *call, reason string) {
	if c == nil {
		return
	}
	c.caller.call, c.callee.call = nil, nil
	data := callData{Kind: reason}
	sendCall(c.outgoing, c.callee, c.id, data)
	if c.incoming != nil {
		sendCall(c.incoming, c.caller, c.id, data)
	} else {
		for ch := range a.live[c.callee.id] {
			sendCall(ch, c.caller, c.id, data)
		}
	}
}

func (a *app) handleCall(r *room, m *member, ch chan []byte, msg notice, d callData, now time.Time) {
	target := r.members[msg.To]
	if target == nil || target == m || !target.online(now) || !m.online(now) {
		if d.Kind == "invite" {
			sendCall(ch, &member{id: msg.To}, msg.Pair, callData{Kind: "busy"})
		}
		return
	}
	c := m.call
	if d.Kind == "invite" {
		if c != nil || target.call != nil || r.conference.person(m.id) != nil || r.conference.person(target.id) != nil ||
			!a.allow("invite-call:"+m.id, 10, time.Minute) {
			sendCall(ch, target, msg.Pair, callData{Kind: "busy"})
			return
		}
		delivered := false
		for other := range a.live[target.id] {
			if sendCall(other, m, msg.Pair, d) {
				delivered = true
			}
		}
		if !delivered {
			sendCall(ch, target, msg.Pair, callData{Kind: "busy"})
			return
		}
		c = &call{id: msg.Pair, caller: m, callee: target, outgoing: ch, deadline: now.Add(45 * time.Second)}
		m.call, target.call = c, c
		return
	}
	if c == nil || c != target.call || msg.Pair != c.id {
		return
	}
	caller := m == c.caller
	if (caller && ch != c.outgoing) || (!caller && c.incoming != nil && ch != c.incoming) {
		return
	}
	if !now.Before(c.deadline) {
		a.finishCall(c, "timeout")
		return
	}
	dest := c.outgoing
	if caller {
		dest = c.incoming
	}
	switch d.Kind {
	case "end", "timeout":
		a.finishCall(c, d.Kind)
		return
	case "decline", "busy":
		if !caller && c.phase == ringing {
			a.finishCall(c, d.Kind)
		}
		return
	case "accept":
		if caller || c.phase != ringing {
			return
		}
		c.incoming = ch
		c.phase = accepted
		c.deadline = now.Add(45 * time.Second)
		for other := range a.live[m.id] {
			if other != ch {
				sendCall(other, target, c.id, callData{Kind: "end"})
			}
		}
	case "offer":
		if !caller || (c.phase != accepted && c.phase != offered && c.phase != connected) {
			return
		}
		c.phase = offered
	case "answer":
		if caller || c.phase != offered {
			return
		}
		c.phase = connected
		c.deadline = r.expires
	case "ice":
		if c.phase == ringing {
			return
		}
	default:
		return
	}
	if !sendCall(dest, m, c.id, d) {
		a.finishCall(c, "end")
	}
}
