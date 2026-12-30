#!/usr/bin/env bash
# Starts the APK on a running emulator or phone and checks that the daemon
# inside the app came up, the window stayed open and something is drawn in
# it. It saves the log and the screenshots in the output directory either way.
#
#   smoke.sh WhatsAppGo.apk [output-dir]
set -euo pipefail

apk="${1:?usage: smoke.sh WhatsAppGo.apk [output-dir]}"
out="${2:-android-smoke}"
package=org.whatsappgo.app
mkdir -p "${out}"

adb wait-for-device
# An x86_64 emulator runs the arm64 app only if it lists arm64-v8a here.
echo "Device ABIs: $(adb shell getprop ro.product.cpu.abilist)"
adb install -r "${apk}"
# The first launch asks to post notifications, then to keep running while the
# phone sleeps. Either dialog over the window would fail the check below.
adb shell pm grant "${package}" android.permission.POST_NOTIFICATIONS >/dev/null 2>&1 || true
adb shell dumpsys deviceidle whitelist "+${package}" >/dev/null 2>&1 || true
# The daemon in the app logs only when asked; its "listening on" line is the check.
adb shell setprop debug.whatsappgo.logs 1
adb shell setprop debug.whatsappgo.notify_test 0
adb logcat -c
adb shell am start -W -n "${package}/org.whatsappgo.app.WhatsAppGoActivity"

listening=0
for _ in $(seq 90); do
    if adb logcat -d -s whatsappd:I | grep -q 'listening on'; then
        listening=1
        break
    fi
    sleep 1
done
# Long enough for the window to dial the daemon and ask for a pairing code.
# An emulator runs the arm64 app through translation, which is slow, so the
# screen is kept twice.
sleep 15
adb exec-out screencap -p > "${out}/screen-15s.png"
sleep 45
adb exec-out screencap -p > "${out}/screen-60s.png"
# The same screen unencoded, for the check below: a width, a height and a
# format, a colour space on newer Android, then RGBA pixels. Over the
# emulator's adb it has come back cut short, so it is taken again until whole.
for _ in 1 2 3; do
    adb exec-out screencap > "${out}/screen-60s.raw"
    python3 -I -c 'import struct, sys; d = open(sys.argv[1], "rb").read(); w, h, _ = struct.unpack_from("<III", d); sys.exit(len(d) < 12 + w * h * 4)' "${out}/screen-60s.raw" && break
    sleep 2
done
alive=0
# pidof over adb has come back empty twice while the app was on screen and
# logcat recorded no death, so one miss is not taken as a crash.
for _ in 1 2 3; do
    if adb shell pidof "${package}" >/dev/null; then
        alive=1
        break
    fi
    sleep 2
done

# The foreground service keeps the process, and so the connection that new
# messages and their notifications come over, alive in the background.
service=0
if adb shell dumpsys activity services "${package}" | grep -q 'ConnectionService'; then
    service=1
fi

# A notification from the daemon, posted through the app the way a new
# message's is (cmd/whatsappd/android.go). None is posted while the app is on
# screen, so it goes to the background first; opening it again clears it.
test_key="|${package}|1|0@s.whatsapp.net|"
adb shell input keyevent KEYCODE_HOME
sleep 3
adb shell setprop debug.whatsappgo.notify_test 1
posted=0
for _ in $(seq 20); do
    if adb shell dumpsys notification --noredact | grep -qF "${test_key}"; then
        posted=1
        break
    fi
    sleep 1
done
adb shell setprop debug.whatsappgo.notify_test 0
adb shell am start -W -n "${package}/org.whatsappgo.app.WhatsAppGoActivity" >/dev/null
sleep 3
cleared=0
if ! adb shell dumpsys notification --noredact | grep -qF "${test_key}"; then
    cleared=1
fi
if ! adb shell dumpsys activity services "${package}" | grep -q 'ConnectionService'; then
    service=0
fi

