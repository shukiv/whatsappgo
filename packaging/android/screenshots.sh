#!/usr/bin/env bash
# Pictures of the Android app for the README and posts, on an emulator, from
# an APK built with the screenshots tag (cmd/whatsappd/gateway_screenshots.go):
# its daemon shows made-up conversations instead of connecting to WhatsApp.
#
#   screenshots.sh WhatsAppGo-screenshots.apk [output-dir]
set -euo pipefail

apk="${1:?usage: screenshots.sh WhatsAppGo-screenshots.apk [output-dir]}"
out="${2:-android-screenshots}"
package=org.whatsappgo.app
mkdir -p "${out}"

shot() { clean_bar; sleep 2; adb exec-out screencap -p > "${out}/$1.png"; }
demo() { adb shell am broadcast -a com.android.systemui.demo -e command "$@" >/dev/null; }
# A clean status bar: full battery and signal, no notification icons. Sent
# again before every picture: SystemUI can drop it while it is still starting.
clean_bar() {
    demo enter
    demo battery -e level 100 -e plugged false
    demo network -e wifi show -e level 4 -e fully true
    demo network -e mobile show -e datatype none -e level 4 -e fully true
    demo notifications -e visible false
}

adb wait-for-device
adb shell wm size
adb install -r "${apk}"
adb shell pm grant "${package}" android.permission.POST_NOTIFICATIONS >/dev/null 2>&1 || true
adb shell dumpsys deviceidle whitelist "+${package}" >/dev/null 2>&1 || true
adb shell settings put global sysui_demo_allowed 1
adb shell cmd uimode night no
adb shell am start -W -n "${package}/org.whatsappgo.app.WhatsAppGoActivity"
# The arm64 app runs through the emulator's ARM translation: slow to start.
sleep 120
shot 1-list-light
adb shell uiautomator dump /sdcard/ui.xml >/dev/null 2>&1 && adb pull /sdcard/ui.xml "${out}/ui-list.xml" >/dev/null 2>&1 || true
# The newest chat is the first row.
adb shell input tap "${CHAT_TAP_X:-540}" "${CHAT_TAP_Y:-670}"
sleep 30
shot 2-chat-light
adb shell cmd uimode night yes
sleep 30
shot 3-chat-dark
adb shell input keyevent KEYCODE_BACK
sleep 20
shot 4-list-dark
adb logcat -d > "${out}/logcat.txt" || true
ls -l "${out}"
