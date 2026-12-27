package whatsapp

import (
	"context"

	"go.mau.fi/whatsmeow/types"
)

// presenceWire is the part of the WhatsApp client that presence uses, so the
// order of what is sent can be checked without a connection.
type presenceWire interface {
	SendPresence(context.Context, types.Presence) error
	SubscribePresence(context.Context, types.JID) error
}

// watchedPresenceLimit bounds how many people are asked for again after a
// reconnect: the conversations opened last, not every one this session.
const watchedPresenceLimit = 8

func (c *Client) presence() presenceWire {
	if c.presenceOverride != nil {
		return c.presenceOverride
	}
	return c.wa
}

// watchPresence asks WhatsApp for one person's online state and last seen.
// WhatsApp seems to send them only to a device it counts as online, and a
// dropped connection takes that away, so this says so again first.
func (c *Client) watchPresence(ctx context.Context, contact types.JID) error {
	wire := c.presence()
	_ = wire.SendPresence(ctx, types.PresenceAvailable)
	c.rememberPresence(contact)
	return wire.SubscribePresence(ctx, contact)
}

// renewPresence runs on every connection. WhatsApp forgets this device's
// online state and what it subscribed to when the connection drops, and
// without them the last seen shown here stops changing.
func (c *Client) renewPresence(ctx context.Context) {
	wire := c.presence()
	_ = wire.SendPresence(ctx, types.PresenceAvailable)
	for _, contact := range c.watchedPresenceList() {
		_ = wire.SubscribePresence(ctx, contact)
	}
}

func (c *Client) rememberPresence(contact types.JID) {
	c.mu.Lock()
	defer c.mu.Unlock()
	kept := []types.JID{contact}
	for _, watched := range c.watchedPresence {
		if watched != contact && len(kept) < watchedPresenceLimit {
			kept = append(kept, watched)
		}
	}
	c.watchedPresence = kept
}

func (c *Client) watchedPresenceList() []types.JID {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return append([]types.JID(nil), c.watchedPresence...)
}
