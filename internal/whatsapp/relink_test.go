package whatsapp

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waAdv"
	waStore "go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
	waEvents "go.mau.fi/whatsmeow/types/events"

	"github.com/shukiv/whatsappgo/internal/gateway"
	"github.com/shukiv/whatsappgo/internal/mediastore"
	"github.com/shukiv/whatsappgo/internal/store"
)

// loggedOutClient is a daemon's client right after WhatsApp logged its device
// out: the event has arrived and whatsmeow has deleted the device, as it does
// on every logout.
func loggedOutClient(t *testing.T) (*Client, *[]map[string]string) {
	t.Helper()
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
	// Nothing here may reach WhatsApp. A refused connection is enough to show
	// that pairing got as far as connecting with a device it can use.
	c.latestWAVersion = func(context.Context) (waStore.WAVersionContainer, error) {
		return waStore.WAVersionContainer{}, errors.New("offline")
	}
	c.prepareClient = func(wa *whatsmeow.Client) {
		wa.SetProxy(func(*http.Request) (*url.URL, error) { return nil, errors.New("offline") })
	}
	c.prepareClient(c.wa)
	device := c.wa.Store
	device.ID = &types.JID{User: "15550001111", Device: 9, Server: types.DefaultUserServer}
	// What a linked device keeps of its phone's signature, in the sizes the
	// device table insists on.
	device.Account = &waAdv.ADVSignedDeviceIdentity{Details: []byte{1},
		AccountSignature: make([]byte, 64), AccountSignatureKey: make([]byte, 32), DeviceSignature: make([]byte, 64)}
	if err := device.Save(ctx); err != nil {
		t.Fatal(err)
	}
	c.status.LoggedIn = true
	c.status.UserJID = device.ID.String()
	var alerts []map[string]string
	c.Subscribe(func(event gateway.Event) {
		if event.Name == "notification.received" {
			alerts = append(alerts, event.Data.(map[string]string))
		}
	})
	c.handleEvent(&waEvents.LoggedOut{Reason: waEvents.ConnectFailureLoggedOut})
	if err := device.Delete(ctx); err != nil {
		t.Fatal(err)
	}
	return c, &alerts
}

func TestALoggedOutProfileCanBeLinkedAgain(t *testing.T) {
	for name, pair := range map[string]func(*Client) error{
		"qr code": func(c *Client) error { return c.StartPairing(context.Background()) },
		"phone number": func(c *Client) error {
			_, err := c.PairPhone(context.Background(), "15550002222")
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			c, _ := loggedOutClient(t)
			deleted := c.wa
			err := pair(c)
			if errors.Is(err, waStore.ErrDeviceDeleted) {
				t.Fatalf("pairing used the deleted device: %v", err)
			}
			if err == nil {
				t.Fatal("pairing connected to a closed port")
			}
			if c.wa == deleted || c.wa.Store.Deleted || c.wa.Store.ID != nil {
				t.Fatalf("no new unlinked device: same client %v, deleted %v, id %v", c.wa == deleted, c.wa.Store.Deleted, c.wa.Store.ID)
			}
		})
	}
}

func TestALogoutIsWrittenDown(t *testing.T) {
	c, alerts := loggedOutClient(t)
	status := c.Status()
	if status.State != "logged_out" || status.LoggedIn || !strings.Contains(status.LastError, "401") {
		t.Fatalf("status = %+v", status)
	}
	if err := c.Connect(context.Background()); err == nil || c.Status().State != "logged_out" {
		t.Fatalf("connecting a logged-out profile: %v, then %+v", err, c.Status())
	}
	if len(*alerts) != 1 || (*alerts)[0]["title"] != "WhatsApp logged out +15550001111" ||
		!strings.Contains((*alerts)[0]["body"], "401: logged out from another device") {
		t.Fatalf("logout notifications = %v", *alerts)
	}
	data, err := os.ReadFile(c.accountLog)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"logged out by WhatsApp", "account=15550001111:9@s.whatsapp.net",
		"reason=401: logged out from another device", "on_connect=false"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("account log %q lacks %q", data, want)
		}
	}
}
