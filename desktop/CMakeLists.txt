cmake_minimum_required(VERSION 3.22)
project(WhatsAppGo VERSION 0.1.34 LANGUAGES CXX)

set(CMAKE_CXX_STANDARD 20)
set(CMAKE_CXX_STANDARD_REQUIRED ON)
set(CMAKE_AUTOMOC ON)
set(CMAKE_AUTORCC ON)

find_package(Qt6 6.5 REQUIRED COMPONENTS Core Gui Widgets Quick QuickControls2 Network Multimedia Svg)
# WhatsApp sends an animated sticker as an animated WebP, which no Qt image
# plugin decodes: the client decodes it itself through libwebp, and without
# the library it can only show a still frame and say animated stickers are
# unavailable. That is exactly what every published build said, because this
# was found quietly and nothing ever installed the library. A packaged build
# now insists on it rather than shipping that message to a reader.
option(WHATSAPPGO_REQUIRE_WEBP "Fail configuration when libwebp is missing" OFF)
# What a build without the library does is a code path of its own: it must show
# the still frame and start no decoder. It could only be reached on a machine
# that happened to lack libwebp, which is why it shipped unexercised; this
# switch lets the suite build it deliberately.
option(WHATSAPPGO_DISABLE_WEBP "Build without libwebp even when it is installed" OFF)
find_package(PkgConfig QUIET)
if(PkgConfig_FOUND AND NOT WHATSAPPGO_DISABLE_WEBP)
    pkg_check_modules(WEBP QUIET IMPORTED_TARGET libwebp libwebpdemux)
endif()
if(WHATSAPPGO_DISABLE_WEBP)
    set(WHATSAPPGO_WEBP "")
elseif(TARGET PkgConfig::WEBP)
    set(WHATSAPPGO_WEBP PkgConfig::WEBP)
else()
    # Homebrew and vcpkg install the library without a pkg-config file this
    # can always reach. Its own CMake package is tried first, because that is
    # what carries the libraries libwebp itself needs: a static build of it
    # does not link without sharpyuv, which naming the two files by hand
    # leaves out.
    find_package(WebP CONFIG QUIET)
    if(TARGET WebP::webpdemux)
        set(WHATSAPPGO_WEBP WebP::webp WebP::webpdemux)
    endif()
endif()
if(NOT WHATSAPPGO_WEBP AND NOT WHATSAPPGO_DISABLE_WEBP)
    find_path(WEBP_DEMUX_INCLUDE_DIR webp/demux.h)
    find_library(WEBP_LIBRARY NAMES webp libwebp)
    find_library(WEBP_DEMUX_LIBRARY NAMES webpdemux libwebpdemux)
    if(WEBP_DEMUX_INCLUDE_DIR AND WEBP_LIBRARY AND WEBP_DEMUX_LIBRARY)
        add_library(WhatsAppGo::WebP INTERFACE IMPORTED)
        target_include_directories(WhatsAppGo::WebP INTERFACE ${WEBP_DEMUX_INCLUDE_DIR})
        target_link_libraries(WhatsAppGo::WebP INTERFACE ${WEBP_DEMUX_LIBRARY} ${WEBP_LIBRARY})
        set(WHATSAPPGO_WEBP WhatsAppGo::WebP)
    endif()
endif()
if(WHATSAPPGO_WEBP)
    message(STATUS "Animated stickers: decoding through ${WHATSAPPGO_WEBP}")
else()
    if(WHATSAPPGO_REQUIRE_WEBP AND WHATSAPPGO_DISABLE_WEBP)
        message(FATAL_ERROR
            "WHATSAPPGO_REQUIRE_WEBP and WHATSAPPGO_DISABLE_WEBP are both on, "
            "which asks for libwebp to be required and left out at the same time.")
    endif()
    if(WHATSAPPGO_REQUIRE_WEBP)
        message(FATAL_ERROR
            "libwebp was not found, so animated stickers would not play in this build. "
            "Install libwebp-dev (Debian and Ubuntu), libwebp-devel (Fedora), webp (Homebrew) "
            "or libwebp (vcpkg), or configure with -DWHATSAPPGO_REQUIRE_WEBP=OFF to build without them.")
    endif()
    if(WHATSAPPGO_DISABLE_WEBP)
        message(STATUS "Animated stickers: left out of this build deliberately, so the client shows a still frame.")
    else()
        message(WARNING "libwebp was not found: animated stickers will not play in this build.")
    endif()
endif()

qt_standard_project_setup(REQUIRES 6.5)
qt_policy(SET QTP0004 NEW)

qt_add_executable(whatsappgo
    src/main.cpp
    src/uninstall.cpp
    src/uninstall.h
    src/lucideprovider.cpp
    src/lucideprovider.h
    src/messagemodel.cpp
    src/messagemodel.h
    src/profilemonitor.cpp
    src/profilemonitor.h
    src/rpcclient.cpp
    src/rpcclient.h
    src/photoquality.cpp
    src/photoquality.h
    src/videopreview.cpp
    src/videopreview.h
    src/updateinstaller.cpp
    src/updateinstaller.h
    src/traybehavior.cpp
    src/traybehavior.h
    src/desktopentry.cpp
    src/desktopentry.h
)

# main.cpp holds the test harness in one very large function. GCC 11, on the
# AppImage's ubuntu-22.04 runner, spent 18 to over 40 minutes optimising it at
# -O3 (GCC 14 takes under a minute). Nothing in it runs hot.
if(CMAKE_CXX_COMPILER_ID STREQUAL "GNU")
    set_source_files_properties(src/main.cpp PROPERTIES COMPILE_OPTIONS "-O1")
endif()

qt_add_resources(whatsappgo "desktop-assets"
    PREFIX "/"
    BASE "${CMAKE_CURRENT_SOURCE_DIR}/../assets"
    FILES "${CMAKE_CURRENT_SOURCE_DIR}/../assets/org.whatsappgo.Desktop.svg"
)

