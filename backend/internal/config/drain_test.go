package config_test

import (
	"strings"
	"testing"

	"github.com/c4u-tech/c4u-telinhasegura-platform/backend/internal/config"
)

func TestShutdownSettingsDefaultTo30And5(t *testing.T) {
	drain, err := config.DrainSeconds(raw(nil))
	if err != nil {
		t.Fatal(err)
	}
	delay, err := config.ShutdownDelaySeconds(raw(nil))
	if err != nil {
		t.Fatal(err)
	}
	if drain != 30 || delay != 5 {
		t.Fatalf("defaults = %d and %d, want 30 and 5", drain, delay)
	}
}

func TestShutdownSettingsAcceptTheWholeRange(t *testing.T) {
	for v, want := range map[string]int{"0": 0, "1": 1, "600": 600} {
		drain, err := config.DrainSeconds(raw(map[string]string{"DRAIN_SECONDS": v}))
		if err != nil || drain != want {
			t.Fatalf("DRAIN_SECONDS=%s read as %d, %v", v, drain, err)
		}
		delay, err := config.ShutdownDelaySeconds(raw(map[string]string{"SHUTDOWN_DELAY_SECONDS": v}))
		if err != nil || delay != want {
			t.Fatalf("SHUTDOWN_DELAY_SECONDS=%s read as %d, %v", v, delay, err)
		}
	}
}

func TestDrainSecondsRejectsANonNumber(t *testing.T) {
	for _, v := range []string{"soon", "1.5", "-1", "601"} {
		_, err := config.DrainSeconds(raw(map[string]string{"DRAIN_SECONDS": v}))
		if err == nil || !strings.Contains(err.Error(), "DRAIN_SECONDS") {
			t.Fatalf("%q: err = %v, want one naming DRAIN_SECONDS", v, err)
		}
	}
}

func TestShutdownDelaySecondsRejectsWhatIsNotInRange(t *testing.T) {
	for _, v := range []string{"later", "-1", "601"} {
		_, err := config.ShutdownDelaySeconds(raw(map[string]string{"SHUTDOWN_DELAY_SECONDS": v}))
		if err == nil || !strings.Contains(err.Error(), "SHUTDOWN_DELAY_SECONDS") {
			t.Fatalf("%q: err = %v, want one naming SHUTDOWN_DELAY_SECONDS", v, err)
		}
	}
}
