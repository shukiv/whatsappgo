//go:build linux

package notify

import (
	"context"
	"errors"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/godbus/dbus/v5"
)

// desktopExecutableName is the application that notification clicks activate.
const desktopExecutableName = "whatsappgo"

const (
	notificationService    = "org.freedesktop.Notifications"
	notificationInterface  = "org.freedesktop.Notifications"
	notificationPath       = "/org/freedesktop/Notifications"
	portalService          = "org.freedesktop.portal.Desktop"
	portalInterface        = "org.freedesktop.portal.Notification"
	portalPath             = "/org/freedesktop/portal/desktop"
	notificationStartWait  = 25 * time.Millisecond
	notificationStartTries = 40
)

var notificationDaemonCandidates = []string{
	"/usr/lib/notification-daemon/notification-daemon",
	"/usr/libexec/notification-daemon/notification-daemon",
	"/usr/libexec/notification-daemon",
}

const notificationSoundName = "message-new-instant"

type Desktop struct {
	mu                sync.Mutex
	conn              *dbus.Conn
	signals           chan *dbus.Signal
	done              chan struct{}
	actions           map[uint32]string
	actionOrder       []uint32
	portalActions     map[string]string
	portalActionOrder []string
	nextPortalID      uint64
	profile           string
	notificationOwner string
	portalOwner       string
	usePortal         bool
	launcher          string
	uiSocket          string
	closeOnce         sync.Once
	serverPlaysSound  bool
	// bodyMarkup is what the session's notification server said about the
	// body it is handed: a server that advertises it parses markup there.
	bodyMarkup bool
	playSound  func()
	// gnomeShell is true when the notification service is GNOME Shell, which
	// is never asked to replace or close a notification. See Notify.
	gnomeShell bool
	// server is how Notify reaches the notification service: the session bus in
	// the daemon, a recording stand-in in tests.
	server notificationServer

	// liveNotifications are the ids this daemon has posted and not yet seen
	// closed, oldest first. chatNotifications maps a chat to its live id so a
	// second message from the same chat replaces the first instead of adding
	// another. Both are guarded by mu.
	liveNotifications []uint32
	chatNotifications map[string]uint32

	// post serialises making room and posting, which have to happen together.
	//
	// Messages are delivered from a goroutine each, so without this every one
	// of a burst reads the same count, every one decides there is room, and
	// every one posts. The bound above was then applied to what had already
	// been sent, which is not a bound at all. It is a separate lock from mu
	// because it is held across D-Bus calls, and mu is not.
	post sync.Mutex
}

