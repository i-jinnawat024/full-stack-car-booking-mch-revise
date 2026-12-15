package config

import (
	"testing"
	"time"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

const dbURL = "postgres://u:p@localhost:5432/db"

func TestLoadRequiresDatabaseURL(t *testing.T) {
	if _, err := Load(env(nil)); err == nil {
		t.Error("missing DATABASE_URL accepted")
	}
}

func TestLoadDefaults(t *testing.T) {
	c, err := Load(env(map[string]string{"DATABASE_URL": dbURL}))
	if err != nil || c.DatabaseURL != dbURL || c.HTTPAddr != ":8080" || c.ShutdownTimeout != 20*time.Second ||
		c.CookieSecure != true || c.SessionTTL != 12*time.Hour || c.ProxyHops != 0 {
		t.Fatalf("got %+v, %v", c, err)
	}
}

func TestLoadOverrides(t *testing.T) {
	c, err := Load(env(map[string]string{"DATABASE_URL": dbURL, "HTTP_ADDR": "127.0.0.1:9000", "SHUTDOWN_TIMEOUT": "5s"}))
	if err != nil || c.HTTPAddr != "127.0.0.1:9000" || c.ShutdownTimeout != 5*time.Second {
		t.Fatalf("got %+v, %v", c, err)
	}
}

func TestLoadRejectsBadTimeout(t *testing.T) {
	for _, v := range []string{"soon", "0s", "-3s", "20"} {
		if _, err := Load(env(map[string]string{"DATABASE_URL": dbURL, "SHUTDOWN_TIMEOUT": v})); err == nil {
			t.Errorf("SHUTDOWN_TIMEOUT=%q accepted", v)
		}
	}
}

func TestLoadAuthSettings(t *testing.T) {
	c, err := Load(env(map[string]string{"DATABASE_URL": dbURL, "COOKIE_SECURE": "false", "SESSION_TTL": "30m", "TRUSTED_PROXY_HOPS": "2"}))
	if err != nil || c.CookieSecure || c.SessionTTL != 30*time.Minute || c.ProxyHops != 2 {
		t.Fatalf("got %+v, %v", c, err)
	}
	for k, v := range map[string]string{
		"COOKIE_SECURE": "maybe", "SESSION_TTL": "30s", "TRUSTED_PROXY_HOPS": "-1",
	} {
		if _, err := Load(env(map[string]string{"DATABASE_URL": dbURL, k: v})); err == nil {
			t.Errorf("%s=%q accepted", k, v)
		}
	}
	if _, err := Load(env(map[string]string{"DATABASE_URL": dbURL, "TRUSTED_PROXY_HOPS": "lots"})); err == nil {
		t.Error("non-numeric hops accepted")
	}
}
