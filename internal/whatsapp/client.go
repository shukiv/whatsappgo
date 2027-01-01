package whatsapp

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	"image/png"
	"io"
	"log"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/skip2/go-qrcode"
	"golang.org/x/image/webp"
	"google.golang.org/protobuf/proto"
	_ "modernc.org/sqlite"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/appstate"
	"go.mau.fi/whatsmeow/proto/waE2E"
	waStore "go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/store/sqlstore"
	"go.mau.fi/whatsmeow/types"

	"github.com/shukiv/whatsappgo/internal/gateway"
	"github.com/shukiv/whatsappgo/internal/imagesafe"
	"github.com/shukiv/whatsappgo/internal/linkpreview"
	"github.com/shukiv/whatsappgo/internal/mediastore"
	"github.com/shukiv/whatsappgo/internal/model"
	"github.com/shukiv/whatsappgo/internal/notify"
	"github.com/shukiv/whatsappgo/internal/store"
)

type Client struct {
	wa        *whatsmeow.Client
	container *sqlstore.Container
	// accountLog keeps a line for each time this profile is linked or logged
	// out. The daemon's own output usually goes nowhere, and a logout that
	// WhatsApp decides on is otherwise forgotten the moment it happens.
	accountLog string
	store      *store.Store
	media      *mediastore.Store
	// baseCtx ends when the daemon shuts down, so background collection stops
	// with it rather than outliving the process's other work.
	baseCtx  context.Context
	notifier notify.Notifier
	mediaDir string

	mu              sync.RWMutex
	status          model.ConnectionStatus
	nextSub         uint64
	subs            map[uint64]func(gateway.Event)
	pairing         bool
	closed          bool
	historyRequests map[string]time.Time
	callAlerts      map[string]time.Time
	// Set while the post-connection sweep is running, so a reconnect does not
	// start a second one beside it.
	connectSweepRunning bool
	// The people whose last seen this device asked for most recently, so a
	// reconnect can ask again. presenceOverride stands in for the
	// WhatsApp client in tests.
	watchedPresence  []types.JID
	presenceOverride presenceWire
	// The reaction backfill outlives the sweep that started it, so a
	// reconnect must not set a second one going beside it: it would ask
	// WhatsApp for the same twenty-five pages again.
	reactionBackfilling atomic.Bool
	resolveLinkPreview  func(context.Context, string) (model.LinkPreview, error)
	mediaRetries        map[types.MessageID]*mediaRetryWaiter

	// These hooks keep the expired-media recovery path deterministic in tests.
	// Production clients leave them nil and use the whatsmeow methods below.
	downloadToFile         func(context.Context, whatsmeow.DownloadableMessage, whatsmeow.File) error
	requestMediaRetryPath  func(context.Context, model.Message, whatsmeow.DownloadableMessage) (string, error)
	downloadWithPathToFile func(context.Context, string, whatsmeow.DownloadableMessage, whatsmeow.File) error
	// downloadPathToFile is the lowest level of the three: it carries the
	// hashes and the key, which is what an attachment missing the hash of
	// its encrypted bytes needs rearranged for it.
	downloadPathToFile  mediaPathDownloader
	sendReactionMessage func(context.Context, types.JID, types.JID, types.MessageID, string) (whatsmeow.SendResponse, error)
	sendPeerMessage     func(context.Context, *waE2E.Message) (whatsmeow.SendResponse, error)
	// latestWAVersion asks WhatsApp Web which client version it serves now;
	// nil means whatsmeow.GetLatestVersion.
	latestWAVersion func(context.Context) (waStore.WAVersionContainer, error)
	// prepareClient adjusts each whatsmeow client before it is used. Tests
	// keep it off the network; production clients leave it nil.
	prepareClient func(*whatsmeow.Client)
	// family dials the websocket; it outlives a device renewed after logout.
	family        *addressFamily
	fetchAppState func(context.Context, appstate.WAPatchName, bool, bool) error
	sendAppState  func(context.Context, appstate.PatchInfo) error
	// lookupIdentity answers with a user's other address. It stands in for
	// whatsmeow's mapping table, which a test has no way to populate.
	lookupIdentity func(context.Context, types.JID) types.JID
	// lookupContact answers with the address book's entry for a user, in
	// place of whatsmeow's contact store, which a test cannot fill.
	lookupContact func(context.Context, types.JID) types.ContactInfo
	// The groups and channels this account belongs to, as WhatsApp reports
	// them. A test has no server to ask.
	fetchNewsletterMessages func(context.Context, types.JID, *whatsmeow.GetNewsletterMessagesParams) ([]*types.NewsletterMessage, error)
	newsletterInfo          func(context.Context, types.JID) (*types.NewsletterMetadata, error)
	sendChannelPost         func(context.Context, types.JID, *waE2E.Message) (whatsmeow.SendResponse, error)
	joinedGroups            func(context.Context) ([]*types.GroupInfo, error)
	groupInfo               func(context.Context, types.JID) (*types.GroupInfo, error)
	// downloadPath fetches a file WhatsApp names by its path alone, such as
	// a channel's picture.
	downloadPath func(context.Context, string) ([]byte, error)
	// userInfo stands in for WhatsApp's profile lookup.
	userInfo func(context.Context, []types.JID) (map[types.JID]types.UserInfo, error)
	// allContacts stands in for whatsmeow's address book.
	allContacts func(context.Context) (map[types.JID]types.ContactInfo, error)
}

func New(ctx context.Context, deviceDB, mediaDir string, st *store.Store, media *mediastore.Store, notifier notify.Notifier) (*Client, error) {
	if notifier == nil {
		notifier = notify.Noop{}
	}
	configureDeviceIdentity()
	db, err := sql.Open("sqlite", "file:"+deviceDB+"?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	logger := libraryLog()
	container := sqlstore.NewWithDB(db, "sqlite", logger.Sub("Database"))
	if err := container.Upgrade(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("upgrade device store: %w", err)
	}
	device, err := container.GetFirstDevice(ctx)
	if err != nil {
		container.Close()
		return nil, fmt.Errorf("load device: %w", err)
	}
	c := &Client{container: container, accountLog: filepath.Join(filepath.Dir(deviceDB), "account.log"), store: st, media: media, notifier: notifier, mediaDir: mediaDir, baseCtx: ctx, subs: make(map[uint64]func(gateway.Event)), historyRequests: make(map[string]time.Time), mediaRetries: make(map[types.MessageID]*mediaRetryWaiter), resolveLinkPreview: linkpreview.Resolve}
	c.useDevice(device)
	wa := c.wa
	if err := c.redactStoredViewOnce(ctx); err != nil {
		container.Close()
		return nil, fmt.Errorf("repair view-once metadata: %w", err)
	}
	c.status = model.ConnectionStatus{State: "disconnected", LoggedIn: wa.Store.ID != nil, LastChange: model.NowMillis()}
	if wa.Store.ID != nil {
		c.status.UserJID = wa.Store.ID.String()
		c.status.UserName = wa.Store.PushName
	}
	c.status.UserPhone, c.status.UserLID = ownPhone(c.status.UserJID), c.ownLID(c.status.UserJID)
	return c, nil
}

// useDevice puts a whatsmeow client for device in place. New does it once,
// and renewDeletedDevice again after WhatsApp logs the device out.
func (c *Client) useDevice(device *waStore.Device) {
	wa := whatsmeow.NewClient(device, libraryLog())
	// Required for the one-time call-history recovery sync. Without this,
	// whatsmeow intentionally suppresses generic app-state events on snapshots.
	wa.EmitAppStateEventsOnFullSync = true
	if c.family == nil {
		c.family = newAddressFamily()
	}
	wa.SetWebsocketHTTPClient(c.family.client())
	wa.AutoReconnectHook = c.family.failed(wa)
	wa.AddEventHandler(c.handleEvent)
	if c.prepareClient != nil {
		c.prepareClient(wa)
	}
	c.wa = wa
}

// renewDeletedDevice gives a profile that was logged out a new, unlinked
// device. whatsmeow deletes the device when WhatsApp logs it out, or when it
// is logged out from here, and refuses to use it after that ("invalid use of
// deleted device"). Without a new one the profile can only be linked again
// after the daemon restarts.
//
// shortcut: c.wa is read without a lock everywhere else. It is replaced only
// here, while the old device is logged out and disconnected, so nothing should
// be using it. Move c.wa behind an accessor if a race ever shows up.
func (c *Client) renewDeletedDevice() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.wa.Store.Deleted {
		return
	}
	c.wa.RemoveEventHandlers()
	c.wa.Disconnect()
	c.useDevice(c.container.NewDevice())
}

