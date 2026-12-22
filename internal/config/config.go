// Package config reads runtime settings from the environment.
package config

import (
	"net/netip"
	"os"
	"strings"
)

type Config struct {
	Addr           string
	DBPath         string
	AdminUser      string
	AdminPassword  string
	CookieSecure   bool
	TrustedProxies []netip.Prefix
	AIProvider     string
	AIAPIKey       string
	BIPassword     string
}

func Load() Config {
	c := Config{
		Addr:          env("ADDR", ":8080"),
		DBPath:        env("DB_PATH", "tetra.db"),
		AdminUser:     env("ADMIN_USER", "admin"),
		AdminPassword: os.Getenv("ADMIN_PASSWORD"),
		CookieSecure:  env("COOKIE_SECURE", "false") == "true",
		AIProvider:    os.Getenv("AI_PROVIDER"),
		AIAPIKey:      os.Getenv("AI_API_KEY"),
		BIPassword:    os.Getenv("BI_PASSWORD"),
	}
	for _, s := range strings.Split(env("TRUSTED_PROXIES", "127.0.0.1/32,::1/128,172.16.0.0/12"), ",") {
		if p, err := netip.ParsePrefix(strings.TrimSpace(s)); err == nil {
			c.TrustedProxies = append(c.TrustedProxies, p)
		}
	}
	return c
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
