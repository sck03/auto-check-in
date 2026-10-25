package store

import (
	"context"
	"testing"
)

func TestInvalidSettingsDoNotReachPersistentState(t *testing.T) {
	s, _, _ := testStore(t)
	ctx := context.Background()
	before, err := s.Settings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	invalid := before
	invalid.Concurrency = 0
	if _, err = s.SaveSettings(ctx, invalid); err == nil {
		t.Fatal("invalid settings were saved")
	}
	after, err := s.Settings(ctx)
	if err != nil || after != before {
		t.Fatal("rejected settings changed storage", after, err)
	}
}
