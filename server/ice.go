package main

import (
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"errors"
	"net"
	"os"
	"strconv"
	"strings"
	"time"
)

type turnConfig struct {
	urls   []string
	secret string
}

type iceServer struct {
	URLs       []string `json:"urls"`
	Username   string   `json:"username,omitempty"`
	Credential string   `json:"credential,omitempty"`
}

func loadTURN() (*turnConfig, error) {
	raw, secret := os.Getenv("APP_TURN_URLS"), os.Getenv("APP_TURN_SECRET")
	if raw == "" && secret == "" {
		return nil, nil
	}
	urls := strings.Split(raw, ",")
	if len(secret) < 24 || len(urls) > 8 {
		return nil, errors.New("configure APP_TURN_URLS and APP_TURN_SECRET (at least 24 bytes) together")
	}
	for i, s := range urls {
		urls[i] = strings.TrimSpace(s)
		scheme, value, _ := strings.Cut(urls[i], ":")
		endpoint, query, hasQuery := strings.Cut(value, "?")
		host, port, err := net.SplitHostPort(endpoint)
		n, portErr := strconv.ParseUint(port, 10, 16)
		if (scheme != "turn" && scheme != "turns") || err != nil || portErr != nil || n == 0 || host == "" ||
			strings.ContainsAny(host, "/@#? \t\r\n") || (hasQuery && query != "transport=tcp" && query != "transport=udp") {
			return nil, errors.New("APP_TURN_URLS requires comma-separated turn:host:port or turns:host:port URLs without credentials")
		}
	}
	return &turnConfig{urls, secret}, nil
}

func (a *app) callServers(r *room, m *member) []iceServer {
	// Calls prefer direct host/srflx candidates and fall back to TURN relay when configured.
	stun := a.stunServer
	if stun == "" {
		stun = "stun.cloudflare.com:3478"
	}
	servers := []iceServer{{URLs: []string{"stun:" + stun}}}
	if a.turn != nil {
		// coturn REST credentials expire shortly after this room. Never send the shared secret.
		username := strconv.FormatInt(r.expires.Add(time.Minute).Unix(), 10) + ":" + m.id
		mac := hmac.New(sha1.New, []byte(a.turn.secret))
		mac.Write([]byte(username))
		servers = append(servers, iceServer{URLs: a.turn.urls, Username: username, Credential: base64.StdEncoding.EncodeToString(mac.Sum(nil))})
	}
	return servers
}