adb logcat -d > "${out}/logcat.txt"
# A native crash or a seccomp kill shows here, not as an exit status.
grep -E 'Fatal signal|FATAL EXCEPTION|SYS_SECCOMP|Undefined instruction' "${out}/logcat.txt" || true

# Qt ends the app's process when its window is swiped away from the recent
# apps. Android starts the connection service again in a new process, and the
# service brings the daemon back, notifications included, without the window
# (ConnectionService.java). A crash ends the process the same way.
first_pid="$(adb shell pidof "${package}" || true)"
adb shell input keyevent KEYCODE_HOME
sleep 3
adb logcat -c
adb shell am crash "${package}" || true
restarted=0
for _ in $(seq 120); do
    pid="$(adb shell pidof "${package}" || true)"
    if [ -n "${pid}" ] && [ "${pid}" != "${first_pid}" ] && adb logcat -d -s whatsappd:I | grep -q 'listening on'; then
        restarted=1
        break
    fi
    sleep 1
done
adb shell setprop debug.whatsappgo.notify_test 1
reposted=0
for _ in $(seq 20); do
    if adb shell dumpsys notification --noredact | grep -qF "${test_key}"; then
        reposted=1
        break
    fi
    sleep 1
done
adb shell setprop debug.whatsappgo.notify_test 0
adb logcat -d > "${out}/logcat-restarted.txt"
grep -E 'restarted without the window|connection service|whatsappd|Fatal signal|FATAL EXCEPTION' "${out}/logcat-restarted.txt" | head -20 || true

if [ "${listening}" -ne 1 ]; then
    echo "The daemon inside the app never said it was listening; see ${out}/logcat.txt" >&2
    exit 1
fi
if [ "${alive}" -ne 1 ]; then
    echo "The app is no longer running; see ${out}/logcat.txt" >&2
    exit 1
fi
if [ "${service}" -ne 1 ]; then
    echo "The connection service is not running, so nothing would notify in the background; see ${out}/logcat.txt" >&2
    exit 1
fi
if [ "${posted}" -ne 1 ]; then
    echo "The daemon's test notification never showed; see ${out}/logcat.txt" >&2
    exit 1
fi
if [ "${cleared}" -ne 1 ]; then
    echo "Opening the app did not clear its message notifications; see ${out}/logcat.txt" >&2
    exit 1
fi
if [ "${restarted}" -ne 1 ]; then
    echo "After the app's process ended, the daemon did not come back without the window; see ${out}/logcat-restarted.txt" >&2
    exit 1
fi
if [ "${reposted}" -ne 1 ]; then
    echo "Without the window, the daemon's test notification never showed; see ${out}/logcat-restarted.txt" >&2
    exit 1
fi
# A window Qt never draws is one flat colour, and the app is still alive with
# its daemon listening, so the checks above pass on it. Look at the middle of
# the screen, below the status bar and above where a keyboard would be.
python3 -I - "${out}/screen-60s.raw" <<'EOF'
import struct, sys
data = open(sys.argv[1], "rb").read()
width, height, _ = struct.unpack_from("<III", data)
# A short capture is not a blank window; say which it was.
if len(data) < 12 + width * height * 4:
    sys.exit(f"The screen capture came back short: {len(data)} bytes for {width}x{height}. See screen-60s.png.")
pixels = data[len(data) - width * height * 4:]
colours = set()
for y in range(height // 5, height * 11 // 20, 4):
    row = y * width * 4
    for x in range(width // 10, width * 9 // 10, 4):
        colours.add(pixels[row + x * 4 : row + x * 4 + 4])
print(f"{width}x{height}, {len(colours)} colours in the middle of the screen")
if len(colours) < 8:
    sys.exit("The window is blank: Qt drew nothing in it. See logcat.txt and screen-60s.png.")
EOF
grep 'whatsappd' "${out}/logcat.txt" | head -20
echo "The daemon is listening, the app is still running, its window is drawn, it notifies, and after its process ended the daemon came back and notified without the window; the screens are in ${out}"
