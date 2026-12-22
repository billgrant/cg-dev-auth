package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A config written by v0.1.0 has no login_lifetime or warn_before: Load
// fills in the defaults and reports them as not set by the file.
func TestLoadOldConfigUsesDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	old := "org: example.com\necosystems: [npm]\npython_index: python\nrefresh_interval: 5m0s\nwarn_before: 24h\n"
	if err := os.WriteFile(path, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if c.LoginLifetime.D() != 20*time.Hour || c.FromFile("login_lifetime") {
		t.Errorf("login_lifetime = %s, from file %v; want default 20h", c.LoginLifetime.D(), c.FromFile("login_lifetime"))
	}
	if !c.Remediated || c.FromFile("remediated") {
		t.Errorf("remediated = %v, from file %v; want default true", c.Remediated, c.FromFile("remediated"))
	}
	if c.WarnBefore.D() != 24*time.Hour || !c.FromFile("warn_before") {
		t.Errorf("warn_before = %s, from file %v; want 24h from the file", c.WarnBefore.D(), c.FromFile("warn_before"))
	}
}

// Save then Load round-trips, and every key then comes from the file.
func TestSaveLoadRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := Save(path, Default("example.com")); err != nil {
		t.Fatal(err)
	}
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"org", "login_lifetime", "warn_before", "refresh_interval"} {
		if !c.FromFile(k) {
			t.Errorf("%s not reported as set by the file", k)
		}
	}
}
