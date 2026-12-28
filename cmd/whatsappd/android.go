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

// adb shell setprop debug.whatsappgo.logs 1, before the app starts.
static int whatsappgo_logs_wanted(void) {
	char value[PROP_VALUE_MAX] = {0};
	return __system_property_get("debug.whatsappgo.logs", value) > 0 && value[0] == '1';
}
*/
import "C"

import (
	"context"
	"io"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"
	"unsafe"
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
		// No desktop notifications or parent to watch: the app is the parent,
		// and Android notifications come from the app.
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
