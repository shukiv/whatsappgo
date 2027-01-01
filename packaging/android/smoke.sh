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

# Whether the text in $1 contains $2. Not "... | grep -q": grep stops at the
# first match, the writer then fails on the closed pipe, and pipefail turns
# that into "not found" exactly when it was found.
contains() {
    [[ "$1" == *"$2"* ]]
}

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
    if contains "$(adb logcat -d -s whatsappd:I)" 'listening on'; then
        listening=1
        break
    fi
    sleep 1
done
# Where every thread of the app stands when the daemon never came up: twice
# the window stayed blank with nothing logged after "qt started". A
# google_apis emulator lets adb run as root, which debuggerd needs.
# How far start-up got: the window's and the daemon's checkpoints.
adb logcat -d | grep -E 'main entered|application made|whatsappgo: |start requested|qt started' | head -20 || true
if [ "${listening}" -ne 1 ]; then
    hung=$(adb shell pidof "${package}" || true)
    if [ -n "${hung}" ]; then
        adb root >/dev/null 2>&1 || true
        adb wait-for-device
        adb shell debuggerd -b "${hung}" > "${out}/stacks.txt" 2>&1 || true
        adb shell debuggerd -j "${hung}" > "${out}/stacks-java.txt" 2>&1 || true
    fi
fi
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
if contains "$(adb shell dumpsys activity services "${package}")" 'ConnectionService'; then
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
conversation=0
for _ in $(seq 20); do
    dump=$(adb shell dumpsys notification --noredact)
    if contains "${dump}" "${test_key}"; then
        posted=1
        # A conversation, as WhatsApp's: the record from its key to the next.
        # Read from the same dump, and again until it shows: the first dump
        # to name the key can come before the record is complete.
        record=$(awk -v key="${test_key}" 'index($0, key) { on = 1 } on && /NotificationRecord\(/ && !index($0, key) { exit } on' <<<"${dump}")
        if contains "${record}" 'Notification$MessagingStyle'; then
            conversation=1
            break
        fi
    fi
    sleep 1
done
adb shell setprop debug.whatsappgo.notify_test 0
# What the checks above read, for when one of them fails.
adb shell dumpsys notification --noredact > "${out}/notifications.txt" 2>&1 || true
adb shell am start -W -n "${package}/org.whatsappgo.app.WhatsAppGoActivity" >/dev/null
sleep 3
cleared=0
if ! contains "$(adb shell dumpsys notification --noredact)" "${test_key}"; then
    cleared=1
fi
if ! contains "$(adb shell dumpsys activity services "${package}")" 'ConnectionService'; then
    service=0
fi

adb logcat -d > "${out}/logcat.txt"
# A native crash or a seccomp kill shows here, not as an exit status.
grep -E 'Fatal signal|FATAL EXCEPTION|SYS_SECCOMP|Undefined instruction' "${out}/logcat.txt" || true

if [ "${listening}" -ne 1 ]; then
    echo "The daemon inside the app never said it was listening; see ${out}/logcat.txt" >&2
    exit 1
fi
if [ "${alive}" -ne 1 ]; then
    echo "The app is no longer running; see ${out}/logcat.txt" >&2
    exit 1
fi
# The logo intro covers the window while it loads and must go once it has
# drawn; an intro left up would hide a working app. It is skipped when the
# system's animations are off, as on some emulators.
intro=$(grep -E 'whatsappgo: intro (shown|ended|skipped)' "${out}/logcat.txt" || true)
if ! contains "${intro}" 'intro skipped' && ! contains "${intro}" 'intro ended'; then
    echo "The logo intro never ended (${intro:-never shown}); see ${out}/logcat.txt and screen-15s.png" >&2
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
if [ "${conversation}" -ne 1 ]; then
    echo "The daemon's test notification is not a conversation (MessagingStyle); see ${out}/logcat.txt" >&2
    exit 1
fi
if [ "${cleared}" -ne 1 ]; then
    echo "Opening the app did not clear its message notifications; see ${out}/logcat.txt" >&2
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
echo "The daemon is listening, the app is still running, its window is drawn and it notifies; the screens are in ${out}"
