package whatsapp

import (
	"context"
	"time"

	"go.mau.fi/whatsmeow"
	waStore "go.mau.fi/whatsmeow/store"

	"github.com/shukiv/whatsappgo/internal/model"
)

// WhatsApp refuses a client whose version it considers too old, and the one
// built into whatsmeow only changes when the library is updated. On
// 2026-12-07 WhatsApp began refusing 2.3000.1045649367 and every build
// stopped connecting, with nothing on screen but "not connected". So the
// version WhatsApp Web serves now is asked for before connecting and again
// when WhatsApp refuses; when it cannot be fetched the one in use is kept.
const waVersionLookupTimeout = 10 * time.Second

func fetchLatestWAVersion(ctx context.Context) (waStore.WAVersionContainer, error) {
	latest, err := whatsmeow.GetLatestVersion(ctx, nil)
	if err != nil {
		return waStore.WAVersionContainer{}, err
	}
	return *latest, nil
}

// refreshWAVersion switches to the version WhatsApp Web serves now, and
// reports whether that changed anything.
func (c *Client) refreshWAVersion(ctx context.Context) bool {
	fetch := c.latestWAVersion
	if fetch == nil {
		fetch = fetchLatestWAVersion
	}
	ctx, cancel := context.WithTimeout(ctx, waVersionLookupTimeout)
	defer cancel()
	latest, err := fetch(ctx)
	if err != nil || latest == (waStore.WAVersionContainer{}) || latest == waStore.GetWAVersion() {
		return false
	}
	waStore.SetWAVersion(latest)
	return true
}

// handleClientOutdated runs when WhatsApp refuses this client's version.
// whatsmeow does not reconnect after that, so this does - but only with a
// version WhatsApp Web has newer than the refused one. Trying the same one
// again would only be refused again, over and over.
func (c *Client) handleClientOutdated() {
	c.setStatus(func(s *model.ConnectionStatus) {
		s.State = "error"
		s.Connected = false
		s.LastError = "WhatsApp refused this version of WhatsAppGo; update it"
	})
	ctx := c.baseCtx
	if ctx == nil {
		ctx = context.Background()
	}
	if !c.refreshWAVersion(ctx) || c.wa == nil {
		return
	}
	c.wa.Disconnect()
	c.setStatus(func(s *model.ConnectionStatus) { s.State = "connecting"; s.LastError = "" })
	_ = c.connectNow(ctx)
}