func NewDesktop(profile string) (*Desktop, error) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, err
	}
	d := &Desktop{conn: conn, server: busNotificationServer{conn: conn}, signals: make(chan *dbus.Signal, 16), done: make(chan struct{}), actions: make(map[uint32]string), portalActions: make(map[string]string), chatNotifications: make(map[string]uint32), profile: profile, playSound: playNotificationSound}
	lookupOwner := func() (string, error) {
		var current string
		err := conn.BusObject().CallWithContext(context.Background(), "org.freedesktop.DBus.GetNameOwner", 0, notificationService).Store(&current)
		return current, err
	}
	owner, ownerErr := lookupOwner()
	if ownerErr != nil {
		// Ask D-Bus to activate a registered notification service first. Minimal
		// X11 sessions often install notification-daemon without a D-Bus service
		// file, so fall back to starting that trusted system executable directly.
		_ = conn.BusObject().CallWithContext(context.Background(), "org.freedesktop.DBus.StartServiceByName", 0, notificationService, uint32(0)).Err
		owner, ownerErr = lookupOwner()
		if ownerErr != nil {
			owner = startNotificationDaemon(notificationDaemonCandidates, lookupOwner, launchNotificationDaemon, time.Sleep)
			if owner != "" {
				log.Printf("started fallback desktop notification service")
			}
		}
	}
	if owner == "" {
		var portalOwner string
		if portalErr := conn.BusObject().CallWithContext(context.Background(), "org.freedesktop.DBus.GetNameOwner", 0, portalService).Store(&portalOwner); portalErr != nil {
			log.Printf("desktop notifications unavailable: neither %s nor %s has an owner", notificationService, portalService)
		} else {
			d.portalOwner = portalOwner
			d.usePortal = true
			log.Printf("using the desktop notification portal because %s is unavailable", notificationService)
		}
	}
	d.notificationOwner = owner
	if owner != "" {
		var capabilities []string
		if err := conn.Object(notificationService, dbus.ObjectPath(notificationPath)).
			CallWithContext(context.Background(), notificationInterface+".GetCapabilities", 0).
			Store(&capabilities); err == nil {
			for _, capability := range capabilities {
				switch capability {
				case "sound":
					d.serverPlaysSound = true
				case "body-markup":
					d.bodyMarkup = true
				}
			}
		}
		var name, vendor, version, specVersion string
		if err := conn.Object(notificationService, dbus.ObjectPath(notificationPath)).
			CallWithContext(context.Background(), notificationInterface+".GetServerInformation", 0).
			Store(&name, &vendor, &version, &specVersion); err == nil {
			d.gnomeShell = isGNOMEShell(name)
		}
	}
	d.launcher = resolveDesktopExecutable(os.Executable, exec.LookPath)
	d.uiSocket = desktopSocketPath(profile)
	// Signals are not restricted to the owner of an interface name, so the
	// match rules pin the sender and every delivered signal is checked against
	// the current owner of the notification service. Otherwise any process on
	// the session bus could forge a click and make this daemon spawn windows.
	if d.notificationOwner != "" {
		for _, member := range []string{"ActionInvoked", "NotificationClosed"} {
			if err := conn.AddMatchSignal(
				dbus.WithMatchInterface(notificationInterface),
				dbus.WithMatchMember(member),
				dbus.WithMatchSender(notificationService),
			); err != nil {
				conn.Close()
				return nil, err
			}
		}
	}
	if d.portalOwner != "" {
		if err := conn.AddMatchSignal(
			dbus.WithMatchInterface(portalInterface),
			dbus.WithMatchMember("ActionInvoked"),
			dbus.WithMatchSender(portalService),
		); err != nil {
			conn.Close()
			return nil, err
		}
	}
	conn.Signal(d.signals)
	go d.watchActions()
	return d, nil
}

func startNotificationDaemon(candidates []string, lookupOwner func() (string, error), launch func(string) error, pause func(time.Duration)) string {
	// Another profile may have started the service after our first lookup.
	if owner, err := lookupOwner(); err == nil && owner != "" {
		return owner
	}
	path := ""
	for _, candidate := range candidates {
		if isTrustedExecutable(candidate) {
			path = candidate
			break
		}
	}
	if path == "" || launch(path) != nil {
		return ""
	}
	for attempt := 0; attempt < notificationStartTries; attempt++ {
		if owner, err := lookupOwner(); err == nil && owner != "" {
			return owner
		}
		if attempt+1 < notificationStartTries {
			pause(notificationStartWait)
		}
	}
	return ""
}

func launchNotificationDaemon(path string) error {
	command := exec.Command(path)
	if err := command.Start(); err != nil {
		return err
	}
	_ = command.Process.Release()
	return nil
}

// maxTrackedNotifications bounds the click-target map. The server tells us
// when a notification closes, but that signal can be missed, so old entries
// are evicted in the order they were created.
const maxTrackedNotifications = 256

// maxLiveNotifications bounds how many notifications this daemon leaves open
// on the server at once.
//
// Notification servers cap their queue and then refuse everything: GNOME's
// notification-daemon answers MaxNotificationsExceeded, and from that moment
// the user silently stops receiving messages. A notification carrying actions
// does not always expire on its own, so without a bound of our own the queue
// fills over a day of use and never drains. Closing the oldest keeps room.
//
// The queue belongs to the session rather than to this program: every other
// application shares it, and a second WhatsApp account runs a second daemon of
// its own against the same server. The bound is therefore a small share of
// what a server allows rather than most of it. At eight, two accounts between
// them asked for sixteen, and one busy hour produced forty refusals.
const maxLiveNotifications = 4

// maxNotificationsExceeded is the error a full server queue returns.
const maxNotificationsExceeded = "org.freedesktop.Notifications.MaxNotificationsExceeded"

