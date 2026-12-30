package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestDeploymentOrigins(t *testing.T) {
	for _, tc := range []struct {
		mode, port, explicit, want string
		dev                        bool
	}{
		{"", "", "", "http://localhost:18080,http://127.0.0.1:18080", true},
		{"development", "18088", "", "http://localhost:18088,http://127.0.0.1:18088", true},
		{"development", "80", "", "http://localhost,http://127.0.0.1", true},
		{"production", "18088", "https://site.test", "https://site.test", false},
		{"development", "", "http://one.test,http://two.test", "http://one.test,http://two.test", true},
	} {
		t.Setenv("APP_MODE", tc.mode)
		t.Setenv("APP_PORT", tc.port)
		t.Setenv("APP_ORIGINS", tc.explicit)
		got, dev, err := deploymentOrigins()
		if err != nil || got != tc.want || dev != tc.dev {
			t.Fatalf("config %+v got %q, dev=%v, error=%v", tc, got, dev, err)
		}
	}
}

func TestRejectInvalidDeployment(t *testing.T) {
	t.Setenv("APP_ORIGINS", "")
	t.Setenv("APP_MODE", "development")
	for _, port := range []string{"0", "-1", "0123", "65536", "80,http://site.test"} {
		t.Setenv("APP_PORT", port)
		if _, _, err := deploymentOrigins(); err == nil {
			t.Errorf("accepted invalid APP_PORT=%s", port)
		}
	}
	t.Setenv("APP_PORT", "18088")
	for _, mode := range []string{"production", "prod", "Production"} {
		t.Setenv("APP_MODE", mode)
		if _, _, err := deploymentOrigins(); err == nil {
			t.Errorf("accepted APP_MODE=%s without origins", mode)
		}
	}
	t.Setenv("APP_MODE", "production")
	t.Setenv("APP_ORIGINS", "http://site.test")
	t.Setenv("APP_DATA", t.TempDir())
	if a, err := newApp(); err == nil {
		a.db.Close()
		t.Fatal("accepted cleartext origin in production")
	}
}

func TestContainerHealthURL(t *testing.T) {
	for _, listen := range []string{":8080", "0.0.0.0:8080", "127.0.0.1:8080"} {
		if got, err := healthURL(listen); err != nil || got != "http://127.0.0.1:8080/healthz" {
			t.Errorf("listen=%s got=%s error=%v", listen, got, err)
		}
	}
	if got, err := healthURL("[::]:8080"); err != nil || got != "http://[::1]:8080/healthz" {
		t.Errorf("IPv6 URL=%s error=%v", got, err)
	}
}

func TestDataDirectoryPermissions(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "state")
	if prepareDataDir(path, "unknown") == nil {
		t.Fatal("accepted an unsupported permission mode")
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0750); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		mode string
		want os.FileMode
	}{{"host", 0750}, {"private", 0700}} {
		if err := prepareDataDir(path, tt.mode); err != nil {
			t.Fatal(err)
		}
		st, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if runtime.GOOS != "windows" && st.Mode().Perm() != tt.want {
			t.Errorf("%s changed permissions to %o", tt.mode, st.Mode().Perm())
		}
		if entries, err := os.ReadDir(path); err != nil || len(entries) != 0 {
			t.Fatal("write probe left files behind", err)
		}
	}
	file := filepath.Join(root, "file")
	if err := os.WriteFile(file, []byte("existing"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := prepareDataDir(file, "host"); err == nil {
		t.Fatal("accepted a regular file as storage")
	}
	if runtime.GOOS != "windows" {
		link := filepath.Join(root, "alias")
		if err := os.Symlink(path, link); err != nil {
			t.Fatal(err)
		}
		if err := prepareDataDir(link, "private"); err == nil {
			t.Fatal("accepted a symlink as storage")
		}
	}
}
