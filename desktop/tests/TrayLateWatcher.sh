#!/bin/bash
# On GNOME the tray icon is shown by the AppIndicator extension, which can come
# up after the window - at login, or again after the lock screen. The icon has
# to reach it each time. Runs the real window on a throwaway X server and
# session bus, with StatusNotifierWatcher.py standing in for the extension.
# $1 = the application, $2 = StatusNotifierWatcher.py, $3 = a work directory,
# $4 = a short runtime directory (Unix socket paths are limited to 108 bytes).
set -u
APP=$1 WATCHER=$2 WORK=$3 RUNTIME=$4

for tool in Xvfb dbus-run-session python3; do
    command -v "$tool" >/dev/null || { echo "SKIP: $tool is not installed"; exit 77; }
done
python3 -c 'from gi.repository import Gio' 2>/dev/null || { echo "SKIP: python3 has no gi"; exit 77; }
[ -n "${TRAY_TEST_SESSION:-}" ] || exec env TRAY_TEST_SESSION=1 dbus-run-session -- "$0" "$@"

mkdir -p "$WORK/home" "$RUNTIME"
chmod 700 "$RUNTIME"
LOG=$WORK/watcher.log
: > "$LOG"
: > "$WORK/display"
pids=()
cleanup() { kill "${pids[@]}" 2>/dev/null; wait 2>/dev/null; }
trap cleanup EXIT

Xvfb -displayfd 3 -nolisten tcp -screen 0 1280x800x24 3>"$WORK/display" >/dev/null 2>&1 &
pids+=($!)
for _ in $(seq 50); do [ -s "$WORK/display" ] && break; sleep 0.1; done
[ -s "$WORK/display" ] || { echo "FAIL: Xvfb did not start"; exit 1; }

env -u QT_QPA_PLATFORMTHEME -u WAYLAND_DISPLAY \
    DISPLAY=":$(cat "$WORK/display")" QT_QPA_PLATFORM=xcb QT_QUICK_BACKEND=software XDG_CURRENT_DESKTOP=GNOME \
    HOME="$WORK/home" XDG_CONFIG_HOME="$WORK/home/.config" XDG_DATA_HOME="$WORK/home/.local/share" \
    XDG_CACHE_HOME="$WORK/home/.cache" XDG_RUNTIME_DIR="$RUNTIME" \
    WHATSAPPGO_BACKEND=/bin/false WHATSAPPGO_DISABLE_PROFILE_MONITORS=1 \
    "$APP" > "$WORK/app.log" 2>&1 &
app=$!
pids+=($app)

# Waits until the watcher has seen $1 registrations.
registered() {
    for _ in $(seq 100); do
        [ "$(grep -c '^registered ' "$LOG")" -ge "$1" ] && return 0
        kill -0 "$app" 2>/dev/null || { echo "FAIL: the window exited"; cat "$WORK/app.log"; exit 1; }
        sleep 0.1
    done
    return 1
}

sleep 3
python3 "$WATCHER" "$LOG" &
watcher=$!
pids+=($watcher)
registered 1 || { echo "FAIL: the icon never reached a tray that came up after the window"; exit 1; }

kill "$watcher"
sleep 3
python3 "$WATCHER" "$LOG" &
pids+=($!)
registered 2 || { echo "FAIL: the icon did not come back when the tray restarted"; exit 1; }
echo "PASS"
