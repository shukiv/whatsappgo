package store

import (
	"context"
	"testing"
)

// Two changes to a chat's timer can cross; the one set later wins, whatever
// order they arrive in, and a change with no time is taken as it comes.
func TestChatTimerKeepsTheNewerSetting(t *testing.T) {
	s, err := OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	ctx := context.Background()
	const chat = "15550000001@s.whatsapp.net"
	steps := []struct {
		seconds, setAt int64
		changed        bool
		wantSeconds    int64
		wantSetAt      int64
	}{
		{86400, 1000, true, 86400, 1000},    // a chat not stored yet
		{0, 900, false, 86400, 1000},        // older: ignored
		{604800, 1000, true, 604800, 1000},  // same moment: the later report
		{604800, 2000, false, 604800, 2000}, // newer, same timer: no change
		{0, 0, true, 0, 2000},               // no time: taken, time kept
	}
	for i, step := range steps {
		changed, err := s.SetChatDisappearingAt(ctx, chat, step.seconds, step.setAt)
		if err != nil {
			t.Fatal(err)
		}
		seconds, setAt, err := s.ChatDisappearing(ctx, chat)
		if err != nil {
			t.Fatal(err)
		}
		if changed != step.changed || seconds != step.wantSeconds || setAt != step.wantSetAt {
			t.Fatalf("step %d: changed %v, kept %d set at %d; want %v, %d, %d",
				i, changed, seconds, setAt, step.changed, step.wantSeconds, step.wantSetAt)
		}
	}
	if seconds, setAt, err := s.ChatDisappearing(ctx, "15550000003@s.whatsapp.net"); err != nil || seconds != 0 || setAt != 0 {
		t.Fatalf("a chat not stored has timer %d set at %d (%v)", seconds, setAt, err)
	}
}