func (c *Client) Status() model.ConnectionStatus { c.mu.RLock(); defer c.mu.RUnlock(); return c.status }

func (c *Client) setStatus(change func(*model.ConnectionStatus)) {
	c.mu.Lock()
	change(&c.status)
	c.status.UserPhone, c.status.UserLID = ownPhone(c.status.UserJID), c.ownLID(c.status.UserJID)
	c.status.LastChange = model.NowMillis()
	snapshot := c.status
	c.mu.Unlock()
	c.emit(gateway.Event{Name: "connection.changed", Data: snapshot})
}

func (c *Client) Subscribe(fn func(gateway.Event)) func() {
	c.mu.Lock()
	c.nextSub++
	id := c.nextSub
	c.subs[id] = fn
	c.mu.Unlock()
	var once sync.Once
	return func() { once.Do(func() { c.mu.Lock(); delete(c.subs, id); c.mu.Unlock() }) }
}
func (c *Client) emit(evt gateway.Event) {
	// A live group message names its sender as a listed one does.
	if m, ok := evt.Data.(model.Message); ok && evt.Name == "message.upsert" {
		named := []model.Message{m}
		c.NameGroupSenders(context.Background(), named)
		evt.Data = named[0]
	}
	c.mu.RLock()
	fns := make([]func(gateway.Event), 0, len(c.subs))
	for _, fn := range c.subs {
		fns = append(fns, fn)
	}
	c.mu.RUnlock()
	for _, fn := range fns {
		fn(evt)
	}
}

func (c *Client) Connect(ctx context.Context) error {
	if c.wa.IsConnected() {
		return nil
	}
	// A logged-out profile has to be linked again. Trying to connect would
	// only replace "logged_out" and its reason with a less useful error.
	if c.wa.Store.Deleted {
		return errors.New("this profile was logged out; link it again")
	}
	c.setStatus(func(s *model.ConnectionStatus) { s.State = "connecting"; s.LastError = "" })
	c.refreshWAVersion(ctx)
	return c.connectNow(ctx)
}

func (c *Client) connectNow(ctx context.Context) error {
	// A linked device's first connection that fails, as on a phone that has
	// just changed networks, is tried again in the background like a dropped
	// one; without this whatsmeow gave up after one attempt and nothing
	// arrived. Not while pairing: whatsmeow would not retry an unlinked
	// device, and the failure would go unreported.
	c.wa.InitialAutoReconnect = c.wa.Store.ID != nil
	if err := c.wa.Connect(); err != nil {
		c.setStatus(func(s *model.ConnectionStatus) { s.State = "error"; s.LastError = err.Error() })
		return err
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	default:
		return nil
	}
}

// pairingLifetime is the context the code exchange runs under. It must not be
// the request's. A client that asks to pair and then closes its connection -
// the command line does, and so does the MCP server - would otherwise have the
// code channel cancelled the moment its request was answered, and no code
// would ever be drawn. Pairing belongs to the daemon, and ends when the daemon
// does.
func (c *Client) pairingLifetime() context.Context {
	if c.baseCtx != nil {
		return c.baseCtx
	}
	return context.Background()
}

func (c *Client) StartPairing(ctx context.Context) error {
	c.renewDeletedDevice()
	c.mu.Lock()
	if c.pairing {
		c.mu.Unlock()
		return errors.New("pairing is already in progress")
	}
	if c.wa.Store.ID != nil {
		c.mu.Unlock()
		return errors.New("this account is already paired")
	}
	c.pairing = true
	c.mu.Unlock()
	if c.wa.IsConnected() {
		c.wa.Disconnect()
	}
	lifetime := c.pairingLifetime()
	qrChan, err := c.wa.GetQRChannel(lifetime)
	if err != nil {
		c.mu.Lock()
		c.pairing = false
		c.mu.Unlock()
		return err
	}
	if err := c.Connect(ctx); err != nil {
		c.mu.Lock()
		c.pairing = false
		c.mu.Unlock()
		return err
	}
	c.setStatus(func(s *model.ConnectionStatus) { s.State = "pairing" })
	go c.consumeQR(lifetime, qrChan)
	return nil
}

func (c *Client) consumeQR(ctx context.Context, ch <-chan whatsmeow.QRChannelItem) {
	defer func() { c.mu.Lock(); c.pairing = false; c.mu.Unlock() }()
	for {
		select {
		case <-ctx.Done():
			return
		case item, ok := <-ch:
			if !ok {
				return
			}
			// A daemon on its way down has nowhere to put these. The select
			// above chooses at random when a code and the shutdown are both
			// ready, so the shutdown is checked here as well: without this,
			// whether a stopped exchange reports is a coin toss.
			if ctx.Err() != nil {
				return
			}
			if item.Event == whatsmeow.QRChannelEventCode {
				png, err := qrcode.Encode(item.Code, qrcode.Medium, 384)
				if err != nil {
					c.emit(gateway.Event{Name: "pairing.error", Data: map[string]string{"message": err.Error()}})
					continue
				}
				c.emit(gateway.Event{Name: "pairing.qr", Data: map[string]any{"code": item.Code, "png_base64": base64.StdEncoding.EncodeToString(png), "expires_in": int(item.Timeout.Seconds())}})
			} else if item.Event == "success" {
				c.emit(gateway.Event{Name: "pairing.success"})
				return
			} else if item.Error != nil {
				c.emit(gateway.Event{Name: "pairing.error", Data: map[string]string{"message": item.Error.Error()}})
				return
			} else {
				c.emit(gateway.Event{Name: "pairing.state", Data: map[string]string{"state": item.Event}})
			}
		}
	}
}

func (c *Client) PairPhone(ctx context.Context, phone string) (string, error) {
	c.renewDeletedDevice()
	if c.wa.Store.ID != nil {
		return "", errors.New("this account is already paired")
	}
	if !c.wa.IsConnected() {
		lifetime := c.pairingLifetime()
		qrChan, err := c.wa.GetQRChannel(lifetime)
		if err != nil {
			return "", err
		}
		if err := c.Connect(ctx); err != nil {
			return "", err
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(15 * time.Second):
			return "", errors.New("timed out preparing phone pairing")
		case <-qrChan:
		}
		// The code is typed on the phone long after this call is answered, so
		// the channel keeps being read until it says what happened. Nobody
		// reading it would leave the account in pairing with no way to learn
		// that the phone accepted or refused.
		c.mu.Lock()
		c.pairing = true
		c.mu.Unlock()
		go c.consumeQR(lifetime, qrChan)
	}
	code, err := c.wa.PairPhone(ctx, phone, true, whatsmeow.PairClientChrome, "Chrome (Linux)")
	if err == nil {
		c.setStatus(func(s *model.ConnectionStatus) { s.State = "pairing" })
	}
	return code, err
}