# WhatsApp Web renders in Roboto, which it ships as a webfont so it looks the
# same on a machine that has never installed it. Qt can only use families the
# font database knows, so the interface carries its own copy instead of relying
# on a distribution package. Apache-2.0; see fonts/Roboto-COPYRIGHT.
#
# BIG_RESOURCES is required, not an optimisation. Without it `rcc` emits the
# fonts as a C++ byte array — roughly 1.5 million lines for the CJK collection
# alone — and the compiler needs gigabytes of scratch space to assemble it.
qt_add_resources(whatsappgo "bundled-fonts"
    BIG_RESOURCES
    PREFIX "/fonts"
    BASE "${CMAKE_CURRENT_SOURCE_DIR}/fonts"
    FILES
        "${CMAKE_CURRENT_SOURCE_DIR}/fonts/NotoSansArabic-Regular.ttf"
        "${CMAKE_CURRENT_SOURCE_DIR}/fonts/NotoSansArmenian-Regular.ttf"
        "${CMAKE_CURRENT_SOURCE_DIR}/fonts/NotoSansBengali-Regular.ttf"
        "${CMAKE_CURRENT_SOURCE_DIR}/fonts/NotoSansCJK-Regular.ttc"
        "${CMAKE_CURRENT_SOURCE_DIR}/fonts/NotoSansCherokee-Regular.ttf"
        "${CMAKE_CURRENT_SOURCE_DIR}/fonts/NotoSansDevanagari-Regular.ttf"
        "${CMAKE_CURRENT_SOURCE_DIR}/fonts/NotoSansEthiopic-Regular.ttf"
        "${CMAKE_CURRENT_SOURCE_DIR}/fonts/NotoSansGeorgian-Regular.ttf"
        "${CMAKE_CURRENT_SOURCE_DIR}/fonts/NotoSansGujarati-Regular.ttf"
        "${CMAKE_CURRENT_SOURCE_DIR}/fonts/NotoSansGurmukhi-Regular.ttf"
        "${CMAKE_CURRENT_SOURCE_DIR}/fonts/NotoSansHebrew-Regular.ttf"
        "${CMAKE_CURRENT_SOURCE_DIR}/fonts/NotoSansKannada-Regular.ttf"
        "${CMAKE_CURRENT_SOURCE_DIR}/fonts/NotoSansKhmer-Regular.ttf"
        "${CMAKE_CURRENT_SOURCE_DIR}/fonts/NotoSansLao-Regular.ttf"
        "${CMAKE_CURRENT_SOURCE_DIR}/fonts/NotoSansMalayalam-Regular.ttf"
        "${CMAKE_CURRENT_SOURCE_DIR}/fonts/NotoSansMongolian-Regular.ttf"
        "${CMAKE_CURRENT_SOURCE_DIR}/fonts/NotoSansMyanmar-Regular.ttf"
        "${CMAKE_CURRENT_SOURCE_DIR}/fonts/NotoSansOriya-Regular.ttf"
        "${CMAKE_CURRENT_SOURCE_DIR}/fonts/NotoSansSinhala-Regular.ttf"
        "${CMAKE_CURRENT_SOURCE_DIR}/fonts/NotoSansSyriac-Regular.ttf"
        "${CMAKE_CURRENT_SOURCE_DIR}/fonts/NotoSansTamil-Regular.ttf"
        "${CMAKE_CURRENT_SOURCE_DIR}/fonts/NotoSansTelugu-Regular.ttf"
        "${CMAKE_CURRENT_SOURCE_DIR}/fonts/NotoSansThaana-Regular.ttf"
        "${CMAKE_CURRENT_SOURCE_DIR}/fonts/NotoSansThai-Regular.ttf"
        "${CMAKE_CURRENT_SOURCE_DIR}/fonts/Roboto-Bold.ttf"
        "${CMAKE_CURRENT_SOURCE_DIR}/fonts/Roboto-Medium.ttf"
        "${CMAKE_CURRENT_SOURCE_DIR}/fonts/Roboto-Regular.ttf"
)

# Android's system emoji font breaks Qt's line height, and a Linux desktop may
# have no emoji font at all; see fonts/README.md.
if(ANDROID OR (UNIX AND NOT APPLE))
    qt_add_resources(whatsappgo "bundled-emoji-font"
        BIG_RESOURCES
        PREFIX "/fonts"
        BASE "${CMAKE_CURRENT_SOURCE_DIR}/fonts"
        FILES
            "${CMAKE_CURRENT_SOURCE_DIR}/fonts/WhatsAppGoEmoji.ttf"
    )
endif()

set_source_files_properties(qml/Theme.qml PROPERTIES QT_QML_SINGLETON_TYPE TRUE)
set_source_files_properties(qml/Playback.qml PROPERTIES QT_QML_SINGLETON_TYPE TRUE)
set_source_files_properties(qml/SearchHighlight.qml PROPERTIES QT_QML_SINGLETON_TYPE TRUE)
set_source_files_properties(qml/MessageSummary.qml PROPERTIES QT_QML_SINGLETON_TYPE TRUE)
set_source_files_properties(qml/RowTime.qml PROPERTIES QT_QML_SINGLETON_TYPE TRUE)

qt_add_qml_module(whatsappgo
    URI org.whatsappgo
    VERSION 1.0
    NO_IMPORT_SCAN
    SOURCES
        src/appsettings.cpp
        src/appsettings.h
        src/gifcatalog.cpp
        src/gifcatalog.h
        src/videoposters.cpp
        src/videoposters.h
        src/stickermaker.cpp
        src/stickermaker.h
        src/composertext.cpp
        src/composertext.h
        src/composermentions.cpp
        src/composermentions.h
        src/searchmarks.cpp
        src/searchmarks.h
        src/videosurface.cpp
        src/videosurface.h
        src/stickeranimation.cpp
        src/stickeranimation.h
    QML_FILES
        qml/Main.qml
        qml/Theme.qml
        qml/Playback.qml
        qml/VideoViewer.qml
        qml/VideoPicture.qml
        qml/SearchHighlight.qml
        qml/MessageSummary.qml
        qml/RowTime.qml
        qml/SearchResultsPane.qml
        qml/ChatSearchPanel.qml
        qml/MessageHistoryDialog.qml
        qml/MessageDateDialog.qml
        qml/PairingPage.qml
        qml/ChatListDelegate.qml
        qml/ChatFilterBar.qml
        qml/ChatFilterChip.qml
        qml/MediaLibraryPane.qml
        qml/StarredPage.qml
        qml/BulkMediaActions.qml
        qml/AccountSwitcherButton.qml
        qml/StatusAvatar.qml
        qml/StatusPage.qml
        qml/StatusViewer.qml
        qml/ComposerLinkPreview.qml
        qml/NewChatPane.qml
        qml/MessageDelegate.qml
        qml/DocumentCard.qml
        qml/SelectableMessageText.qml
        qml/FeatureSection.qml
        qml/Avatar.qml
        qml/TintedIcon.qml
        qml/ThemedToolButton.qml
        qml/OverlayScrollBar.qml
        qml/StartPage.qml
        qml/ReadReceipt.qml
        qml/EmojiPicker.qml
        qml/ExpressionPanel.qml
        qml/InlineAnimation.qml
        qml/ExpressionButton.qml
        qml/ComposerEditMenu.qml
        qml/AttachmentMenu.qml
        qml/ContactShareDialog.qml
        qml/SettingsPane.qml
        qml/ProfilePhotoDialog.qml
        qml/WhatsAppGoSettings.qml
        qml/SettingsRow.qml
        qml/SettingsToggleRow.qml
        qml/SettingsChoiceRow.qml
        qml/DialogRadioButton.qml
        qml/DialogTextField.qml
        qml/WhatsAppDialog.qml
        qml/BugReportDialog.qml
        qml/WhatsAppMenuPopup.qml
        qml/WhatsAppMenuItem.qml
        qml/WhatsAppMenuDivider.qml
        qml/VoiceRecorder.qml
        qml/VoiceHoldButton.qml
        qml/VoiceHoldStrip.qml
        qml/VoiceRecordingPanel.qml
        qml/DetectedItemSheet.qml
        qml/SenderSheet.qml
        qml/MediaPreview.qml
        qml/ScheduleSendDialog.qml
        qml/ScheduledMessagesDialog.qml
        qml/ChatMediaViewer.qml
        qml/ContactInfoDrawer.qml
        qml/CopyableInfoText.qml
        qml/GroupInfoContent.qml
        qml/GroupInfoRow.qml
        qml/GroupMemberRow.qml
        qml/GroupActions.qml
        qml/GroupMetadataDialog.qml
        qml/GroupPhotoDialog.qml
        qml/FeatureRequest.qml
        qml/PollCreationDialog.qml
        qml/PollBubble.qml
        qml/DisappearingPage.qml
        qml/TimerChoiceRow.qml
        qml/InteractiveMessageDialog.qml
        qml/GroupInvitationDialog.qml
        qml/CommunityDetailsDialog.qml
        qml/GroupInviteQRDialog.qml
        qml/StatusAudienceDialog.qml
        qml/GroupPermissionsDialog.qml
        qml/GroupJoinRequestsDialog.qml
        qml/GroupCreationDialog.qml
        qml/MentionPicker.qml
        qml/CommunityCreationDialog.qml
		qml/MessageInfoDrawer.qml
    RESOURCES
        qml/icons/PoweredBy_200px-Black_HorizLogo.png
        qml/icons/PoweredBy_200px-White_HorizLogo.png
        qml/icons/LICENSE.lucide
        qml/icons/block.svg
        qml/icons/bell.svg
        qml/icons/shield.svg
        qml/icons/flag.svg
        qml/icons/calls.svg
        qml/icons/channels.svg
        qml/icons/check.svg
        qml/icons/clear-chat.svg
        qml/icons/dialpad.svg
        qml/icons/disappearing.svg
        qml/icons/select.svg
        qml/icons/check-check.svg
        qml/icons/chevron-down.svg
        qml/icons/chevrons-down.svg
        qml/icons/users.svg
        qml/icons/communities.svg
        qml/icons/download.svg
        qml/icons/forward.svg
        qml/icons/group-add.svg
        qml/icons/pause.svg
        qml/icons/pause-filled.svg
        qml/icons/play.svg
        qml/icons/play-filled.svg
        qml/icons/profile.svg
        qml/icons/sort.svg
        qml/icons/settings.svg
        qml/icons/star.svg
        qml/icons/star-filled.svg
        qml/icons/status.svg
        qml/icons/user-add.svg
        qml/icons/new-chat.svg
        qml/icons/menu.svg
        qml/icons/bug.svg
        qml/icons/search.svg
        qml/icons/attach.svg
        qml/icons/send.svg
        qml/icons/corner-down-left.svg
        qml/icons/mic.svg
        qml/icons/stop.svg
        qml/icons/close.svg
        qml/icons/smile.svg
        qml/icons/reconnect.svg
        qml/icons/logout.svg
        qml/icons/reply.svg
        qml/icons/heart.svg
        qml/icons/edit.svg
        qml/icons/delete.svg
        qml/icons/copy.svg
        qml/icons/rotate-left.svg
        qml/icons/rotate-right.svg
        qml/icons/user.svg
        qml/icons/pin.svg
        qml/icons/archive.svg
        qml/icons/back.svg
        qml/icons/mute.svg
        qml/icons/volume.svg
        qml/icons/volume-off.svg
        qml/icons/fullscreen.svg
        qml/icons/chats.svg
        qml/icons/sun.svg
        qml/icons/moon.svg
        qml/icons/phone.svg
        qml/icons/video.svg
        qml/icons/gallery.svg
        qml/icons/document.svg
        qml/icons/camera.svg
        qml/icons/headphones.svg
        qml/icons/contact.svg
        qml/icons/poll.svg
        qml/icons/calendar.svg
        qml/icons/sticker.svg
        qml/icons/link.svg
		qml/icons/info.svg
        qml/icons/lock.svg
        qml/icons/lock-filled.svg
        qml/icons/clock.svg
        qml/icons/clock-dashed.svg
        qml/icons/timer-badge.svg
        qml/icons/person-default.svg
        qml/icons/key.svg
        qml/icons/keyboard.svg
        qml/icons/circle-help.svg
        qml/icons/view-once.svg
        qml/icons/chevron-right.svg
        qml/icons/plus.svg
        qml/assets/chat-background.png
)

