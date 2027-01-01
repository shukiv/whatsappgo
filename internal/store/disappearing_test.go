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

// The owner's own change is kept whatever was kept, and a chat known by two
// addresses keeps the newer timer of the two when they are joined.
func TestChatTimerOwnChangeAndAliases(t *testing.T) {
	s, err := OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	ctx := context.Background()
	const phone, lid = "15550000001@s.whatsapp.net", "100000000000099@lid"
	if _, err := s.SetChatDisappearingAt(ctx, phone, 86400, 9000); err != nil {
		t.Fatal(err)
	}
	if err := s.SetChatDisappearing(ctx, phone, 0, 100); err != nil {
		t.Fatal(err)
	}
	if seconds, setAt, _ := s.ChatDisappearing(ctx, phone); seconds != 0 || setAt != 100 {
		t.Fatalf("the own change was kept as %d set at %d", seconds, setAt)
	}
	if _, err := s.SetChatDisappearingAt(ctx, lid, 604800, 5000); err != nil {
		t.Fatal(err)
	}
	if err := s.LinkChatAliases(ctx, phone, lid); err != nil {
		t.Fatal(err)
	}
	if seconds, setAt, _ := s.ChatDisappearing(ctx, phone); seconds != 604800 || setAt != 5000 {
		t.Fatalf("joining kept %d set at %d, not the newer 604800 at 5000", seconds, setAt)
	}
	const other, otherLID = "15550000003@s.whatsapp.net", "100000000000098@lid"
	if _, err := s.SetChatDisappearingAt(ctx, other, 86400, 7000); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetChatDisappearingAt(ctx, otherLID, 7776000, 6000); err != nil {
		t.Fatal(err)
	}
	if err := s.LinkChatAliases(ctx, other, otherLID); err != nil {
		t.Fatal(err)
	}
	if seconds, setAt, _ := s.ChatDisappearing(ctx, other); seconds != 86400 || setAt != 7000 {
		t.Fatalf("joining replaced the newer 86400 at 7000 with %d at %d", seconds, setAt)
	}
	// The address the chat moves to may not be stored yet.
	const fresh, freshLID = "15550000004@s.whatsapp.net", "100000000000097@lid"
	if _, err := s.SetChatDisappearingAt(ctx, freshLID, 86400, 8000); err != nil {
		t.Fatal(err)
	}
	if err := s.LinkChatAliases(ctx, fresh, freshLID); err != nil {
		t.Fatal(err)
	}
	if seconds, setAt, _ := s.ChatDisappearing(ctx, fresh); seconds != 86400 || setAt != 8000 {
		t.Fatalf("moving to a new address kept %d at %d", seconds, setAt)
	}
}
