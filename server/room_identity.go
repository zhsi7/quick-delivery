package main

import (
	"context"
	"time"
)

type roomSocket struct {
	cancel context.CancelFunc
}

func (r *room) guestMember(browser string) *member {
	if browser == "" {
		return nil
	}
	for _, m := range r.members {
		if m.browser == browser {
			return m
		}
	}
	return nil
}

func (a *app) endDirectPair(id string) {
	if pair := a.links[id]; pair != nil {
		for _, memberID := range []string{pair.a, pair.b} {
			a.push(memberID, notice{Type: "pairEnded", Pair: id})
		}
		delete(a.links, id)
	}
	if task := a.jobs[id]; task != nil && task.kind == "direct" {
		delete(a.jobs, id)
	}
}

func (a *app) authorizeJob(j *job, browser string) bool {
	if j == nil || browser == "" || j.browser != browser {
		return false
	}
	if room := a.rooms[j.room]; room != nil {
		member := room.members[j.actor]
		return room.active(time.Now()) && member != nil && !member.left && member.browser == browser
	}
	return false
}
