#!/usr/bin/env bash
# Tests a built AppImage the way the AppImage catalog (appimage.github.io)
# tests it, so an image that would fail there fails here, before a release:
#
#   1. Nothing in it may need a newer glibc than the oldest Ubuntu LTS still in
#      standard support has: 2.35, Ubuntu 22.04. The catalog runs it there.
#   2. Started with no network, it must show a visible window with a name and
#      keep running. The catalog starts it under firejail --net=none on an
#      800x600 Xvfb, waits up to 30 seconds, and fails it otherwise.
#
# Usage:
#   xvfb-run -a -s '-screen 0 800x600x24' packaging/appimage/check.sh build/WhatsAppGo-x86_64.AppImage
# Needs firejail, xdotool and xprop (x11-utils).
set -euo pipefail

appimage="$(readlink -f "$1")"
# The aarch64 image is built on Ubuntu 24.04, because Qt's arm64 binaries
# need glibc 2.38; appimage.yml raises the limit for it.
max_glibc="${MAX_GLIBC:-2.35}"
work="$(mktemp -d)"
app_pid=""
cleanup() {
  if [[ -n "${app_pid}" ]]; then kill "${app_pid}" 2>/dev/null || true; sleep 2; fi
  rm -rf "${work}"
}
trap cleanup EXIT

cd "${work}"
"${appimage}" --appimage-extract >/dev/null
# Only what the image needs from the host counts, as in the catalog's
# code/check-libc.sh: an undefined reference to a GLIBC_x.y symbol version.
need="$(find squashfs-root -type f -exec objdump -T {} + 2>/dev/null \
  | grep '\*UND\*' | grep -oE 'GLIBC_[0-9]+\.[0-9]+' | sed 's/^GLIBC_//' | sort -uV | tail -n 1 || true)"
echo "newest glibc the AppImage needs: ${need:-none} (allowed: ${max_glibc})"
if [[ -n "${need}" && "$(printf '%s\n%s\n' "${need}" "${max_glibc}" | sort -V | tail -n 1)" != "${max_glibc}" ]]; then
  echo "error: the AppImage needs glibc ${need}, newer than the allowed ${max_glibc}; build it on an older Ubuntu" >&2
  exit 1
fi

# A profile of its own: never the one of a WhatsAppGo already running here,
# whose single-instance socket would answer and raise that window instead.
for dir in config data cache state runtime; do mkdir -p "${work}/${dir}"; done
chmod 700 "${work}/runtime"
export XDG_CONFIG_HOME="${work}/config" XDG_DATA_HOME="${work}/data" XDG_CACHE_HOME="${work}/cache" \
       XDG_STATE_HOME="${work}/state" XDG_RUNTIME_DIR="${work}/runtime"
# install-qt-action points these at the Qt it installed. Left set, the image
# would load that Qt instead of its own and pass with libraries it lacks.
unset LD_LIBRARY_PATH QT_PLUGIN_PATH QML2_IMPORT_PATH QML_IMPORT_PATH QT_ROOT_DIR
firejail --quiet --noprofile --net=none --appimage "${appimage}" >"${work}/app.log" 2>&1 &
app_pid=$!

# The catalog's test: xdotool --name reads only WM_NAME, so a window whose
# title is only in _NET_WM_NAME is found by its class and checked with xprop.
has_window() {
  local window
  xdotool search --onlyvisible --name '.' >/dev/null 2>&1 && return 0
  for window in $(xdotool search --onlyvisible --class '.' 2>/dev/null); do
    xprop -id "${window}" _NET_WM_NAME 2>/dev/null | grep -q '= "[^"]' && return 0
  done
  return 1
}

fail() {
  echo "error: $1" >&2
  echo "--- application output ---" >&2
  cat "${work}/app.log" >&2
  exit 1
}

for second in $(seq 1 30); do
  kill -0 "${app_pid}" 2>/dev/null || fail "with no network the AppImage exited after ${second}s, before showing a window"
  if has_window; then
    # The catalog takes its screenshot after this: it must still be there.
    sleep 5
    kill -0 "${app_pid}" 2>/dev/null || fail "with no network the AppImage showed a window, then exited"
    has_window || fail "with no network the AppImage's window went away"
    echo "with no network a window showed after ${second}s and stayed"
    exit 0
  fi
  sleep 1
done
fail "with no network no window showed within 30s"