// recordAccount appends a dated line to the profile's account log. A profile
// is linked or logged out a few times a year, so the file is never trimmed.
func (c *Client) recordAccount(format string, args ...any) {
	message := fmt.Sprintf(format, args...)
	log.Print(message)
	if c.accountLog == "" {
		return
	}
	f, err := os.OpenFile(c.accountLog, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		log.Printf("account log: %v", err)
		return
	}
	defer f.Close()
	if _, err := fmt.Fprintln(f, time.Now().Format(time.RFC3339), message); err != nil {
		log.Printf("account log: %v", err)
	}
}

func (c *Client) Disconnect() {
	c.wa.Disconnect()
	c.setStatus(func(s *model.ConnectionStatus) { s.State = "disconnected"; s.Connected = false })
}

func (c *Client) Logout(ctx context.Context) error {
	account := c.Status().UserJID
	if err := c.wa.Logout(ctx); err != nil {
		return err
	}
	c.recordAccount("logged out from here: account=%s", account)
	c.setStatus(func(s *model.ConnectionStatus) {
		*s = model.ConnectionStatus{State: "logged_out", LastChange: model.NowMillis()}
	})
	return nil
}

// chatAddress is where a chat is: a person's is at their address, not one of
// their devices', which whatsmeow refuses to send to. Messages stored before
// the writer's address lost its device part still name one.
func chatAddress(chat types.JID) types.JID {
	if chat.Device != 0 && (chat.Server == types.DefaultUserServer || chat.Server == types.HiddenUserServer) {
		return chat.ToNonAD()
	}
	return chat
}

func (c *Client) SendText(ctx context.Context, req gateway.TextRequest) (model.Message, error) {
	chat, err := types.ParseJID(req.ChatJID)
	if err != nil {
		return model.Message{}, err
	}
	chat = chatAddress(chat)
	req.ChatJID = chat.String()
	req.Mentions, err = model.NormalizeMentions(req.ChatJID, req.Text, req.Mentions)
	if err != nil {
		return model.Message{}, err
	}
	quoteChatJID := req.ReplyChatJID
	if quoteChatJID == "" {
		quoteChatJID = req.ChatJID
	}
	quote := c.replyContextIn(ctx, req.ChatJID, quoteChatJID, req.ReplyTo)
	if quote == nil {
		req.ReplyTo = ""
	}
	if quote != nil && quoteChatJID != req.ChatJID {
		// A reply to another chat's message (a group's, privately, or a
		// status) says which chat it quotes.
		quote.RemoteJID = proto.String(quoteChatJID)
	}
	payload := textMessagePayload(req, quote)
	c.stampExpiration(ctx, chat, payload)
	resp, err := c.wa.SendMessage(ctx, chat, payload)
	if err != nil {
		return model.Message{}, err
	}
	result := model.Message{ID: string(resp.ID), ChatJID: chat.String(), SenderJID: c.selfJID(), Timestamp: resp.Timestamp.UnixMilli(), Kind: "text", Body: req.Text, FromMe: true, Status: "sent", ReplyTo: req.ReplyTo, LinkURL: req.Preview.URL, LinkTitle: req.Preview.Title, LinkDescription: req.Preview.Description}
	result.Mentions = req.Mentions
	// A reply sent from here describes what it answers, the same way a
	// received one does; without this the reader's own reply is the one bubble
	// with nothing above it.
	result = c.withReplyPreview(ctx, result)
	if quote != nil && quoteChatJID != req.ChatJID && result.ReplyPreview == "" {
		// The quoted message is in another chat: the reply shows the copy
		// it carries, as a received one does.
		withQuotedCopy(&result, quote)
		result.ReplyChatJID = quoteChatJID
	}
	return c.withCachedOutgoingLinkPreview(result, req.Preview), nil
}

// withQuotedCopy fills a reply's preview from the copy of the quoted message
// its context carries.
func withQuotedCopy(m *model.Message, quote *waE2E.ContextInfo) {
	m.ReplyPreview = quotedPreview(quote.GetQuotedMessage())
	m.ReplyViewOnce = isViewOnce(quote.GetQuotedMessage())
	if participant := quote.GetParticipant(); participant != "" {
		m.ReplySender = displayJID(participant)
		if jid, err := types.ParseJID(participant); err == nil {
			m.ReplySenderJID = jid.ToNonAD().String()
		}
	}
}

// historyRequestWindow is how long one page request suppresses an identical
// one. It also bounds how long the dedup record is worth keeping.
const historyRequestWindow = 30 * time.Second

// ErrHistoryRequestInFlight reports that an identical page was already
// requested and its answer has not arrived yet.
var ErrHistoryRequestInFlight = errors.New("a history page for this anchor was already requested")

func (c *Client) RequestHistory(ctx context.Context, chatJID string, count int) error {
	oldest, err := c.store.OldestMessage(ctx, chatJID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return errors.New("no local message is available to anchor history sync")
		}
		return err
	}
	return c.requestHistoryFrom(ctx, oldest, count, "older")
}

// RefreshHistory asks for the recent page again. This repairs delivery states
// that were stored before history status import existed, without guessing that
// a sent message was read: WhatsApp remains the source of truth.
func (c *Client) RefreshHistory(ctx context.Context, chatJID string, count int) error {
	newest, err := c.store.NewestMessage(ctx, chatJID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return errors.New("no local message is available to anchor history refresh")
		}
		return err
	}
	return c.requestHistoryFrom(ctx, newest, count, "refresh")
}

func (c *Client) requestHistoryFrom(ctx context.Context, anchor model.Message, count int, purpose string) error {
	chat, err := types.ParseJID(anchor.ChatJID)
	if err != nil {
		return err
	}
	sender, err := types.ParseJID(anchor.SenderJID)
	if err != nil || sender.IsEmpty() {
		if anchor.FromMe {
			sender, err = types.ParseJID(c.selfJID())
		} else {
			sender, err = chat, nil
		}
		if err != nil {
			return err
		}
	}
	if count <= 0 || count > 200 {
		count = 50
	}
	boundary := purpose + ":" + chat.String() + ":" + anchor.ID
	c.mu.Lock()
	if requestedAt, ok := c.historyRequests[boundary]; ok && time.Since(requestedAt) < historyRequestWindow {
		c.mu.Unlock()
		// Someone else asked for this exact page moments ago. Saying so lets
		// the caller wait for that answer instead of mistaking the silence
		// for "this conversation has no more history".
		return ErrHistoryRequestInFlight
	}
	// Entries older than the window can never suppress anything again, so they
	// are dropped here rather than accumulating for the life of the daemon.
	for key, requestedAt := range c.historyRequests {
		if time.Since(requestedAt) >= historyRequestWindow {
			delete(c.historyRequests, key)
		}
	}
	c.historyRequests[boundary] = time.Now()
	c.mu.Unlock()
	info := &types.MessageInfo{
		MessageSource: types.MessageSource{Chat: chat, Sender: sender, IsFromMe: anchor.FromMe, IsGroup: chat.Server == types.GroupServer},
		ID:            types.MessageID(anchor.ID),
		Timestamp:     time.UnixMilli(anchor.Timestamp),
	}
	_, err = c.wa.SendPeerMessage(ctx, c.wa.BuildHistorySyncRequest(info, count))
	if err != nil {
		c.mu.Lock()
		delete(c.historyRequests, boundary)
		c.mu.Unlock()
	}
	return err
}