func (d *Desktop) Notify(ctx context.Context, message Message) error {
	if d.usePortal {
		return d.notifyPortal(ctx, message)
	}
	actions := []string{}
	if d.canOpenChat() {
		actions = []string{"default", "Open"}
	}
	message.Body = d.presentedBody(message.Body)
	appIcon, hints := freedesktopMessage(message)
	// A chat's previous notification is replaced rather than stacked on, which
	// is what WhatsApp itself does and what keeps one busy group from filling
	// the server's queue on its own.
	// Making room and posting are one action. Anything between them lets a
	// second message take the room this one just made.
	//
	// GNOME Shell is the exception: it is handed every message as a new
	// notification and is never asked to replace or close one. Replacing the
	// notification it is showing as a banner sends GNOME Shell 48 and 49 down
	// the path that updates the banner on screen, and there its message tray
	// can lose the notification while it still counts one as shown: it throws
	// "this._notification is null" and shows no banner again, from any
	// program, until the shell restarts. Closing is left alone too, as it acts
	// on a notification that may be on screen, and GNOME Shell never needs it:
	// it trims each program's notifications to its own limit and never refuses
	// one for a full queue.
	d.post.Lock()
	defer d.post.Unlock()

	var replaces uint32
	if !d.gnomeShell {
		d.makeRoom(ctx)
		d.mu.Lock()
		replaces = d.chatNotifications[message.ChatJID]
		d.mu.Unlock()
	}

	id, err := d.postNotification(ctx, replaces, appIcon, message, actions, hints)
	if isMaxNotificationsExceeded(err) {
		// The server is full of somebody else's notifications, since our own
		// are already within their bound, and it stays full until something
		// closes. Give back everything this daemon still holds and post again
		// as a new notification, since the id being replaced is now closed.
		d.closeLiveNotifications(ctx)
		id, err = d.postNotification(ctx, 0, appIcon, message, actions, hints)
	}
	if err != nil {
		return err
	}

	d.mu.Lock()
	d.trackActionLocked(id, message.ChatJID)
	// Nothing posted to GNOME Shell is replaced or closed, so keeping its ids
	// would only grow the list.
	if !d.gnomeShell {
		d.trackLiveLocked(id, message.ChatJID)
	}
	d.mu.Unlock()
	if !message.Silent && !d.serverPlaysSound && d.playSound != nil {
		go d.playSound()
	}
	return nil
}

// presentedBody prepares message text for the session's notification server.
//
// A server that advertises body-markup parses a small HTML subset in the body.
// Message text and push names are written by other people, so for those
// servers the text is escaped rather than interpreted: a body holding "5 < 6"
// must not be read as an unclosed tag, and a tag somebody typed must not
// become formatting, a link, or an image this computer fetches. A server
// without the capability shows the text as it arrived, so it is left alone.
// The summary is not markup on either kind of server.
func (d *Desktop) presentedBody(body string) string {
	if !d.bodyMarkup {
		return body
	}
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(body)
}

func (d *Desktop) postNotification(ctx context.Context, replaces uint32, appIcon string, message Message, actions []string, hints map[string]dbus.Variant) (uint32, error) {
	// The D-Bus round trip is not guarded, so delivering a notification never
	// blocks the signal watcher that resolves earlier notification clicks.
	return d.server.Notify(ctx, replaces, appIcon, message.Title, message.Body, actions, hints)
}

// notificationServer is the part of org.freedesktop.Notifications that Notify
// calls.
type notificationServer interface {
	Notify(ctx context.Context, replaces uint32, appIcon, summary, body string, actions []string, hints map[string]dbus.Variant) (uint32, error)
	CloseNotification(ctx context.Context, id uint32) error
}

// busNotificationServer reaches the notification service over the session bus.
type busNotificationServer struct{ conn *dbus.Conn }

func (s busNotificationServer) Notify(ctx context.Context, replaces uint32, appIcon, summary, body string, actions []string, hints map[string]dbus.Variant) (uint32, error) {
	call := s.conn.Object(notificationService, dbus.ObjectPath(notificationPath)).CallWithContext(ctx, notificationInterface+".Notify", 0,
		"WhatsAppGo", replaces, appIcon, summary, body, actions, hints, int32(8000))
	if call.Err != nil {
		return 0, call.Err
	}
	var id uint32
	if err := call.Store(&id); err != nil {
		return 0, err
	}
	return id, nil
}

func (s busNotificationServer) CloseNotification(ctx context.Context, id uint32) error {
	return s.conn.Object(notificationService, dbus.ObjectPath(notificationPath)).
		CallWithContext(ctx, notificationInterface+".CloseNotification", 0, id).Err
}

// gnomeShellServerName is the name GNOME Shell's notification service gives in
// GetServerInformation, its package name. GNOME's separate notification-daemon
// names itself differently, and since it does refuse a full queue it keeps the
// replacing and closing.
const gnomeShellServerName = "gnome-shell"