# The generated QML type registration includes <videosurface.h> by name.
target_include_directories(whatsappgo PRIVATE src)

target_link_libraries(whatsappgo PRIVATE
    Qt6::Core Qt6::Gui Qt6::Widgets Qt6::Quick Qt6::QuickControls2 Qt6::Network Qt6::Multimedia Qt6::Svg
)
if(WHATSAPPGO_WEBP)
    target_link_libraries(whatsappgo PRIVATE ${WHATSAPPGO_WEBP})
    target_compile_definitions(whatsappgo PRIVATE WHATSAPPGO_WEBP=1)
endif()

target_compile_definitions(whatsappgo PRIVATE
    QT_NO_CAST_FROM_ASCII
    QT_NO_CAST_TO_ASCII
)

# The daemon carries the platform's executable suffix; the desktop client looks
# for it next to itself under exactly this name.
if(WIN32)
    set(WHATSAPPGO_DAEMON_SUFFIX ".exe")
else()
    set(WHATSAPPGO_DAEMON_SUFFIX "")
endif()

set_target_properties(whatsappgo PROPERTIES
    # No console window behind the application on Windows. include(CTest)
    # below turns this off again for a testing tree, where the tests' own
    # output has to reach ctest.
    WIN32_EXECUTABLE ON
    # A .app bundle on macOS: the platform will not show a notification, a dock
    # icon or a menu bar for a bare executable.
    MACOSX_BUNDLE ON
    MACOSX_BUNDLE_BUNDLE_NAME "WhatsAppGo"
    MACOSX_BUNDLE_GUI_IDENTIFIER "org.whatsappgo.Desktop"
    MACOSX_BUNDLE_BUNDLE_VERSION "${PROJECT_VERSION}"
    MACOSX_BUNDLE_SHORT_VERSION_STRING "${PROJECT_VERSION}"
)

if(ANDROID)
    # Android runs the daemon inside the app, from a Go shared library that
    # packaging/android/build.sh builds: an app may not start a program it
    # wrote, and the system kills the processes an app starts.
    set(WHATSAPPGO_ANDROID_DAEMON "${CMAKE_CURRENT_SOURCE_DIR}/../bin/android/${ANDROID_ABI}/libwhatsappd.so"
        CACHE FILEPATH "The daemon built as an Android shared library")
    if(NOT EXISTS "${WHATSAPPGO_ANDROID_DAEMON}")
        message(FATAL_ERROR "${WHATSAPPGO_ANDROID_DAEMON} does not exist; build it with packaging/android/build.sh.")
    endif()
    add_library(whatsappd SHARED IMPORTED)
    set_target_properties(whatsappd PROPERTIES IMPORTED_LOCATION "${WHATSAPPGO_ANDROID_DAEMON}")
    # log: main() writes start-up checkpoints before Qt's own logging is up.
    target_link_libraries(whatsappgo PRIVATE whatsappd log)
    # A phone refuses an update whose version code is not higher than the
    # installed one, so it follows the release number.
    math(EXPR WHATSAPPGO_VERSION_CODE
         "${PROJECT_VERSION_MAJOR} * 1000000 + ${PROJECT_VERSION_MINOR} * 1000 + ${PROJECT_VERSION_PATCH}")
    set_target_properties(whatsappgo PROPERTIES
        # The manifest turns backup and transfer off; it says why.
        QT_ANDROID_PACKAGE_SOURCE_DIR "${CMAKE_CURRENT_SOURCE_DIR}/../packaging/android/package"
        QT_ANDROID_PACKAGE_NAME "org.whatsappgo.app"
        QT_ANDROID_APP_NAME "WhatsAppGo"
        QT_ANDROID_MIN_SDK_VERSION 28
        QT_ANDROID_TARGET_SDK_VERSION 35
        QT_ANDROID_VERSION_NAME "${PROJECT_VERSION}"
        QT_ANDROID_VERSION_CODE ${WHATSAPPGO_VERSION_CODE}
        QT_ANDROID_EXTRA_LIBS "${WHATSAPPGO_ANDROID_DAEMON}"
    )
