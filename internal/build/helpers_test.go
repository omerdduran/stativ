package build

import (
	"os"
	"testing"
	"time"
)

func TestResolveGenerationTime(t *testing.T) {
	old, had := os.LookupEnv("SOURCE_DATE_EPOCH")
	defer func() {
		if had {
			os.Setenv("SOURCE_DATE_EPOCH", old)
		} else {
			os.Unsetenv("SOURCE_DATE_EPOCH")
		}
	}()
	now := time.Date(2025, 3, 4, 5, 6, 7, 0, time.UTC)
	os.Unsetenv("SOURCE_DATE_EPOCH")
	if got := resolveGenerationTime(now); !got.Equal(now) {
		t.Errorf("without SOURCE_DATE_EPOCH = %v, want %v", got, now)
	}
	os.Setenv("SOURCE_DATE_EPOCH", "1704164645")
	want := time.Unix(1704164645, 0).UTC()
	if got := resolveGenerationTime(now); !got.Equal(want) {
		t.Errorf("with SOURCE_DATE_EPOCH = %v, want %v", got, want)
	}
	// Invalid SOURCE_DATE_EPOCH falls back to the session clock.
	os.Setenv("SOURCE_DATE_EPOCH", "not-a-number")
	if got := resolveGenerationTime(now); !got.Equal(now) {
		t.Errorf("invalid SOURCE_DATE_EPOCH = %v, want %v", got, now)
	}
	// Zero fallback now is handled.
	os.Unsetenv("SOURCE_DATE_EPOCH")
	if got := resolveGenerationTime(time.Time{}); got.IsZero() {
		t.Error("zero-now fallback returned zero time")
	}
}