func isGNOMEShell(serverName string) bool { return serverName == gnomeShellServerName }

func isMaxNotificationsExceeded(err error) bool {
	var dbusErr dbus.Error
	if errors.As(err, &dbusErr) {
		return dbusErr.Name == maxNotificationsExceeded
	}
	return false
}

func (d *Desktop) closeNotification(ctx context.Context, id uint32) {
	if id == 0 {
		return
	}
	_ = d.server.CloseNotification(ctx, id)
	d.mu.Lock()
	d.forgetLiveLocked(id)
	d.mu.Unlock()
}

// closeLiveNotifications clears everything this daemon still has open. It is
// the recovery path for a server that has stopped accepting new notifications.
func (d *Desktop) closeLiveNotifications(ctx context.Context) {
	d.mu.Lock()
	open := d.takeLiveLocked()
	d.mu.Unlock()
	for _, id := range open {
		d.closeNotification(ctx, id)
	}
}

// takeLiveLocked hands over everything this daemon still has open and forgets
// it. Keeping the ids would mean closing the same already-closed notifications
// on the next refusal while the ones actually holding the queue stay put.
func (d *Desktop) takeLiveLocked() []uint32 {
	open := d.liveNotifications
	d.liveNotifications = nil
	// Those ids are closed, so naming one as a chat's live notification would
	// ask the server to replace something that is no longer there.
	d.chatNotifications = make(map[string]uint32)
	return open
}

// makeRoom closes this daemon's oldest notifications until one more fits
// inside the bound.
func (d *Desktop) makeRoom(ctx context.Context) {
	d.mu.Lock()
	stale := d.reserveLiveSlotLocked()
	d.mu.Unlock()
	for _, old := range stale {
		d.closeNotification(ctx, old)
	}
}

func (d *Desktop) trackLiveLocked(id uint32, chatJID string) {
	previous, existed := d.chatNotifications[chatJID]
	if existed && previous != id {
		d.forgetLiveLocked(previous)
	}
	d.chatNotifications[chatJID] = id
	for _, tracked := range d.liveNotifications {
		if tracked == id {
			return
		}
	}
	d.liveNotifications = append(d.liveNotifications, id)
}

// reserveLiveSlotLocked drops the oldest ids until one more notification fits
// inside the bound, and returns them so the caller can close them without
// holding the lock across D-Bus calls.
//
// Room is made before posting rather than after. Trimming afterwards meant the
// server had already been handed the notification that went over, and during a
// burst it was handed several at once.
func (d *Desktop) reserveLiveSlotLocked() []uint32 {
	var stale []uint32
	for len(d.liveNotifications) >= maxLiveNotifications {
		oldest := d.liveNotifications[0]
		stale = append(stale, oldest)
		// Forgotten rather than dropped from the list alone: a chat still
		// naming this one would have the server asked to replace a
		// notification that is no longer there.
		d.forgetLiveLocked(oldest)
	}
	return stale
}

func (d *Desktop) forgetLiveLocked(id uint32) {
	for i, tracked := range d.liveNotifications {
		if tracked == id {
			d.liveNotifications = append(d.liveNotifications[:i], d.liveNotifications[i+1:]...)
			break
		}
	}
	for chatJID, tracked := range d.chatNotifications {
		if tracked == id {
			delete(d.chatNotifications, chatJID)
			break
		}
	}
}

func freedesktopMessage(message Message) (string, map[string]dbus.Variant) {
	hints := map[string]dbus.Variant{
		"desktop-entry":                   dbus.MakeVariant("org.whatsappgo.Desktop"),
		"category":                        dbus.MakeVariant("im.received"),
		"sound-name":                      dbus.MakeVariant(notificationSoundName),
		"x-canonical-private-synchronous": dbus.MakeVariant("whatsappgo-" + message.ChatJID),
	}
	icon := notificationImagePath(message.IconPath)
	if message.Silent {
		delete(hints, "sound-name")
		hints["suppress-sound"] = dbus.MakeVariant(true)
	}
	if icon != "" {
		hints["image-path"] = dbus.MakeVariant(icon)
	}
	return icon, hints
}

func notificationImagePath(path string) string {
	if !filepath.IsAbs(path) {
		return ""
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return ""
	}
	return filepath.Clean(path)
}

