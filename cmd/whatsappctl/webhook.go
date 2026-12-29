package main

// events --webhook follows wacli's sync --webhook: each event is POSTed as it
// arrives, signed with an HMAC when a secret is given, best effort and without
// retries.

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/shukiv/whatsappgo/internal/rpc"
)

const (
	webhookSecretEnv   = "WHATSAPPCTL_WEBHOOK_SECRET"
	webhookSignature   = "X-WhatsAppGo-Signature"
	webhookQueueLength = 256
	maxSecretBytes     = 64 << 10
)

type delivery struct {
	event string
	body  []byte
}

type webhook struct {
	url    string
	secret []byte
	client *http.Client
	queue  chan delivery
	done   chan struct{}
	log    io.Writer
}

func newWebhook(rawURL, secretFile, envSecret string, log io.Writer) (*webhook, error) {
	target, err := url.Parse(rawURL)
	if err != nil || (target.Scheme != "http" && target.Scheme != "https") || target.Host == "" {
		return nil, errors.New("events: --webhook must be an http:// or https:// URL")
	}
	if target.User != nil {
		// Anything in argv can be read by other local users through ps.
		return nil, errors.New("events: do not put credentials in the --webhook URL; sign with --webhook-secret-file instead")
	}
	secret, err := webhookSecret(secretFile, envSecret)
	if err != nil {
		return nil, err
	}
	if target.Scheme == "http" && !isLoopback(target.Hostname()) {
		fmt.Fprintln(log, "whatsappctl: warning: --webhook uses plain http, so message text crosses the network unencrypted")
	}
	return &webhook{
		url:    target.String(),
		secret: secret,
		client: &http.Client{
			Timeout:       15 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		queue: make(chan delivery, webhookQueueLength),
		done:  make(chan struct{}),
		log:   log,
	}, nil
}

func isLoopback(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// webhookSecret reads the signing secret. A file must be a private regular
// file of at most 64 KiB; one trailing newline is dropped, as editors add it.
func webhookSecret(path, env string) ([]byte, error) {
	if path != "" && env != "" {
		return nil, fmt.Errorf("events: use --webhook-secret-file or %s, not both", webhookSecretEnv)
	}
	if path == "" {
		return []byte(env), nil
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("events: open webhook secret: %w", err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, fmt.Errorf("events: open webhook secret: %w", err)
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("events: the webhook secret must be a regular file")
	}
	// Windows has no Unix permission bits to check.
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Errorf("events: other users can read the webhook secret; run chmod 600 %s", path)
	}
	raw, err := io.ReadAll(io.LimitReader(file, maxSecretBytes+1))
	if err != nil {
		return nil, fmt.Errorf("events: read webhook secret: %w", err)
	}
	if len(raw) > maxSecretBytes {
		return nil, errors.New("events: the webhook secret is larger than 64 KiB")
	}
	secret := string(raw)
	if strings.HasSuffix(secret, "\r\n") {
		secret = secret[:len(secret)-2]
	} else {
		secret = strings.TrimSuffix(secret, "\n")
	}
	if secret == "" {
		return nil, errors.New("events: the webhook secret file is empty")
	}
	return []byte(secret), nil
}

func signBody(secret, body []byte) string {
	mac := hmac.New(sha256.New, secret)
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

// enqueue never blocks the event stream: when the receiver falls behind, new
// events are dropped and said so on stderr.
func (w *webhook) enqueue(evt rpc.Event) error {
	body, err := json.Marshal(evt)
	if err != nil {
		return err
	}
	select {
	case w.queue <- delivery{event: evt.Event, body: body}:
	default:
		fmt.Fprintf(w.log, "whatsappctl: webhook is behind; dropped a %s event\n", evt.Event)
	}
	return nil
}

func (w *webhook) run(ctx context.Context) {
	defer close(w.done)
	for item := range w.queue {
		w.post(ctx, item)
	}
}

// stop waits for the queued events to be posted, or to fail at once when the
// context is already cancelled.
func (w *webhook) stop() {
	close(w.queue)
	<-w.done
}

func (w *webhook) post(ctx context.Context, item delivery) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, w.url, bytes.NewReader(item.body))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "whatsappctl/"+version)
	req.Header.Set("X-WhatsAppGo-Event", item.event)
	if len(w.secret) != 0 {
		req.Header.Set(webhookSignature, signBody(w.secret, item.body))
	}
	resp, err := w.client.Do(req)
	if err != nil {
		if ctx.Err() == nil {
			// url.Error repeats the URL, which can carry a token.
			var urlErr *url.Error
			if errors.As(err, &urlErr) {
				err = urlErr.Err
			}
			fmt.Fprintf(w.log, "whatsappctl: webhook delivery of a %s event failed: %v\n", item.event, err)
		}
		return
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	_ = resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		fmt.Fprintf(w.log, "whatsappctl: webhook answered %s to a %s event\n", resp.Status, item.event)
	}
}
