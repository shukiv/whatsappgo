#!/usr/bin/env bash
# Starts the APK on a running emulator or phone and checks that the daemon
# inside the app came up and the window stayed open. It saves the log and a
# screenshot in the output directory either way.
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
# The daemon in the app logs only when asked; its "listening on" line is the check.
adb shell setprop debug.whatsappgo.logs 1
adb logcat -c
adb shell monkey -p "${package}" -c android.intent.category.LAUNCHER 1 >/dev/null

listening=0
for _ in $(seq 90); do
    if adb logcat -d -s whatsappd:I | grep -q 'listening on'; then
        listening=1
        break
    fi
    sleep 1
done
# Long enough for the window to dial the daemon and ask for a pairing code.
sleep 15
alive=0
adb shell pidof "${package}" >/dev/null && alive=1

adb logcat -d > "${out}/logcat.txt"
adb exec-out screencap -p > "${out}/screen.png"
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
grep 'whatsappd' "${out}/logcat.txt" | head -20
echo "The daemon is listening and the app is still running; the screen is in ${out}/screen.png"