func playNotificationSound() {
	_ = PlaySound(context.Background(), "incoming")
}

func (d *Desktop) notifyPortal(ctx context.Context, message Message) error {
	d.mu.Lock()
	d.nextPortalID++
	id := "whatsappgo-" + strconv.FormatInt(time.Now().UnixMilli(), 10) + "-" + strconv.FormatUint(d.nextPortalID, 10)
	if d.canOpenChat() {
		d.trackPortalActionLocked(id, message.ChatJID)
	}
	d.mu.Unlock()

	notification := map[string]dbus.Variant{
		"title":    dbus.MakeVariant(message.Title),
		"body":     dbus.MakeVariant(message.Body),
		"category": dbus.MakeVariant("im.received"),
		"priority": dbus.MakeVariant("normal"),
	}
	if d.canOpenChat() {
		notification["default-action"] = dbus.MakeVariant("open")
	}
	call := d.conn.Object(portalService, dbus.ObjectPath(portalPath)).CallWithContext(
		ctx, portalInterface+".AddNotification", 0, id, notification)
	if call.Err != nil {
		d.mu.Lock()
		d.forgetPortalActionLocked(id)
		d.mu.Unlock()
	} else if !message.Silent && d.playSound != nil {
		go d.playSound()
	}
	return call.Err
}

func (d *Desktop) trackActionLocked(id uint32, chatJID string) {
	if _, exists := d.actions[id]; !exists {
		d.actionOrder = append(d.actionOrder, id)
	}
	d.actions[id] = chatJID
	for len(d.actionOrder) > maxTrackedNotifications {
		delete(d.actions, d.actionOrder[0])
		d.actionOrder = d.actionOrder[1:]
	}
}

func (d *Desktop) forgetActionLocked(id uint32) {
	if _, exists := d.actions[id]; !exists {
		return
	}
	delete(d.actions, id)
	for i, tracked := range d.actionOrder {
		if tracked == id {
			d.actionOrder = append(d.actionOrder[:i], d.actionOrder[i+1:]...)
			break
		}
	}
	// A closed notification no longer occupies the server's queue.
	d.forgetLiveLocked(id)
}

func (d *Desktop) trackPortalActionLocked(id, chatJID string) {
	if _, exists := d.portalActions[id]; !exists {
		d.portalActionOrder = append(d.portalActionOrder, id)
	}
	d.portalActions[id] = chatJID
	for len(d.portalActionOrder) > maxTrackedNotifications {
		delete(d.portalActions, d.portalActionOrder[0])
		d.portalActionOrder = d.portalActionOrder[1:]
	}
}

func (d *Desktop) forgetPortalActionLocked(id string) {
	if _, exists := d.portalActions[id]; !exists {
		return
	}
	delete(d.portalActions, id)
	for i, tracked := range d.portalActionOrder {
		if tracked == id {
			d.portalActionOrder = append(d.portalActionOrder[:i], d.portalActionOrder[i+1:]...)
			break
		}
	}
}

func (d *Desktop) watchActions() {
	for {
		select {
		case <-d.done:
			return
		case signal, ok := <-d.signals:
			if !ok {
				return
			}
			if len(signal.Body) < 1 {
				continue
			}
			if signal.Name == portalInterface+".ActionInvoked" {
				if !d.portalSignalIsTrusted(signal.Sender) {
					continue
				}
				id, ok := signal.Body[0].(string)
				if !ok {
					continue
				}
				d.mu.Lock()
				chatJID, owned := d.portalActions[id]
				if owned {
					d.forgetPortalActionLocked(id)
				}
				d.mu.Unlock()
				if owned {
					log.Printf("notification %s: the portal reported action %s; opening its chat", id, signalAction(signal.Body))
					d.launchChat(chatJID)
				}
				continue
			}
			if !d.signalIsTrusted(signal.Sender) {
				continue
			}
			id, ok := signal.Body[0].(uint32)
			if !ok {
				continue
			}
			invoked := signal.Name == notificationInterface+".ActionInvoked"
			d.mu.Lock()
			chatJID, owned := d.actions[id]
			// A notification id is acted on once. Forgetting it here also stops
			// a repeated signal from reopening the window again and again.
			if owned {
				d.forgetActionLocked(id)
			}
			d.mu.Unlock()
			if owned && invoked {
				// The window says why it came up; this says which click it was,
				// for a desktop that reports one nobody made (GitHub #68).
				log.Printf("notification %d: the desktop reported action %s; opening its chat", id, signalAction(signal.Body))
				d.launchChat(chatJID)
			}
		}
	}
}

