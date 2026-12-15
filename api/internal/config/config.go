// Package config reads settings from environment variables once at startup.
// A bad value stops the process immediately instead of failing later at runtime.
package config

import (
	"fmt"
	"strconv"
	"time"
)

type Config struct {
	DatabaseURL     string        // DATABASE_URL, required (postgres://user:pass@host:5432/db)
	HTTPAddr        string        // HTTP_ADDR, default ":8080"
	CookieSecure    bool          // COOKIE_SECURE, default true; set false only for http://localhost development
	SessionTTL      time.Duration // SESSION_TTL, default 12h (absolute session lifetime)
	ProxyHops       int           // TRUSTED_PROXY_HOPS, default 0; 2 behind CloudFront + ALB
	ShutdownTimeout time.Duration // SHUTDOWN_TIMEOUT, default 20s (keep below the ECS stopTimeout)
}

// Load takes the lookup function as a parameter (os.Getenv in main) so tests
// do not have to touch the real environment.
func Load(getenv func(string) string) (Config, error) {
	c := Config{
		DatabaseURL:     getenv("DATABASE_URL"),
		HTTPAddr:        ":8080",
		CookieSecure:    true,
		SessionTTL:      12 * time.Hour,
		ShutdownTimeout: 20 * time.Second,
	}
	if c.DatabaseURL == "" {
		return Config{}, fmt.Errorf("DATABASE_URL is required")
	}
	if v := getenv("HTTP_ADDR"); v != "" {
		c.HTTPAddr = v
	}
	if v := getenv("SHUTDOWN_TIMEOUT"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 {
			return Config{}, fmt.Errorf("SHUTDOWN_TIMEOUT: %q is not a positive duration (e.g. 20s)", v)
		}
		c.ShutdownTimeout = d
	}
	if v := getenv("COOKIE_SECURE"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return Config{}, fmt.Errorf("COOKIE_SECURE: %q is not true or false", v)
		}
		c.CookieSecure = b
	}
	if v := getenv("SESSION_TTL"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d < time.Minute {
			return Config{}, fmt.Errorf("SESSION_TTL: %q is not a duration of at least 1m (e.g. 12h)", v)
		}
		c.SessionTTL = d
	}
	if v := getenv("TRUSTED_PROXY_HOPS"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 || n > 10 {
			return Config{}, fmt.Errorf("TRUSTED_PROXY_HOPS: %q is not a number from 0 to 10", v)
		}
		c.ProxyHops = n
	}
	return c, nil
}