elseif(APPLE)
    # Inside the bundle the daemon sits beside the client in Contents/MacOS,
    # which is the first place daemonExecutable() looks.
    install(TARGETS whatsappgo BUNDLE DESTINATION .)
    install(PROGRAMS
        ${CMAKE_CURRENT_SOURCE_DIR}/../bin/whatsappd
        ${CMAKE_CURRENT_SOURCE_DIR}/../bin/whatsappctl
        DESTINATION whatsappgo.app/Contents/MacOS
    )
elseif(WIN32)
    install(TARGETS whatsappgo RUNTIME DESTINATION .)
    install(PROGRAMS
        ${CMAKE_CURRENT_SOURCE_DIR}/../bin/whatsappd${WHATSAPPGO_DAEMON_SUFFIX}
        ${CMAKE_CURRENT_SOURCE_DIR}/../bin/whatsappctl${WHATSAPPGO_DAEMON_SUFFIX}
        DESTINATION .
    )
else()
    install(TARGETS whatsappgo RUNTIME DESTINATION bin)
    install(PROGRAMS
        ${CMAKE_CURRENT_SOURCE_DIR}/../bin/whatsappd
        ${CMAKE_CURRENT_SOURCE_DIR}/../bin/whatsappctl
        DESTINATION bin
    )
    # Freedesktop metadata has no meaning on Windows or macOS, which describe
    # an application through the executable itself.
    install(FILES ../packaging/applications/org.whatsappgo.Desktop.desktop
            DESTINATION share/applications)
    install(FILES ../assets/org.whatsappgo.Desktop.svg
            DESTINATION share/icons/hicolor/scalable/apps)
endif()