// DownloadMedia fetches an attachment somebody is waiting for. That is what
// entitles it to ask the phone for an attachment WhatsApp no longer serves.
func (c *Client) DownloadMedia(ctx context.Context, chatJID, messageID string) (model.Message, error) {
	return c.fetchStoredMedia(ctx, chatJID, messageID, true, true)
}

// collectStoredMedia fetches an attachment for the background sweep. It asks
// the phone only when askPhone says so.
//
// The sweep walks the whole history and begins again once it reaches the end,
// so an attachment WhatsApp no longer serves is reached on every pass. Asking
// the phone for each of those came to thousands of requests a day: 7717 in one
// eight-hour log, 1716 of them for a single conversation. So the sweep decides
// per attachment, and asks for each at most once ever (collectMedia).
func (c *Client) collectStoredMedia(ctx context.Context, chatJID, messageID string, askPhone bool) (model.Message, error) {
	return c.fetchStoredMedia(ctx, chatJID, messageID, false, askPhone)
}

// fetchStoredMedia brings one attachment onto this computer. askPhone allows a
// media retry when WhatsApp no longer serves it; someoneWaiting also allows
// asking the phone to send a message that has nothing stored at all.
func (c *Client) fetchStoredMedia(ctx context.Context, chatJID, messageID string, someoneWaiting, askPhone bool) (model.Message, error) {
	msg, err := c.store.GetMessage(ctx, chatJID, messageID)
	if err != nil {
		return model.Message{}, err
	}
	if msg.Kind == "view_once" {
		return model.Message{}, errors.New("view-once messages can only be opened on your phone")
	}
	if msg.MediaPath != "" {
		if _, statErr := os.Stat(msg.MediaPath); statErr == nil {
			converted := c.withDisplayableSticker(msg)
			if converted.MediaPath != msg.MediaPath {
				_ = c.store.UpsertMessage(ctx, converted, "", false)
			}
			return converted, nil
		}
	}
	// The attachment database is the durable copy. Clearing the media cache
	// therefore loses nothing: the file is written back from storage instead of
	// being fetched from WhatsApp again, which may no longer be possible.
	if c.media != nil {
		path := c.cachePath(msg)
		identities, err := c.store.ChatIdentityJIDs(ctx, msg.ChatJID)
		if err != nil {
			return model.Message{}, err
		}
		for _, identity := range identities {
			restored, restoreErr := c.media.Materialise(ctx, identity, msg.ID, path)
			if restoreErr != nil {
				return model.Message{}, restoreErr
			}
			if !restored {
				continue
			}
			msg.MediaPath = path
			if info, statErr := os.Stat(path); statErr == nil {
				msg.MediaSize = info.Size()
			}
			msg = c.withDisplayableSticker(msg)
			if err := c.store.UpsertMessage(ctx, msg, "", false); err != nil {
				return model.Message{}, err
			}
			c.emit(gateway.Event{Name: "message.upsert", Data: msg})
			return msg, nil
		}
	}
	payload, available, err := c.store.MediaPayload(ctx, chatJID, messageID)
	if err != nil {
		return model.Message{}, err
	}
	if available {
		var raw waE2E.Message
		if err := proto.Unmarshal(payload, &raw); err != nil {
			return model.Message{}, err
		}
		downloadable := downloadableFromMessage(&raw)
		if downloadable == nil {
			return model.Message{}, errors.New("stored message does not contain downloadable media")
		}
		return c.downloadMedia(ctx, msg, downloadable, &raw, askPhone)
	}
	if !someoneWaiting {
		// Nothing is stored for this message and nobody is waiting for it.
		// Asking the phone to send it again belongs to an explicit request,
		// not to a sweep that reaches this message again on its next pass.
		return model.Message{}, errors.New("this attachment is not stored on this computer")
	}
	chat, err := types.ParseJID(chatJID)
	if err != nil {
		return model.Message{}, err
	}
	sender, err := types.ParseJID(msg.SenderJID)
	if err != nil || sender.IsEmpty() {
		if msg.FromMe {
			sender, err = types.ParseJID(c.selfJID())
		} else {
			sender, err = chat, nil
		}
		if err != nil {
			return model.Message{}, err
		}
	}
	_, err = c.wa.SendPeerMessage(ctx, c.wa.BuildUnavailableMessageRequest(chat, sender, messageID))
	return msg, err
}

// SetChannelFollowed follows or leaves a channel. WhatsApp calls these
// newsletters on the wire.
func (c *Client) SetChannelFollowed(ctx context.Context, channelJID string, followed bool) error {
	target, err := types.ParseJID(channelJID)
	if err != nil {
		return err
	}
	if followed {
		err = c.wa.FollowNewsletter(ctx, target)
	} else {
		err = c.wa.UnfollowNewsletter(ctx, target)
	}
	if err != nil {
		return err
	}
	c.emit(gateway.Event{Name: "channel.updated", Data: map[string]any{"jid": channelJID, "followed": followed}})
	return nil
}

// SetChannelMuted mutes or unmutes a channel's updates.
func (c *Client) SetChannelMuted(ctx context.Context, channelJID string, muted bool) error {
	target, err := types.ParseJID(channelJID)
	if err != nil {
		return err
	}
	if err := c.wa.NewsletterToggleMute(ctx, target, muted); err != nil {
		return err
	}
	c.emit(gateway.Event{Name: "channel.updated", Data: map[string]any{"jid": channelJID, "muted": muted}})
	return nil
}

func (c *Client) ListChannels(ctx context.Context) ([]model.Channel, error) {
	items, err := c.wa.GetSubscribedNewsletters(ctx)
	if err != nil {
		return nil, err
	}
	result := make([]model.Channel, 0, len(items))
	for _, item := range items {
		if item == nil {
			continue
		}
		channel := model.Channel{
			JID:             item.ID.String(),
			Name:            item.ThreadMeta.Name.Text,
			Description:     item.ThreadMeta.Description.Text,
			SubscriberCount: item.ThreadMeta.SubscriberCount,
			Verified:        item.ThreadMeta.VerificationState == types.NewsletterVerificationStateVerified,
		}
		if item.ViewerMeta != nil {
			channel.Muted = item.ViewerMeta.Mute == types.NewsletterMuteOn
			channel.Role = string(item.ViewerMeta.Role)
		}
		picture := item.ThreadMeta.Preview
		if picture.DirectPath == "" && item.ThreadMeta.Picture != nil {
			picture = *item.ThreadMeta.Picture
		}
		channel.AvatarPath = c.channelPicture(ctx, item.ID, picture)
		result = append(result, channel)
	}
	return result, nil
}

