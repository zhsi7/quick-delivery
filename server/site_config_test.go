package main

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDirectEndpointIsOptIn(t *testing.T) {
	for _, endpoint := range []string{"", "relay.test:3478", "192.0.2.1:3478", "[2001:db8::1]:3478"} {
		t.Setenv("APP_STUN_SERVER", endpoint)
		_, makeClient := publicFixture(t)
		client := makeClient("one.test")
		room := client.json(t, "POST", "/api/rooms", map[string]any{"name": "A", "password": testRoomPassword, "direct": true}, 201)
		page := client.call("GET", "/direct/"+room["id"].(string), nil)
		if page.Code != 200 || !strings.Contains(page.Body.String(), "data-stun=\""+endpoint+"\"") {
			t.Errorf("unexpected direct page for endpoint %q", endpoint)
		}
		if strings.Contains(client.call("GET", "/en/", nil).Body.String(), "data-stun=") {
			t.Error("endpoint leaked to the landing page")
		}
	}
}

func TestInvalidDirectEndpoint(t *testing.T) {
	for _, endpoint := range []string{"relay.test", "@relay.test:3478", "relay.test:0", "relay.test:65536", "relay.test:80/path", "https://relay.test:3478", ":3478"} {
		t.Setenv("APP_STUN_SERVER", endpoint)
		if err := new(app).configureSite(); err == nil {
			t.Fatalf("accepted invalid STUN server %q", endpoint)
		}
	}
}

func TestIncompleteDomainPairDoesNotShareSlots(t *testing.T) {
	for _, tc := range []struct{ domain, origins string }{
		{"", "https://a.site.test,https://b.site.test"},
		{"site.test", "https://a.site.test"},
		{"site.test", "https://a.site.test,https://b.nested.site.test"},
		{"site.test", "https://a.site.test,https://b.site.test,https://c.site.test"},
		{"site.test", "https://a.site.test,https://b.other.test"},
		{"other.site.test", "https://a.site.test,https://b.site.test"},
	} {
		t.Setenv("APP_MODE", "production")
		t.Setenv("APP_DATA", t.TempDir())
		t.Setenv("APP_ORIGINS", tc.origins)
		t.Setenv("APP_SITE_DOMAIN", tc.domain)
		a, err := newApp()
		if err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		a.routes().ServeHTTP(w, httptest.NewRequest("GET", "https://a.site.test/api/me/rooms", nil))
		a.db.Close()
		if w.Code != 200 || a.slotDomain != "" {
			t.Fatalf("unexpected sharing for %+v", tc)
		}
		for _, c := range w.Result().Cookies() {
			if c.Name == "qd_room_slot" || c.Domain != "" {
				t.Fatal("unexpected cross-host cookie")
			}
		}
	}
}

func TestSiteConfigurationRejectsInvalidValues(t *testing.T) {
	for _, domain := range []string{"https://site.test", "site.test/path", "*.site.test", "site.test:443", "127.0.0.1", "test", "site..test", "-site.test"} {
		t.Setenv("APP_SITE_DOMAIN", domain)
		if err := new(app).configureSite(); err == nil {
			t.Fatalf("accepted invalid domain %s", domain)
		}
	}
	t.Setenv("APP_SITE_DOMAIN", "Site.TEST")
	a := new(app)
	if err := a.configureSite(); err != nil || a.slotDomain != "" {
		t.Fatal("an explicit pair of origins is required")
	}
}
