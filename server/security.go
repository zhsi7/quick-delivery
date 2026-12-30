package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"

	"golang.org/x/crypto/argon2"
)

func validOpaque(value string, bytes int) bool {
	if len(value) != base64.RawURLEncoding.EncodedLen(bytes) {
		return false
	}
	decoded, err := base64.RawURLEncoding.Strict().DecodeString(value)
	return err == nil && len(decoded) == bytes
}

func validAssetName(name string) bool {
	if name == "" || len(name) > 180 || strings.Contains(name, "..") {
		return false
	}
	for _, c := range name {
		if c != '.' && c != '_' && c != '-' && !(c >= 'a' && c <= 'z') && !(c >= 'A' && c <= 'Z') && !(c >= '0' && c <= '9') {
			return false
		}
	}
	return strings.HasSuffix(name, ".js") || strings.HasSuffix(name, ".css")
}

func loadTrustedProxies() ([]net.IP, error) {
	var result []net.IP
	for _, raw := range strings.Split(env("APP_TRUSTED_PROXY_IPS", "127.0.0.1,::1"), ",") {
		value := net.ParseIP(strings.TrimSpace(raw))
		if value == nil {
			return nil, errors.New("APP_TRUSTED_PROXY_IPS must list individual IP addresses")
		}
		result = append(result, value)
	}
	return result, nil
}

func (a *app) cookieName(name string) string {
	if a.dev {
		return strings.TrimPrefix(name, "__Host-")
	}
	return name
}
func (a *app) readCookie(r *http.Request, name string) string { return cookie(r, a.cookieName(name)) }

func validResourcePath(path string) bool {
	parts := strings.Split(path, "/")
	if len(parts) >= 3 && (parts[1] == "room" || parts[1] == "direct") {
		return len(parts) == 3 && validOpaque(parts[2], 12)
	}
	if len(parts) < 4 || parts[1] != "api" {
		return true
	}
	index := 2
	switch parts[index] {
	case "rooms":
		return validOpaque(parts[index+1], 12)
	case "files", "jobs", "direct":
		return validOpaque(parts[index+1], 16)
	}
	return true
}

func validSignal(raw json.RawMessage) bool {
	var signal struct {
		Description *struct {
			Type string
			SDP  string
		} `json:"description"`
		Candidate *struct {
			Candidate        string  `json:"candidate"`
			SDPMid           *string `json:"sdpMid"`
			SDPMLineIndex    *int    `json:"sdpMLineIndex"`
			UsernameFragment *string `json:"usernameFragment"`
		} `json:"candidate"`
	}
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&signal) != nil || (signal.Description == nil) == (signal.Candidate == nil) {
		return false
	}
	if d := signal.Description; d != nil {
		return (d.Type == "offer" || d.Type == "answer") && len(d.SDP) > 0 && len(d.SDP) <= 12*1024
	}
	c := signal.Candidate
	return len(c.Candidate) <= 2048 && (c.SDPMid == nil || len(*c.SDPMid) <= 64) &&
		(c.SDPMLineIndex == nil || (*c.SDPMLineIndex >= 0 && *c.SDPMLineIndex <= 128)) &&
		(c.UsernameFragment == nil || len(*c.UsernameFragment) <= 256)
}

func (a *app) signBrowser(id string) string {
	mac := hmac.New(sha256.New, a.browserKey[:])
	mac.Write([]byte(id))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}
func (a *app) checkBrowser(id, signature string) bool {
	expected := a.signBrowser(id)
	return expected != "" && hmac.Equal([]byte(expected), []byte(signature))
}
func passwordHash(password string) string {
	salt := token(18)
	hash := argon2.IDKey([]byte(password), []byte(salt), 2, 19*1024, 1, 32)
	return salt + "." + base64.RawURLEncoding.EncodeToString(hash)
}
func passwordOK(saved, password string) bool {
	p := strings.Split(saved, ".")
	if len(p) != 2 || len(password) > 1024 {
		return false
	}
	expected, err := base64.RawURLEncoding.DecodeString(p[1])
	if err != nil {
		return false
	}
	hash := argon2.IDKey([]byte(password), []byte(p[0]), 2, 19*1024, 1, 32)
	return subtle.ConstantTimeCompare(hash, expected) == 1
}