// channelPicture keeps a channel's picture beside the contacts' and fetches
// it again only when WhatsApp names a different one. The profile-picture
// query that serves people has no answer for a channel; its listing carries
// the picture's path instead. An empty answer leaves the letter avatar.
func (c *Client) channelPicture(ctx context.Context, jid types.JID, picture types.ProfilePictureInfo) string {
	if c.mediaDir == "" || !strings.HasPrefix(picture.DirectPath, "/") {
		return ""
	}
	dir := filepath.Join(c.mediaDir, "avatars")
	path := filepath.Join(dir, safeName(jid.String())+".jpg")
	idPath := path + ".channel-id"
	if known, err := os.ReadFile(idPath); err == nil && strings.TrimSpace(string(known)) == picture.ID {
		if rounded, err := roundedAvatar(path); err == nil {
			return rounded
		}
	}
	download := c.downloadPath
	if download == nil {
		if c.wa == nil {
			return ""
		}
		download = c.wa.DownloadMediaWithOnlyPath
	}
	data, err := download(ctx, picture.DirectPath)
	if err != nil || len(data) == 0 || len(data) > 8*1024*1024 {
		return ""
	}
	if imagesafe.EnsureDecodable(data, imagesafe.MaxThumbnailPixels) != nil {
		return ""
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return ""
	}
	tmp, err := os.CreateTemp(dir, "avatar-*")
	if err != nil {
		return ""
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	_, writeErr := tmp.Write(data)
	closeErr := tmp.Close()
	if writeErr != nil || closeErr != nil || os.Chmod(tmpName, 0o600) != nil || os.Rename(tmpName, path) != nil {
		return ""
	}
	_ = os.WriteFile(idPath, []byte(picture.ID+"\n"), 0o600)
	rounded, err := roundedAvatar(path)
	if err != nil {
		return ""
	}
	return rounded
}

func (c *Client) ListCommunities(ctx context.Context) ([]model.Community, error) {
	list := c.joinedGroups
	if list == nil {
		if c.wa == nil {
			return nil, errors.New("WhatsApp is disconnected")
		}
		list = c.wa.GetJoinedGroups
	}
	groups, err := list(ctx)
	if err != nil {
		return nil, err
	}
	result := make([]model.Community, 0)
	seen := make(map[string]bool)
	// The communities this account belongs to in its own right.
	for _, group := range groups {
		if group == nil || !group.IsParent || seen[group.JID.String()] {
			continue
		}
		seen[group.JID.String()] = true
		result = append(result, model.Community{
			JID:              group.JID.String(),
			Name:             group.Name,
			Description:      group.Topic,
			ParticipantCount: group.ParticipantCount,
		})
	}
	// And the ones it belongs to only through a group. Being in a community's
	// group is how most people are in a community at all, and listing only the
	// first kind left this page empty for them.
	for _, group := range groups {
		if group == nil || group.LinkedParentJID.IsEmpty() || seen[group.LinkedParentJID.String()] {
			continue
		}
		seen[group.LinkedParentJID.String()] = true
		community := model.Community{JID: group.LinkedParentJID.String()}
		if info := c.lookUpGroup(ctx, group.LinkedParentJID); info != nil {
			community.Name = info.Name
			community.Description = info.Topic
			community.ParticipantCount = info.ParticipantCount
		}
		if strings.TrimSpace(community.Name) == "" {
			// A community whose name cannot be read is still a community this
			// account is in, and hiding it is the empty page again.
			community.Name = displayJID(community.JID)
		}
		result = append(result, community)
	}
	return result, nil
}

// lookUpGroup reads one group's details, or answers nil when they cannot be
// read. The community a group is linked to is named nowhere else: the group
// carries only its address.
func (c *Client) lookUpGroup(ctx context.Context, jid types.JID) *types.GroupInfo {
	read := c.groupInfo
	if read == nil {
		if c.wa == nil {
			return nil
		}
		read = c.wa.GetGroupInfo
	}
	info, err := read(ctx, jid)
	if err != nil {
		return nil
	}
	return info
}

func (c *Client) SendMedia(ctx context.Context, req gateway.MediaRequest) (model.Message, error) {
	if c.wa == nil || !c.wa.IsConnected() {
		return model.Message{}, errors.New("WhatsApp is disconnected")
	}
	chat, err := types.ParseJID(req.ChatJID)
	if err != nil {
		return model.Message{}, err
	}
	f, err := os.Open(req.Path)
	if err != nil {
		return model.Message{}, err
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil {
		return model.Message{}, err
	}
	if stat.Size() > 2*1024*1024*1024 {
		return model.Message{}, errors.New("file exceeds 2 GiB limit")
	}
	mimeType := detectMIME(f, req.Path)
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return model.Message{}, err
	}
	kind, mediaType := classifyMedia(mimeType, req.Document)
	var voice voiceNote
	if req.Voice {
		if kind != "audio" {
			return model.Message{}, errVoiceNotOpus
		}
		if voice, err = readVoiceNote(f); err != nil {
			return model.Message{}, err
		}
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return model.Message{}, err
		}
		mimeType = voiceNoteMIME
	}
	var stickerWidth, stickerHeight uint32
	var animatedSticker bool
	if req.GIF {
		if kind != "video" || req.Sticker || mimeType != "video/mp4" || stat.Size() > 16<<20 {
			return model.Message{}, errors.New("GIFs must be MP4 animations up to 16 MiB")
		}
	}
	if req.Sticker {
		if mimeType != "image/webp" || stat.Size() > maxStickerBytes {
			return model.Message{}, errors.New("stickers must be WebP files up to 1 MiB")
		}
		cfg, err := webp.DecodeConfig(f)
		if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 512 || cfg.Height > 512 {
			return model.Message{}, errors.New("sticker dimensions must fit within 512 by 512 pixels")
		}
		stickerWidth, stickerHeight = uint32(cfg.Width), uint32(cfg.Height)
		_, _ = f.Seek(0, io.SeekStart)
		header := make([]byte, 21)
		if _, err := io.ReadFull(f, header); err == nil {
			animatedSticker = string(header[12:16]) == "VP8X" && header[20]&2 != 0
		}
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return model.Message{}, err
		}
		kind, mediaType = "sticker", whatsmeow.MediaImage
		req.Caption = ""
	}
	tmp, err := os.CreateTemp(c.mediaDir, "upload-*")
	if err != nil {
		return model.Message{}, err
	}
	tmpName := tmp.Name()
	defer func() { tmp.Close(); os.Remove(tmpName) }()
	upload, err := c.wa.UploadReader(ctx, f, tmp, mediaType)
	if err != nil {
		return model.Message{}, err
	}
	contextInfo := c.replyContext(ctx, req.ChatJID, req.ReplyTo)
	if req.ForwardingScore > 0 {
		if contextInfo == nil {
			contextInfo = &waE2E.ContextInfo{}
		}
		contextInfo.IsForwarded = proto.Bool(true)
		contextInfo.ForwardingScore = proto.Uint32(uint32(req.ForwardingScore))
	}
	payload := buildMediaPayload(kind, mimeType, filepath.Base(req.Path), req.Caption, upload, contextInfo, req.Voice)
	if req.GIF {
		payload.VideoMessage.GifPlayback = proto.Bool(true)
	}
	duration := 0
	var waveform []int
	if req.Voice {
		payload.AudioMessage.Seconds = proto.Uint32(voice.Seconds)
		payload.AudioMessage.Waveform = voice.Waveform
		duration = int(voice.Seconds)
		for _, bar := range voice.Waveform {
			waveform = append(waveform, int(bar))
		}
	}
	if payload.VideoMessage != nil {
		applyVideoPreview(payload.VideoMessage, req.Video)
		duration = int(payload.VideoMessage.GetSeconds())
	}
	if req.Sticker {
		payload.StickerMessage.Width = &stickerWidth
		payload.StickerMessage.Height = &stickerHeight
		payload.StickerMessage.IsAnimated = &animatedSticker
	}
	c.stampExpiration(ctx, chat, payload)
	resp, err := c.wa.SendMessage(ctx, chat, payload)
	if err != nil {
		return model.Message{}, err
	}
	localPath := req.Path
	if cached, err := c.cacheOutgoing(req.Path, chat.String(), string(resp.ID), kind); err == nil {
		localPath = cached
	}
	if c.media != nil {
		info := mediastore.Info{MIME: mimeType, Name: filepath.Base(req.Path), Size: stat.Size()}
		if err := c.media.PutFile(ctx, chat.String(), string(resp.ID), info, localPath); err != nil {
			c.emit(gateway.Event{Name: "daemon.error", Data: map[string]string{"message": "store sent attachment: " + err.Error()}})
		}
	}
	sent := model.Message{ID: string(resp.ID), ChatJID: chat.String(), SenderJID: c.selfJID(), Timestamp: resp.Timestamp.UnixMilli(), Kind: kind, Body: req.Caption, FromMe: true, Status: "sent", ReplyTo: req.ReplyTo, MediaMIME: mimeType, MediaName: filepath.Base(req.Path), MediaPath: localPath, MediaSize: stat.Size(), MediaDuration: duration, AudioWaveform: waveform, ForwardingScore: req.ForwardingScore, GIFPlayback: req.GIF}
	// The still sent with a video is kept here too, as a received one is: the
	// device that sent the video otherwise drew it as an empty box.
	return c.withReplyPreview(ctx, c.withCachedThumbnail(sent, payload)), nil
}

