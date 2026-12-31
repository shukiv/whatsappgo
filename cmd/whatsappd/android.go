//go:build android

package main

// On Android the daemon cannot be a process of its own: an app may not run a
// file it wrote, and the system kills the processes an app starts. The window
// loads this package as a shared library (go build -buildmode=c-shared) and
// starts the daemon inside its own process instead. The daemon still listens
// on the profile's socket, so the window talks to it as it does everywhere.

/*
#cgo LDFLAGS: -llog
#include <stdlib.h>
#include <android/log.h>
#include <sys/system_properties.h>

static void whatsappgo_logcat(const char *line) {
	__android_log_write(ANDROID_LOG_INFO, "whatsappd", line);
}

static int whatsappgo_property_on(const char *name) {
	char value[PROP_VALUE_MAX] = {0};
	return __system_property_get(name, value) > 0 && value[0] == '1';
}

// adb shell setprop debug.whatsappgo.logs 1, before the app starts.
static int whatsappgo_logs_wanted(void) {
	return whatsappgo_property_on("debug.whatsappgo.logs");
}

// adb shell setprop debug.whatsappgo.notify_test 1, while the logs are on.
static int whatsappgo_notify_test_wanted(void) {
	return whatsappgo_property_on("debug.whatsappgo.notify_test");
}

// The app's function that posts an Android notification. Go cannot call a C
// function pointer itself, so these hold it and call it.
// Keep in step with postAndroidNotification in desktop/src/main.cpp: the
// function crosses as a bare pointer, so a mismatch compiles and then fails.
typedef void (*whatsappgo_notify_fn)(const char *chat, const char *title, const char *body,
                                     const char *icon, int silent, const char *sender,
                                     const char *sender_jid, const char *text, int group);
static whatsappgo_notify_fn whatsappgo_notify_handler;

static void whatsappgo_set_notify_handler(void *handler) {
	__atomic_store_n(&whatsappgo_notify_handler, (whatsappgo_notify_fn)handler, __ATOMIC_RELEASE);
}

static int whatsappgo_has_notify_handler(void) {
	return __atomic_load_n(&whatsappgo_notify_handler, __ATOMIC_ACQUIRE) != NULL;
}

static int whatsappgo_notify(const char *chat, const char *title, const char *body, const char *icon, int silent,
                             const char *sender, const char *sender_jid, const char *text, int group) {
	whatsappgo_notify_fn handler = __atomic_load_n(&whatsappgo_notify_handler, __ATOMIC_ACQUIRE);
	if (handler == NULL)
		return 0;
	handler(chat, title, body, icon, silent, sender, sender_jid, text, group);
	return 1;
}
*/
import "C"

import (
	"bufio"
	"context"
	"errors"
	"io"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"
	"unsafe"

	"github.com/shukiv/whatsappgo/internal/notify"
)

// logcat carries the daemon's log to Android's log, only when asked for: the
// log names chats and contacts, and the desktop throws it away too unless
// WHATSAPPGO_BACKEND_LOGS is set.
type logcat struct{}

func (logcat) Write(p []byte) (int, error) {
	line := C.CString(string(p))
	defer C.free(unsafe.Pointer(line))
	C.whatsappgo_logcat(line)
	return len(p), nil
}

func init() {
	platformNotifier = androidNotifier{}
}

// androidNotifier posts the daemon's notifications through the app, which
// registers the function that does it before it starts a daemon. Android has
// no notification service a process can reach without Java, and the window
// cannot present them: its event loop stops while it is in the background,
// which is when they matter.
type androidNotifier struct{}

var errNoNotificationHandler = errors.New("the app registered no notification handler")

func (androidNotifier) Notify(_ context.Context, message notify.Message) error {
	texts := make([]*C.char, 0, 7)
	for _, text := range []string{message.ChatJID, message.Title, message.Body, message.IconPath, message.Sender, message.SenderJID, message.Text} {
		texts = append(texts, C.CString(text))
	}
	defer func() {
		for _, text := range texts {
			C.free(unsafe.Pointer(text))
		}
	}()
	silent := C.int(0)
	if message.Silent {
		silent = 1
	}
	group := C.int(0)
	if message.Group {
		group = 1
	}
	if C.whatsappgo_notify(texts[0], texts[1], texts[2], texts[3], silent, texts[4], texts[5], texts[6], group) == 0 {
		return errNoNotificationHandler
	}
	return nil
}

// Presents is true once the app has registered its handler; without one the
// window is told to present the message itself.
func (androidNotifier) Presents() bool { return C.whatsappgo_has_notify_handler() != 0 }
func (androidNotifier) Close() error   { return nil }

// notificationTestChat is the chat the self-test notification is about. No
// real chat has this address.
const notificationTestChat = "0@s.whatsapp.net"

