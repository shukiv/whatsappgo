package whatsapp

import (
	"context"
	"net"
	"net/http"
	"sync/atomic"
	"time"

	"go.mau.fi/whatsmeow"
)

// maxReconnectErrors caps whatsmeow's wait between attempts to reconnect,
// which grows by 2 s after each failure: at 15 it stays at 30 s. A phone that
// was offline for an hour would otherwise wait minutes after its network
// came back.
const maxReconnectErrors = 15

// addressFamily dials WhatsApp's websocket, over IPv4 alone while ipv4 is set.
// A mobile carrier was seen to let the IPv6 connection open and then reset the
// handshake on it. Go's dialer falls back to IPv4 only when a connection
// cannot be opened, so every attempt went over IPv6 and failed the same way.
type addressFamily struct {
	ipv4 atomic.Bool
	dial func(ctx context.Context, network, address string) (net.Conn, error)
}

func newAddressFamily() *addressFamily {
	// The dialer Go's default transport uses.
	dialer := &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}
	return &addressFamily{dial: dialer.DialContext}
}

// client is the websocket's HTTP client: whatsmeow's own, with this dialer.
func (f *addressFamily) client() *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		if network == "tcp" && f.ipv4.Load() {
			network = "tcp4"
		}
		return f.dial(ctx, network, address)
	}
	return &http.Client{Transport: transport}
}

// failed is whatsmeow's hook after an attempt to reconnect fails: the next
// one goes over the other address family, and the wait stays bounded.
// whatsmeow calls it on the goroutine that reads the count.
func (f *addressFamily) failed(wa *whatsmeow.Client) func(error) bool {
	return func(error) bool {
		f.ipv4.Store(!f.ipv4.Load())
		if wa.AutoReconnectErrors > maxReconnectErrors {
			wa.AutoReconnectErrors = maxReconnectErrors
		}
		return true
	}
}