// applyVideoPreview adds what a phone shows of a video before downloading it:
// a still, the length and the picture size. WhatsApp's own apps always send
// them; a video without them is a grey box with no length on the phone.
func applyVideoPreview(video *waE2E.VideoMessage, preview gateway.VideoPreview) {
	if len(preview.Thumbnail) > 0 {
		video.JPEGThumbnail = preview.Thumbnail
	}
	if preview.Seconds > 0 {
		video.Seconds = proto.Uint32(uint32(preview.Seconds))
	}
	if preview.Width > 0 && preview.Height > 0 {
		video.Width = proto.Uint32(uint32(preview.Width))
		video.Height = proto.Uint32(uint32(preview.Height))
	}
}

func (c *Client) cacheOutgoing(sourcePath, chatJID, messageID, kind string) (string, error) {
	source, err := os.Open(sourcePath)
	if err != nil {
		return "", err
	}
	defer source.Close()
	dir := filepath.Join(c.mediaDir, "sent", kind)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	targetPath := filepath.Join(dir, safeName(chatJID+"-"+messageID)+filepath.Ext(sourcePath))
	tmp, err := os.CreateTemp(dir, "copy-*")
	if err != nil {
		return "", err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := io.Copy(tmp, source); err != nil {
		tmp.Close()
		return "", err
	}
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := os.Rename(tmpName, targetPath); err != nil {
		return "", err
	}
	return targetPath, nil
}

func (c *Client) SendReaction(ctx context.Context, chatJID, messageID, senderJID, emoji string) error {
	chat, err := types.ParseJID(chatJID)
	if err != nil {
		return err
	}
	sender := types.EmptyJID
	if senderJID != "" {
		sender, err = types.ParseJID(senderJID)
		if err != nil {
			return err
		}
	}
	var resp whatsmeow.SendResponse
	if c.sendReactionMessage != nil {
		resp, err = c.sendReactionMessage(ctx, chat, sender, types.MessageID(messageID), emoji)
	} else {
		resp, err = c.wa.SendMessage(ctx, chat, c.wa.BuildReaction(chat, sender, types.MessageID(messageID), emoji))
	}
	if err != nil {
		return err
	}
	timestamp := resp.Timestamp.UnixMilli()
	if resp.Timestamp.IsZero() {
		timestamp = time.Now().UnixMilli()
	}
	return c.recordReaction(ctx, model.Reaction{
		ChatJID: chat.String(), MessageID: messageID,
		SenderJID: c.reactionSenderJID(resp.Sender, true),
		Emoji:     emoji, Timestamp: timestamp,
	})
}

func (c *Client) reactionSenderJID(sender types.JID, fromMe bool) string {
	if fromMe && c.wa != nil && c.wa.Store != nil && c.wa.Store.ID != nil {
		sender = *c.wa.Store.ID
	}
	return sender.ToNonAD().String()
}

func (c *Client) recordReaction(ctx context.Context, reaction model.Reaction) error {
	if err := c.store.UpsertReaction(ctx, reaction); err != nil {
		return err
	}
	c.emit(gateway.Event{Name: "message.reaction", Data: reaction})
	return nil
}

func (c *Client) PinMessage(ctx context.Context, chatJID, messageID, senderJID string, duration time.Duration) error {
	if duration != 24*time.Hour && duration != 7*24*time.Hour && duration != 30*24*time.Hour {
		return errors.New("pin duration must be 24 hours, 7 days, or 30 days")
	}
	return c.sendMessagePin(ctx, chatJID, messageID, senderJID, duration, true)
}

func (c *Client) UnpinMessage(ctx context.Context, chatJID, messageID, senderJID string) error {
	return c.sendMessagePin(ctx, chatJID, messageID, senderJID, 0, false)
}

func (c *Client) sendMessagePin(ctx context.Context, chatJID, messageID, senderJID string, duration time.Duration, pinned bool) error {
	chat, err := types.ParseJID(chatJID)
	if err != nil {
		return err
	}
	sender := types.EmptyJID
	if senderJID != "" {
		sender, err = types.ParseJID(senderJID)
		if err != nil {
			return err
		}
	}
	action := waE2E.PinInChatMessage_UNPIN_FOR_ALL
	if pinned {
		action = waE2E.PinInChatMessage_PIN_FOR_ALL
	}
	now := time.Now()
	message := &waE2E.Message{
		MessageContextInfo: &waE2E.MessageContextInfo{MessageAddOnDurationInSecs: proto.Uint32(uint32(duration / time.Second))},
		PinInChatMessage: &waE2E.PinInChatMessage{
			Key:  c.wa.BuildMessageKey(chat, sender, types.MessageID(messageID)),
			Type: action.Enum(), SenderTimestampMS: proto.Int64(now.UnixMilli()),
		},
		EventMessage: &waE2E.EventMessage{},
	}
	if _, err = c.wa.SendMessage(ctx, chat, message); err != nil {
		return err
	}
	if pinned {
		err = c.store.SetMessagePinned(ctx, chatJID, messageID, now.Add(duration).UnixMilli())
	} else {
		err = c.store.ClearMessagePin(ctx, chatJID)
	}
	if err == nil {
		c.emit(gateway.Event{Name: "message.pinned", Data: map[string]any{
			"chat_jid": chatJID, "message_id": messageID, "pinned": pinned,
		}})
	}
	return err
}

func (c *Client) EditText(ctx context.Context, chatJID, messageID, text string) error {
	chat, err := types.ParseJID(chatJID)
	if err != nil {
		return err
	}
	_, err = c.wa.SendMessage(ctx, chat, c.wa.BuildEdit(chat, types.MessageID(messageID), &waE2E.Message{Conversation: proto.String(text)}))
	return err
}

func (c *Client) DeleteMessage(ctx context.Context, chatJID, messageID, senderJID string) error {
	chat, err := types.ParseJID(chatJID)
	if err != nil {
		return err
	}
	sender := types.EmptyJID
	if senderJID != "" {
		sender, err = types.ParseJID(senderJID)
		if err != nil {
			return err
		}
	}
	_, err = c.wa.SendMessage(ctx, chat, c.wa.BuildRevoke(chat, sender, types.MessageID(messageID)))
	return err
}

func (c *Client) ResolvePhone(ctx context.Context, phone string) (model.Chat, error) {
	results, err := c.wa.IsOnWhatsApp(ctx, []string{phone})
	if err != nil {
		return model.Chat{}, err
	}
	for _, result := range results {
		if !result.IsIn {
			continue
		}
		title := result.JID.User
		if info, err := c.wa.Store.Contacts.GetContact(ctx, result.JID); err == nil {
			title = firstNonEmpty(info.FullName, info.FirstName, info.PushName, info.BusinessName, title)
		}
		return model.Chat{JID: result.JID.String(), Title: title}, nil
	}
	return model.Chat{}, errors.New("that phone number is not registered on WhatsApp")
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func (c *Client) FetchAvatar(ctx context.Context, jidString string) (string, error) {
	return c.fetchAvatar(ctx, jidString, false)
}

func (c *Client) RefreshAvatar(ctx context.Context, jidString string) (string, error) {
	return c.fetchAvatar(ctx, jidString, true)
}

// avatarSubject names whose picture is being asked for. A picture belongs to a
// person, not to one of their phones: asking for 100000000000077:17@lid is
// answered with "400: bad-request", which the window then drew in red across
// the conversation. Status senders arrive with the device still on them, so it
// is dropped here rather than at each of the places that ask.
func avatarSubject(jidString string) (types.JID, error) {
	jid, err := types.ParseJID(jidString)
	if err != nil {
		return types.JID{}, err
	}
	return jid.ToNonAD(), nil
}

func (c *Client) fetchAvatar(ctx context.Context, jidString string, refresh bool) (string, error) {
	jid, err := avatarSubject(jidString)
	if err != nil {
		return "", err
	}
	dir := filepath.Join(c.mediaDir, "avatars")
	path := filepath.Join(dir, safeName(jid.String())+".jpg")
	if info, err := os.Stat(path); !refresh && err == nil && info.Size() > 0 {
		if rounded, roundErr := roundedAvatar(path); roundErr == nil {
			return rounded, nil
		}
		return path, nil
	}
	var existingID string
	fullIDPath := path + ".full-id"
	if refresh {
		if data, readErr := os.ReadFile(fullIDPath); readErr == nil {
			existingID = strings.TrimSpace(string(data))
		}
	}
	info, err := c.wa.GetProfilePictureInfo(ctx, jid, &whatsmeow.GetProfilePictureParams{
		// A refreshed avatar is used by the contact drawer and native viewer,
		// where WhatsApp's 96 px preview is visibly pixelated.
		Preview:    !refresh,
		ExistingID: existingID,
	})
	if errors.Is(err, whatsmeow.ErrProfilePictureNotSet) || errors.Is(err, whatsmeow.ErrProfilePictureUnauthorized) {
		return "", nil
	}
	if err == nil && info == nil && refresh {
		if cached, statErr := os.Stat(path); statErr == nil && cached.Size() > 0 {
			if rounded, roundErr := roundedAvatar(path); roundErr == nil {
				return rounded, nil
			}
			return path, nil
		}
	}
	if err != nil || info == nil || info.URL == "" {
		return "", err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, info.URL, nil)
	if err != nil {
		return "", err
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("avatar download returned %s", response.Status)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, 8*1024*1024+1))
	if err != nil {
		return "", err
	}
	if len(data) > 8*1024*1024 {
		return "", errors.New("avatar exceeds 8 MiB")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(dir, "avatar-*")
	if err != nil {
		return "", err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return "", err
	}
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return "", err
	}
	if refresh && info.ID != "" {
		_ = os.WriteFile(fullIDPath, []byte(info.ID+"\n"), 0o600)
	}
	rounded, err := roundedAvatar(path)
	if err != nil {
		return path, nil
	}
	return rounded, nil
}

func roundedAvatar(sourcePath string) (string, error) {
	sourceInfo, err := os.Stat(sourcePath)
	if err != nil {
		return "", err
	}
	ext := filepath.Ext(sourcePath)
	basePath := strings.TrimSuffix(sourcePath, ext)
	// Include the source generation in the returned path. QML image caching is
	// URL-based, so overwriting a stable filename would leave the old avatar on
	// screen even after WhatsApp returned a newer picture.
	targetPath := fmt.Sprintf("%s-round-%d.png", basePath, sourceInfo.ModTime().UnixNano())
	if info, err := os.Stat(targetPath); err == nil && info.Size() > 0 {
		return targetPath, nil
	}
	for _, stalePath := range avatarDerivedPaths(basePath) {
		if stalePath != targetPath {
			_ = os.Remove(stalePath)
		}
	}

	sourceFile, err := os.Open(sourcePath)
	if err != nil {
		return "", err
	}
	source, _, err := image.Decode(sourceFile)
	sourceFile.Close()
	if err != nil {
		return "", err
	}
	bounds := source.Bounds()
	side := bounds.Dx()
	if bounds.Dy() < side {
		side = bounds.Dy()
	}
	if side > 640 {
		side = 640
	}
	if side <= 0 {
		return "", errors.New("avatar has invalid dimensions")
	}

	output := image.NewNRGBA(image.Rect(0, 0, side, side))
	sourceSide := bounds.Dx()
	if bounds.Dy() < sourceSide {
		sourceSide = bounds.Dy()
	}
	startX := bounds.Min.X + (bounds.Dx()-sourceSide)/2
	startY := bounds.Min.Y + (bounds.Dy()-sourceSide)/2
	radius := float64(side) / 2
	for y := 0; y < side; y++ {
		for x := 0; x < side; x++ {
			dx := float64(x) + 0.5 - radius
			dy := float64(y) + 0.5 - radius
			if dx*dx+dy*dy > radius*radius {
				continue
			}
			sourceX := startX + x*sourceSide/side
			sourceY := startY + y*sourceSide/side
			output.Set(x, y, source.At(sourceX, sourceY))
		}
	}

	tmp, err := os.CreateTemp(filepath.Dir(targetPath), "avatar-round-*")
	if err != nil {
		return "", err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return "", err
	}
	if err := png.Encode(tmp, output); err != nil {
		tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := os.Rename(tmpName, targetPath); err != nil {
		return "", err
	}
	return targetPath, nil
}

func avatarDerivedPaths(basePath string) []string {
	paths, err := filepath.Glob(basePath + "-round*.png")
	if err != nil {
		return nil
	}
	return paths
}

func (c *Client) MarkRead(ctx context.Context, chatJID, senderJID string, ids []string, timestamp int64) error {
	return c.markReceipt(ctx, chatJID, senderJID, ids, timestamp)
}

func (c *Client) MarkPlayed(ctx context.Context, chatJID, senderJID, messageID string, timestamp int64) error {
	return c.markReceipt(ctx, chatJID, senderJID, []string{messageID}, timestamp, types.ReceiptTypePlayed)
}

func (c *Client) markReceipt(ctx context.Context, chatJID, senderJID string, ids []string, timestamp int64, receiptType ...types.ReceiptType) error {
	chat, err := types.ParseJID(chatJID)
	if err != nil {
		return err
	}
	messageIDs := make([]types.MessageID, len(ids))
	for i, id := range ids {
		messageIDs[i] = types.MessageID(id)
	}
	at := time.UnixMilli(timestamp)
	if timestamp <= 0 {
		at = time.Now()
	}
	sender := types.EmptyJID
	if senderJID != "" {
		sender, err = types.ParseJID(senderJID)
		if err != nil {
			return err
		}
	}
	return c.wa.MarkRead(ctx, messageIDs, at, chat, sender, receiptType...)
}

func (c *Client) SubscribePresence(ctx context.Context, chatJID string) error {
	contact, err := types.ParseJID(chatJID)
	if err != nil {
		return err
	}
	if contact.Server == types.GroupServer || contact.Server == types.BroadcastServer {
		return nil
	}
	return c.watchPresence(ctx, contact.ToNonAD())
}

func (c *Client) SetTyping(ctx context.Context, chatJID string, typing bool) error {
	chat, err := types.ParseJID(chatJID)
	if err != nil {
		return err
	}
	state := types.ChatPresencePaused
	if typing {
		state = types.ChatPresenceComposing
	}
	return c.wa.SendChatPresence(ctx, chat, state, types.ChatPresenceMediaText)
}

func (c *Client) Close() error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil
	}
	c.closed = true
	for id, waiter := range c.mediaRetries {
		delete(c.mediaRetries, id)
		waiter.err = errors.New("WhatsApp client closed while refreshing media")
		close(waiter.done)
	}
	c.mu.Unlock()
	c.wa.Disconnect()
	return c.container.Close()
}