// notificationSelfTest posts one notification when the debug property asks for
// it, for packaging/android/smoke.sh: the emulator there has no account that a
// message could come to. It runs only with the logs on, which takes adb.
func notificationSelfTest() {
	for range 300 {
		time.Sleep(2 * time.Second)
		if C.whatsappgo_notify_test_wanted() == 0 {
			continue
		}
		message := notify.Message{ChatJID: notificationTestChat, Title: "WhatsAppGo", Body: "Notification test", Text: "Notification test"}
		if err := (androidNotifier{}).Notify(context.Background(), message); err != nil {
			log.Printf("the test notification was not posted: %v", err)
		} else {
			log.Printf("posted the test notification")
		}
		return
	}
}

// WhatsAppGoSetNotificationHandler registers the app's function that posts a
// notification: void (const char *chat, const char *title, const char *body,
// const char *icon, int silent, const char *sender, const char *sender_jid,
// const char *text, int group).
// It is called on one of the daemon's threads.
//
//export WhatsAppGoSetNotificationHandler
func WhatsAppGoSetNotificationHandler(handler unsafe.Pointer) {
	C.whatsappgo_set_notify_handler(handler)
}

type daemon struct {
	stop context.CancelFunc
	done chan struct{}
}

var (
	daemonsMu sync.Mutex
	daemons   = map[string]*daemon{}
	logOnce   sync.Once
)

// WhatsAppGoStartDaemon starts the daemon for profile unless it already runs.
// The directories are the app's own: Go in a library does not see the
// environment the app sets, so the window passes them here, and the daemon
// reads them the way it reads XDG_* on Linux. It returns 0 when the daemon
// runs and -1 when a directory is not absolute.
//
//export WhatsAppGoStartDaemon
func WhatsAppGoStartDaemon(profile, dataHome, cacheHome, runtimeDir *C.char) C.int {
	name := C.GoString(profile)
	dirs := [][2]string{
		{"XDG_DATA_HOME", C.GoString(dataHome)},
		{"XDG_CACHE_HOME", C.GoString(cacheHome)},
		{"XDG_RUNTIME_DIR", C.GoString(runtimeDir)},
		// Go's default here is /data/local/tmp, which an app cannot write.
		{"TMPDIR", C.GoString(cacheHome)},
	}
	for _, dir := range dirs {
		if !filepath.IsAbs(dir[1]) {
			return -1
		}
	}
	daemonsMu.Lock()
	defer daemonsMu.Unlock()
	if _, running := daemons[name]; running {
		return 0
	}
	logOnce.Do(func() {
		if C.whatsappgo_logs_wanted() != 0 {
			log.SetOutput(logcat{})
			// The WhatsApp library writes to stdout, which Android drops. At
			// INFO it says what it receives, history and app state included,
			// without the messages' contents.
			if reader, writer, err := os.Pipe(); err == nil {
				os.Stdout = writer
				go func() {
					lines := bufio.NewScanner(reader)
					for lines.Scan() {
						_, _ = logcat{}.Write(lines.Bytes())
					}
				}()
				if os.Getenv("WHATSAPPGO_LOG_LEVEL") == "" {
					os.Setenv("WHATSAPPGO_LOG_LEVEL", "INFO")
				}
			}
			go notificationSelfTest()
		} else {
			log.SetOutput(io.Discard)
		}
	})
	for _, dir := range dirs {
		os.Setenv(dir[0], dir[1])
	}
	ctx, stop := context.WithCancel(context.Background())
	d := &daemon{stop: stop, done: make(chan struct{})}
	daemons[name] = d
	go func() {
		defer close(d.done)
		defer func() {
			daemonsMu.Lock()
			if daemons[name] == d {
				delete(daemons, name)
			}
			daemonsMu.Unlock()
		}()
		// No parent to watch: the app is the parent. Notifications go
		// through platformNotifier, set above.
		if err := run(ctx, "", name, false, false); err != nil {
			log.Printf("whatsappd for %q stopped: %v", name, err)
		}
	}()
	return 0
}

// WhatsAppGoStopDaemon stops the daemon for profile and waits for it to close
// its databases, for at most timeoutMillis. It returns 0 once it has stopped
// or was not running and 1 when the wait ran out.
//
//export WhatsAppGoStopDaemon
func WhatsAppGoStopDaemon(profile *C.char, timeoutMillis C.int) C.int {
	daemonsMu.Lock()
	d := daemons[C.GoString(profile)]
	daemonsMu.Unlock()
	if d == nil {
		return 0
	}
	d.stop()
	select {
	case <-d.done:
		return 0
	case <-time.After(time.Duration(timeoutMillis) * time.Millisecond):
		return 1
	}
}
