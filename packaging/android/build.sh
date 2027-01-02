#!/usr/bin/env bash
# Builds the Android app: the daemon as a Go shared library, then the window
# with Qt for Android, packed into an APK.
#
#   QT_ANDROID  Qt for Android, arm64, e.g. ~/Qt/6.9.3/android_arm64_v8a
#   QT_HOST     the desktop Qt of the same version, e.g. ~/Qt/6.9.3/gcc_64
#   ANDROID_SDK_ROOT, ANDROID_NDK_ROOT
set -euo pipefail

project_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
# Phones only. An x86_64 build does not run: modernc's libc, under the
# store, calls lstat on x86_64, and Android's seccomp filter kills an app
# that does. The emulator runs this arm64 build through ARM translation.
abi=arm64-v8a
: "${QT_ANDROID:?set QT_ANDROID to Qt for Android, e.g. ~/Qt/6.9.3/android_arm64_v8a}"
: "${QT_HOST:?set QT_HOST to the desktop Qt of the same version}"
: "${ANDROID_SDK_ROOT:?}"
: "${ANDROID_NDK_ROOT:?}"

# Qt 6.9 needs Android 9 (API 28) at least; the daemon is built for the same.
api=28
toolchain="${ANDROID_NDK_ROOT}/toolchains/llvm/prebuilt/linux-x86_64/bin"

cd "${project_root}"
version="$("${project_root}/scripts/version.sh")"
lib_dir="${project_root}/bin/android/${abi}"
mkdir -p "${lib_dir}"
# The SONAME is what the window's library records as its dependency. Without
# one it records this machine's path to the file, and a phone cannot load it.
GOOS=android GOARCH=arm64 CGO_ENABLED=1 CC="${toolchain}/aarch64-linux-android${api}-clang" \
    go build -trimpath -buildmode=c-shared ${WHATSAPPGO_GO_TAGS:+-tags "${WHATSAPPGO_GO_TAGS}"} \
    -ldflags "-s -w -X main.version=${version} -extldflags=-Wl,-soname,libwhatsappd.so" \
    -o "${lib_dir}/libwhatsappd.so" ./cmd/whatsappd

build_dir="${project_root}/desktop/build-android-${abi}"
# Signed only when a key is given (QT_ANDROID_KEYSTORE_PATH, _ALIAS,
# _STORE_PASS and _KEY_PASS); otherwise the APK is unsigned and no phone
# installs it.
signing=()
if [ -n "${QT_ANDROID_KEYSTORE_PATH:-}" ]; then
    signing=(-DQT_ANDROID_SIGN_APK=ON)
fi
# No libwebp for Android yet: animated stickers show a still frame, which is
# the build's own tested path. pkg-config would otherwise hand over the build
# machine's library.
"${QT_ANDROID}/bin/qt-cmake" -S "${project_root}/desktop" -B "${build_dir}" -G Ninja \
    -DCMAKE_BUILD_TYPE=Release -DBUILD_TESTING=OFF \
    -DWHATSAPPGO_DISABLE_WEBP=ON \
    -DQT_HOST_PATH="${QT_HOST}" \
    -DANDROID_SDK_ROOT="${ANDROID_SDK_ROOT}" -DANDROID_NDK_ROOT="${ANDROID_NDK_ROOT}" \
    -DWHATSAPPGO_ANDROID_DAEMON="${lib_dir}/libwhatsappd.so" "${signing[@]}"
cmake --build "${build_dir}" --parallel "${JOBS:-$("${project_root}/scripts/build-jobs.sh")}"
cmake --build "${build_dir}" --target apk