func (c *Client) selfJID() string {
	if c.wa.Store.ID == nil {
		return ""
	}
	return c.wa.Store.ID.String()
}

func (c *Client) replyContext(ctx context.Context, chatJID, replyTo string) *waE2E.ContextInfo {
	return c.replyContextIn(ctx, chatJID, chatJID, replyTo)
}

// replyContextIn quotes a message of chatJID in a reply sent to destination,
// which differs for a private reply to a group's message or to a status.
func (c *Client) replyContextIn(ctx context.Context, destination, chatJID, replyTo string) *waE2E.ContextInfo {
	if replyTo == "" {
		return nil
	}
	quoted, err := c.store.GetMessage(ctx, chatJID, replyTo)
	// A timer notice is this app's own note, not a message WhatsApp knows.
	if err == nil && quoted.Kind == "timer" {
		return nil
	}
	// No RemoteJID: that names another chat the quote comes from, and a
	// phone given this chat there took the quote for one from elsewhere.
	info := &waE2E.ContextInfo{StanzaID: proto.String(replyTo)}
	if err == nil {
		if participant := c.quotedParticipant(ctx, destination, chatJID, quoted); participant != "" {
			info.Participant = proto.String(participant)
		}
		if quoted.Kind == "view_once" {
			// Quote only the protection marker, not the placeholder prose or
			// any payload an older version may have retained.
			info.QuotedMessage = &waE2E.Message{ViewOnceMessageV2: &waE2E.FutureProofMessage{Message: &waE2E.Message{}}}
			return info
		}
		if payload, ok, _ := c.store.MediaPayload(ctx, chatJID, replyTo); ok {
			var raw waE2E.Message
			if proto.Unmarshal(payload, &raw) == nil {
				info.QuotedMessage = &raw
			}
		}
		text := quoted.Body
		if text == "" {
			text = quoted.Kind
		}
		if info.QuotedMessage == nil {
			info.QuotedMessage = &waE2E.Message{Conversation: proto.String(text)}
		}
	}
	return info
}

