package whatsapp

import (
	"context"
	"errors"
	"net"
	"path/filepath"
	"sync"
	"syscall"
	"testing"
	"time"

	"go.mau.fi/whatsmeow"
	waStore "go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"

	"github.com/shukiv/whatsappgo/internal/mediastore"
	"github.com/shukiv/whatsappgo/internal/store"
)

// A linked device whose first connection is reset, as a phone's carrier did
// to IPv6, keeps trying in the background, and over IPv4 after a failure.
// It used to try once and then sit with nothing arriving.
func TestAFailedFirstConnectionIsTriedAgainOverTheOtherFamily(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	st, err := store.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	media, err := mediastore.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { media.Close() })
	c, err := New(ctx, filepath.Join(dir, "device.db"), filepath.Join(dir, "media"), st, media, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	c.latestWAVersion = func(context.Context) (waStore.WAVersionContainer, error) {
		return waStore.WAVersionContainer{}, errors.New("offline")
	}
	c.wa.Store.ID = &types.JID{User: "15550001111", Device: 9, Server: types.DefaultUserServer}
	var mu sync.Mutex
	var networks []string
	tried := make(chan struct{}, 16)
	c.family.dial = func(_ context.Context, network, _ string) (net.Conn, error) {
		mu.Lock()
		networks = append(networks, network)
		mu.Unlock()
		tried <- struct{}{}
		return nil, &net.OpError{Op: "read", Net: network, Err: syscall.ECONNRESET}
	}
	if err := c.Connect(ctx); err != nil {
		t.Fatalf("a reset first connection was reported as final: %v", err)
	}
	t.Cleanup(c.wa.Disconnect)
	for range 3 {
		select {
		case <-tried:
		case <-time.After(10 * time.Second):
			mu.Lock()
			defer mu.Unlock()
			t.Fatalf("no further attempt; dialled %v", networks)
		}
	}
	mu.Lock()
	got := append([]string(nil), networks[:3]...)
	mu.Unlock()
	// The first two over both families as Go picks; after a failure, IPv4.
	if got[0] != "tcp" || got[1] != "tcp" || got[2] != "tcp4" {
		t.Fatalf("attempts dialled %v, want [tcp tcp tcp4]", got)
	}
}

func TestTheWaitBetweenReconnectsStaysBounded(t *testing.T) {
	f := newAddressFamily()
	wa := whatsmeow.NewClient(&waStore.Device{}, nil)
	hook := f.failed(wa)
	wa.AutoReconnectErrors = 40
	if !hook(errors.New("reset")) || wa.AutoReconnectErrors != maxReconnectErrors || !f.ipv4.Load() {
		t.Fatalf("after a failure: keep trying, errors %d, ipv4 %v", wa.AutoReconnectErrors, f.ipv4.Load())
	}
	if hook(errors.New("reset")); f.ipv4.Load() {
		t.Fatal("the next failure did not go back to both families")
	}
}