include(CTest)
if(BUILD_TESTING)
    # A Windows GUI subsystem binary has no console, so everything a --*-test
    # run writes to stdout or stderr is discarded and a failure reports nothing
    # at all. The release scripts configure with BUILD_TESTING=OFF and still
    # get a windowless binary.
    set_target_properties(whatsappgo PROPERTIES WIN32_EXECUTABLE OFF)

    # desktop-backend-lifecycle starts the real daemon, which the client looks
    # for beside itself. `make desktop` copies it there; a bare cmake build
    # never did, so the test could only pass in a tree built through the
    # Makefile. Copy it here too when it has been built.
    set(WHATSAPPGO_BUILT_DAEMON "${CMAKE_CURRENT_SOURCE_DIR}/../bin/whatsappd${CMAKE_EXECUTABLE_SUFFIX}")
    if(EXISTS "${WHATSAPPGO_BUILT_DAEMON}")
        add_custom_command(TARGET whatsappgo POST_BUILD
            COMMAND ${CMAKE_COMMAND} -E copy_if_different
                    "${WHATSAPPGO_BUILT_DAEMON}"
                    "$<TARGET_FILE_DIR:whatsappgo>/whatsappd${CMAKE_EXECUTABLE_SUFFIX}"
            VERBATIM
        )
    endif()
    qt_add_executable(profile-monitor-test
        tests/ProfileMonitor.cpp
        src/profilemonitor.cpp
        src/profilemonitor.h
    )
    target_include_directories(profile-monitor-test PRIVATE src)
    target_link_libraries(profile-monitor-test PRIVATE Qt6::Core Qt6::Network)
    # A Unix socket path cannot exceed 104 characters on macOS, and a runner's
    # build directory alone spends most of that: the tests that serve a socket
    # under one failed with "QLocalServer::listen: Name error". The suffix
    # keeps two build trees on one machine apart.
    if(UNIX)
        string(MD5 whatsappgo_build_hash "${CMAKE_BINARY_DIR}")
        string(SUBSTRING "${whatsappgo_build_hash}" 0 8 whatsappgo_build_hash)
        set(WHATSAPPGO_TEST_RUNTIME_BASE "/tmp/wag-${whatsappgo_build_hash}")
    else()
        set(WHATSAPPGO_TEST_RUNTIME_BASE "${CMAKE_BINARY_DIR}/rt")
    endif()

    add_test(NAME desktop-profile-monitor COMMAND profile-monitor-test)
    set_tests_properties(desktop-profile-monitor PROPERTIES TIMEOUT 10)

    qt_add_executable(pairing-auto-start-test
        tests/PairingAutoStart.cpp
        src/messagemodel.cpp
        src/messagemodel.h
        src/profilemonitor.cpp
        src/profilemonitor.h
        src/rpcclient.cpp
        src/rpcclient.h
        src/updateinstaller.cpp
        src/updateinstaller.h
    )
    target_include_directories(pairing-auto-start-test PRIVATE src)
    target_link_libraries(pairing-auto-start-test PRIVATE Qt6::Core Qt6::Gui Qt6::Network)

    qt_add_executable(presence-updates-test
        tests/PresenceUpdates.cpp
        src/messagemodel.cpp
        src/messagemodel.h
        src/profilemonitor.cpp
        src/profilemonitor.h
        src/rpcclient.cpp
        src/rpcclient.h
        src/updateinstaller.cpp
        src/updateinstaller.h
    )
    target_include_directories(presence-updates-test PRIVATE src)
    target_link_libraries(presence-updates-test PRIVATE Qt6::Core Qt6::Gui Qt6::Network)

    qt_add_executable(update-flow-test
        tests/UpdateFlow.cpp
        src/messagemodel.cpp
        src/messagemodel.h
        src/profilemonitor.cpp
        src/profilemonitor.h
        src/rpcclient.cpp
        src/rpcclient.h
        src/updateinstaller.cpp
        src/updateinstaller.h
    )
    target_include_directories(update-flow-test PRIVATE src)
    target_link_libraries(update-flow-test PRIVATE Qt6::Core Qt6::Gui Qt6::Network)

    qt_add_executable(chat-list-updates-test
        tests/ChatListUpdates.cpp
        src/messagemodel.cpp
        src/messagemodel.h
        src/profilemonitor.cpp
        src/profilemonitor.h
        src/rpcclient.cpp
        src/rpcclient.h
        src/updateinstaller.cpp
        src/updateinstaller.h
    )
    target_include_directories(chat-list-updates-test PRIVATE src)
    target_link_libraries(chat-list-updates-test PRIVATE Qt6::Core Qt6::Gui Qt6::Network)

    qt_add_executable(conversation-updates-test
        tests/ConversationUpdates.cpp
        tests/PrivacySettings.cpp
        src/messagemodel.cpp
        src/messagemodel.h
        src/profilemonitor.cpp
        src/profilemonitor.h
        src/rpcclient.cpp
        src/rpcclient.h
        src/updateinstaller.cpp
        src/updateinstaller.h
    )
    target_include_directories(conversation-updates-test PRIVATE src)
    target_link_libraries(conversation-updates-test PRIVATE Qt6::Core Qt6::Gui Qt6::Network)

    qt_add_executable(video-surface-test
        tests/VideoSurface.cpp
        src/videosurface.cpp
        src/videosurface.h
    )
    target_include_directories(video-surface-test PRIVATE src)
    target_link_libraries(video-surface-test PRIVATE Qt6::Core Qt6::Gui Qt6::Quick Qt6::Multimedia)

    qt_add_executable(notification-routing-test
        tests/NotificationRouting.cpp
        src/messagemodel.cpp
        src/messagemodel.h
        src/profilemonitor.cpp
        src/profilemonitor.h
        src/rpcclient.cpp
        src/rpcclient.h
        src/updateinstaller.cpp
        src/updateinstaller.h
    )
    target_include_directories(notification-routing-test PRIVATE src)
    target_link_libraries(notification-routing-test PRIVATE Qt6::Core Qt6::Gui Qt6::Network)

    qt_add_executable(backend-probe-test
        tests/BackendProbe.cpp
        src/messagemodel.cpp
        src/messagemodel.h
        src/profilemonitor.cpp
        src/profilemonitor.h
        src/rpcclient.cpp
        src/rpcclient.h
        src/updateinstaller.cpp
        src/updateinstaller.h
    )
    target_include_directories(backend-probe-test PRIVATE src)
    target_link_libraries(backend-probe-test PRIVATE Qt6::Core Qt6::Gui Qt6::Network)

    qt_add_executable(link-preview-upgrade-test
        tests/LinkPreviewUpgrade.cpp
        src/messagemodel.cpp
        src/messagemodel.h
        src/profilemonitor.cpp
        src/profilemonitor.h
        src/rpcclient.cpp
        src/rpcclient.h
        src/updateinstaller.cpp
        src/updateinstaller.h
    )
    target_include_directories(link-preview-upgrade-test PRIVATE src)
    target_link_libraries(link-preview-upgrade-test PRIVATE Qt6::Core Qt6::Gui Qt6::Network)

    qt_add_executable(profile-display-names-test
        tests/ProfileDisplayNames.cpp
        src/messagemodel.cpp
        src/messagemodel.h
        src/profilemonitor.cpp
        src/profilemonitor.h
        src/rpcclient.cpp
        src/rpcclient.h
        src/updateinstaller.cpp
        src/updateinstaller.h
    )
    qt_add_executable(video-send-test
        tests/VideoSend.cpp
        src/messagemodel.cpp
        src/messagemodel.h
        src/profilemonitor.cpp
        src/profilemonitor.h
        src/rpcclient.cpp
        src/rpcclient.h
        src/updateinstaller.cpp
        src/updateinstaller.h
    )
    target_include_directories(video-send-test PRIVATE src)
    target_link_libraries(video-send-test PRIVATE Qt6::Core Qt6::Gui Qt6::Network)
    add_test(NAME desktop-video-send COMMAND video-send-test)
    set_tests_properties(desktop-video-send PROPERTIES ENVIRONMENT "QT_QPA_PLATFORM=offscreen" TIMEOUT 60)

    foreach(rpc_target pairing-auto-start-test presence-updates-test update-flow-test
            chat-list-updates-test conversation-updates-test notification-routing-test
            backend-probe-test link-preview-upgrade-test profile-display-names-test
            video-send-test)
        target_sources(${rpc_target} PRIVATE src/photoquality.cpp src/photoquality.h
            src/videopreview.cpp src/videopreview.h)
        target_link_libraries(${rpc_target} PRIVATE Qt6::Multimedia)
    endforeach()
    target_include_directories(profile-display-names-test PRIVATE src)
    target_link_libraries(profile-display-names-test PRIVATE Qt6::Core Qt6::Gui Qt6::Network)
    add_test(NAME desktop-profile-display-names COMMAND profile-display-names-test)
    add_test(NAME desktop-conversation-updates COMMAND conversation-updates-test)
    add_test(NAME desktop-privacy-settings COMMAND conversation-updates-test --privacy-settings)
    set_tests_properties(desktop-privacy-settings PROPERTIES TIMEOUT 20)
    add_test(NAME desktop-video-surface COMMAND video-surface-test)
    set_tests_properties(desktop-video-surface PROPERTIES ENVIRONMENT "QT_QPA_PLATFORM=offscreen")

    qt_add_executable(video-preview-test
        tests/VideoPreview.cpp
        src/videopreview.cpp
        src/videopreview.h
        src/videoposters.cpp
        src/videoposters.h
    )
    target_include_directories(video-preview-test PRIVATE src)
    target_link_libraries(video-preview-test PRIVATE Qt6::Core Qt6::Gui Qt6::Multimedia Qt6::Qml)
    add_test(NAME desktop-video-preview COMMAND video-preview-test)
    set_tests_properties(desktop-video-preview PROPERTIES ENVIRONMENT "QT_QPA_PLATFORM=offscreen" TIMEOUT 20)
    add_test(NAME desktop-notification-routing COMMAND notification-routing-test)
    add_test(NAME desktop-backend-probe COMMAND backend-probe-test)
    set_tests_properties(desktop-profile-display-names PROPERTIES TIMEOUT 5)

    qt_add_executable(message-model-test
        tests/MessageModel.cpp
        src/messagemodel.cpp
        src/messagemodel.h
    )
    target_include_directories(message-model-test PRIVATE src)
    target_link_libraries(message-model-test PRIVATE Qt6::Core Qt6::Gui)
    add_test(NAME desktop-message-model COMMAND message-model-test)
    set_tests_properties(desktop-message-model PROPERTIES TIMEOUT 10)

    qt_add_executable(tray-behavior-test
        tests/TrayBehavior.cpp
        src/traybehavior.cpp
        src/traybehavior.h
    )
    target_include_directories(tray-behavior-test PRIVATE src)
    target_link_libraries(tray-behavior-test PRIVATE Qt6::Gui)
    add_test(NAME desktop-tray-behavior COMMAND tray-behavior-test)
    set_tests_properties(desktop-tray-behavior PROPERTIES TIMEOUT 10 ENVIRONMENT "QT_QPA_PLATFORM=offscreen")
    if(UNIX AND NOT APPLE)
        add_test(NAME desktop-tray-late-watcher
            COMMAND ${CMAKE_CURRENT_SOURCE_DIR}/tests/TrayLateWatcher.sh
                $<TARGET_FILE:whatsappgo>
                ${CMAKE_CURRENT_SOURCE_DIR}/tests/StatusNotifierWatcher.py
                ${CMAKE_CURRENT_BINARY_DIR}/tray-late-watcher-test
                ${WHATSAPPGO_TEST_RUNTIME_BASE}/tw
        )
        set_tests_properties(desktop-tray-late-watcher PROPERTIES TIMEOUT 40 SKIP_RETURN_CODE 77)
    endif()

    add_test(NAME desktop-bundled-font COMMAND whatsappgo --bundled-font-test)
    set_tests_properties(desktop-bundled-font PROPERTIES
        ENVIRONMENT "QT_QPA_PLATFORM=offscreen"
        TIMEOUT 15
    )

    add_test(NAME desktop-qml-smoke COMMAND whatsappgo --smoke-test)
    add_test(NAME desktop-menu-placement COMMAND whatsappgo --menu-placement-test)
    set_tests_properties(desktop-qml-smoke PROPERTIES
        ENVIRONMENT "QT_QPA_PLATFORM=offscreen"
        TIMEOUT 10
    )
    # Plasma Mobile names its own style, org.kde.breeze, which an AppImage
    # does not carry. A style that is not installed must not stop the window.
    add_test(NAME desktop-missing-style COMMAND whatsappgo --smoke-test)
    set_tests_properties(desktop-missing-style PROPERTIES
        ENVIRONMENT "QT_QPA_PLATFORM=offscreen;QT_QUICK_CONTROLS_STYLE=org.example.notinstalled"
        TIMEOUT 10
    )
    # The menus are measured on a window that has been laid out, so this one
    # shows a window. There is no display on CI, hence the offscreen platform.
    set_tests_properties(desktop-menu-placement PROPERTIES
        ENVIRONMENT "QT_QPA_PLATFORM=offscreen"
        TIMEOUT 20
    )
    add_test(NAME desktop-clean-startup
        COMMAND ${CMAKE_COMMAND}
            -DAPP=$<TARGET_FILE:whatsappgo>
            -P ${CMAKE_CURRENT_SOURCE_DIR}/tests/CleanStartup.cmake
    )
    set_tests_properties(desktop-clean-startup PROPERTIES TIMEOUT 10)
    if(UNIX)
        # Its stand-in for the terminal client is a shell script.
        add_test(NAME desktop-tui-flag
            COMMAND ${CMAKE_COMMAND}
                -DAPP=$<TARGET_FILE:whatsappgo>
                -DWORK=${CMAKE_CURRENT_BINARY_DIR}/tui-flag-test
                -P ${CMAKE_CURRENT_SOURCE_DIR}/tests/TerminalClient.cmake
        )
        set_tests_properties(desktop-tui-flag PROPERTIES TIMEOUT 10)
    endif()
    add_test(NAME desktop-light-theme COMMAND whatsappgo --theme light --smoke-test)
    add_test(NAME desktop-dark-theme COMMAND whatsappgo --theme dark --smoke-test)
    add_test(NAME desktop-search-navigation COMMAND whatsappgo --search-navigation-test)
    add_test(NAME desktop-message-interactions COMMAND whatsappgo --message-interaction-test)
    add_test(NAME desktop-schedule-send COMMAND whatsappgo --schedule-send-test)
    add_test(NAME desktop-channel-posts COMMAND whatsappgo --channel-posts-test)
    add_test(NAME desktop-voice-seek COMMAND whatsappgo --voice-seek-test)
    # On a phone a tap outside a menu only closes it; a tap on a row runs it.
    add_test(NAME desktop-touch-menu COMMAND whatsappgo --touch-menu-test)
    set_tests_properties(desktop-touch-menu PROPERTIES ENVIRONMENT "QT_QPA_PLATFORM=offscreen" TIMEOUT 90)
    add_test(NAME desktop-voice-gesture COMMAND whatsappgo --voice-gesture-test)
    set_tests_properties(desktop-voice-gesture PROPERTIES ENVIRONMENT "QT_QPA_PLATFORM=offscreen" TIMEOUT 30)
    # These three never named the platform plugin, so they aborted on every
    # machine without a display and had been failing in CI since the day it
    # started running this suite.
    set_tests_properties(desktop-schedule-send desktop-channel-posts desktop-voice-seek
        PROPERTIES ENVIRONMENT "QT_QPA_PLATFORM=offscreen")
    add_test(NAME desktop-prompt-choices COMMAND whatsappgo --prompt-choices-test)
    add_test(NAME desktop-interactive-methods COMMAND whatsappgo --interactive-methods-test)
    set_tests_properties(desktop-prompt-choices PROPERTIES ENVIRONMENT "QT_QPA_PLATFORM=offscreen")
    set_tests_properties(desktop-interactive-methods PROPERTIES ENVIRONMENT "QT_QPA_PLATFORM=offscreen")
    add_test(NAME desktop-sticker-grid COMMAND whatsappgo --sticker-grid-test)
    add_test(NAME desktop-gif-grid COMMAND whatsappgo --gif-grid-test)
    set_tests_properties(desktop-gif-grid PROPERTIES ENVIRONMENT "QT_QPA_PLATFORM=offscreen")
    add_test(NAME desktop-sticker-animation COMMAND whatsappgo --sticker-animation-test)
    set_tests_properties(desktop-sticker-animation PROPERTIES ENVIRONMENT "QT_QPA_PLATFORM=offscreen")
    set_tests_properties(desktop-sticker-grid PROPERTIES ENVIRONMENT "QT_QPA_PLATFORM=offscreen")
    add_test(NAME desktop-message-history COMMAND whatsappgo --message-history-test)
    add_test(NAME desktop-message-receipts COMMAND whatsappgo --message-receipts-test)
    add_test(NAME desktop-clipboard-images COMMAND whatsappgo --clipboard-image-test)
    add_test(NAME desktop-layout-regressions COMMAND whatsappgo --layout-regression-test)
    add_test(NAME desktop-media-preview COMMAND whatsappgo --media-preview-test)
    add_test(NAME desktop-chat-filters COMMAND whatsappgo --chat-filter-test)
    add_test(NAME desktop-chat-row-menu COMMAND whatsappgo --chat-row-menu-test)
    add_test(NAME desktop-search-results COMMAND whatsappgo --search-results-test)
    add_test(NAME desktop-archived-list COMMAND whatsappgo --archived-list-test)
    add_test(NAME desktop-narrow-layout COMMAND whatsappgo --narrow-layout-test)
    # A stub daemon serves this one too, from a runtime directory of its own.
    set_tests_properties(desktop-narrow-layout PROPERTIES TIMEOUT 60
        ENVIRONMENT "QT_QPA_PLATFORM=offscreen;XDG_RUNTIME_DIR=${WHATSAPPGO_TEST_RUNTIME_BASE}/nl;XDG_DATA_HOME=${CMAKE_CURRENT_BINARY_DIR}/narrow-layout-test/data;XDG_CACHE_HOME=${CMAKE_CURRENT_BINARY_DIR}/narrow-layout-test/cache;XDG_CONFIG_HOME=${CMAKE_CURRENT_BINARY_DIR}/narrow-layout-test/config")
    # Its own runtime directory, so the stub it serves is never a real daemon.
    set_tests_properties(desktop-archived-list PROPERTIES TIMEOUT 30
        ENVIRONMENT "QT_QPA_PLATFORM=offscreen;XDG_RUNTIME_DIR=${WHATSAPPGO_TEST_RUNTIME_BASE}/al;XDG_DATA_HOME=${CMAKE_CURRENT_BINARY_DIR}/archived-list-test/data;XDG_CACHE_HOME=${CMAKE_CURRENT_BINARY_DIR}/archived-list-test/cache;XDG_CONFIG_HOME=${CMAKE_CURRENT_BINARY_DIR}/archived-list-test/config")
    add_test(NAME desktop-video-download COMMAND whatsappgo --video-download-test)
    set_tests_properties(desktop-video-download PROPERTIES TIMEOUT 30
        ENVIRONMENT "QT_QPA_PLATFORM=offscreen;HOME=${CMAKE_CURRENT_BINARY_DIR}/video-download-test/home;XDG_RUNTIME_DIR=${WHATSAPPGO_TEST_RUNTIME_BASE}/vd;XDG_DATA_HOME=${CMAKE_CURRENT_BINARY_DIR}/video-download-test/data;XDG_CACHE_HOME=${CMAKE_CURRENT_BINARY_DIR}/video-download-test/cache;XDG_CONFIG_HOME=${CMAKE_CURRENT_BINARY_DIR}/video-download-test/config")
    add_test(NAME desktop-profile-removal COMMAND whatsappgo --profile-removal-test)
    # The same removal with the per-account monitors constructed, which is how
    # the application runs it. WHATSAPPGO_BACKEND points at a program that exits
    # at once, so no daemon is left behind - which also means the monitors never
    # reach a live socket. This covers the teardown path; it does not reproduce
    # the crash that needed a connected monitor. See docs for that repro.
    add_test(NAME desktop-profile-removal-monitored COMMAND whatsappgo --profile-removal-test)
    add_test(NAME desktop-backend-lifecycle COMMAND whatsappgo --profile lifecycle-test --backend-lifecycle-test)
    add_test(NAME desktop-resize-rendering COMMAND whatsappgo --resize-rendering-test)
    add_test(NAME desktop-channel-row COMMAND whatsappgo --channel-row-test)
    add_test(NAME desktop-message-layout COMMAND whatsappgo --message-layout-test)
    add_test(NAME desktop-message-scroll COMMAND whatsappgo --message-scroll-test)
    add_test(NAME desktop-pairing-auto-start COMMAND pairing-auto-start-test)
    add_test(NAME desktop-presence-updates COMMAND presence-updates-test)
    add_test(NAME desktop-chat-list-updates COMMAND chat-list-updates-test)
    add_test(NAME desktop-update-flow COMMAND update-flow-test)
    set_tests_properties(desktop-update-flow PROPERTIES TIMEOUT 15)
    add_test(NAME desktop-link-preview-upgrade COMMAND link-preview-upgrade-test)
    add_test(NAME desktop-system-integration COMMAND whatsappgo --desktop-integration-test)
    add_test(NAME desktop-contact-info COMMAND whatsappgo --contact-info-test)
    add_test(NAME desktop-file-drop COMMAND whatsappgo --file-drop-test)
    # Every other window-opening test names the platform plugin; this one did
    # not, so it tried to reach a display and aborted on any headless machine.
    set_tests_properties(desktop-file-drop PROPERTIES ENVIRONMENT "QT_QPA_PLATFORM=offscreen")
    add_test(NAME desktop-status-stories COMMAND whatsappgo --status-stories-test)
    add_test(NAME desktop-file-urls COMMAND whatsappgo --file-url-test)
    set_tests_properties(desktop-file-urls PROPERTIES ENVIRONMENT "QT_QPA_PLATFORM=offscreen")
    add_test(NAME desktop-style-detection COMMAND whatsappgo --style-detection-test)
    set_tests_properties(desktop-style-detection PROPERTIES ENVIRONMENT "QT_QPA_PLATFORM=offscreen")
    add_test(NAME desktop-update-settings COMMAND whatsappgo --update-settings-test)
    add_test(NAME desktop-uninstall COMMAND whatsappgo --uninstall-test)
    # Uninstalling deletes accounts, so the test is given an installation of its
    # own: these directories are the only ones it can reach.
    set_tests_properties(desktop-uninstall PROPERTIES
        ENVIRONMENT "QT_QPA_PLATFORM=offscreen;WHATSAPPGO_BACKEND=/bin/false;XDG_RUNTIME_DIR=${WHATSAPPGO_TEST_RUNTIME_BASE}/un;XDG_DATA_HOME=${CMAKE_CURRENT_BINARY_DIR}/uninstall-test/data;XDG_CACHE_HOME=${CMAKE_CURRENT_BINARY_DIR}/uninstall-test/cache;XDG_CONFIG_HOME=${CMAKE_CURRENT_BINARY_DIR}/uninstall-test/config")
    add_test(NAME desktop-platform-theme COMMAND whatsappgo --platform-theme-test)
    # The program builds its QApplication before it reads which test to run, so
    # every test needs a platform plugin whatever it goes on to do. Without
    # this one it tried to reach a display and aborted on any machine with
    # none, which is every machine the suite runs on in CI.
    set_tests_properties(desktop-platform-theme PROPERTIES ENVIRONMENT "QT_QPA_PLATFORM=offscreen")
    # A launcher entry is a freedesktop file, and installDesktopEntry writes
    # none anywhere else: on macOS and Windows this test asked for two files
    # and was handed none, which is how it failed on both for as long as it
    # ran there. The XDG directories below do not redirect anything on those
    # systems either, so it would write into the real one if it ever could.
    if(CMAKE_SYSTEM_NAME STREQUAL "Linux")
        add_test(NAME desktop-desktop-entry COMMAND whatsappgo --desktop-entry-test)
        # Writing a launcher entry puts a file in the applications menu, so the
        # test is given a menu of its own rather than the one on this computer.
        set_tests_properties(desktop-desktop-entry PROPERTIES
            ENVIRONMENT "QT_QPA_PLATFORM=offscreen;WHATSAPPGO_BACKEND=/bin/false;XDG_RUNTIME_DIR=${WHATSAPPGO_TEST_RUNTIME_BASE}/de;XDG_DATA_HOME=${CMAKE_CURRENT_BINARY_DIR}/desktop-entry-test/data;XDG_CACHE_HOME=${CMAKE_CURRENT_BINARY_DIR}/desktop-entry-test/cache;XDG_CONFIG_HOME=${CMAKE_CURRENT_BINARY_DIR}/desktop-entry-test/config"
            TIMEOUT 10)
    endif()
    add_test(NAME desktop-composer-drafts COMMAND whatsappgo --composer-draft-test)
    # The drafts test adds and switches accounts, so it needs settings of its
    # own and a backend that cannot start: it must never touch the accounts the
    # person running the suite actually uses.
    set_tests_properties(desktop-composer-drafts PROPERTIES
        ENVIRONMENT "QT_QPA_PLATFORM=offscreen;WHATSAPPGO_BACKEND=/bin/false;XDG_RUNTIME_DIR=${WHATSAPPGO_TEST_RUNTIME_BASE}/cd;XDG_DATA_HOME=${CMAKE_CURRENT_BINARY_DIR}/composer-draft-test/data;XDG_CACHE_HOME=${CMAKE_CURRENT_BINARY_DIR}/composer-draft-test/cache;XDG_CONFIG_HOME=${CMAKE_CURRENT_BINARY_DIR}/composer-draft-test/config"
        TIMEOUT 15
    )
    set_tests_properties(desktop-update-settings PROPERTIES ENVIRONMENT "QT_QPA_PLATFORM=offscreen" TIMEOUT 15)
    add_test(NAME desktop-bug-report COMMAND whatsappgo --profile bug-report-test --bug-report-test)
    # Browser feedback must not race a real backend's startup failures. Use
    # the in-process stub with isolated settings and a separate Windows pipe.
    set_tests_properties(desktop-bug-report PROPERTIES
        ENVIRONMENT "QT_QPA_PLATFORM=offscreen;XDG_RUNTIME_DIR=${WHATSAPPGO_TEST_RUNTIME_BASE}/br;XDG_DATA_HOME=${CMAKE_CURRENT_BINARY_DIR}/bug-report-test/data;XDG_CACHE_HOME=${CMAKE_CURRENT_BINARY_DIR}/bug-report-test/cache;XDG_CONFIG_HOME=${CMAKE_CURRENT_BINARY_DIR}/bug-report-test/config"
        TIMEOUT 15
    )
    add_test(NAME desktop-presence-display COMMAND whatsappgo --presence-display-test)
    set_tests_properties(desktop-light-theme desktop-dark-theme PROPERTIES
        ENVIRONMENT "QT_QPA_PLATFORM=offscreen"
        TIMEOUT 10
    )
    set_tests_properties(desktop-search-navigation PROPERTIES
        ENVIRONMENT "QT_QPA_PLATFORM=offscreen"
        TIMEOUT 10
    )
    set_tests_properties(desktop-message-interactions PROPERTIES
        ENVIRONMENT "QT_QPA_PLATFORM=offscreen"
        TIMEOUT 10
    )
    set_tests_properties(desktop-message-history PROPERTIES
        ENVIRONMENT "QT_QPA_PLATFORM=offscreen"
        TIMEOUT 30
    )
    set_tests_properties(desktop-message-receipts PROPERTIES
        ENVIRONMENT "QT_QPA_PLATFORM=offscreen"
        TIMEOUT 30
    )
    set_tests_properties(desktop-clipboard-images PROPERTIES
        ENVIRONMENT "QT_QPA_PLATFORM=offscreen"
        TIMEOUT 10
    )
    set_tests_properties(desktop-profile-removal PROPERTIES
        ENVIRONMENT "QT_QPA_PLATFORM=offscreen;XDG_DATA_HOME=${CMAKE_CURRENT_BINARY_DIR}/profile-removal-test/data;XDG_CACHE_HOME=${CMAKE_CURRENT_BINARY_DIR}/profile-removal-test/cache;XDG_CONFIG_HOME=${CMAKE_CURRENT_BINARY_DIR}/profile-removal-test/config"
        TIMEOUT 20
    )
    set_tests_properties(desktop-profile-removal-monitored PROPERTIES
        ENVIRONMENT "QT_QPA_PLATFORM=offscreen;WHATSAPPGO_DISABLE_PROFILE_MONITORS=0;WHATSAPPGO_BACKEND=/bin/false;XDG_DATA_HOME=${CMAKE_CURRENT_BINARY_DIR}/profile-removal-monitored/data;XDG_CACHE_HOME=${CMAKE_CURRENT_BINARY_DIR}/profile-removal-monitored/cache;XDG_CONFIG_HOME=${CMAKE_CURRENT_BINARY_DIR}/profile-removal-monitored/config"
        TIMEOUT 30
    )
    # The search test stands up its own daemon, so it must not be able to reach
    # a real one: without its own runtime directory it connected to whatever
    # daemon the developer had running, and passed on their live account.
    set_tests_properties(desktop-search-results PROPERTIES
        ENVIRONMENT "QT_QPA_PLATFORM=offscreen;XDG_RUNTIME_DIR=${WHATSAPPGO_TEST_RUNTIME_BASE}/sr;XDG_DATA_HOME=${CMAKE_CURRENT_BINARY_DIR}/search-results-test/data;XDG_CACHE_HOME=${CMAKE_CURRENT_BINARY_DIR}/search-results-test/cache;XDG_CONFIG_HOME=${CMAKE_CURRENT_BINARY_DIR}/search-results-test/config"
    )
    set_tests_properties(desktop-layout-regressions desktop-media-preview desktop-chat-filters desktop-chat-row-menu PROPERTIES
        ENVIRONMENT "QT_QPA_PLATFORM=offscreen"
        TIMEOUT 10
    )
    # These three build many delegates each and time out on a machine that is
    # busy with a serial build, though each finishes in about two seconds on
    # its own. The budget is generous on purpose: a timeout here has never
    # been a real failure, only a slow machine.
    set_tests_properties(desktop-resize-rendering desktop-message-layout desktop-message-scroll PROPERTIES
        ENVIRONMENT "QT_QPA_PLATFORM=offscreen;XDG_CACHE_HOME=${CMAKE_CURRENT_BINARY_DIR}/message-layout-test/cache"
        TIMEOUT 30
    )
    # Kept away from the developer's own account, which it had been reaching:
    # unisolated it attached to a running daemon, drew that account's
    # conversations and read its avatar cache. That is also what made the
    # teardown crash it was failing on show up on 7 runs in 12 rather than 1,
    # so finding the crash needed the live account and the test must not.
    set_tests_properties(desktop-resize-rendering PROPERTIES
        ENVIRONMENT "QT_QPA_PLATFORM=offscreen;WHATSAPPGO_BACKEND=/bin/false;XDG_RUNTIME_DIR=${WHATSAPPGO_TEST_RUNTIME_BASE}/rr;XDG_DATA_HOME=${CMAKE_CURRENT_BINARY_DIR}/resize-rendering-test/data;XDG_CACHE_HOME=${CMAKE_CURRENT_BINARY_DIR}/resize-rendering-test/cache;XDG_CONFIG_HOME=${CMAKE_CURRENT_BINARY_DIR}/resize-rendering-test/config"
        TIMEOUT 30
    )
    set_tests_properties(desktop-channel-row PROPERTIES
        ENVIRONMENT "QT_QPA_PLATFORM=offscreen;WHATSAPPGO_BACKEND=/bin/false;XDG_RUNTIME_DIR=${WHATSAPPGO_TEST_RUNTIME_BASE}/cr;XDG_DATA_HOME=${CMAKE_CURRENT_BINARY_DIR}/channel-row-test/data;XDG_CACHE_HOME=${CMAKE_CURRENT_BINARY_DIR}/channel-row-test/cache;XDG_CONFIG_HOME=${CMAKE_CURRENT_BINARY_DIR}/channel-row-test/config"
        TIMEOUT 20
    )
    # Enter-to-send exercises a local stub, never the developer's live account.
    set_tests_properties(desktop-message-scroll PROPERTIES
        ENVIRONMENT "QT_QPA_PLATFORM=offscreen;WHATSAPPGO_BACKEND=/bin/false;XDG_RUNTIME_DIR=${WHATSAPPGO_TEST_RUNTIME_BASE}/ms;XDG_DATA_HOME=${CMAKE_CURRENT_BINARY_DIR}/message-scroll-test/data;XDG_CACHE_HOME=${CMAKE_CURRENT_BINARY_DIR}/message-scroll-test/cache;XDG_CONFIG_HOME=${CMAKE_CURRENT_BINARY_DIR}/message-scroll-test/config"
    )
    set_tests_properties(desktop-pairing-auto-start desktop-presence-updates desktop-link-preview-upgrade PROPERTIES TIMEOUT 20)
    set_tests_properties(desktop-system-integration PROPERTIES
        ENVIRONMENT "QT_QPA_PLATFORM=offscreen"
        TIMEOUT 10
    )
    set_tests_properties(desktop-contact-info PROPERTIES
        ENVIRONMENT "QT_QPA_PLATFORM=offscreen"
        TIMEOUT 10
    )
    set_tests_properties(desktop-status-stories PROPERTIES
        ENVIRONMENT "QT_QPA_PLATFORM=offscreen"
        TIMEOUT 10
    )
    set_tests_properties(desktop-presence-display PROPERTIES
        ENVIRONMENT "QT_QPA_PLATFORM=offscreen"
        TIMEOUT 10
    )
    set_tests_properties(desktop-backend-lifecycle PROPERTIES
        # AF_UNIX paths are limited to roughly 108 bytes on Linux. Keep the
        # runtime root deliberately short so an out-of-tree build directory
        # cannot make the daemon socket invalid.
        ENVIRONMENT "QT_QPA_PLATFORM=offscreen;XDG_DATA_HOME=${CMAKE_BINARY_DIR}/lifecycle-data;XDG_CACHE_HOME=${CMAKE_BINARY_DIR}/lifecycle-cache;XDG_CONFIG_HOME=${CMAKE_BINARY_DIR}/lifecycle-config;XDG_RUNTIME_DIR=${WHATSAPPGO_TEST_RUNTIME_BASE}/lc"
        TIMEOUT 10
    )
endif()
