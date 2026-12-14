package config_test

import (
	"strings"
	"testing"

	"github.com/c4u-tech/c4u-telinhasegura-platform/backend/internal/config"
)

func shutdownEnv(extra map[string]string) func(string) string {
	m := map[string]string{"DATABASE_URL": "postgres://x", "APP_BASE_URL": "https://app.test/"}
	for k, v := range extra {
		m[k] = v
	}
	return env(m)
}

func TestShutdownSettingsDefaultTo30And5(t *testing.T) {
	c, err := config.Load(shutdownEnv(nil))
	if err != nil {
		t.Fatal(err)
	}
	if c.DrainSeconds != 30 || c.ShutdownDelaySeconds != 5 {
		t.Fatalf("defaults = %d and %d, want 30 and 5", c.DrainSeconds, c.ShutdownDelaySeconds)
	}
}

func TestShutdownSettingsAcceptTheWholeRange(t *testing.T) {
	for v, want := range map[string]int{"0": 0, "1": 1, "600": 600} {
		c, err := config.Load(shutdownEnv(map[string]string{
			"DRAIN_SECONDS": v, "SHUTDOWN_DELAY_SECONDS": v,
		}))
		if err != nil {
			t.Fatalf("%s: %v", v, err)
		}
		if c.DrainSeconds != want || c.ShutdownDelaySeconds != want {
			t.Fatalf("%s read as %d and %d", v, c.DrainSeconds, c.ShutdownDelaySeconds)
		}
	}
}

func TestDrainSecondsRejectsANonNumber(t *testing.T) {
	for _, v := range []string{"soon", "1.5", "-1", "601"} {
		_, err := config.Load(shutdownEnv(map[string]string{"DRAIN_SECONDS": v}))
		if err == nil || !strings.Contains(err.Error(), "DRAIN_SECONDS") {
			t.Fatalf("%q: err = %v, want one naming DRAIN_SECONDS", v, err)
		}
	}
}

func TestShutdownDelaySecondsRejectsWhatIsNotInRange(t *testing.T) {
	for _, v := range []string{"later", "-1", "601"} {
		_, err := config.Load(shutdownEnv(map[string]string{"SHUTDOWN_DELAY_SECONDS": v}))
		if err == nil || !strings.Contains(err.Error(), "SHUTDOWN_DELAY_SECONDS") {
			t.Fatalf("%q: err = %v, want one naming SHUTDOWN_DELAY_SECONDS", v, err)
		}
	}
}