// quotedParticipant is the writer of a quoted message as WhatsApp's apps
// name them in a reply: without the device it was written on, and one's own
// message in the address space the chat uses. Given this device's address
// in a chat kept by LID, the other phone did not know the writer and named
// itself instead (G72).
func (c *Client) quotedParticipant(ctx context.Context, destination, chatJID string, quoted model.Message) string {
	chat, _ := types.ParseJID(chatJID)
	if quoted.FromMe {
		// The number stays out where either chat keeps it out.
		hides := func(jid string) bool {
			at, _ := types.ParseJID(jid)
			return at.Server == types.HiddenUserServer ||
				(at.Server == types.GroupServer && c.groupHidesNumbers(ctx, at, quoted.SenderJID))
		}
		if lid := c.wa.Store.GetLID(); !lid.IsEmpty() && (hides(chatJID) || (destination != chatJID && hides(destination))) {
			return lid.ToNonAD().String()
		}
		if c.wa.Store.ID != nil {
			return c.wa.Store.ID.ToNonAD().String()
		}
	}
	if sender, err := types.ParseJID(quoted.SenderJID); err == nil && !sender.IsEmpty() {
		return sender.ToNonAD().String()
	}
	// A one-to-one chat's other writer is the chat.
	if !quoted.FromMe && (chat.Server == types.DefaultUserServer || chat.Server == types.HiddenUserServer) {
		return chat.ToNonAD().String()
	}
	return ""
}

// groupHidesNumbers is whether a group names its members by LID, so that
// one's own number must not be written into it. When that cannot be told,
// it is taken to hide them: an LID gives nothing away.
func (c *Client) groupHidesNumbers(ctx context.Context, group types.JID, ownSender string) bool {
	if strings.HasSuffix(ownSender, "@"+types.HiddenUserServer) {
		return true
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	info, err := c.readGroup(ctx, group.String())
	return err != nil || info.AddressingMode != types.AddressingModePN
}

func detectMIME(f *os.File, path string) string {
	if byExt := mime.TypeByExtension(strings.ToLower(filepath.Ext(path))); byExt != "" {
		return byExt
	}
	buf := make([]byte, 512)
	n, _ := f.Read(buf)
	return http.DetectContentType(buf[:n])
}
func classifyMedia(m string, document bool) (string, whatsmeow.MediaType) {
	if document {
		return "document", whatsmeow.MediaDocument
	}
	switch {
	case strings.HasPrefix(m, "image/"):
		return "image", whatsmeow.MediaImage
	case strings.HasPrefix(m, "video/"):
		return "video", whatsmeow.MediaVideo
	case strings.HasPrefix(m, "audio/"):
		return "audio", whatsmeow.MediaAudio
	default:
		return "document", whatsmeow.MediaDocument
	}
}

func buildMediaPayload(kind, mimeType, name, caption string, u whatsmeow.UploadResponse, ctx *waE2E.ContextInfo, voice bool) *waE2E.Message {
	switch kind {
	case "image":
		return &waE2E.Message{ImageMessage: &waE2E.ImageMessage{URL: &u.URL, DirectPath: &u.DirectPath, MediaKey: u.MediaKey, FileEncSHA256: u.FileEncSHA256, FileSHA256: u.FileSHA256, FileLength: &u.FileLength, Mimetype: &mimeType, Caption: &caption, ContextInfo: ctx}}
	case "video":
		return &waE2E.Message{VideoMessage: &waE2E.VideoMessage{URL: &u.URL, DirectPath: &u.DirectPath, MediaKey: u.MediaKey, FileEncSHA256: u.FileEncSHA256, FileSHA256: u.FileSHA256, FileLength: &u.FileLength, Mimetype: &mimeType, Caption: &caption, ContextInfo: ctx}}
	case "audio":
		ptt := voice
		return &waE2E.Message{AudioMessage: &waE2E.AudioMessage{URL: &u.URL, DirectPath: &u.DirectPath, MediaKey: u.MediaKey, FileEncSHA256: u.FileEncSHA256, FileSHA256: u.FileSHA256, FileLength: &u.FileLength, Mimetype: &mimeType, PTT: &ptt, ContextInfo: ctx}}
	case "sticker":
		return &waE2E.Message{StickerMessage: &waE2E.StickerMessage{URL: &u.URL, DirectPath: &u.DirectPath, MediaKey: u.MediaKey, FileEncSHA256: u.FileEncSHA256, FileSHA256: u.FileSHA256, FileLength: &u.FileLength, Mimetype: &mimeType, ContextInfo: ctx}}
	default:
		return &waE2E.Message{DocumentMessage: &waE2E.DocumentMessage{URL: &u.URL, DirectPath: &u.DirectPath, MediaKey: u.MediaKey, FileEncSHA256: u.FileEncSHA256, FileSHA256: u.FileSHA256, FileLength: &u.FileLength, Mimetype: &mimeType, FileName: &name, Caption: &caption, ContextInfo: ctx}}
	}
}

// beginConnectSweep claims the right to run the post-connection sweep. It
// reports false when one is already running, so a reconnect does not start a
// second sweep alongside it.
func (c *Client) beginConnectSweep() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.connectSweepRunning {
		return false
	}
	c.connectSweepRunning = true
	return true
}

func (c *Client) endConnectSweep() {
	c.mu.Lock()
	c.connectSweepRunning = false
	c.mu.Unlock()
}
