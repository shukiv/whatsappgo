#!/usr/bin/env bash
# Builds the Android app: the daemon as a Go shared library, then the window
# with Qt for Android, packed into an APK.
#
#   QT_ANDROID  Qt for Android of one ABI, e.g. ~/Qt/6.9.3/android_arm64_v8a
#   QT_HOST     the desktop Qt of the same version, e.g. ~/Qt/6.9.3/gcc_64
#   ANDROID_SDK_ROOT, ANDROID_NDK_ROOT
#   ABI         arm64-v8a (default) or x86_64, which the emulator runs
set -euo pipefail

project_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
abi="${ABI:-arm64-v8a}"
: "${QT_ANDROID:?set QT_ANDROID to Qt for Android, e.g. ~/Qt/6.9.3/android_arm64_v8a}"
: "${QT_HOST:?set QT_HOST to the desktop Qt of the same version}"
: "${ANDROID_SDK_ROOT:?}"
: "${ANDROID_NDK_ROOT:?}"

case "${abi}" in
    arm64-v8a) goarch=arm64 clang=aarch64-linux-android ;;
    x86_64) goarch=amd64 clang=x86_64-linux-android ;;
    *) echo "ABI must be arm64-v8a or x86_64, not ${abi}" >&2; exit 1 ;;
esac
# Qt 6.9 needs Android 9 (API 28) at least; the daemon is built for the same.
api=28
toolchain="${ANDROID_NDK_ROOT}/toolchains/llvm/prebuilt/linux-x86_64/bin"

cd "${project_root}"
version="$("${project_root}/scripts/version.sh")"
lib_dir="${project_root}/bin/android/${abi}"
mkdir -p "${lib_dir}"
# The SONAME is what the window's library records as its dependency. Without
# one it records this machine's path to the file, and a phone cannot load it.
GOOS=android GOARCH="${goarch}" CGO_ENABLED=1 CC="${toolchain}/${clang}${api}-clang" \
    go build -trimpath -buildmode=c-shared \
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
