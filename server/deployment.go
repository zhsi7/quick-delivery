package main

import (
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
)

// APP_PORT describes the host mapping. APP_LISTEN is the socket inside the container.
func deploymentOrigins() (string, bool, error) {
	mode := env("APP_MODE", "development")
	if mode != "development" && mode != "production" {
		return "", false, errors.New("APP_MODE must be development or production")
	}
	dev := mode == "development"
	if origins := os.Getenv("APP_ORIGINS"); origins != "" {
		return origins, dev, nil
	}
	if !dev {
		return "", false, errors.New("production requires explicit HTTPS APP_ORIGINS")
	}
	port := env("APP_PORT", "18080")
	n, err := strconv.ParseUint(port, 10, 16)
	if err != nil || n == 0 || port != strconv.FormatUint(n, 10) {
		return "", false, errors.New("APP_PORT must be a decimal port from 1 to 65535")
	}
	// Browsers omit the default HTTP port from Host and Origin.
	suffix := ":" + port
	if port == "80" {
		suffix = ""
	}
	return "http://localhost" + suffix + ",http://127.0.0.1" + suffix, true, nil
}

func healthURL(listen string) (string, error) {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return "", err
	}
	switch host {
	case "", "0.0.0.0":
		host = "127.0.0.1"
	case "::":
		host = "::1"
	}
	return "http://" + net.JoinHostPort(host, port) + "/healthz", nil
}

// Only an explicitly configured HTTPS pair can share the room-creation slot.
// Visitor authentication stays host-only, including when the slot is shared.
func (a *app) configureSite() error {
	if endpoint := os.Getenv("APP_STUN_SERVER"); endpoint != "" {
		host, port, err := net.SplitHostPort(endpoint)
		n, portErr := strconv.ParseUint(port, 10, 16)
		if err != nil || portErr != nil || n == 0 || strconv.FormatUint(n, 10) != port ||
			(net.ParseIP(host) == nil && !validSiteDomain(host)) || net.JoinHostPort(host, port) != endpoint {
			return errors.New("APP_STUN_SERVER must be a public host:port without credentials")
		}
		a.stunServer = endpoint
	}
	domain := strings.ToLower(os.Getenv("APP_SITE_DOMAIN"))
	if domain == "" {
		return nil
	}
	if !validSiteDomain(domain) {
		return errors.New("invalid APP_SITE_DOMAIN")
	}
	// Only two explicitly allowed, direct subdomains of the same parent
	// share the creation slot. The first configured origin remains primary.
	if len(a.hosts) != 2 {
		return nil
	}
	for host, origin := range a.hosts {
		label, parent, ok := strings.Cut(host, ".")
		if !ok || label == "" || parent != domain || !validSiteDomain(host) || origin != "https://"+host {
			return nil
		}
	}
	a.slotDomain = domain
	return nil
}

func validSiteDomain(domain string) bool {
	if len(domain) > 253 || !strings.Contains(domain, ".") || net.ParseIP(domain) != nil {
		return false
	}
	for _, label := range strings.Split(domain, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, c := range label {
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
				return false
			}
		}
	}
	return true
}

// Host-managed mounts can be writable even if the container cannot chmod them.
// In either mode, check create and remove access before accepting transfers.
func prepareDataDir(path, mode string) error {
	if mode != "private" && mode != "host" {
		return errors.New("APP_DATA_PERMISSIONS must be private or host")
	}
	if err := os.MkdirAll(path, 0700); err != nil {
		return err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("expected a dedicated data directory at %s", path)
	}
	if mode == "private" {
		if err := os.Chmod(path, 0700); err != nil {
			return fmt.Errorf("check volume ownership or use APP_DATA_PERMISSIONS=host with private host permissions: %w", err)
		}
	}
	f, err := os.CreateTemp(path, ".write-check-*")
	if err != nil {
		return fmt.Errorf("cannot write data directory: %w", err)
	}
	return errors.Join(f.Close(), os.Remove(f.Name()))
}
