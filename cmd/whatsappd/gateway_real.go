//go:build !screenshots

package main

import (
	"context"

	"github.com/shukiv/whatsappgo/internal/gateway"
	"github.com/shukiv/whatsappgo/internal/mediastore"
	"github.com/shukiv/whatsappgo/internal/notify"
	"github.com/shukiv/whatsappgo/internal/store"
	"github.com/shukiv/whatsappgo/internal/whatsapp"
)

// newGateway connects to WhatsApp. A build with the screenshots tag puts a
// stand-in with made-up conversations here instead (gateway_screenshots.go).
func newGateway(ctx context.Context, deviceDB, mediaDir string, st *store.Store, media *mediastore.Store, notifier notify.Notifier) (gateway.Gateway, error) {
	return whatsapp.New(ctx, deviceDB, mediaDir, st, media, notifier)
}