// signalAction is the action key of an ActionInvoked signal, quoted, for the
// log. Both the notification service and the portal send it second.
func signalAction(body []any) string {
	if len(body) < 2 {
		return "(none)"
	}
	if action, ok := body[1].(string); ok {
		return strconv.Quote(action)
	}
	return "(not a string)"
}

// signalIsTrusted reports whether a signal came from the bus name that owns
// the notification service. The owner is resolved once, when the connection is
// established; an unknown owner rejects every signal.
func (d *Desktop) signalIsTrusted(sender string) bool {
	return d.notificationOwner != "" && sender == d.notificationOwner
}

func (d *Desktop) portalSignalIsTrusted(sender string) bool {
	return d.portalOwner != "" && sender == d.portalOwner
}

func (d *Desktop) launchChat(chatJID string) {
	if openRunningDesktop(d.uiSocket, chatJID) {
		return
	}
	launcher := d.launcher
	// The path is re-validated immediately before running it so a binary that
	// was replaced after startup is not executed.
	if launcher == "" || !isTrustedExecutable(launcher) {
		return
	}
	args := []string{}
	if d.profile != "" && d.profile != "default" {
		args = []string{"--profile", d.profile}
	}
	args = append(args, "--chat", chatJID)
	command := exec.Command(launcher, args...)
	if command.Start() == nil {
		_ = command.Process.Release()
	}
}

func (d *Desktop) canOpenChat() bool {
	return d.uiSocket != "" || d.launcher != ""
}

func desktopSocketPath(profile string) string {
	runtimeDir := os.Getenv("XDG_RUNTIME_DIR")
	if runtimeDir == "" {
		runtimeDir = filepath.Join("/run/user", strconv.Itoa(os.Geteuid()))
	}
	if profile == "" {
		profile = "default"
	}
	return filepath.Join(runtimeDir, "whatsappgo", "ui-"+profile+".sock")
}

func openRunningDesktop(socketPath, chatJID string) bool {
	if socketPath == "" || chatJID == "" || strings.ContainsAny(chatJID, "\r\n") {
		return false
	}
	conn, err := net.DialTimeout("unix", socketPath, 250*time.Millisecond)
	if err != nil {
		return false
	}
	defer conn.Close()
	_ = conn.SetWriteDeadline(time.Now().Add(250 * time.Millisecond))
	_, err = conn.Write([]byte(chatJID + "\n"))
	return err == nil
}

// resolveDesktopExecutable locates the desktop application for notification
// actions. The backend is installed and started beside the desktop
// executable, so that sibling is preferred over a PATH lookup, which fails for
// development builds that were never installed.
func resolveDesktopExecutable(executable func() (string, error), lookPath func(string) (string, error)) string {
	if self, err := executable(); err == nil {
		sibling := filepath.Join(filepath.Dir(self), desktopExecutableName)
		if isTrustedExecutable(sibling) {
			return sibling
		}
	}
	if path, err := lookPath(desktopExecutableName); err == nil && isTrustedExecutable(path) {
		return path
	}
	return ""
}

// isTrustedExecutable reports whether a path is an executable file that only
// its owner can replace. A notification click runs this program, so a file or
// parent directory that other local accounts may write to is rejected: on a
// shared machine that would let another user choose what this daemon executes.
func isTrustedExecutable(path string) bool {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
		return false
	}
	return ownedAndProtected(info) && ownedAndProtected(directoryInfo(filepath.Dir(path)))
}

func directoryInfo(path string) os.FileInfo {
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		return nil
	}
	return info
}

// ownedAndProtected reports whether the current user or root owns the entry
// and no other account can write to it.
func ownedAndProtected(info os.FileInfo) bool {
	if info == nil {
		return false
	}
	if info.Mode().Perm()&0o022 != 0 {
		return false
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return false
	}
	return stat.Uid == 0 || stat.Uid == uint32(os.Geteuid())
}

// Presents is true for the freedesktop backend: it hands the message to the
// session's notification service, which draws it whether or not a client of
// this daemon is running.
func (d *Desktop) Presents() bool { return true }

func (d *Desktop) Close() error {
	var err error
	d.closeOnce.Do(func() { close(d.done); d.conn.RemoveSignal(d.signals); err = d.conn.Close() })
	return err
}
