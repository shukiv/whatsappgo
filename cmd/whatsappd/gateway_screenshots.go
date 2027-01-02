//go:build screenshots

package main

import (
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/shukiv/whatsappgo/internal/gateway"
	"github.com/shukiv/whatsappgo/internal/mediastore"
	"github.com/shukiv/whatsappgo/internal/model"
	"github.com/shukiv/whatsappgo/internal/notify"
	"github.com/shukiv/whatsappgo/internal/store"
)

// The screenshots build replaces WhatsApp with a stand-in: a connected
// account and a store of made-up conversations, for pictures of the real
// window. Every name, number and message here is fiction. Never in a release.

const screenshotsOwnJID = "15550000001@s.whatsapp.net"

type screenshotsGateway struct{ gateway.Unavailable }

func (screenshotsGateway) Status() model.ConnectionStatus {
	return model.ConnectionStatus{State: "connected", LoggedIn: true, Connected: true,
		UserJID: screenshotsOwnJID, UserPhone: "+1 555-0100", UserName: "Alex", LastChange: time.Now().UnixMilli()}
}

func (screenshotsGateway) Connect(context.Context) error { return nil }

func newGateway(ctx context.Context, deviceDB, mediaDir string, st *store.Store, media *mediastore.Store, notifier notify.Notifier) (gateway.Gateway, error) {
	if err := seedScreenshots(ctx, mediaDir, st); err != nil {
		return nil, err
	}
	return screenshotsGateway{}, nil
}

type screenshotsLine struct {
	from    string // "" is this account
	name    string
	ago     time.Duration
	kind    string
	body    string
	seconds int
}

func seedScreenshots(ctx context.Context, mediaDir string, st *store.Store) error {
	if err := os.MkdirAll(mediaDir, 0o700); err != nil {
		return err
	}
	photo := filepath.Join(mediaDir, "screenshots-lake.jpg")
	if err := writeScreenshotsPhoto(photo); err != nil {
		return err
	}
	voice := filepath.Join(mediaDir, "screenshots-voice.ogg")
	if err := os.WriteFile(voice, []byte("OggS"), 0o600); err != nil {
		return err
	}
	now := time.Now()
	maya := "15550000101@s.whatsapp.net"
	hike := "120363000000000001@g.us"
	chats := []struct {
		jid, title string
		unread     bool
		lines      []screenshotsLine
	}{
		{"15550000107@s.whatsapp.net", "Grandma Rose", false, []screenshotsLine{
			{from: "15550000107@s.whatsapp.net", name: "Grandma Rose", ago: 26 * time.Hour, kind: "text", body: "Thank you for the flowers, they are lovely 🌷"}}},
		{"120363000000000002@g.us", "Book club", false, []screenshotsLine{
			{from: "15550000106@s.whatsapp.net", name: "Sam Carter", ago: 5 * time.Hour, kind: "text", body: "Next month: The Left Hand of Darkness?"}}},
		{"15550000105@s.whatsapp.net", "Priya Nair", false, []screenshotsLine{
			{from: "", ago: 3 * time.Hour, kind: "text", body: "Sent you the slides, see you at 10"}}},
		{"15550000104@s.whatsapp.net", "Daniel Ortiz", true, []screenshotsLine{
			{from: "15550000104@s.whatsapp.net", name: "Daniel Ortiz", ago: 95 * time.Minute, kind: "text", body: "Can you bring the tent on Saturday?"}}},
		{hike, "Weekend hike", true, []screenshotsLine{
			{from: "15550000103@s.whatsapp.net", name: "Leo Brandt", ago: 50 * time.Minute, kind: "text", body: "Forecast says sun all day ☀️"},
			{from: "15550000102@s.whatsapp.net", name: "Noa Adler", ago: 40 * time.Minute, kind: "text", body: "Meet at the trailhead at 8?"}}},
		{maya, "Maya Levin", false, []screenshotsLine{
			{from: maya, name: "Maya Levin", ago: 32 * time.Minute, kind: "text", body: "Are you back from the lake?"},
			{from: "", ago: 30 * time.Minute, kind: "text", body: "Just got home. It was beautiful this morning"},
			{from: "", ago: 29 * time.Minute, kind: "image", body: "No filter needed"},
			{from: maya, name: "Maya Levin", ago: 20 * time.Minute, kind: "text", body: "Wow, I need to go there!"},
			{from: maya, name: "Maya Levin", ago: 19 * time.Minute, kind: "audio", seconds: 14},
			{from: "", ago: 12 * time.Minute, kind: "text", body: "Let's go together next weekend"},
			{from: maya, name: "Maya Levin", ago: 10 * time.Minute, kind: "text", body: "Deal. I'll bring coffee ☕"}}},
	}
	for _, chat := range chats {
		for i, line := range chat.lines {
			at := now.Add(-line.ago).UnixMilli()
			msg := model.Message{
				ID: chat.jid[:11] + "-" + string(rune('a'+i)), ChatJID: chat.jid, Timestamp: at,
				Kind: line.kind, Body: line.body, FromMe: line.from == "",
				SenderJID: line.from, SenderName: line.name, Status: "read", ReadAt: at + 60000, DeliveredAt: at + 1000,
			}
			if msg.FromMe {
				msg.SenderJID = screenshotsOwnJID
			}
			switch line.kind {
			case "image":
				msg.MediaPath, msg.MediaThumbnail, msg.MediaMIME = photo, photo, "image/jpeg"
			case "audio":
				msg.MediaPath, msg.MediaMIME, msg.MediaDuration = voice, "audio/ogg; codecs=opus", line.seconds
				msg.AudioWaveform = []int{10, 30, 55, 40, 70, 90, 60, 35, 50, 80, 95, 70, 45, 30, 60, 85, 65, 40, 25, 50, 75, 55, 30, 20, 40, 60, 35, 15, 25, 10}
			}
			if err := st.UpsertMessage(ctx, msg, chat.title, chat.unread && !msg.FromMe); err != nil {
				return err
			}
		}
	}
	// A reaction on the photo, as the chat shows it.
	return st.UpsertReaction(ctx, model.Reaction{ChatJID: maya, MessageID: maya[:11] + "-c",
		SenderJID: maya, Emoji: "😍", Timestamp: now.Add(-21 * time.Minute).UnixMilli()})
}

// writeScreenshotsPhoto draws a lake at dawn: sky, hills and water.
func writeScreenshotsPhoto(path string) error {
	const w, h = 1200, 900
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			fy := float64(y) / h
			fx := float64(x) / w
			hill := 0.50 + 0.05*math.Sin(fx*5.1+0.7) + 0.025*math.Sin(fx*13.3+2.1)
			var c color.RGBA
			switch {
			case fy < hill:
				c = color.RGBA{uint8(255 - 120*fy), uint8(170 + 60*fy), uint8(120 + 200*fy), 255}
			case fy < 0.62:
				c = color.RGBA{46, 94, 78, 255}
			default:
				c = color.RGBA{uint8(60 + 80*(1-fy)), uint8(110 + 70*(1-fy)), uint8(160 + 40*(1-fy)), 255}
			}
			img.Set(x, y, c)
		}
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return jpeg.Encode(f, img, &jpeg.Options{Quality: 90})
}
