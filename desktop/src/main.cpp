#include "rpcclient.h"
#include "desktopentry.h"
#include "traybehavior.h"
#include "lucideprovider.h"
#include "uninstall.h"
#include "stickeranimation.h"
#include "gifcatalog.h"
#include "videoposters.h"

#include <QApplication>
#include <QAction>
#include <QClipboard>
#include <QColor>
#include <QCommandLineParser>
#include <QDebug>
#include <QDir>
#include <QElapsedTimer>
#include <QEventLoop>
#include <QQmlApplicationEngine>
#include <QQmlComponent>
#include <QQmlContext>
#include <QQmlExpression>
#include <QQuickStyle>
#include <QLocalServer>
#include <QLocalSocket>
#include <QPointer>
#include <QRegularExpression>
#include <QSettings>
#include <QStandardPaths>
#include <QTimer>
#include <QWindow>
#include <QQuickWindow>
#include <QScreen>
#include <QPointingDevice>
#include <QtGui/qtestsupport_gui.h>
#include <QImage>
#include <QVideoFrame>
#include <QVideoFrameFormat>
#include <QVideoSink>
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QKeyEvent>
#include <QIcon>
#include <QLibraryInfo>
#include <QDataStream>
#include <QDirIterator>
#include <QFile>
#include <QFileInfo>
#include <QFont>
#include <QFontDatabase>
#include <QFontInfo>
#include <QFontMetrics>
#include <QMenu>
#include <QQmlProperty>
#include <QQuickItem>
#include <QQuickTextDocument>
#include <QTextBlock>
#include <QTextDocument>
#include <QTextLayout>
#include <QTextOption>
#include <QScopeGuard>
#include <QQuickView>
#include <QStyleHints>
#include <QProcess>
#include <QSystemTrayIcon>
#include <QTemporaryDir>
#include <QtMath>

#include <algorithm>
#include <cerrno>
#include <cstdio>
#include <cstdlib>
#include <cstring>
#include <functional>
#include <tuple>
#include <vector>

#ifdef Q_OS_UNIX
#include <unistd.h>
#endif

#ifdef Q_OS_ANDROID
#include <QInputMethod>
#include <QJniObject>
#include <sys/system_properties.h>
#include <android/log.h>
#include <QtCore/qcoreapplication_platform.h>
#endif

// QtTest's wheel helper enters through this QtGui window-system seam. Calling
// it here keeps the production target free of a QtTest dependency while the
// embedded headless regression still receives a genuine spontaneous event.
Q_GUI_EXPORT void qt_handleWheelEvent(QWindow *window, const QPointF &local,
                                      const QPointF &global, QPoint pixelDelta,
                                      QPoint angleDelta, Qt::KeyboardModifiers modifiers,
                                      Qt::ScrollPhase phase);

// The same seam for mouse events. Dragging a zoomed photo is a press, several
// moves and a release, and only real events exercise the hit testing and the
// button state the handler reads.
Q_GUI_EXPORT void qt_handleMouseEvent(QWindow *window, const QPointF &local, const QPointF &global,
                                      Qt::MouseButtons state, Qt::MouseButton button,
                                      QEvent::Type type, Qt::KeyboardModifiers mods, int timestamp);

// And for a key that a shortcut takes, as QtTest delivers one.
Q_GUI_EXPORT bool qt_sendShortcutOverrideEvent(QObject *o, ulong timestamp, int k, Qt::KeyboardModifiers mods,
                                               const QString &text = QString(), bool autorep = false,
                                               ushort count = 1);

namespace {

QString configBaseDir()
{
    const auto configured = qEnvironmentVariable("XDG_CONFIG_HOME");
    if (!configured.isEmpty())
        return configured;
#if defined(Q_OS_WIN)
    return qEnvironmentVariable("APPDATA");
#elif defined(Q_OS_MACOS)
    return QDir::home().filePath(QStringLiteral("Library/Application Support"));
#else
    return QDir::home().filePath(QStringLiteral(".config"));
#endif
}

void installResizeRepaintGuard(QQuickWindow *window)
{
    if (window == nullptr)
        return;

    // Qt Quick's software scene graph can occasionally leave stale backing-store
    // tiles behind when X11 resizes overlap a large QML state change (for example,
    // switching account data while dragging the window edge). Request an immediate
    // frame during the drag, then dirty the complete root item once the geometry
    // has settled so the final window cannot retain old or uninitialised tiles.
    auto *settledRepaint = new QTimer(window);
    settledRepaint->setObjectName(QStringLiteral("resizeRepaintTimer"));
    settledRepaint->setSingleShot(true);
    settledRepaint->setInterval(32);
    window->setProperty("_resizeRepaintGeneration", 0);

    const auto scheduleRepaint = [window, settledRepaint] {
        window->update();
        settledRepaint->start();
    };
    QObject::connect(window, &QWindow::widthChanged, window,
                     [scheduleRepaint](int) { scheduleRepaint(); });
    QObject::connect(window, &QWindow::heightChanged, window,
                     [scheduleRepaint](int) { scheduleRepaint(); });
    QObject::connect(settledRepaint, &QTimer::timeout, window, [window] {
        if (auto *rootItem = window->contentItem())
            rootItem->update();
        window->update();
        window->setProperty("_resizeRepaintGeneration",
                            window->property("_resizeRepaintGeneration").toInt() + 1);
    });
}

// Closes the topmost open modal popup that closes on Escape, as Back would
// close it if it had the focus. Popups are found by class name: Qt Quick
// Controls' C++ types are private.
bool closeTopModalPopup(QObject *root)
{
    constexpr int closeOnEscape = 0x10; // QQuickPopup::CloseOnEscape
    QObject *top = nullptr;
    qreal topZ = 0;
    for (auto *object : root->findChildren<QObject *>()) {
        if (!object->inherits("QQuickPopup") || !object->property("visible").toBool()
            || !object->property("modal").toBool()
            || !(object->property("closePolicy").toInt() & closeOnEscape))
            continue;
        const auto z = object->property("z").toReal();
        if (top == nullptr || z >= topZ) {
            top = object;
            topZ = z;
        }
    }
    return top != nullptr && QMetaObject::invokeMethod(top, "close");
}

#ifdef Q_OS_ANDROID
// Qt 6.9 closes the window when nothing handles Android's Back, and closing
// the last window quits the app, daemon and all. An Android app goes to the
// background instead and comes back where it was, as Qt does from 6.12. Main.qml
// handles Back while there is somewhere to go back to inside the app.
//
// The keyboard takes the Back press that hides it, so Qt sees only the
// release, finds it unhandled and closes the window: Back while typing left
// the app. A close while the keyboard is up, or just after it went down, is
// that release, and is dropped.
class AndroidCloseToBackground : public QObject
{
public:
    explicit AndroidCloseToBackground(QObject *parent)
        : QObject(parent)
    {
        sinceKeyboardHidden.start();
        connect(QGuiApplication::inputMethod(), &QInputMethod::visibleChanged, this, [this] {
            if (!QGuiApplication::inputMethod()->isVisible())
                sinceKeyboardHidden.restart();
        });
    }

protected:
    bool eventFilter(QObject *watched, QEvent *event) override
    {
        if (event->type() != QEvent::Close)
            return QObject::eventFilter(watched, event);
        event->ignore();
        if (QGuiApplication::inputMethod()->isVisible() || sinceKeyboardHidden.elapsed() < 600)
            return true;
        // A dialog without the focus does not see Back, which then arrives here.
        // Leaving the app with it open kept it waiting for the next launch.
        if (closeTopModalPopup(watched))
            return true;
        QNativeInterface::QAndroidApplication::runOnAndroidMainThread([] {
            QJniObject activity = QNativeInterface::QAndroidApplication::context();
            activity.callMethod<jboolean>("moveTaskToBack", "(Z)Z", jboolean(true));
            return QVariant();
        });
        return true;
    }

private:
    QElapsedTimer sinceKeyboardHidden;
};

// Qt 6.9 shows the keyboard by asking Android for control of the keyboard's
// animation, then asking for the keyboard, and does nothing with the control
// once it arrives (QtInputDelegate.showKeyboard). When the control lands after
// the keyboard started to come up, the keyboard counts as shown but is held
// below the screen: on a Pixel the bottom of the window went black and nothing
// could be typed. Asking again cancels that control, and Android brings the
// keyboard up itself.
void reshowAndroidKeyboard()
{
    // shortcut: WindowInsetsController is API 30+; Android 9 and 10 keep Qt's behaviour.
    if (QNativeInterface::QAndroidApplication::sdkVersion() < 30)
        return;
    QObject::connect(QGuiApplication::inputMethod(), &QInputMethod::visibleChanged, qApp, [] {
        if (!QGuiApplication::inputMethod()->isVisible())
            return;
        QTimer::singleShot(250, qApp, [] {
            if (!QGuiApplication::inputMethod()->isVisible())
                return;
            qInfo("Asking Android again to show the keyboard");
            QNativeInterface::QAndroidApplication::runOnAndroidMainThread([] {
                QJniObject activity = QNativeInterface::QAndroidApplication::context();
                QJniObject controller = activity.callObjectMethod("getWindow", "()Landroid/view/Window;")
                    .callObjectMethod("getInsetsController", "()Landroid/view/WindowInsetsController;");
                const jint ime = QJniObject::callStaticMethod<jint>("android/view/WindowInsets$Type", "ime", "()I");
                if (controller.isValid())
                    controller.callMethod<void>("show", "(I)V", ime);
                return QVariant();
            });
        });
    });
}

// Android draws the status and navigation bar icons white unless told the
// bars are light. With the app's light theme behind them they were white on
// white. The icons follow the app's theme, not the phone's, and so does the
// status bar, which stayed dark in the light theme: it takes the header's
// colour, as in WhatsApp's app. The navigation bar turns white in the light
// theme and keeps the phone's colour in the dark one.
void followThemeWithSystemBars(QQuickWindow *window)
{
    // shortcut: WindowInsetsController is API 30+; Android 9 and 10 keep the phone's icons.
    if (QNativeInterface::QAndroidApplication::sdkVersion() < 30)
        return;
    auto *dark = new QQmlExpression(qmlContext(window), window, QStringLiteral("Theme.dark"), window);
    dark->setNotifyOnValueChanged(true);
    auto *header = new QQmlExpression(qmlContext(window), window, QStringLiteral("Theme.surface"), window);
    const auto apply = [dark, header] {
        const bool light = !dark->evaluate().toBool();
        const jint headerColour = jint(header->evaluate().value<QColor>().rgba());
        QNativeInterface::QAndroidApplication::runOnAndroidMainThread([light, headerColour] {
            constexpr jint lightStatusBars = 8;      // APPEARANCE_LIGHT_STATUS_BARS
            constexpr jint lightNavigationBars = 16; // APPEARANCE_LIGHT_NAVIGATION_BARS
            constexpr jint both = lightStatusBars | lightNavigationBars;
            QJniObject activity = QNativeInterface::QAndroidApplication::context();
            QJniObject androidWindow = activity.callObjectMethod("getWindow", "()Landroid/view/Window;");
            // Android 15 draws the app behind the bars and ignores these two.
            static const jint phoneNavigation = androidWindow.callMethod<jint>("getNavigationBarColor", "()I");
            androidWindow.callMethod<void>("setStatusBarColor", "(I)V", headerColour);
            androidWindow.callMethod<void>("setNavigationBarColor", "(I)V", light ? headerColour : phoneNavigation);
            QJniObject controller = androidWindow.callObjectMethod("getInsetsController", "()Landroid/view/WindowInsetsController;");
            if (controller.isValid())
                controller.callMethod<void>("setSystemBarsAppearance", "(II)V", light ? both : 0, both);
            return QVariant();
        });
    };
    QObject::connect(dark, &QQmlExpression::valueChanged, window, apply);
    // Qt sets the status bar icons itself when the phone's theme changes.
    QObject::connect(QGuiApplication::styleHints(), &QStyleHints::colorSchemeChanged, window, apply);
    apply();
}

extern "C" void WhatsAppGoSetNotificationHandler(void *handler);

// The daemon's notifications, posted as Android's (Notifications.java). It is
// called on one of the daemon's threads, mostly while the app is in the
// background and Qt's event loop is stopped, so it goes straight to Java.
// The notification is one JSON object (androidNotification in
// cmd/whatsappd/android.go), which Java reads.
static void postAndroidNotification(const char *notification)
{
    const QJniObject context = QNativeInterface::QAndroidApplication::context();
    QJniObject::callStaticMethod<void>(
        "org/whatsappgo/app/Notifications", "post", "(Landroid/content/Context;Ljava/lang/String;)V",
        context.object(), QJniObject::fromString(QString::fromUtf8(notification)).object<jstring>());
}

// The chat a tapped notification opened the app for, once; otherwise empty.
static QString takeNotifiedChat()
{
    const QJniObject context = QNativeInterface::QAndroidApplication::context();
    return QJniObject::callStaticObjectMethod("org/whatsappgo/app/Notifications", "takeChat",
                                              "(Landroid/content/Context;)Ljava/lang/String;", context.object())
        .toString();
}
#endif


// Java's date pattern letters (ICU's) in Qt's. They agree on d, M and quoted
// text; a lone y is the full year in Java but not a Qt field, and L is a
// stand-alone month. Anything without a day, month and year is refused.
QString qtDateFormatFromJava(const QString &pattern)
{
    static const QRegularExpression loneYear(QStringLiteral("(?<!y)y(?!y)"));
    auto format = pattern;
    format.replace(QLatin1Char('L'), QLatin1Char('M'));
    format.replace(loneYear, QStringLiteral("yyyy"));
    if (!format.contains(QLatin1Char('d')) || !format.contains(QLatin1Char('M')) || !format.contains(QLatin1Char('y')))
        return {};
    return format;
}

// Hands the phone's date pattern to RowTime. False when either is missing.
bool applyShortDateFormat(QQmlEngine &engine, const QString &javaPattern)
{
    const auto format = qtDateFormatFromJava(javaPattern);
    auto *rowTime = engine.singletonInstance<QObject *>(QStringLiteral("org.whatsappgo"), QStringLiteral("RowTime"));
    if (format.isEmpty() || rowTime == nullptr)
        return false;
    return rowTime->setProperty("shortDateFormat", format);
}

// A Qt Quick Controls style is a QML module. Naming one that is not installed
// does not fall back to anything: the style's own imports fail and the
// application's root component never loads. setFallbackStyle only covers
// controls a present style does not implement, so it does not help here.
QStringList qmlImportRoots()
{
    QStringList roots{QLibraryInfo::path(QLibraryInfo::QmlImportsPath)};
    for (const char *name : {"QML_IMPORT_PATH", "QML2_IMPORT_PATH"}) {
        const QString value = QString::fromLocal8Bit(qgetenv(name));
        if (!value.isEmpty())
            roots += value.split(QDir::listSeparator(), Qt::SkipEmptyParts);
    }
    return roots;
}

bool styleModuleInstalled(const QString &module, const QStringList &roots)
{
    QString relative = module;
    relative.replace(QLatin1Char('.'), QLatin1Char('/'));
    for (const QString &root : roots) {
        if (QFileInfo::exists(root + QLatin1Char('/') + relative + QLatin1String("/qmldir")))
            return true;
    }
    return false;
}

// Whether a style named in QT_QUICK_CONTROLS_STYLE can load: a module such as
// org.kde.breeze, one of Qt's own (Fusion is QtQuick.Controls.Fusion), or a
// path, which is left to Qt.
bool quickStyleAvailable(const QString &style, const QStringList &roots)
{
    if (style.contains(QLatin1Char('/')) || style.contains(QLatin1Char('\\')))
        return true;
    return styleModuleInstalled(style, roots)
        || styleModuleInstalled(QStringLiteral("QtQuick.Controls.") + style, roots);
}

// Which platform theme to force on Linux, or an empty value to leave Qt's own
// detection alone. Separated from main so the choice can be tested: get it
// wrong and the program draws its own file dialog instead of the desktop's.
QByteArray linuxPlatformTheme(const std::function<QByteArray(const char *)> &env)
{
    // An explicit choice is the reader's, and outranks anything decided here.
    if (!env("QT_QPA_PLATFORMTHEME").isEmpty())
        return {};
    // An AppImage carries its own Qt and its own plugin path, so the host's
    // platform themes are invisible to it. It bundles two: the portal theme,
    // which reaches the desktop's own file chooser over D-Bus, and the GTK
    // theme, which Qt builds the portal theme on top of and falls back to when
    // nothing answers the portal. Asking for the portal theme by name gets
    // both, because Qt picks the base from the desktop it detects. Left to
    // itself Qt would ask only for the GTK theme, and on a desktop whose
    // portal is running it would miss the better answer.
    if (!env("APPDIR").isEmpty())
        return QByteArrayLiteral("xdgdesktopportal");
    // Service/terminal launchers can omit the desktop identity. Qt then uses
    // its generic Unix theme, which has no native file dialog, even when the
    // GTK integration is installed. Use it in that otherwise-unidentified
    // graphical session. Normal desktop detection and explicit theme choices
    // (including KDE/portals) still win; headless runs stay independent of GTK.
    const QByteArray platform = env("QT_QPA_PLATFORM");
    if (env("XDG_CURRENT_DESKTOP").isEmpty()
        && env("DESKTOP_SESSION").isEmpty()
        && env("KDE_FULL_SESSION").isEmpty()
        && (platform.isEmpty() || platform.startsWith("xcb") || platform.startsWith("wayland"))
        && (!env("DISPLAY").isEmpty() || !env("WAYLAND_DISPLAY").isEmpty()))
        return QByteArrayLiteral("gtk3");
    return {};
}

} // namespace

// A --*-test run that returns EXIT_FAILURE without saying anything leaves a red
// CI job with nothing in it. That is bearable on a machine you can rerun by
// hand and useless for Windows or macOS, so every failing assertion names the
// line it came from.
static int testFailure(const char *file, int line)
{
    qWarning("FAILED at %s:%d", file, line);
    return EXIT_FAILURE;
}
#define WHATSAPPGO_TEST_FAILURE() testFailure(__FILE__, __LINE__)


#ifdef Q_OS_UNIX
// The terminal client ships beside the window, and is looked for the way the
// daemon is: where the environment points, beside this program, in the build
// tree, then on PATH. Only on Unix: Windows ships no terminal client, and its
// window has no console to give one.
static QString terminalClientExecutable()
{
    const auto applicationDir = QCoreApplication::applicationDirPath();
    const QString name = QStringLiteral("whatsapptui");
    const QStringList candidates{
        qEnvironmentVariable("WHATSAPPGO_TUI"),
        QDir(applicationDir).filePath(name),
        QDir(applicationDir).filePath(QStringLiteral("../../bin/") + name),
        QStandardPaths::findExecutable(name),
    };
    for (const auto &candidate : candidates) {
        if (!candidate.isEmpty() && QFileInfo(candidate).isExecutable())
            return QDir::cleanPath(candidate);
    }
    return {};
}

// --tui starts the terminal client in place of the window and hands it every
// other argument, so the one AppImage can be either. It runs before anything
// that needs a display, which is the point of a terminal client: over ssh, or
// on a machine with no desktop at all.
static int runTerminalClient(int argc, char *argv[])
{
    QList<QByteArray> passed;
    for (int at = 1; at < argc; ++at) {
        if (qstrcmp(argv[at], "--tui") != 0)
            passed.append(QByteArray(argv[at]));
    }
    // Only to find where this program is; a core application needs no display.
    QCoreApplication core(argc, argv);
    const QString program = terminalClientExecutable();
    if (program.isEmpty()) {
        fprintf(stderr, "whatsappgo: the terminal client (whatsapptui) is not part of this installation\n");
        return EXIT_FAILURE;
    }
    // Replacing this process rather than starting another keeps the terminal
    // the client's alone, and keeps an AppImage's files mounted while it runs.
    QByteArray path = QFile::encodeName(program);
    std::vector<char *> arguments{path.data()};
    for (auto &argument : passed)
        arguments.push_back(argument.data());
    arguments.push_back(nullptr);
    execv(path.constData(), arguments.data());
    fprintf(stderr, "whatsappgo: cannot start %s: %s\n", path.constData(), std::strerror(errno));
    return EXIT_FAILURE;
}
#endif

int main(int argc, char *argv[])
{
#ifdef Q_OS_ANDROID
    // Start-up checkpoints for the emulator smoke test, which now and then
    // sees nothing after "qt started". Written straight to logcat, as Qt's
    // own logging may not be up yet.
    __android_log_write(ANDROID_LOG_INFO, "whatsappgo", "main entered");
    // Qt passes the "applicationArguments" extra of the intent that started
    // the app as arguments, and any other app can start it with one. None of
    // the options below is for a phone, and some remove an account or run a
    // test, so none is read.
    argc = qMin(argc, 1);
#endif
#ifdef Q_OS_UNIX
    for (int at = 1; at < argc; ++at) {
        if (qstrcmp(argv[at], "--tui") == 0)
            return runTerminalClient(argc, argv);
    }
#endif

#ifdef Q_OS_LINUX
    const QByteArray forcedTheme = linuxPlatformTheme(
        [](const char *name) { return qgetenv(name); });
    if (!forcedTheme.isEmpty())
        qputenv("QT_QPA_PLATFORMTHEME", forcedTheme);
#endif

    // The client is a mostly static, low-memory UI. Qt's software scene graph
    // avoids fragile GLX/EGL setup on hybrid-GPU Linux systems and does not
    // create a persistent GPU context. Set QT_QUICK_BACKEND=rhi to opt back
    // into the hardware renderer on systems with a working graphics stack.
    //
    // Not on Android: there a software window still reaches the screen through
    // a GLES context, made for a raster surface, which phone and emulator
    // drivers refuse (EGL_BAD_MATCH, "Failed to create QRhi for
    // QBackingStoreRhiSupport"), so the window stayed blank.
#ifndef Q_OS_ANDROID
    if (qEnvironmentVariableIsEmpty("QT_QUICK_BACKEND"))
        qputenv("QT_QUICK_BACKEND", QByteArrayLiteral("software"));
#else
    // Qt's threaded render loop kept drawing into a surface Android had taken
    // away when the app went to the background: on a Pixel, about 150 errors
    // ("A surface is no longer available", "BufferQueue has been abandoned",
    // "eglSwapBuffers failed: 300d") each time. The basic loop draws on the
    // main thread, which handles the surface going away before it draws again.
    if (qEnvironmentVariableIsEmpty("QSG_RENDER_LOOP"))
        qputenv("QSG_RENDER_LOOP", QByteArrayLiteral("basic"));
    // Rendering is chased on phones we cannot run here. Only adb can set a
    // debug. property, so this is for whoever holds the phone:
    //   adb shell setprop debug.whatsappgo.render vulkan,nodf,threaded,info
    // vulkan: Qt Quick on Vulkan instead of OpenGL ES; nodf: glyphs drawn as
    // bitmaps, not distance fields; threaded: Qt's threaded render loop;
    // info: the scene graph and RHI log to logcat.
    {
        char value[PROP_VALUE_MAX] = {};
        const auto options = QByteArray(value, __system_property_get("debug.whatsappgo.render", value)).split(',');
        if (options.contains("vulkan"))
            qputenv("QSG_RHI_BACKEND", QByteArrayLiteral("vulkan"));
        if (options.contains("nodf"))
            qputenv("QML_DISABLE_DISTANCE_FIELD", QByteArrayLiteral("1"));
        if (options.contains("threaded"))
            qputenv("QSG_RENDER_LOOP", QByteArrayLiteral("threaded"));
        if (options.contains("info")) {
            qputenv("QSG_INFO", QByteArrayLiteral("1"));
            qputenv("QT_LOGGING_RULES", QByteArrayLiteral("qt.scenegraph.*=true;qt.rhi.*=true"));
        }
        // rows: each chat row logs how its parts were laid out (see
        // ChatListDelegate.qml); lengths and kinds only, no names or text.
        if (options.contains("rows"))
            qputenv("WHATSAPPGO_DEBUG_ROWS", QByteArrayLiteral("1"));
    }
#endif

    QApplication app(argc, argv);
#ifdef Q_OS_ANDROID
    __android_log_write(ANDROID_LOG_INFO, "whatsappgo", "application made");
#endif
    QApplication::setOrganizationName(QStringLiteral("WhatsAppGo"));
    QApplication::setOrganizationDomain(QStringLiteral("whatsappgo.org"));
    QApplication::setApplicationName(QStringLiteral("WhatsAppGo"));
    QApplication::setDesktopFileName(QStringLiteral("org.whatsappgo.Desktop"));
#ifdef Q_OS_ANDROID
    // Android has no XDG directories, and the window and the daemon find every
    // account's files through these variables, so they name the app's own
    // storage. RpcClient hands the same ones to the daemon library.
    {
        const QDir files(QStandardPaths::writableLocation(QStandardPaths::AppDataLocation));
        const std::pair<const char *, QString> directories[] = {
            {"XDG_DATA_HOME", files.filePath(QStringLiteral("data"))},
            {"XDG_CONFIG_HOME", files.filePath(QStringLiteral("config"))},
            {"XDG_RUNTIME_DIR", files.filePath(QStringLiteral("run"))},
            {"XDG_CACHE_HOME", QStandardPaths::writableLocation(QStandardPaths::CacheLocation)},
        };
        for (const auto &[name, path] : directories) {
            QDir().mkpath(path);
            qputenv(name, QFile::encodeName(path));
        }
        // The socket's access control rests on its directory being private.
        QFile::setPermissions(files.filePath(QStringLiteral("run")),
                              QFileDevice::ReadOwner | QFileDevice::WriteOwner | QFileDevice::ExeOwner);
    }
#endif
#ifndef Q_OS_LINUX
    // On Linux QSettings already writes an INI file under XDG_CONFIG_HOME,
    // beside everything else the application keeps per account. Windows stores
    // settings in the registry and macOS in a plist under ~/Library/Preferences,
    // neither of which follows that directory: the account list outlived the
    // accounts themselves, which is why removing an account passed on Linux and
    // failed on both of the others.
    QSettings::setDefaultFormat(QSettings::IniFormat);
    QSettings::setPath(QSettings::IniFormat, QSettings::UserScope, configBaseDir());
#endif
    const QIcon applicationIcon = QIcon::fromTheme(QStringLiteral("org.whatsappgo.Desktop"),
                                                   QIcon(QStringLiteral(":/org.whatsappgo.Desktop.svg")));
    QApplication::setWindowIcon(applicationIcon);
    // The same face stack WhatsApp Web asks for, resolved against whatever the
    // system actually has. Leaving it to Qt's default picked a heavier font
    // than the interface is designed around.
    //
    // Roboto leads the list because that is what the web client renders. It is
    // bundled rather than depended on, so the interface looks the same on a
    // machine that has never installed it.
    //
    // Roboto covers no Hebrew or Arabic, so the families after it are not
    // decoration: they are what actually draws those scripts. WhatsApp Web
    // falls back the same way, which is why the two clients agree there too.
    // Roboto draws Latin, Greek and Cyrillic; the bundled Noto faces draw the
    // scripts Roboto has no glyphs for. Without them a conversation in Hebrew,
    // Hindi or Thai is rendered by whatever the machine happens to have, which
    // on a minimal system means several unrelated typefaces in one list.
    {
        QStringList bundledFamilies;
        const QDir fontDirectory(QStringLiteral(":/fonts"));
        // Sorted so the resulting fallback order is identical on every machine.
        const auto faces = fontDirectory.entryList({QStringLiteral("*.ttf"), QStringLiteral("*.ttc")},
                                                   QDir::Files, QDir::Name);
        for (const auto &face : faces) {
            const int id = QFontDatabase::addApplicationFont(fontDirectory.filePath(face));
            if (id < 0) {
                qWarning().noquote() << QStringLiteral("bundled font %1 could not be loaded").arg(face);
                continue;
            }
            for (const auto &family : QFontDatabase::applicationFontFamilies(id)) {
                if (!bundledFamilies.contains(family))
                    bundledFamilies.append(family);
            }
        }
        // Roboto has to be first: it is the face the interface is measured
        // against, and every other bundled family is only a script fallback.
        bundledFamilies.removeAll(QStringLiteral("Roboto"));
        bundledFamilies.prepend(QStringLiteral("Roboto"));
#if defined(Q_OS_LINUX)
        // Android and Linux bundle this face (see fonts/README.md). Android's
        // own emoji font is an sbix bitmap font that Qt lays out with a line
        // several hundred pixels tall, which pushed a chat row's text out of
        // the row; a Linux machine may have no emoji font at all, and then
        // every emoji was a box. Registering ours as the emoji font makes
        // every emoji draw from it. It is not a text face - it has digits for
        // keycaps - so it stays out of the list below on every Qt.
        if (bundledFamilies.removeAll(QStringLiteral("WhatsAppGo Emoji")) > 0) {
#if QT_VERSION >= QT_VERSION_CHECK(6, 9, 0)
            QFontDatabase::addApplicationEmojiFontFamily(QStringLiteral("WhatsAppGo Emoji"));
#endif
        }
#endif

        QFont interfaceFont = QGuiApplication::font();
        interfaceFont.setFamilies(bundledFamilies + QStringList{
            // Anything the bundle does not cover, CJK most of all, is still
            // drawn from the system so no script degrades to empty boxes.
            QStringLiteral("Noto Sans CJK SC"), QStringLiteral("Noto Sans CJK JP"),
            QStringLiteral("Noto Sans CJK KR"), QStringLiteral("Noto Sans"),
            QStringLiteral("Segoe UI"), QStringLiteral("Helvetica Neue"), QStringLiteral("Helvetica"),
            QStringLiteral("Lucida Grande"), QStringLiteral("Ubuntu"), QStringLiteral("Cantarell"),
            QStringLiteral("Fira Sans"), QStringLiteral("Droid Sans Fallback"),
            QStringLiteral("WenQuanYi Zen Hei"), QStringLiteral("DejaVu Sans"), QStringLiteral("Arial"),
        });
        interfaceFont.setPixelSize(14);
        QGuiApplication::setFont(interfaceFont);
    }
#ifdef Q_OS_ANDROID
    // Qt for Android keeps its own 800 ms for a press and hold, twice
    // Android's, so the long press that opens a chat row's menu in other apps
    // opened the chat here. The phone's own timeout, accessibility setting
    // included, is asked for instead.
    if (const jint hold = QJniObject::callStaticMethod<jint>("android/view/ViewConfiguration", "getLongPressTimeout");
        hold >= 100 && hold <= 3000)
        QGuiApplication::styleHints()->setMousePressAndHoldInterval(hold);
#endif
    // org.kde.desktop draws Qt Quick Controls with the platform's own widget
    // theme, which is what makes the application look native on a Linux
    // desktop; it does not require running the Plasma shell. It ships with
    // qqc2-desktop-style, which is not installed everywhere and does not exist
    // on Windows or macOS, so it is chosen only when it is actually available
    // and Qt's own default is left alone otherwise. QT_QUICK_CONTROLS_STYLE
    // still overrides both, when it can load: Plasma Mobile sets
    // org.kde.breeze, which an AppImage does not carry, and naming a style
    // that is missing stops Main.qml from loading at all.
    if (const auto named = qEnvironmentVariable("QT_QUICK_CONTROLS_STYLE");
        !named.isEmpty() && !quickStyleAvailable(named, qmlImportRoots())) {
        qWarning().noquote() << QStringLiteral("The Qt Quick Controls style %1 is not installed; using the default style.").arg(named);
        qunsetenv("QT_QUICK_CONTROLS_STYLE");
    }
    if (qEnvironmentVariableIsEmpty("QT_QUICK_CONTROLS_STYLE")) {
#ifdef Q_OS_LINUX
        // Fusion is named as the fallback so a Linux desktop without
        // qqc2-desktop-style still gets a styled application rather than the
        // unstyled Basic controls.
        QQuickStyle::setFallbackStyle(QStringLiteral("Fusion"));
        // qqc2-desktop-style is packaged separately on every distribution and
        // is absent from most containers, so ask whether its module is on the
        // import path instead of assuming it. Choosing it when it is missing
        // does not degrade to Fusion, it stops Main.qml from loading at all.
        if (styleModuleInstalled(QStringLiteral("org.kde.desktop"), qmlImportRoots()))
            QQuickStyle::setStyle(QStringLiteral("org.kde.desktop"));
        else
            QQuickStyle::setStyle(QStringLiteral("Fusion"));
#else
        // Windows and macOS get Fusion rather than their native style. Almost
        // every control here is drawn by the application's own QML against
        // Theme.qml, so a native style would restyle only the handful of
        // primitives underneath and make those the one part of the window that
        // does not match WhatsApp. Fusion leaves them neutral, which keeps all
        // three platforms rendering the same design.
        QQuickStyle::setStyle(QStringLiteral("Fusion"));
#endif
    }

    QCommandLineParser parser;
    parser.setApplicationDescription(QStringLiteral("Native low-memory WhatsApp client"));
    parser.addHelpOption();
    QCommandLineOption profileOption(QStringLiteral("profile"), QStringLiteral("Open an isolated account profile"), QStringLiteral("name"));
    parser.addOption(profileOption);
    QCommandLineOption chatOption(QStringLiteral("chat"), QStringLiteral("Open a conversation JID"), QStringLiteral("jid"));
    parser.addOption(chatOption);
    QCommandLineOption smokeTestOption(QStringLiteral("smoke-test"), QStringLiteral("Load the complete QML interface and exit"));
    parser.addOption(smokeTestOption);
    QCommandLineOption menuPlacementTestOption(QStringLiteral("menu-placement-test"), QStringLiteral("Verify each menu opens under the control that owns it"));
    parser.addOption(menuPlacementTestOption);
    QCommandLineOption searchNavigationTestOption(QStringLiteral("search-navigation-test"), QStringLiteral("Verify that the rail search action opens and focuses chat search"));
    parser.addOption(searchNavigationTestOption);
    QCommandLineOption messageInteractionTestOption(QStringLiteral("message-interaction-test"), QStringLiteral("Verify message text can be selected and links are interactive"));
    parser.addOption(messageInteractionTestOption);
    QCommandLineOption messageHistoryTestOption(QStringLiteral("message-history-test"), QStringLiteral("Verify every earlier version of a message is offered and listed"));
    parser.addOption(messageHistoryTestOption);
    QCommandLineOption messageReceiptsTestOption(QStringLiteral("message-receipts-test"), QStringLiteral("Verify Message info lists who in a group got and read a message"));
    parser.addOption(messageReceiptsTestOption);
    QCommandLineOption promptChoicesTestOption(QStringLiteral("prompt-choices-test"), QStringLiteral("Verify a received question draws its answers and reports the one pressed"));
    parser.addOption(promptChoicesTestOption);
    QCommandLineOption interactiveMethodsTestOption(QStringLiteral("interactive-methods-test"), QStringLiteral("Verify every method the interface asks for is one the client will send"));
    parser.addOption(interactiveMethodsTestOption);
    QCommandLineOption scheduleSendTestOption(QStringLiteral("schedule-send-test"), QStringLiteral("Verify the moment a scheduled message is given"));
    parser.addOption(scheduleSendTestOption);
    QCommandLineOption channelPostsTestOption(QStringLiteral("channel-posts-test"), QStringLiteral("Verify a followed channel opens onto its posts and offers no composer, nor does a group where only admins send"));
    parser.addOption(channelPostsTestOption);
    QCommandLineOption touchMenuTestOption(QStringLiteral("touch-menu-test"), QStringLiteral("Verify a tap outside a menu on a phone only closes it, and a tap on a row still runs it"));
    parser.addOption(touchMenuTestOption);
    QCommandLineOption voiceGestureTestOption(QStringLiteral("voice-gesture-test"), QStringLiteral("Verify the phone's record button: hold sends, slide left cancels, slide up or a tap locks"));
    parser.addOption(voiceGestureTestOption);
    QCommandLineOption voiceSeekTestOption(QStringLiteral("voice-seek-test"), QStringLiteral("Verify moving through a recording that is not playing survives the decoder"));
    parser.addOption(voiceSeekTestOption);
    QCommandLineOption desktopEntryTestOption(QStringLiteral("desktop-entry-test"), QStringLiteral("Verify the launcher entry and icon this program writes for itself"));
    parser.addOption(desktopEntryTestOption);
    QCommandLineOption platformThemeTestOption(QStringLiteral("platform-theme-test"), QStringLiteral("Verify which platform theme each kind of session is given"));
    parser.addOption(platformThemeTestOption);
    QCommandLineOption voiceSeekFileOption(QStringLiteral("voice-seek-file"), QStringLiteral("The recording --voice-seek-test moves through"), QStringLiteral("path"));
    parser.addOption(voiceSeekFileOption);
    QCommandLineOption stickerAnimationTestOption(QStringLiteral("sticker-animation-test"), QStringLiteral("Verify an animated sticker decodes and draws a frame"));
    parser.addOption(stickerAnimationTestOption);
    QCommandLineOption stickerGridTestOption(QStringLiteral("sticker-grid-test"), QStringLiteral("Verify the sticker picker plays an animated sticker in its grid"));
    parser.addOption(stickerGridTestOption);
    QCommandLineOption gifGridTestOption(QStringLiteral("gif-grid-test"), QStringLiteral("Verify the GIF picker plays a moving GIF in its grid"));
    parser.addOption(gifGridTestOption);
    QCommandLineOption stickerAnimationFileOption(QStringLiteral("sticker-animation-file"), QStringLiteral("The animated sticker --sticker-animation-test plays"), QStringLiteral("path"));
    parser.addOption(stickerAnimationFileOption);
    QCommandLineOption bundledFontTestOption(QStringLiteral("bundled-font-test"), QStringLiteral("Verify the bundled Roboto faces load and drive the interface font"));
    parser.addOption(bundledFontTestOption);
    QCommandLineOption clipboardImageTestOption(QStringLiteral("clipboard-image-test"), QStringLiteral("Verify native image copy and paste preparation"));
    parser.addOption(clipboardImageTestOption);
    QCommandLineOption layoutRegressionTestOption(QStringLiteral("layout-regression-test"), QStringLiteral("Verify unread badges and multiline message geometry"));
    parser.addOption(layoutRegressionTestOption);
    QCommandLineOption mediaPreviewTestOption(QStringLiteral("media-preview-test"), QStringLiteral("Verify the native media preview composer"));
    parser.addOption(mediaPreviewTestOption);
    QCommandLineOption chatFilterTestOption(QStringLiteral("chat-filter-test"), QStringLiteral("Verify chat filter controls and filtering behavior"));
    parser.addOption(chatFilterTestOption);
    QCommandLineOption profileRemovalTestOption(QStringLiteral("profile-removal-test"), QStringLiteral("Verify removing an account deletes its data and refuses the first account"));
    parser.addOption(profileRemovalTestOption);
    QCommandLineOption openDialogOption(QStringLiteral("open-dialog"), QStringLiteral("Open the named dialog before taking a screenshot"), QStringLiteral("objectName"));
    parser.addOption(openDialogOption);
    QCommandLineOption searchQueryOption(QStringLiteral("search-query"), QStringLiteral("Run a sidebar search before taking a screenshot"), QStringLiteral("text"));
    parser.addOption(searchQueryOption);
    QCommandLineOption conversationSearchOption(QStringLiteral("conversation-search"), QStringLiteral("Search inside the open conversation before taking a screenshot"), QStringLiteral("text"));
    parser.addOption(conversationSearchOption);
    QCommandLineOption removeProfileOption(QStringLiteral("remove-account"), QStringLiteral("Accept the account-removal dialog for the named account before taking a screenshot"), QStringLiteral("profile"));
    parser.addOption(removeProfileOption);
    QCommandLineOption chatRowMenuTestOption(QStringLiteral("chat-row-menu-test"), QStringLiteral("Verify the hovered chat row's chevron opens the row menu"));
    parser.addOption(chatRowMenuTestOption);
    QCommandLineOption searchResultsTestOption(QStringLiteral("search-results-test"), QStringLiteral("Verify the sidebar search swaps the chat list for grouped results"));
    parser.addOption(searchResultsTestOption);
    QCommandLineOption narrowLayoutTestOption(QStringLiteral("narrow-layout-test"), QStringLiteral("Verify a phone-sized window shows one pane at a time with a way back, cuts nothing off, and opens menus on a held touch"));
    parser.addOption(narrowLayoutTestOption);
    QCommandLineOption archivedListTestOption(QStringLiteral("archived-list-test"), QStringLiteral("Verify the chat list moves a fixed step per wheel notch, and the archive shows only archived chats after it was scrolled"));
    parser.addOption(archivedListTestOption);
    QCommandLineOption videoDownloadTestOption(QStringLiteral("video-download-test"), QStringLiteral("Verify the video viewer's Download button saves the video"));
    parser.addOption(videoDownloadTestOption);
    QCommandLineOption bugReportTestOption(QStringLiteral("bug-report-test"), QStringLiteral("Verify report-a-problem actions open GitHub issues directly"));
    parser.addOption(bugReportTestOption);
    QCommandLineOption updateSettingsTestOption(QStringLiteral("update-settings-test"), QStringLiteral("Verify the Help page reports the version and offers the update button"));
    parser.addOption(updateSettingsTestOption);
    QCommandLineOption composerDraftTestOption(QStringLiteral("composer-draft-test"), QStringLiteral("Verify a draft and the message it replies to stay with their own conversation"));
    parser.addOption(composerDraftTestOption);
    QCommandLineOption styleDetectionTestOption(QStringLiteral("style-detection-test"), QStringLiteral("Verify the Qt Quick Controls style is only chosen when its module is installed"));
    parser.addOption(styleDetectionTestOption);
    QCommandLineOption fileUrlTestOption(QStringLiteral("file-url-test"), QStringLiteral("Verify local paths and file URLs convert both ways, including Windows drive letters"));
    parser.addOption(fileUrlTestOption);
    QCommandLineOption backendLifecycleTestOption(QStringLiteral("backend-lifecycle-test"), QStringLiteral("Verify that the desktop owns its bundled backend process"));
    parser.addOption(backendLifecycleTestOption);
    QCommandLineOption resizeRenderingTestOption(QStringLiteral("resize-rendering-test"), QStringLiteral("Verify that resizing schedules a complete scene repaint"));
    parser.addOption(resizeRenderingTestOption);
    QCommandLineOption channelRowTestOption(QStringLiteral("channel-row-test"), QStringLiteral("Verify that a channel row keeps its name and description inside the panel"));
    parser.addOption(channelRowTestOption);
    QCommandLineOption messageLayoutTestOption(QStringLiteral("message-layout-test"), QStringLiteral("Verify message bubble width limits, padding, and media previews"));
    parser.addOption(messageLayoutTestOption);
    QCommandLineOption messageScrollTestOption(QStringLiteral("message-scroll-test"), QStringLiteral("Verify conversations open and remain anchored at the newest message"));
    parser.addOption(messageScrollTestOption);
    QCommandLineOption desktopIntegrationTestOption(QStringLiteral("desktop-integration-test"), QStringLiteral("Verify system tray and notification integration"));
    parser.addOption(desktopIntegrationTestOption);
    QCommandLineOption contactInfoTestOption(QStringLiteral("contact-info-test"), QStringLiteral("Verify the contact information and shared-content drawer"));
    parser.addOption(contactInfoTestOption);
    QCommandLineOption fileDropTestOption(QStringLiteral("file-drop-test"), QStringLiteral("Verify the dropped-file confirmation"));
    parser.addOption(fileDropTestOption);
    QCommandLineOption statusStoriesTestOption(QStringLiteral("status-stories-test"), QStringLiteral("Verify grouped status rows and sequential story playback"));
    parser.addOption(statusStoriesTestOption);
    QCommandLineOption presenceDisplayTestOption(QStringLiteral("presence-display-test"), QStringLiteral("Verify offline and last-seen header text"));
    parser.addOption(presenceDisplayTestOption);
    QCommandLineOption screenshotOption(QStringLiteral("screenshot"), QStringLiteral("Render the interface to a PNG and exit"), QStringLiteral("path"));
    parser.addOption(screenshotOption);
    QCommandLineOption screenshotChatOption(QStringLiteral("screenshot-chat"),
        QStringLiteral("Open this conversation before the screenshot is taken"), QStringLiteral("jid"));
    parser.addOption(screenshotChatOption);
    QCommandLineOption themeOption(QStringLiteral("theme"), QStringLiteral("Override the appearance for this run (system, light, or dark)"), QStringLiteral("mode"));
    parser.addOption(themeOption);
    QCommandLineOption sectionOption(QStringLiteral("section"), QStringLiteral("Open a primary section (chats, status, calls, channels, communities, media, or profile)"), QStringLiteral("name"));
    parser.addOption(sectionOption);
    QCommandLineOption settingsSectionOption(QStringLiteral("settings-section"), QStringLiteral("Open one page of Settings (profile, account, privacy, chats, blocked, or help)"), QStringLiteral("name"));
    parser.addOption(settingsSectionOption);
    QCommandLineOption uninstallTestOption(QStringLiteral("uninstall-test"), QStringLiteral("Verify that uninstalling removes everything, and that --keep-accounts spares the accounts"));
    parser.addOption(uninstallTestOption);
    QCommandLineOption uninstallOption(QStringLiteral("uninstall"), QStringLiteral("Remove WhatsAppGo's accounts, settings and cached files from this computer"));
    parser.addOption(uninstallOption);
#ifdef Q_OS_UNIX
    // Handled before the application exists, at the top of main; listed here
    // so that --help says it is there.
    QCommandLineOption tuiOption(QStringLiteral("tui"), QStringLiteral("Open the terminal client instead of the window; the other arguments go to it"));
    parser.addOption(tuiOption);
#endif
    QCommandLineOption uninstallYesOption(QStringLiteral("yes"), QStringLiteral("Answer yes to --uninstall rather than asking"));
    parser.addOption(uninstallYesOption);
    QCommandLineOption keepAccountsOption(QStringLiteral("keep-accounts"), QStringLiteral("With --uninstall, leave the accounts and their message history in place"));
    parser.addOption(keepAccountsOption);
    parser.process(app);

    // Removing the program is answered before anything is built: no window, no
    // settings read back on the way out, and nothing started that would put
    // back what is about to be removed.
    if (parser.isSet(uninstallOption))
        return runUninstall(planUninstall(), parser.isSet(uninstallYesOption), parser.isSet(keepAccountsOption));

    if (parser.isSet(uninstallTestOption)) {
        // The test's own installation: the XDG directories point at the build
        // tree, so this can never reach the accounts of whoever runs the suite.
        const auto data = QDir(qEnvironmentVariable("XDG_DATA_HOME")).filePath(QStringLiteral("whatsappgo"));
        const auto cache = QDir(qEnvironmentVariable("XDG_CACHE_HOME")).filePath(QStringLiteral("whatsappgo"));
        const auto settingsPath = QSettings().fileName();
        const auto write = [](const QString &path, const QByteArray &contents) {
            QDir().mkpath(QFileInfo(path).absolutePath());
            QFile file(path);
            if (!file.open(QIODevice::WriteOnly))
                return false;
            return file.write(contents) == contents.size();
        };
        if (!write(QDir(data).filePath(QStringLiteral("device.db")), QByteArray(2048, 'k'))
                || !write(QDir(data).filePath(QStringLiteral("profiles/work/messages.db")), QByteArray(1024, 'm'))
                || !write(QDir(cache).filePath(QStringLiteral("avatar.png")), QByteArray(512, 'a'))
                || !write(settingsPath, QByteArrayLiteral("[accounts]\nprofiles=default, work\ncurrent=work\n")))
            return WHATSAPPGO_TEST_FAILURE();

        // Sparing the accounts spares exactly them: the settings and the cache
        // still go, or "keep" would mean "keep everything".
        if (runUninstall(planUninstall(), true, true) != 0)
            return WHATSAPPGO_TEST_FAILURE();
        if (!QFileInfo::exists(QDir(data).filePath(QStringLiteral("device.db")))
                || !QFileInfo::exists(QDir(data).filePath(QStringLiteral("profiles/work/messages.db"))))
            return WHATSAPPGO_TEST_FAILURE();
        if (QFileInfo::exists(cache) || QFileInfo::exists(settingsPath))
            return WHATSAPPGO_TEST_FAILURE();
        // Wherever the settings are kept - a file here, the registry on
        // Windows - nothing of them may be left.
        if (!QSettings().allKeys().isEmpty())
            return WHATSAPPGO_TEST_FAILURE();

        // And the whole thing leaves nothing of the account behind - the keys
        // above all else.
        if (runUninstall(planUninstall(), true, false) != 0)
            return WHATSAPPGO_TEST_FAILURE();
        if (QFileInfo::exists(data))
            return WHATSAPPGO_TEST_FAILURE();

        // A computer with nothing on it is not an error, and removes nothing.
        if (runUninstall(planUninstall(), true, false) != 0)
            return WHATSAPPGO_TEST_FAILURE();
        return EXIT_SUCCESS;
    }
    if (parser.isSet(platformThemeTestOption)) {
        // Qt draws its own file dialog unless a platform theme offers a native
        // one. Which theme is asked for is the whole of that decision.
        const auto chosen = [](const QVariantMap &environment) {
            return QString::fromUtf8(linuxPlatformTheme([&](const char *name) {
                return environment.value(QString::fromUtf8(name)).toString().toUtf8();
            }));
        };
        const QVariantMap appImageOnGnome{
            {QStringLiteral("APPDIR"), QStringLiteral("/tmp/.mount_WhatsAppGo")},
            {QStringLiteral("XDG_CURRENT_DESKTOP"), QStringLiteral("GNOME")},
            {QStringLiteral("DISPLAY"), QStringLiteral(":0")},
        };
        QVariantMap appImageWithOwnChoice = appImageOnGnome;
        appImageWithOwnChoice.insert(QStringLiteral("QT_QPA_PLATFORMTHEME"), QStringLiteral("qt6ct"));
        const QVariantMap installedOnGnome{
            {QStringLiteral("XDG_CURRENT_DESKTOP"), QStringLiteral("GNOME")},
            {QStringLiteral("DISPLAY"), QStringLiteral(":0")},
        };
        const QVariantMap unnamedGraphicalSession{
            {QStringLiteral("DISPLAY"), QStringLiteral(":0")},
        };
        const QVariantMap headless{};
        const auto note = [](const char *what, const QString &value) {
            qInfo().noquote() << what << (value.isEmpty() ? QStringLiteral("<Qt decides>") : value);
        };
        note("appimage on gnome:", chosen(appImageOnGnome));
        note("appimage, own choice:", chosen(appImageWithOwnChoice));
        note("installed on gnome:", chosen(installedOnGnome));
        note("unnamed graphical session:", chosen(unnamedGraphicalSession));
        note("headless:", chosen(headless));
        return
            // The reported bug: a GNOME session showed Qt's own file dialog
            // because the AppImage cannot see the host's GTK theme.
            chosen(appImageOnGnome) == QStringLiteral("xdgdesktopportal")
            // Whatever the reader asked for outranks all of this.
            && chosen(appImageWithOwnChoice).isEmpty()
            // Installed next to the host's Qt, Qt's own detection is right.
            && chosen(installedOnGnome).isEmpty()
            && chosen(unnamedGraphicalSession) == QStringLiteral("gtk3")
            // A run with no screen must not pull in a desktop toolkit.
            && chosen(headless).isEmpty()
            ? EXIT_SUCCESS
            : EXIT_FAILURE;
    }
    if (parser.isSet(desktopEntryTestOption)) {
        // The entry is written into the directories this run was given, which
        // the suite points at the build tree: nothing here can reach the menus
        // of whoever is running the tests.
        const auto shareRoot = QStandardPaths::writableLocation(QStandardPaths::GenericDataLocation);
        const auto entryPath = QDir(shareRoot).filePath(QStringLiteral("applications/org.whatsappgo.Desktop.desktop"));
        const auto iconPath = QDir(shareRoot).filePath(QStringLiteral("icons/hicolor/scalable/apps/org.whatsappgo.Desktop.svg"));
        // Where an AppImage manager such as Gear Lever puts its own entry.
        const auto managed = QDir(shareRoot).filePath(QStringLiteral("applications/whatsappgo.desktop"));
        const auto readAll = [](const QString &path) {
            QFile file(path);
            return file.open(QIODevice::ReadOnly) ? QString::fromUtf8(file.readAll()) : QString();
        };
        // A run of the suite leaves these behind, and the next run has to
        // begin from a computer that has never seen this program.
        QFile::remove(entryPath);
        QFile::remove(iconPath);
        QFile::remove(managed);

        const auto downloaded = QStringLiteral("/home/someone/Downloads/WhatsAppGo-x86_64.AppImage");
        const auto first = installDesktopEntry(downloaded);
        if (first.size() != 2)
            return WHATSAPPGO_TEST_FAILURE();
        const auto entry = readAll(entryPath);
        // Without a name the shell has nothing to call it, without an icon
        // nothing to draw, and without the window class nothing to tie the
        // window it can see to the entry it has.
        if (!entry.contains(QStringLiteral("\nName=WhatsAppGo\n"))
                || !entry.contains(QStringLiteral("\nIcon=org.whatsappgo.Desktop\n"))
                || !entry.contains(QStringLiteral("\nStartupWMClass=WhatsAppGo\n"))
                || !entry.contains(QStringLiteral("\nExec=\"") + downloaded + QStringLiteral("\"\n"))) {
            qWarning().noquote() << entry;
            return WHATSAPPGO_TEST_FAILURE();
        }
        // The icon has to be the picture itself, not a name pointing at one
        // the computer has never been given.
        const auto icon = readAll(iconPath);
        if (!icon.startsWith(QStringLiteral("<svg")) || !icon.contains(QStringLiteral("</svg>")))
            return WHATSAPPGO_TEST_FAILURE();

        // Startup runs this every time. Writing the same entry again would
        // have the desktop reread its menus for nothing.
        if (!installDesktopEntry(downloaded).isEmpty())
            return WHATSAPPGO_TEST_FAILURE();

        // A file moved elsewhere leaves an entry that starts nothing. Only the
        // entry is rewritten; the icon has not changed.
        const auto moved = QStringLiteral("/opt/whatsappgo/WhatsAppGo-x86_64.AppImage");
        const auto again = installDesktopEntry(moved);
        if (again.size() != 1 || again.constFirst() != entryPath)
            return WHATSAPPGO_TEST_FAILURE();
        if (!readAll(entryPath).contains(QStringLiteral("\nExec=\"") + moved + QStringLiteral("\"\n")))
            return WHATSAPPGO_TEST_FAILURE();

        // And nothing is written for a program with no path to start.
        if (!installDesktopEntry(QString()).isEmpty())
            return WHATSAPPGO_TEST_FAILURE();

        // An AppImage manager that made an entry of its own for the file has
        // the menu covered (GitHub issue #58): nothing is written, and the
        // entry written before it took over goes, with its icon.
        const auto manage = [&managed](const QString &lines) {
            QFile file(managed);
            return file.open(QIODevice::WriteOnly | QIODevice::Truncate)
                && file.write((QStringLiteral("[Desktop Entry]\nType=Application\nName=WhatsAppGo\n") + lines).toUtf8()) > 0;
        };
        if (!manage(QStringLiteral("Exec=\"%1\" %U\n").arg(moved))
                || !installDesktopEntry(moved).isEmpty()
                || QFile::exists(entryPath) || QFile::exists(iconPath))
            return WHATSAPPGO_TEST_FAILURE();
        // That entry starts the one file only: another copy still gets its own.
        if (installDesktopEntry(downloaded).size() != 2)
            return WHATSAPPGO_TEST_FAILURE();
        // A manager may start the file through something else and name it only
        // as the file that has to be there.
        if (!manage(QStringLiteral("TryExec=%1\nExec=appimage-run %1-wrapped\n").arg(downloaded))
                || !installDesktopEntry(downloaded).isEmpty() || QFile::exists(entryPath))
            return WHATSAPPGO_TEST_FAILURE();
        QFile::remove(managed);

        // Started by a manager that says it has taken the program in, as Gear
        // Lever does with DESKTOPINTEGRATION=1.
        if (installDesktopEntry(downloaded).size() != 2)
            return WHATSAPPGO_TEST_FAILURE();
        qputenv("DESKTOPINTEGRATION", "1");
        const auto told = installDesktopEntry(downloaded);
        qunsetenv("DESKTOPINTEGRATION");
        if (!told.isEmpty() || QFile::exists(entryPath) || QFile::exists(iconPath))
            return WHATSAPPGO_TEST_FAILURE();
        return EXIT_SUCCESS;
    }
    const bool smokeTest = parser.isSet(smokeTestOption);
    const bool menuPlacementTest = parser.isSet(menuPlacementTestOption);
    const bool searchNavigationTest = parser.isSet(searchNavigationTestOption);
    const bool messageInteractionTest = parser.isSet(messageInteractionTestOption);
    const bool scheduleSendTest = parser.isSet(scheduleSendTestOption);
    const bool messageHistoryTest = parser.isSet(messageHistoryTestOption);
    const bool messageReceiptsTest = parser.isSet(messageReceiptsTestOption);
    const bool promptChoicesTest = parser.isSet(promptChoicesTestOption);
    const bool interactiveMethodsTest = parser.isSet(interactiveMethodsTestOption);
    const bool bundledFontTest = parser.isSet(bundledFontTestOption);
    const bool styleDetectionTest = parser.isSet(styleDetectionTestOption);
    const bool fileUrlTest = parser.isSet(fileUrlTestOption);
    const bool clipboardImageTest = parser.isSet(clipboardImageTestOption);
    const bool layoutRegressionTest = parser.isSet(layoutRegressionTestOption);
    const bool mediaPreviewTest = parser.isSet(mediaPreviewTestOption);
    const bool chatFilterTest = parser.isSet(chatFilterTestOption);
    const bool chatRowMenuTest = parser.isSet(chatRowMenuTestOption);
    const bool searchResultsTest = parser.isSet(searchResultsTestOption);
    const bool narrowLayoutTest = parser.isSet(narrowLayoutTestOption);
    const bool archivedListTest = parser.isSet(archivedListTestOption);
    const bool videoDownloadTest = parser.isSet(videoDownloadTestOption);
    const bool bugReportTest = parser.isSet(bugReportTestOption);
    const bool updateSettingsTest = parser.isSet(updateSettingsTestOption);
    const bool composerDraftTest = parser.isSet(composerDraftTestOption);
    const bool profileRemovalTest = parser.isSet(profileRemovalTestOption);
    const bool backendLifecycleTest = parser.isSet(backendLifecycleTestOption);
    const bool resizeRenderingTest = parser.isSet(resizeRenderingTestOption);
    const bool channelRowTest = parser.isSet(channelRowTestOption);
    const bool messageLayoutTest = parser.isSet(messageLayoutTestOption);
    const bool messageScrollTest = parser.isSet(messageScrollTestOption);
    const bool desktopIntegrationTest = parser.isSet(desktopIntegrationTestOption);
    const bool contactInfoTest = parser.isSet(contactInfoTestOption);
    const bool fileDropTest = parser.isSet(fileDropTestOption);
    const bool statusStoriesTest = parser.isSet(statusStoriesTestOption);
    const bool channelPostsTest = parser.isSet(channelPostsTestOption);
    const bool voiceSeekTest = parser.isSet(voiceSeekTestOption);
    const bool touchMenuTest = parser.isSet(touchMenuTestOption);
    const bool voiceGestureTest = parser.isSet(voiceGestureTestOption);
    const bool stickerAnimationTest = parser.isSet(stickerAnimationTestOption);
    const bool stickerGridTest = parser.isSet(stickerGridTestOption);
    const bool gifGridTest = parser.isSet(gifGridTestOption);
    const bool presenceDisplayTest = parser.isSet(presenceDisplayTestOption);
    const auto screenshotPath = parser.value(screenshotOption);
    const auto openDialogName = parser.value(openDialogOption);
    const auto screenshotSearchQuery = parser.value(searchQueryOption);
    const auto screenshotRemoveAccount = parser.value(removeProfileOption);
    const auto screenshotConversationSearch = parser.value(conversationSearchOption);
    const auto screenshotChat = parser.value(screenshotChatOption);
    const bool automatedRun = smokeTest || searchNavigationTest || messageInteractionTest || messageHistoryTest || messageReceiptsTest || promptChoicesTest || scheduleSendTest || clipboardImageTest
        || layoutRegressionTest || mediaPreviewTest || chatFilterTest || chatRowMenuTest || searchResultsTest || archivedListTest || videoDownloadTest || profileRemovalTest
        || backendLifecycleTest || resizeRenderingTest || channelRowTest
        || messageLayoutTest || messageScrollTest || desktopIntegrationTest || contactInfoTest || statusStoriesTest
        || channelPostsTest || voiceSeekTest || touchMenuTest || voiceGestureTest || stickerAnimationTest
        || presenceDisplayTest || bundledFontTest || fileDropTest || bugReportTest || updateSettingsTest
        || styleDetectionTest || fileUrlTest || menuPlacementTest || composerDraftTest || narrowLayoutTest
        || !screenshotPath.isEmpty();

    // Automated runs keep the per-account monitors off, because each one opens
    // a socket and can start a daemon. An explicit setting wins, so the paths
    // that only exist with monitors running can still be exercised.
    if (automatedRun && !qEnvironmentVariableIsSet("WHATSAPPGO_DISABLE_PROFILE_MONITORS"))
        qputenv("WHATSAPPGO_DISABLE_PROFILE_MONITORS", "1");

    // Tell the desktop what this program is called and what it looks like. A
    // downloaded single file is not installed anywhere, so nothing else will.
    // Never during an automated run: the suite must not write into the menus
    // of whoever happens to be running it.
    if (!automatedRun) {
        // The file the program was started from, which for a single
        // downloaded file is the download itself rather than what it unpacked
        // into a temporary directory to run.
        const auto appImage = qEnvironmentVariable("APPIMAGE");
        installDesktopEntry(appImage.isEmpty() ? QCoreApplication::applicationFilePath() : appImage);
    }

    auto initialProfile = parser.value(profileOption);
    const QRegularExpression validProfile(QStringLiteral("^[a-z0-9][a-z0-9_-]{0,31}$"));
    const auto askedForProfile = validProfile.match(initialProfile).hasMatch();
    if (!askedForProfile)
        initialProfile = QSettings().value(QStringLiteral("accounts/current"), QStringLiteral("default")).toString();
    if (!validProfile.match(initialProfile).hasMatch())
        initialProfile = QStringLiteral("default");
    // The account last used may have been saved to a file for another machine
    // since. Its daemon refuses to open it, so open the next account that still
    // works - unless this run asked for that account by name, which is the one
    // case where being told it has gone is the answer wanted.
    if (!askedForProfile && QFileInfo::exists(retiredMarkerPath(initialProfile))) {
        const auto known = QSettings().value(QStringLiteral("accounts/profiles")).toStringList();
        for (const auto &profile : known) {
            if (profile == initialProfile || !validProfile.match(profile).hasMatch())
                continue;
            if (!QFileInfo::exists(retiredMarkerPath(profile))) {
                initialProfile = profile;
                break;
            }
        }
    }
    auto runtime = qEnvironmentVariable("XDG_RUNTIME_DIR");
    if (runtime.isEmpty())
        runtime = QStandardPaths::writableLocation(QStandardPaths::RuntimeLocation);
    const auto uiRuntime = QDir(runtime).filePath(QStringLiteral("whatsappgo"));
    QDir().mkpath(uiRuntime);
    const auto instanceSocket = QDir(uiRuntime).filePath(QStringLiteral("ui-%1.sock").arg(initialProfile));
    QLocalServer instanceServer;
    if (!automatedRun) {
        QLocalSocket existingInstance;
        existingInstance.connectToServer(instanceSocket, QIODevice::WriteOnly);
        if (existingInstance.waitForConnected(150)) {
            existingInstance.write(parser.value(chatOption).toUtf8() + '\n');
            existingInstance.waitForBytesWritten(150);
            return EXIT_SUCCESS;
        }
        QLocalServer::removeServer(instanceSocket);
        instanceServer.setSocketOptions(QLocalServer::UserAccessOption);
        if (!instanceServer.listen(instanceSocket))
            return EXIT_FAILURE;
    }

    // The chat a tray notification was about. QSystemTrayIcon::messageClicked
    // carries nothing, so the chat has to be remembered between showing the
    // message and the click that follows it.
    QString lastNotifiedChat;
    bool trayAvailable = !automatedRun && QSystemTrayIcon::isSystemTrayAvailable();
    if (!automatedRun)
        app.setQuitOnLastWindowClosed(!TrayBehavior::shouldKeepRunning(trayAvailable));

    // The chat interface only exists once an account reports itself logged in,
    // which is the daemon's answer to status.get. A test that drives the main
    // window and has no daemon asserts against a hidden tree; on a developer
    // machine it finds the real daemon instead and reads the real account. A
    // stub answers just enough for the window to come up.
    QLocalServer stubDaemon;
    int rejectedDraftSends = 0;
    // The channel a followed-channel run reads, and how many times its posts
    // were asked for. A channel that is never asked shows nothing.
    const auto fixtureChannel = QStringLiteral("120363421242390117@newsletter");
    int channelPostRequests = 0;
    // A channel this account runs, which takes posts, and what was posted in
    // it - and whether anything tried to send a message to a channel instead.
    const auto ownedChannel = QStringLiteral("120363000000000002@newsletter");
    QJsonObject lastChannelPost;
    // The last message.send of any chat, for the private-reply check.
    QJsonObject lastTextSend;
    int channelMessageSends = 0;
    int channelTypingReports = 0;
    // The narrow run's last chat.mute, how many came, and what it left Alice muted until.
    QJsonObject lastChatMute;
    int chatMuteRequests = 0;
    // How many message.delete requests the scroll run's stub received.
    int messageDeletes = 0;
    int messageDeletesForMe = 0;
    int messageEdits = 0;
    // How many message.star requests to unstar the search run's stub received.
    int starredUnstars = 0;
    qint64 aliceMutedUntil = 0;
    // The narrow run's poll: votes from others for Pizza, and the stub's
    // connection, so the test can push the daemon's poll.updated event.
    static int lunchOthers = 1;
    // The disappearing-timer requests the narrow run's stub received.
    static QStringList narrowDisappearing;
    // Alice's disappearing timer, as the stub last set it.
    static int aliceTimer = 0;
    static QPointer<QLocalSocket> narrowStubSocket;
    if (searchResultsTest || composerDraftTest || messageScrollTest || bugReportTest
            || channelPostsTest || channelRowTest || archivedListTest || videoDownloadTest || narrowLayoutTest
            || menuPlacementTest) {
        const auto stubPath = RpcClient::socketPathForProfile(initialProfile);
#ifndef Q_OS_WIN
        QDir().mkpath(QFileInfo(stubPath).absolutePath());
#endif
        QLocalServer::removeServer(stubPath);
        if (!stubDaemon.listen(stubPath)) {
            qWarning().noquote() << QStringLiteral("stub daemon could not listen on %1: %2")
                                        .arg(stubPath, stubDaemon.errorString());
            return WHATSAPPGO_TEST_FAILURE();
        }
        QObject::connect(&stubDaemon, &QLocalServer::newConnection, &app, [&stubDaemon, composerDraftTest, messageScrollTest, channelPostsTest, channelRowTest, archivedListTest, narrowLayoutTest, fixtureChannel, ownedChannel, &channelPostRequests, &rejectedDraftSends, &lastChannelPost, &lastTextSend, &channelMessageSends, &channelTypingReports, &lastChatMute, &chatMuteRequests, &aliceMutedUntil, &messageDeletes, &messageDeletesForMe, &messageEdits, searchResultsTest, &starredUnstars] {
            auto *socket = stubDaemon.nextPendingConnection();
            QObject::connect(socket, &QLocalSocket::readyRead, socket, [socket, composerDraftTest, messageScrollTest, channelPostsTest, channelRowTest, archivedListTest, narrowLayoutTest, fixtureChannel, ownedChannel, &channelPostRequests, &rejectedDraftSends, &lastChannelPost, &lastTextSend, &channelMessageSends, &channelTypingReports, &lastChatMute, &chatMuteRequests, &aliceMutedUntil, &messageDeletes, &messageDeletesForMe, &messageEdits, searchResultsTest, &starredUnstars] {
                while (socket->canReadLine()) {
                    const auto request = QJsonDocument::fromJson(socket->readLine()).object();
                    const auto method = request.value(QStringLiteral("method")).toString();
                    // The scroll test delivers pages straight to the real
                    // model at controlled times. An empty daemon reply must
                    // not erase its fixture or involve a real account.
                    if (messageScrollTest && method == QStringLiteral("messages.list"))
                        continue;
                    if (messageScrollTest && method == QStringLiteral("message.delete"))
                        ++messageDeletes;
                    if (messageScrollTest && method == QStringLiteral("message.delete_for_me"))
                        ++messageDeletesForMe;
                    if (messageScrollTest && method == QStringLiteral("message.edit"))
                        ++messageEdits;
                    QJsonValue result = QJsonObject{};
                    // Three starred messages, newest first: one's own in a
                    // one-to-one chat, a saved contact's in a group, and one from
                    // a saved contact whose name is Hebrew and push name is not.
                    if (searchResultsTest && method == QStringLiteral("messages.starred")) {
                        const auto now = QDateTime::currentMSecsSinceEpoch();
                        result = QJsonObject{{QStringLiteral("items"), QJsonArray{
                            QJsonObject{{QStringLiteral("id"), QStringLiteral("s1")}, {QStringLiteral("chat_jid"), QStringLiteral("573001234567@s.whatsapp.net")},
                                        {QStringLiteral("chat_title"), QStringLiteral("Karen Gomez")}, {QStringLiteral("from_me"), true},
                                        {QStringLiteral("kind"), QStringLiteral("text")}, {QStringLiteral("body"), QStringLiteral("See you at noon")},
                                        {QStringLiteral("status"), QStringLiteral("read")}, {QStringLiteral("timestamp"), now - 60000},
                                        {QStringLiteral("starred"), true}},
                            QJsonObject{{QStringLiteral("id"), QStringLiteral("s2")}, {QStringLiteral("chat_jid"), QStringLiteral("120363000000000001@g.us")},
                                        {QStringLiteral("chat_title"), QStringLiteral("Family")}, {QStringLiteral("from_me"), false},
                                        {QStringLiteral("sender_jid"), QStringLiteral("573001234568@s.whatsapp.net")}, {QStringLiteral("sender_name"), QStringLiteral("Ana")},
                                        {QStringLiteral("sender_contact"), QStringLiteral("Ana Maria")},
                                        {QStringLiteral("kind"), QStringLiteral("text")}, {QStringLiteral("body"), QStringLiteral("Dinner on Friday, ") + QStringLiteral("and then a long walk by the river ").repeated(20)},
                                        {QStringLiteral("timestamp"), now - 120000}, {QStringLiteral("starred"), true}},
                            QJsonObject{{QStringLiteral("id"), QStringLiteral("s3")}, {QStringLiteral("chat_jid"), QStringLiteral("573001110001@s.whatsapp.net")},
                                        {QStringLiteral("chat_title"), QStringLiteral("\u05D3\u05E0\u05D4")}, {QStringLiteral("from_me"), false},
                                        {QStringLiteral("sender_jid"), QStringLiteral("573001110001@s.whatsapp.net")}, {QStringLiteral("sender_name"), QStringLiteral("Sam")},
                                        {QStringLiteral("kind"), QStringLiteral("text")}, {QStringLiteral("body"), QStringLiteral("Lunch?")},
                                        {QStringLiteral("timestamp"), now - 180000}, {QStringLiteral("starred"), true}}}}};
                    }
                    if (searchResultsTest && method == QStringLiteral("message.star")
                            && !request.value(QStringLiteral("params")).toObject().value(QStringLiteral("starred")).toBool(true))
                        ++starredUnstars;
                    // One followed channel whose name and description are both
                    // far wider than the panel, and written right to left.
                    if (channelRowTest && method == QStringLiteral("channels.list")) {
                        const QJsonObject channel{
                            {QStringLiteral("jid"), QStringLiteral("123@newsletter")},
                            {QStringLiteral("name"), QStringLiteral("\u05E2\u05D3\u05DB\u05D5\u05E0\u05D9 \u05D8\u05DB\u05E0\u05D5\u05DC\u05D5\u05D2\u05D9\u05D4 - Labtop \u05D5\u05DE\u05D7\u05E9\u05D1\u05D9\u05DD \u05E0\u05D9\u05D9\u05D3\u05D9\u05DD")},
                            {QStringLiteral("description"), QStringLiteral("\u05D1\u05E8\u05D5\u05DB\u05D9\u05DD \u05D4\u05D1\u05D0\u05D9\u05DD \u05DC\u05E2\u05E8\u05D5\u05E5 \u05D7\u05D5\u05D1\u05D1\u05D9 \u05D4\u05D8\u05DB\u05E0\u05D5\u05DC\u05D5\u05D2\u05D9\u05D4 \u05D4\u05D2\u05D3\u05D5\u05DC \u05D1\u05D9\u05E9\u05E8\u05D0\u05DC \u05E2\u05DD \u05DB\u05DC \u05D4\u05D7\u05D3\u05E9\u05D5\u05EA")},
                            {QStringLiteral("subscriber_count"), 1200},
                            {QStringLiteral("muted"), false},
                            // Its newest post, as long as the description.
                            {QStringLiteral("last_message_preview"), QStringLiteral("\u05D4\u05D7\u05D3\u05E9\u05D5\u05EA \u05E9\u05DC \u05D4\u05E9\u05D1\u05D5\u05E2 \u05D1\u05E2\u05D5\u05DC\u05DD \u05D4\u05D8\u05DB\u05E0\u05D5\u05DC\u05D5\u05D2\u05D9\u05D4 \u05D5\u05D4\u05DE\u05D7\u05E9\u05D1\u05D9\u05DD \u05D4\u05E0\u05D9\u05D9\u05D3\u05D9\u05DD")},
                            {QStringLiteral("last_message_at"), QDateTime::currentMSecsSinceEpoch()},
                            {QStringLiteral("unread_count"), 3},
                        };
                        const QJsonObject response{{QStringLiteral("version"), 1},
                                                   {QStringLiteral("id"), request.value(QStringLiteral("id"))},
                                                   {QStringLiteral("result"), QJsonArray{channel}}};
                        socket->write(QJsonDocument(response).toJson(QJsonDocument::Compact) + '\n');
                        continue;
                    }
                    if (request.value(QStringLiteral("method")).toString() == QStringLiteral("status.get")) {
                        result = QJsonObject{{QStringLiteral("logged_in"), true},
                                             {QStringLiteral("state"), QStringLiteral("connected")}};
                        if (searchResultsTest)
                            result = QJsonObject{{QStringLiteral("logged_in"), true}, {QStringLiteral("state"), QStringLiteral("connected")},
                                                 {QStringLiteral("user_name"), QStringLiteral("Dana Test")}};
                    }
                    if (narrowLayoutTest && method == QStringLiteral("chat.mute")) {
                        lastChatMute = request.value(QStringLiteral("params")).toObject();
                        ++chatMuteRequests;
                        const auto seconds = lastChatMute.value(QStringLiteral("duration_seconds")).toInteger();
                        aliceMutedUntil = !lastChatMute.value(QStringLiteral("value")).toBool() ? 0
                            : seconds > 0 ? QDateTime::currentMSecsSinceEpoch() + seconds * 1000
                                          : 4102444800000LL; // "Always": far ahead, as the daemon reports it
                    }
                    if (narrowLayoutTest && method == QStringLiteral("contact.about"))
                        result = QJsonObject{{QStringLiteral("about"), QStringLiteral("Out walking the dog")}};
                    // Alice's number, and as WhatsApp writes it.
                    if (narrowLayoutTest && method == QStringLiteral("chat.info")
                            && request.value(QStringLiteral("params")).toObject().value(QStringLiteral("chat_jid")).toString() == QStringLiteral("15550000001@s.whatsapp.net"))
                        result = QJsonObject{{QStringLiteral("phone"), QStringLiteral("15550000001")},
                                             {QStringLiteral("chat"), QJsonObject{{QStringLiteral("jid"), QStringLiteral("15550000001@s.whatsapp.net")},
                                                                                  {QStringLiteral("title"), QStringLiteral("Alice")},
                                                                                  {QStringLiteral("muted_until"), aliceMutedUntil},
                                                                                  {QStringLiteral("display_phone"), QStringLiteral("+1 555-000-0001")}}}};
                    if (narrowLayoutTest && method == QStringLiteral("status.get"))
                        result = QJsonObject{{QStringLiteral("logged_in"), true},
                                             {QStringLiteral("state"), QStringLiteral("connected")},
                                             {QStringLiteral("connected"), true},
                                             {QStringLiteral("user_jid"), QStringLiteral("15550000099:3@s.whatsapp.net")},
                                             {QStringLiteral("user_phone"), QStringLiteral("+1 555-000-0099")}};
                    // The address book, A to Z as the daemon sends it.
                    if (narrowLayoutTest && method == QStringLiteral("contacts.all")) {
                        QJsonArray contacts;
                        for (const auto &[jid, name] : {std::pair{"15550000001", "Alice"}, std::pair{"15550000003", "Bob"},
                                                        std::pair{"15550000004", "Bruno"}})
                            contacts.append(QJsonObject{{QStringLiteral("jid"), QString::fromLatin1(jid) + QStringLiteral("@s.whatsapp.net")},
                                                        {QStringLiteral("name"), QString::fromLatin1(name)},
                                                        {QStringLiteral("phone"), QString::fromLatin1(jid)}});
                        result = contacts;
                    }
                    // Two chats, one named far wider than a phone, and a
                    // conversation with a message long enough to be cut short
                    // behind "Read more".
                    if (narrowLayoutTest && method == QStringLiteral("chats.list")) {
                        const auto params = request.value(QStringLiteral("params")).toObject();
                        QJsonArray chats;
                        if (!params.value(QStringLiteral("archived")).toBool() && params.value(QStringLiteral("offset")).toInt() == 0) {
                            chats.append(QJsonObject{{QStringLiteral("jid"), QStringLiteral("15550000001@s.whatsapp.net")},
                                                     {QStringLiteral("title"), QStringLiteral("Alice")},
                                                     {QStringLiteral("muted_until"), aliceMutedUntil},
                                                     {QStringLiteral("disappearing_seconds"), aliceTimer},
                                                     {QStringLiteral("last_message_preview"), QStringLiteral("See you at the station at eight, the one by the river")},
                                                     {QStringLiteral("last_message_at"), 1790000000000LL},
                                                     {QStringLiteral("unread_count"), 2}});
                            chats.append(QJsonObject{{QStringLiteral("jid"), QStringLiteral("120363000000000010@g.us")},
                                                     {QStringLiteral("title"), QStringLiteral("A group whose name is far wider than any phone screen has room for")},
                                                     {QStringLiteral("is_group"), true},
                                                     {QStringLiteral("last_message_preview"), QStringLiteral("Who is bringing the long folding table")},
                                                     {QStringLiteral("last_message_at"), 1789999990000LL}});
                            // Someone the phone has not saved, as the daemon
                            // describes them.
                            chats.append(QJsonObject{{QStringLiteral("jid"), QStringLiteral("100000000000099@lid")},
                                                     {QStringLiteral("title"), QStringLiteral("NIGHTOWL")},
                                                     {QStringLiteral("unsaved_number"), QStringLiteral("+57 300 7654321")},
                                                     {QStringLiteral("push_name"), QStringLiteral("NIGHTOWL")},
                                                     {QStringLiteral("last_message_preview"), QStringLiteral("Buenos días")},
                                                     {QStringLiteral("last_message_at"), 1789999980000LL}});
                        }
                        result = chats;
                    }
                    // Two matches in Alice's chat, newest first, for any words.
                    if (narrowLayoutTest && method == QStringLiteral("messages.search")
                            && request.value(QStringLiteral("params")).toObject().value(QStringLiteral("chat_jid")).toString() == QStringLiteral("15550000001@s.whatsapp.net"))
                        result = QJsonArray{QJsonObject{{QStringLiteral("id"), QStringLiteral("narrow-long")}, {QStringLiteral("chat_jid"), QStringLiteral("15550000001@s.whatsapp.net")}},
                                            QJsonObject{{QStringLiteral("id"), QStringLiteral("narrow-1")}, {QStringLiteral("chat_jid"), QStringLiteral("15550000001@s.whatsapp.net")}}};
                    if (narrowLayoutTest && method == QStringLiteral("messages.list")) {
                        const auto params = request.value(QStringLiteral("params")).toObject();
                        QJsonArray messages;
                        if (params.value(QStringLiteral("chat_jid")).toString() == QStringLiteral("15550000001@s.whatsapp.net")) {
                            const auto message = [](const QString &id, bool fromMe, const QString &body, qint64 at) {
                                return QJsonObject{{QStringLiteral("id"), id},
                                                   {QStringLiteral("chat_jid"), QStringLiteral("15550000001@s.whatsapp.net")},
                                                   {QStringLiteral("sender_jid"), fromMe ? QString() : QStringLiteral("15550000001@s.whatsapp.net")},
                                                   {QStringLiteral("from_me"), fromMe},
                                                   {QStringLiteral("kind"), QStringLiteral("text")},
                                                   {QStringLiteral("body"), body},
                                                   {QStringLiteral("timestamp"), at},
                                                   {QStringLiteral("status"), fromMe ? QStringLiteral("read") : QStringLiteral("received")}};
                            };
                            messages.append(message(QStringLiteral("narrow-1"), false, QStringLiteral("Are you coming tonight?"), 1789999900000LL));
                            messages.append(message(QStringLiteral("narrow-2"), true, QStringLiteral("Yes, see you at the station at eight"), 1789999950000LL));
                            messages.append(message(QStringLiteral("narrow-long"), false, QStringList(120, QStringLiteral("chorizo")).join(QLatin1Char(' ')), 1790000000000LL));
                        }
                        // A chat with older messages still to load.
                        const bool partial = params.value(QStringLiteral("chat_jid")).toString() == QStringLiteral("15550000003@s.whatsapp.net");
                        if (partial)
                            for (const auto &id : {QStringLiteral("partial-1"), QStringLiteral("partial-2")})
                                messages.append(QJsonObject{{QStringLiteral("id"), id}, {QStringLiteral("chat_jid"), QStringLiteral("15550000003@s.whatsapp.net")},
                                                            {QStringLiteral("from_me"), true}, {QStringLiteral("kind"), QStringLiteral("text")},
                                                            {QStringLiteral("body"), QStringLiteral("Later")}, {QStringLiteral("timestamp"), 1790000000000LL},
                                                            {QStringLiteral("status"), QStringLiteral("read")}});
                        // Two polls: anyone may pick several in the first, one
                        // in the second, which is this account's own.
                        if (params.value(QStringLiteral("chat_jid")).toString() == QStringLiteral("15550000005@s.whatsapp.net"))
                            // MSVC cannot take structured bindings into the
                            // lambdas QStringLiteral expands to, so no tuple.
                            for (int poll = 0; poll < 2; ++poll) {
                                const bool fromMe = poll == 1;
                                messages.append(QJsonObject{{QStringLiteral("id"), fromMe ? QStringLiteral("poll-2") : QStringLiteral("poll-1")},
                                                            {QStringLiteral("chat_jid"), QStringLiteral("15550000005@s.whatsapp.net")},
                                                            {QStringLiteral("sender_jid"), fromMe ? QString() : QStringLiteral("15550000005@s.whatsapp.net")},
                                                            {QStringLiteral("from_me"), fromMe}, {QStringLiteral("kind"), QStringLiteral("poll")},
                                                            {QStringLiteral("body"), fromMe ? QStringLiteral("Coming?") : QStringLiteral("Lunch?")}, {QStringLiteral("timestamp"), 1790000000000LL},
                                                            {QStringLiteral("status"), fromMe ? QStringLiteral("read") : QStringLiteral("received")}});
                            }
                        // A chat nobody has asked the phone about yet.
                        if (params.value(QStringLiteral("chat_jid")).toString() == QStringLiteral("15550000004@s.whatsapp.net"))
                            messages.append(QJsonObject{{QStringLiteral("id"), QStringLiteral("fresh-1")}, {QStringLiteral("chat_jid"), QStringLiteral("15550000004@s.whatsapp.net")},
                                                        {QStringLiteral("from_me"), true}, {QStringLiteral("kind"), QStringLiteral("text")},
                                                        {QStringLiteral("body"), QStringLiteral("Hi")}, {QStringLiteral("timestamp"), 1790000000000LL},
                                                        {QStringLiteral("status"), QStringLiteral("read")}});
                        result = QJsonObject{{QStringLiteral("messages"), messages}, {QStringLiteral("has_more"), partial}};
                    }
                    // Sixty chats, enough to scroll, and two archived ones.
                    // Each answer moves one more chat from the bottom to the
                    // top, the way a message arriving in it does.
                    if (archivedListTest && method == QStringLiteral("chats.list")) {
                        static int mainListAnswers = 0;
                        const auto params = request.value(QStringLiteral("params")).toObject();
                        QJsonArray chats;
                        if (params.value(QStringLiteral("archived")).toBool()) {
                            for (int i = 1; i <= 2; ++i)
                                chats.append(QJsonObject{{QStringLiteral("jid"), QStringLiteral("archived-%1@g.us").arg(i)},
                                                         {QStringLiteral("title"), QStringLiteral("Archived %1").arg(i)},
                                                         {QStringLiteral("archived"), true}});
                        } else if (params.value(QStringLiteral("offset")).toInt() == 0) {
                            const int moved = qMin(mainListAnswers++, 30);
                            for (int row = 0; row < 60; ++row) {
                                const int i = (row + 60 - moved) % 60;
                                chats.append(QJsonObject{{QStringLiteral("jid"), QStringLiteral("main-%1@s.whatsapp.net").arg(i)},
                                                         {QStringLiteral("title"), QStringLiteral("Main %1").arg(i)},
                                                         {QStringLiteral("last_message_at"), 1790000000000LL - row}});
                            }
                        }
                        result = chats;
                    }
                    if (channelPostsTest) {
                        const auto params = request.value(QStringLiteral("params")).toObject();
                        const QJsonObject firstPost{
                            {QStringLiteral("id"), QStringLiteral("POST1")},
                            {QStringLiteral("chat_jid"), fixtureChannel},
                            {QStringLiteral("sender_jid"), fixtureChannel},
                            {QStringLiteral("kind"), QStringLiteral("text")},
                            {QStringLiteral("body"), QStringLiteral("A post nobody was sent")},
                            {QStringLiteral("timestamp"), 1790000000000LL},
                            {QStringLiteral("status"), QStringLiteral("received")}};
                        if (method == QStringLiteral("channels.list")) {
                            result = QJsonArray{QJsonObject{
                                {QStringLiteral("jid"), fixtureChannel},
                                {QStringLiteral("name"), QStringLiteral("Labtop")},
                                {QStringLiteral("description"), QStringLiteral("Technology news")},
                                {QStringLiteral("subscriber_count"), 1200},
                                {QStringLiteral("verified"), false},
                                {QStringLiteral("muted"), false},
                                {QStringLiteral("role"), QStringLiteral("subscriber")}},
                                QJsonObject{
                                {QStringLiteral("jid"), ownedChannel},
                                {QStringLiteral("name"), QStringLiteral("Opening hours")},
                                {QStringLiteral("verified"), false},
                                {QStringLiteral("muted"), false},
                                {QStringLiteral("role"), QStringLiteral("owner")}}};
                        } else if (method == QStringLiteral("channel.post")) {
                            lastChannelPost = params;
                            result = QJsonObject{
                                {QStringLiteral("id"), QStringLiteral("POSTED1")},
                                {QStringLiteral("chat_jid"), params.value(QStringLiteral("jid"))},
                                {QStringLiteral("sender_jid"), params.value(QStringLiteral("jid"))},
                                {QStringLiteral("kind"), QStringLiteral("text")},
                                {QStringLiteral("body"), params.value(QStringLiteral("text"))},
                                {QStringLiteral("timestamp"), 1790000001000LL}};
                        } else if (method == QStringLiteral("message.send")
                                   && params.value(QStringLiteral("chat_jid")).toString().endsWith(QStringLiteral("@newsletter"))) {
                            ++channelMessageSends;
                        } else if (method == QStringLiteral("chat.typing")
                                   && params.value(QStringLiteral("chat_jid")).toString().endsWith(QStringLiteral("@newsletter"))) {
                            ++channelTypingReports;
                        } else if (method == QStringLiteral("group.info")) {
                            // One group where only admins send, and this
                            // account is not one of them; every other lets it.
                            const auto asked = params.value(QStringLiteral("chat_jid")).toString();
                            result = QJsonObject{{QStringLiteral("jid"), asked},
                                                 {QStringLiteral("can_send"), asked != QStringLiteral("120363000000000003@g.us")},
                                                 {QStringLiteral("participants"), QJsonArray{
                                                     QJsonObject{{QStringLiteral("jid"), QStringLiteral("100000000000001@lid")},
                                                                 {QStringLiteral("name"), QStringLiteral("Zoe Adams")},
                                                                 {QStringLiteral("contact_name"), QStringLiteral("Zoe Adams")},
                                                                 {QStringLiteral("contact_first_name"), QStringLiteral("Zoe")}},
                                                     QJsonObject{{QStringLiteral("jid"), QStringLiteral("100000000000002@lid")},
                                                                 {QStringLiteral("name"), QStringLiteral("Me myself")},
                                                                 {QStringLiteral("is_self"), true}},
                                                     QJsonObject{{QStringLiteral("jid"), QStringLiteral("100000000000004@lid")},
                                                                 {QStringLiteral("name"), QStringLiteral("Carl")},
                                                                 {QStringLiteral("push_name"), QStringLiteral("Carl")}},
                                                     QJsonObject{{QStringLiteral("jid"), QStringLiteral("573001234567@s.whatsapp.net")},
                                                                 {QStringLiteral("name"), QStringLiteral("+573001234567")}},
                                                     QJsonObject{{QStringLiteral("jid"), QStringLiteral("100000000000003@lid")},
                                                                 {QStringLiteral("name"), QStringLiteral("Ana Bell")},
                                                                 {QStringLiteral("contact_name"), QStringLiteral("Ana Bell")},
                                                                 {QStringLiteral("contact_first_name"), QStringLiteral("Ana")}}}}};
                        } else if (method == QStringLiteral("channel.messages")) {
                            if (params.value(QStringLiteral("jid")).toString() == fixtureChannel)
                                ++channelPostRequests;
                            result = QJsonArray{firstPost};
                        } else if (method == QStringLiteral("messages.list")) {
                            const auto asked = params.value(QStringLiteral("chat_jid")).toString();
                            result = QJsonObject{
                                {QStringLiteral("messages"), asked == fixtureChannel
                                    ? QJsonArray{firstPost} : QJsonArray{}},
                                {QStringLiteral("has_more"), false}};
                        }
                    }
                    if (narrowLayoutTest && method == QStringLiteral("privacy.default_timer.set"))
                        narrowDisappearing << QStringLiteral("default=")
                                + QString::number(request.value(QStringLiteral("params")).toObject().value(QStringLiteral("seconds")).toInt());
                    if (narrowLayoutTest && method == QStringLiteral("chat.disappearing")) {
                        const auto params = request.value(QStringLiteral("params")).toObject();
                        narrowDisappearing << params.value(QStringLiteral("chat_jid")).toString() + QLatin1Char('=')
                                + QString::number(params.value(QStringLiteral("duration_seconds")).toInt());
                        if (params.value(QStringLiteral("chat_jid")).toString() == QStringLiteral("15550000001@s.whatsapp.net"))
                            aliceTimer = params.value(QStringLiteral("duration_seconds")).toInt();
                    }
                    // This account's choices in the polls.
                    static QHash<QString, QStringList> pollChoices{{QStringLiteral("poll-1"), {QStringLiteral("Sushi")}},
                                                                   {QStringLiteral("poll-2"), {QStringLiteral("Yes")}}};
                    if (narrowLayoutTest)
                        narrowStubSocket = socket;
                    if (narrowLayoutTest && (method == QStringLiteral("poll.info") || method == QStringLiteral("poll.vote"))) {
                        const auto params = request.value(QStringLiteral("params")).toObject();
                        const auto id = params.value(QStringLiteral("message_id")).toString();
                        if (method == QStringLiteral("poll.vote")) {
                            QStringList chosen;
                            for (const auto &value : params.value(QStringLiteral("options")).toArray())
                                chosen << value.toString();
                            pollChoices[id] = chosen;
                            result = QJsonObject{{QStringLiteral("ok"), true}};
                        } else {
                            const bool lunch = id == QStringLiteral("poll-1");
                            const auto chosen = pollChoices.value(id);
                            const auto option = [&chosen](const QString &name, int others) {
                                return QJsonObject{{QStringLiteral("name"), name}, {QStringLiteral("count"), others + int(chosen.contains(name))},
                                                   {QStringLiteral("selected"), chosen.contains(name)}};
                            };
                            result = lunch
                                ? QJsonObject{{QStringLiteral("question"), QStringLiteral("Lunch?")}, {QStringLiteral("limit"), 0},
                                              {QStringLiteral("options"), QJsonArray{option(QStringLiteral("Pizza"), lunchOthers),
                                                                                     option(QStringLiteral("Sushi"), 1)}}}
                                : QJsonObject{{QStringLiteral("question"), QStringLiteral("Coming?")}, {QStringLiteral("limit"), 1},
                                              {QStringLiteral("options"), QJsonArray{option(QStringLiteral("Yes"), 0), option(QStringLiteral("No"), 0),
                                                                                     option(QStringList(12, QStringLiteral("Perhaps")).join(QLatin1Char(' ')), 0)}}};
                        }
                    }
                    if (method == QStringLiteral("message.send"))
                        lastTextSend = request.value(QStringLiteral("params")).toObject();
                    QJsonObject response{{QStringLiteral("version"), 1},
                                               {QStringLiteral("id"), request.value(QStringLiteral("id"))},
                                               {QStringLiteral("result"), result}};
                    if (composerDraftTest && (method == QStringLiteral("message.send") || method == QStringLiteral("message.send_media"))) {
                        ++rejectedDraftSends;
                        response.remove(QStringLiteral("result"));
                        response.insert(QStringLiteral("error"), QJsonObject{{QStringLiteral("message"), QStringLiteral("Fixture: WhatsApp is offline")}});
                    }
                    socket->write(QJsonDocument(response).toJson(QJsonDocument::Compact) + '\n');
                }
            });
        });
    }

#ifdef Q_OS_ANDROID
    // Registered before any daemon starts, so none of its notifications is
    // left to a window that cannot show them. A tap on one may be what
    // started the app.
    WhatsAppGoSetNotificationHandler(reinterpret_cast<void *>(&postAndroidNotification));
    const auto startChat = takeNotifiedChat();
#else
    const auto startChat = parser.value(chatOption);
#endif
    RpcClient backend(initialProfile, startChat);
    // Destroyed immediately after the engine, which is the only moment the rows
    // the chat list leaves behind can be got rid of safely.
    //
    // When the interface goes, one of the rows the list was showing is left
    // parented to the application object rather than destroyed, so it outlives
    // the interface entirely. What leaves it there has not been established:
    // nothing in this project parents anything to the application object, and
    // the row is not there yet when the event loop returns. What is measured is
    // where it ends up - a QQuickItem among the application object's children -
    // and the application object deletes its children only after Qt has taken
    // the platform integration down. Deleting a row there lays its text out
    // again, measuring text asks the font database to populate itself, and with
    // no platform left to ask it of Qt prints "QFontDatabase: Must construct a
    // QGuiApplication before accessing QFontDatabase" and ends the process with
    // SIGABRT. The window has closed by then so nobody sees it, but the exit
    // status says the program crashed and nothing registered to run at exit
    // runs. It is what desktop-resize-rendering kept failing on: it aborted
    // after it had already passed, 7 runs in 12 against a populated chat list,
    // and the row the abort came from was named by deleting the children one at
    // a time: ChatListDelegate, an ItemDelegate whose RowLayout re-measures the
    // text in its labels as it goes.
    //
    // A local declared here is destroyed after the engine and before everything
    // above it, the application object last of all, so this is the one point
    // where the row has been left behind and there is still a platform to
    // measure text with.
    struct ParkedRowSweeper {
        QApplication *app;
        ~ParkedRowSweeper()
        {
            const auto parked = app->children();
            for (QObject *child : parked) {
                if (qobject_cast<QQuickItem *>(child) != nullptr)
                    delete child;
            }
        }
    } parkedRowSweeper{&app};
#ifdef Q_OS_ANDROID
    // Start-up timing on a phone, where the window took seconds to load. The
    // first text laid out reads every system font; asking for them here says
    // what that costs apart from building the window. They name no account.
    QElapsedTimer startupClock;
    startupClock.start();
    const auto fontFamilies = QFontDatabase::families().size();
    qInfo("whatsappgo: fonts ready, %lld families in %lld ms", qint64(fontFamilies), startupClock.restart());
#endif
    QQmlApplicationEngine engine;
    engine.addImageProvider(QStringLiteral("lucide"), new LucideProvider);
    engine.rootContext()->setContextProperty(QStringLiteral("backend"), &backend);
    engine.rootContext()->setContextProperty(QStringLiteral("debugRows"), qEnvironmentVariableIsSet("WHATSAPPGO_DEBUG_ROWS"));
    QObject::connect(&engine, &QQmlApplicationEngine::objectCreationFailed, &app,
                     [] { QCoreApplication::exit(EXIT_FAILURE); }, Qt::QueuedConnection);
    engine.loadFromModule(QStringLiteral("org.whatsappgo"), QStringLiteral("Main"));
    auto *applicationWindow = engine.rootObjects().isEmpty()
        ? nullptr
        : qobject_cast<QQuickWindow *>(engine.rootObjects().constFirst());
    if (applicationWindow != nullptr)
        installResizeRepaintGuard(applicationWindow);
#ifdef Q_OS_ANDROID
    qInfo("whatsappgo: window loaded %d in %lld ms", applicationWindow != nullptr, startupClock.elapsed());
    if (applicationWindow != nullptr) {
        applicationWindow->installEventFilter(new AndroidCloseToBackground(applicationWindow));
        followThemeWithSystemBars(applicationWindow);
        // The first frame drawn ends the logo intro the activity plays while
        // the window loads (WhatsAppGoActivity.java). frameSwapped comes from
        // the render thread; once is enough.
        QObject::connect(applicationWindow, &QQuickWindow::frameSwapped, applicationWindow, [] {
            QJniObject::callStaticMethod<void>("org/whatsappgo/app/WhatsAppGoActivity", "windowReady", "()V");
        }, Qt::ConnectionType(Qt::QueuedConnection | Qt::SingleShotConnection));
    }
    // A tap on a notification while the app ran in the background.
    QObject::connect(&app, &QGuiApplication::applicationStateChanged, &backend,
                     [&backend](Qt::ApplicationState state) {
                         if (state != Qt::ApplicationActive)
                             return;
                         if (const auto chat = takeNotifiedChat(); !chat.isEmpty())
                             backend.openChat(chat, chat);
                     });
    // Dates as the phone writes them, region preferences included.
    {
        const QJniObject format = QJniObject::callStaticObjectMethod(
            "java/text/DateFormat", "getDateInstance", "(I)Ljava/text/DateFormat;", jint(3) /* SHORT */);
        const auto pattern = format.isValid()
            ? format.callObjectMethod("toPattern", "()Ljava/lang/String;").toString()
            : QString();
        const bool applied = applyShortDateFormat(engine, pattern);
        qInfo().noquote() << QStringLiteral("Short dates follow the phone: \"%1\" %2")
                                 .arg(pattern, applied ? QStringLiteral("applied") : QStringLiteral("NOT applied"));
    }
    reshowAndroidKeyboard();
#endif
    // The first size is a laptop's; a phone or a small screen gets a window
    // that fits it. Test runs keep the fixed size their layouts expect, which
    // the offscreen platform's small screen would otherwise cut down.
    if (applicationWindow != nullptr && !automatedRun && applicationWindow->screen() != nullptr) {
        const QSize fitted = applicationWindow->size().boundedTo(applicationWindow->screen()->availableGeometry().size());
        if (fitted != applicationWindow->size())
            applicationWindow->resize(fitted);
    }

    // Every way WhatsAppGo brings its window up goes through here and says
    // why, and a window that comes up any other way says that too. "It opens
    // by itself" (GitHub #68) cannot be traced without knowing which it was.
    const char *windowShowReason = nullptr;
    const auto activateWindow = [applicationWindow, &windowShowReason](const char *reason) {
        if (applicationWindow == nullptr)
            return;
        windowShowReason = reason;
        applicationWindow->show();
        applicationWindow->raise();
        applicationWindow->requestActivate();
        windowShowReason = nullptr;
    };
    if (applicationWindow != nullptr && !automatedRun) {
        QObject::connect(applicationWindow, &QWindow::visibilityChanged, &app,
                         [&windowShowReason, wasOnScreen = TrayBehavior::isOnScreen(applicationWindow->visibility())](
                             QWindow::Visibility visibility) mutable {
                             const bool onScreen = TrayBehavior::isOnScreen(visibility);
                             if (onScreen && !wasOnScreen)
                                 qInfo().noquote() << "WhatsAppGo: the window came up:"
                                                   << (windowShowReason != nullptr
                                                           ? windowShowReason
                                                           : "none of WhatsAppGo's own ways of opening it asked for it");
                             wasOnScreen = onScreen;
                         });
    }

    // Built for every interactive run, but never for the offscreen test
    // platform, whose widget teardown is not tray-safe.
    //
    // Qt decides how an icon reaches the tray when the icon is made. On X11 it
    // uses the desktop's StatusNotifier watcher - what GNOME's AppIndicator
    // extension provides - only if one is running at that moment; otherwise it
    // waits for an X11 system tray, which GNOME never offers. An icon made
    // before the extension was up never appeared, so a tray that becomes
    // available later gets a new icon. On Wayland Qt always uses the watcher
    // and registers the icon whenever one appears.
    std::unique_ptr<QMenu> trayMenu;
    std::unique_ptr<QSystemTrayIcon> trayIcon;
    QTimer trayAvailabilityTimer;
    if (!automatedRun) {
        trayMenu = std::make_unique<QMenu>();
        trayMenu->setObjectName(QStringLiteral("whatsappgoTrayMenu"));
        auto *trayStatusAction = trayMenu->addAction(QStringLiteral("Connecting…"));
        trayStatusAction->setObjectName(QStringLiteral("trayStatusAction"));
        trayStatusAction->setEnabled(false);
        trayMenu->addSeparator();
        auto *trayToggleAction = trayMenu->addAction(QStringLiteral("Hide WhatsAppGo"));
        trayToggleAction->setObjectName(QStringLiteral("trayToggleAction"));
        trayMenu->addSeparator();
        auto *trayQuitAction = trayMenu->addAction(QStringLiteral("Quit WhatsAppGo"));
        trayQuitAction->setObjectName(QStringLiteral("trayQuitAction"));

        const auto updateToggleAction = [applicationWindow, trayToggleAction] {
            trayToggleAction->setText(applicationWindow != nullptr
                                              && TrayBehavior::isOnScreen(applicationWindow->visibility())
                                          ? QStringLiteral("Hide WhatsAppGo")
                                          : QStringLiteral("Open WhatsAppGo"));
        };
        QObject::connect(trayToggleAction, &QAction::triggered, &app, [applicationWindow, activateWindow, updateToggleAction] {
            if (applicationWindow == nullptr)
                return;
            if (TrayBehavior::isOnScreen(applicationWindow->visibility()))
                applicationWindow->hide();
            else
                activateWindow("Open WhatsAppGo was chosen in the tray menu");
            updateToggleAction();
        });
        QObject::connect(trayQuitAction, &QAction::triggered, &app, &QApplication::quit);
        const auto updateTrayStatus = [&backend, &trayIcon, trayStatusAction] {
            const auto status = backend.status();
            const bool connected = status.value(QStringLiteral("connected")).toBool();
            const auto label = connected ? QStringLiteral("Connected") : QStringLiteral("Disconnected");
            trayStatusAction->setText(label);
            if (trayIcon)
                trayIcon->setToolTip(QStringLiteral("WhatsAppGo — %1").arg(label));
        };
        // Everything that talks to the icon has the icon as its context, so
        // replacing the icon takes its connections with it.
        const auto makeTrayIcon = [&trayIcon, &backend, &app, &lastNotifiedChat, applicationIcon,
                                   menu = trayMenu.get(), activateWindow, updateTrayStatus] {
            trayIcon = std::make_unique<QSystemTrayIcon>(applicationIcon);
            auto *icon = trayIcon.get();
            icon->setObjectName(QStringLiteral("whatsappgoTrayIcon"));
            icon->setContextMenu(menu);
            QObject::connect(icon, &QSystemTrayIcon::activated, icon,
                             [activateWindow](QSystemTrayIcon::ActivationReason reason) {
                                 if (reason == QSystemTrayIcon::Trigger)
                                     activateWindow("the tray icon was clicked");
                                 else if (reason == QSystemTrayIcon::DoubleClick)
                                     activateWindow("the tray icon was double-clicked");
                             });
            // Where the daemon has no notification service of its own - Windows
            // and macOS both route notifications through the foreground
            // application - it forwards the message and the tray icon presents
            // it. The daemon marks the ones it already showed, so this never
            // fires twice.
            QObject::connect(&backend, &RpcClient::notificationRequested, icon,
                             [icon, applicationIcon, &lastNotifiedChat](const QString &chatJid, const QString &title, const QString &body) {
                                 lastNotifiedChat = chatJid;
                                 icon->showMessage(title, body, applicationIcon, 8000);
                             });
            QObject::connect(icon, &QSystemTrayIcon::messageClicked, icon,
                             [&backend, activateWindow, &lastNotifiedChat] {
                                 const auto chatJid = lastNotifiedChat;
                                 activateWindow("a notification shown by the tray icon was clicked");
                                 if (!chatJid.isEmpty())
                                     backend.openChat(chatJid, chatJid);
                             });
            QObject::connect(&backend, &RpcClient::statusChanged, icon, updateTrayStatus);
            QObject::connect(&backend, &RpcClient::daemonConnectedChanged, icon, updateTrayStatus);
            QObject::connect(&app, &QCoreApplication::aboutToQuit, icon, &QSystemTrayIcon::hide);
            // The same total as the account button's badge: every account's
            // unread messages.
            const auto showUnread = [icon, applicationIcon, &backend] {
                int total = 0;
                for (const auto &count : backend.profileUnreadCounts())
                    total += count.toInt();
                icon->setIcon(TrayBehavior::badgedIcon(applicationIcon, total));
            };
            QObject::connect(&backend, &RpcClient::profileUnreadCountsChanged, icon, showUnread);
            showUnread();
            updateTrayStatus();
            icon->show();
        };
        const auto syncTrayAvailability = [&app, &trayIcon, makeTrayIcon, &trayAvailable] {
            const bool availableNow = QSystemTrayIcon::isSystemTrayAvailable();
            const bool trayAppeared = availableNow && !trayAvailable;
            // A tray that goes away is no reason to show a hidden window.
            // GNOME turns the AppIndicator extension off while the screen is
            // locked, so the window used to come up behind the lock screen
            // after every lock. Opening WhatsAppGo again, or a notification,
            // still brings it back.
            trayAvailable = availableNow;
            app.setQuitOnLastWindowClosed(!TrayBehavior::shouldKeepRunning(trayAvailable));
            if (trayAppeared && QGuiApplication::platformName() == QLatin1String("xcb"))
                makeTrayIcon();
            else if (trayIcon && !trayIcon->isVisible())
                trayIcon->show();
        };
        if (applicationWindow != nullptr) {
            // The menu is destroyed before the QML window at shutdown. Scope
            // this callback to its action, not QApplication, so destruction's
            // visibilityChanged cannot dereference an already-freed action.
            // A minimized window is left to the window manager: hiding it
            // made GNOME re-minimize it on every show, so the tray could
            // never bring it back.
            QObject::connect(applicationWindow, &QWindow::visibilityChanged, trayToggleAction, updateToggleAction);
        }
        trayAvailabilityTimer.setInterval(1500);
        QObject::connect(&trayAvailabilityTimer, &QTimer::timeout, &trayAvailabilityTimer, syncTrayAvailability);
        trayAvailabilityTimer.start();
        updateToggleAction();
        makeTrayIcon();
        syncTrayAvailability();
    }

    if (desktopIntegrationTest) {
        return !applicationIcon.isNull() && !trayAvailable && trayIcon == nullptr && trayMenu == nullptr
            ? EXIT_SUCCESS : EXIT_FAILURE;
    }
    if (presenceDisplayTest) {
        if (engine.rootObjects().isEmpty())
            return WHATSAPPGO_TEST_FAILURE();
        auto *root = engine.rootObjects().constFirst();
        QVariant unknownResult;
        const QVariantMap offline{{QStringLiteral("state"), QStringLiteral("offline")},
                                  {QStringLiteral("last_seen"), 0}};
        if (!QMetaObject::invokeMethod(root, "presenceText", Q_RETURN_ARG(QVariant, unknownResult),
                                       Q_ARG(QVariant, offline), Q_ARG(QVariant, QVariant::fromValue<qint64>(0))))
            return WHATSAPPGO_TEST_FAILURE();
        QVariant cachedResult;
        const auto oneHourAgo = QDateTime::currentMSecsSinceEpoch() - 60 * 60 * 1000;
        if (!QMetaObject::invokeMethod(root, "presenceText", Q_RETURN_ARG(QVariant, cachedResult),
                                       Q_ARG(QVariant, offline), Q_ARG(QVariant, QVariant::fromValue(oneHourAgo))))
            return WHATSAPPGO_TEST_FAILURE();
        return unknownResult.toString().isEmpty() && cachedResult.toString().contains(QStringLiteral("Last seen"))
            ? EXIT_SUCCESS : EXIT_FAILURE;
    }
    if (contactInfoTest) {
        QQmlComponent component(&engine, QUrl(QStringLiteral("qrc:/qt/qml/org/whatsappgo/qml/ContactInfoDrawer.qml")));
        const QVariantMap chat{
            {QStringLiteral("jid"), QStringLiteral("573133878085@s.whatsapp.net")},
            {QStringLiteral("title"), QStringLiteral("Test contact")},
            {QStringLiteral("avatar_path"), QStringLiteral("/tmp/test-contact-round-123.png")},
            {QStringLiteral("muted_until"), 0},
            {QStringLiteral("favorite"), false},
            {QStringLiteral("archived"), false},
        };
        const QVariantMap info{
            {QStringLiteral("chat"), chat},
            {QStringLiteral("phone"), QStringLiteral("573133878085")},
            {QStringLiteral("shared_count"), 3},
            {QStringLiteral("media_count"), 1},
            {QStringLiteral("document_count"), 1},
            {QStringLiteral("link_count"), 1},
            {QStringLiteral("preview"), QVariantList{}},
        };
        // Both photos carry the small preview that comes inside a message. The
        // first is stored; the second's stored file is gone.
        const auto storedPhoto = QStringLiteral("qrc:/qt/qml/org/whatsappgo/qml/assets/chat-background.png");
        const auto messagePreview = QStringLiteral("qrc:/qt/qml/org/whatsappgo/qml/icons/gallery.svg");
        const auto missingPhoto = QDir(QDir::tempPath()).filePath(QStringLiteral("whatsappgo-no-such-photo.jpg"));
        const QVariantList sharedContent{
            QVariantMap{{QStringLiteral("id"), QStringLiteral("photo-1")},
                        {QStringLiteral("kind"), QStringLiteral("image")},
                        {QStringLiteral("media_path"), storedPhoto},
                        {QStringLiteral("media_thumbnail"), messagePreview}},
            QVariantMap{{QStringLiteral("id"), QStringLiteral("photo-2")},
                        {QStringLiteral("kind"), QStringLiteral("image")},
                        {QStringLiteral("media_path"), missingPhoto},
                        {QStringLiteral("media_thumbnail"), messagePreview}},
        };
        std::unique_ptr<QObject> drawer(component.createWithInitialProperties({
            {QStringLiteral("opened"), true},
            {QStringLiteral("width"), 440},
            {QStringLiteral("height"), 800},
            {QStringLiteral("selectedChat"), chat},
            {QStringLiteral("info"), info},
            {QStringLiteral("sharedContent"), sharedContent},
        }));
        if (!drawer)
            return WHATSAPPGO_TEST_FAILURE();
        QCoreApplication::processEvents();
        auto *back = qobject_cast<QQuickItem *>(drawer->findChild<QObject *>(QStringLiteral("contactInfoBackButton")));
        auto *avatarButton = qobject_cast<QQuickItem *>(drawer->findChild<QObject *>(QStringLiteral("contactAvatarButton")));
        QVariant originalAvatarPath;
        const bool resolvedOriginalAvatar = QMetaObject::invokeMethod(
            drawer.get(), "originalAvatarPath", Q_RETURN_ARG(QVariant, originalAvatarPath),
            Q_ARG(QVariant, QStringLiteral("/tmp/test-contact-round-123.png")));
        const bool avatarClicked = avatarButton && QMetaObject::invokeMethod(avatarButton, "click");
        drawer->setProperty("sharedView", true);
        drawer->setProperty("activeCategory", QStringLiteral("media"));
        QCoreApplication::processEvents();
        auto *drawerItem = qobject_cast<QQuickItem *>(drawer.get());
        auto *grid = qobject_cast<QQuickItem *>(drawer->findChild<QObject *>(QStringLiteral("contactMediaGrid")));
        const auto gridTop = grid && drawerItem ? grid->mapToItem(drawerItem, QPointF(0, 0)).y() : -1.0;
        const auto gridHeight = grid ? grid->height() : -1.0;
        const auto gridCount = grid ? grid->property("count").toInt() : -1;
        qInfo().noquote() << QStringLiteral("contact shared grid top=%1 height=%2 count=%3")
                                .arg(gridTop).arg(gridHeight).arg(gridCount);

        // A tile draws the stored photo, not the preview inside the message:
        // stretched over a tile the preview is a blur that looks like nothing
        // was downloaded. When the stored file is gone the preview comes back.
        // The month list builds its rows only in a shown window.
        QQuickWindow tileWindow;
        tileWindow.resize(440, 800);
        if (drawerItem)
            drawerItem->setParentItem(tileWindow.contentItem());
        tileWindow.show();
        QCoreApplication::processEvents();
        if (grid) {
            for (auto *view : grid->findChildren<QQuickItem *>()) {
                if (view->inherits("QQuickListView"))
                    QMetaObject::invokeMethod(view, "forceLayout");
            }
        }
        // Repeater tiles are not QObject children of the drawer; the visual
        // tree is walked instead.
        const auto findVisual = [](auto &&self, QQuickItem *from, const QString &name) -> QQuickItem * {
            if (from == nullptr)
                return nullptr;
            if (from->objectName() == name)
                return from;
            for (auto *child : from->childItems()) {
                if (auto *found = self(self, child, name))
                    return found;
            }
            return nullptr;
        };
        const auto tileImage = [&](const QString &id) -> QObject * {
            auto *tile = findVisual(findVisual, drawerItem, QStringLiteral("contactSharedItem_") + id);
            return findVisual(findVisual, tile, QStringLiteral("contactMediaImage"));
        };
        const auto shows = [](QObject *image, const QString &url) {
            return image && image->property("source").toUrl().toString() == url
                && image->property("status").toInt() == 1; // Image.Ready
        };
        auto *storedTile = tileImage(QStringLiteral("photo-1"));
        auto *missingTile = tileImage(QStringLiteral("photo-2"));
        QElapsedTimer tilesWaited;
        tilesWaited.start();
        while (tilesWaited.elapsed() < 5000
               && !(shows(storedTile, storedPhoto) && shows(missingTile, messagePreview)))
            QCoreApplication::processEvents(QEventLoop::AllEvents, 20);
        const bool tilesShowStoredPhotos = shows(storedTile, storedPhoto) && shows(missingTile, messagePreview);
        if (drawerItem)
            drawerItem->setParentItem(nullptr);
        tileWindow.hide();
        if (!tilesShowStoredPhotos) {
            qWarning().noquote() << QStringLiteral("contact media tiles: stored=%1 (%2) missing=%3 (%4)")
                .arg(storedTile ? storedTile->property("source").toUrl().toString() : QStringLiteral("no tile"))
                .arg(storedTile ? storedTile->property("status").toInt() : -1)
                .arg(missingTile ? missingTile->property("source").toUrl().toString() : QStringLiteral("no tile"))
                .arg(missingTile ? missingTile->property("status").toInt() : -1);
        }

        drawer->setProperty("activeCategory", QStringLiteral("links"));
        QCoreApplication::processEvents();
        auto *list = qobject_cast<QQuickItem *>(drawer->findChild<QObject *>(QStringLiteral("contactSharedList")));
        const auto listTop = list && drawerItem ? list->mapToItem(drawerItem, QPointF(0, 0)).y() : -1.0;

        // The drawer carries the same actions the PWA's does. They are asserted
        // by name because a row that quietly stops being built would otherwise
        // look like a shorter drawer rather than a missing feature.
        bool drawerActionsPresent = true;
        for (const auto &name : {QStringLiteral("drawerFavoriteRow"), QStringLiteral("drawerStarredRow"),
                                 QStringLiteral("drawerDisappearingRow"), QStringLiteral("drawerExportRow"),
                                 QStringLiteral("drawerBlockRow"), QStringLiteral("drawerClearRow"),
                                 QStringLiteral("drawerDeleteRow")}) {
            if (drawer->findChild<QObject *>(name) == nullptr)
                drawerActionsPresent = false;
        }
        auto *blockRow = drawer->findChild<QObject *>(QStringLiteral("drawerBlockRow"));
        // The action list belongs to the drawer's own page, not to the shared
        // content view the assertions above left open.
        drawer->setProperty("sharedView", false);
        QCoreApplication::processEvents();
        // Read from the row's own decision rather than from `visible`: the drawer
        // under test has no window, so effective visibility says nothing.
        const bool blockShownForContact = blockRow != nullptr && blockRow->property("blockable").toBool();
        // A second drawer rather than a mutated one: the group case is about what
        // the drawer builds for a group, and building it is the clearest way to
        // ask.
        QVariantMap groupChat = chat;
        groupChat[QStringLiteral("jid")] = QStringLiteral("120363000000000000@g.us");
        groupChat[QStringLiteral("is_group")] = true;
        std::unique_ptr<QObject> groupDrawer(component.createWithInitialProperties({
            {QStringLiteral("opened"), true},
            {QStringLiteral("width"), 440},
            {QStringLiteral("height"), 800},
            {QStringLiteral("selectedChat"), groupChat},
            {QStringLiteral("info"), QVariantMap{{QStringLiteral("chat"), groupChat}}},
        }));
        QCoreApplication::processEvents();
        auto *groupBlockRow = groupDrawer
            ? groupDrawer->findChild<QObject *>(QStringLiteral("drawerBlockRow")) : nullptr;
        const bool blockHiddenForGroup = groupBlockRow != nullptr
            && !groupBlockRow->property("blockable").toBool();
        // Restored so the checks below still describe the view they were written
        // against.
        drawer->setProperty("sharedView", true);
        drawer->setProperty("activeCategory", QStringLiteral("links"));
        QCoreApplication::processEvents();
        return back != nullptr && back->width() >= 44 && back->height() >= 44
                && avatarButton && avatarButton->width() >= 120 && avatarButton->height() >= 120
                && resolvedOriginalAvatar && originalAvatarPath.toString() == QStringLiteral("/tmp/test-contact.jpg?v=123")
                && avatarClicked
                && drawerActionsPresent && blockShownForContact && blockHiddenForGroup
                && drawer->property("sharedView").toBool()
                && drawer->property("activeCategory").toString() == QStringLiteral("links")
                && drawer->property("width").toReal() >= 320
                && gridCount == 2 && tilesShowStoredPhotos
                && gridTop >= 120.0 && gridTop <= 150.0 && gridHeight >= 600.0
                && list != nullptr && list->property("count").toInt() == 2
                && listTop >= 120.0 && listTop <= 150.0 && list->height() >= 600.0
            ? EXIT_SUCCESS
            : EXIT_FAILURE;
    }
    if (voiceGestureTest) {
        // WhatsApp's phone app records while the green button is held and
        // sends on release; a slide left throws it away, a slide up or a tap
        // locks it. Nothing may be sent except by a release after a hold.
        struct Finger : QTest::QTouchEventSequence {
            Finger(QWindow *window, QPointingDevice *device) : QTest::QTouchEventSequence(window, device, false) {}
        };
        QPointingDevice *finger = QTest::createTouchDevice();
        const auto wait = [](int milliseconds) {
            QEventLoop pause;
            QTimer::singleShot(milliseconds, &pause, &QEventLoop::quit);
            pause.exec();
        };
        QQmlComponent harnessComponent(&engine);
        harnessComponent.setData(R"QML(
import QtQuick
import QtQuick.Controls
import org.whatsappgo
ApplicationWindow {
    id: harness
    width: 400; height: 600; visible: true
    property string log: ""
    function note(what) { log += what + "," }
    VoiceHoldButton {
        objectName: "holdButton"
        x: 330; y: 520; width: 52; height: 52
        cancelDistance: 130; lockDistance: 90
        onSendTextRequested: harness.note("text")
        onRecordStarted: harness.note("start")
        onRecordLocked: harness.note("lock")
        onRecordCanceled: harness.note("cancel")
        onRecordReleased: harness.note("send")
    }
    QtObject {
        id: fakeRecorder
        objectName: "fakeRecorder"
        property bool paused: false
        property bool canPause: true
        property real elapsed: 15000
        property var levels: [0.2, 0.8, 0.5]
    }
    VoiceRecordingPanel {
        objectName: "panel"
        y: 100; width: 400
        recorder: fakeRecorder
        onDiscardRequested: harness.note("discard")
        onPauseRequested: { harness.note("pause"); fakeRecorder.paused = true }
        onResumeRequested: { harness.note("resume"); fakeRecorder.paused = false }
        onSendRequested: harness.note("panelsend")
    }
}
)QML", QUrl(QStringLiteral("qrc:/voice-gesture-test.qml")));
        std::unique_ptr<QObject> harness(harnessComponent.create());
        auto *window = qobject_cast<QQuickWindow *>(harness.get());
        auto *button = harness ? harness->findChild<QObject *>(QStringLiteral("holdButton")) : nullptr;
        auto *panel = harness ? harness->findChild<QObject *>(QStringLiteral("panel")) : nullptr;
        if (!window || !button || !panel) {
            qWarning() << "the voice gesture test window did not load" << harnessComponent.errorString();
            return WHATSAPPGO_TEST_FAILURE();
        }
        QCoreApplication::processEvents();
        const QPoint centre(356, 546);
        // Presses, holds, slides by the given steps and releases where the
        // finger ended; returns what the button reported.
        const auto gesture = [&](int holdMilliseconds, QPoint slide) {
            harness->setProperty("log", QString());
            Finger(window, finger).press(0, centre, window).commit();
            QCoreApplication::processEvents();
            QPoint at = centre;
            for (int step = 1; step <= 10; ++step) {
                at = centre + slide * step / 10;
                Finger(window, finger).move(0, at, window).commit();
                QCoreApplication::processEvents();
            }
            if (holdMilliseconds > 0)
                wait(holdMilliseconds);
            Finger(window, finger).release(0, at, window).commit();
            QCoreApplication::processEvents();
            return harness->property("log").toString();
        };
        const QString tapped = gesture(0, QPoint());
        const QString held = gesture(600, QPoint());
        const QString slidLeft = gesture(600, QPoint(-160, 0));
        const QString slidUp = gesture(600, QPoint(0, -120));
        const QString wobbled = gesture(600, QPoint(-40, -30));
        button->setProperty("hasText", true);
        const QString textTap = gesture(0, QPoint());
        const QString textSlidOff = gesture(0, QPoint(-200, 0));
        button->setProperty("hasText", false);
        if (tapped != QStringLiteral("start,lock,") || held != QStringLiteral("start,send,")
                || slidLeft != QStringLiteral("start,cancel,") || slidUp != QStringLiteral("start,lock,")
                || wobbled != QStringLiteral("start,send,") || textTap != QStringLiteral("text,")
                || !textSlidOff.isEmpty() || button->property("holding").toBool()) {
            qWarning() << "the record button reported: tap" << tapped << "hold" << held << "slide left" << slidLeft
                       << "slide up" << slidUp << "small wobble" << wobbled << "tap with text" << textTap
                       << "text press slid off" << textSlidOff;
            return WHATSAPPGO_TEST_FAILURE();
        }
        // The locked panel: Pause turns into Continue and shows the length;
        // the bin and Send report themselves.
        const auto tapItem = [&](const char *name) {
            auto *item = qobject_cast<QQuickItem *>(panel->findChild<QObject *>(QLatin1String(name)));
            if (!item || !item->isVisible())
                return false;
            const QPoint at = item->mapToScene(QPointF(item->width() / 2, item->height() / 2)).toPoint();
            Finger(window, finger).press(0, at, window).commit();
            QCoreApplication::processEvents();
            Finger(window, finger).release(0, at, window).commit();
            QCoreApplication::processEvents();
            return true;
        };
        harness->setProperty("log", QString());
        auto *length = qobject_cast<QQuickItem *>(panel->findChild<QObject *>(QStringLiteral("voiceRecordingLength")));
        auto *time = qobject_cast<QQuickItem *>(panel->findChild<QObject *>(QStringLiteral("voiceRecordingTime")));
        const bool runningShown = time && time->isVisible() && length && !length->isVisible()
            && time->property("text").toString() == QStringLiteral("0:15");
        const bool paused = tapItem("voicePauseButton") && length->isVisible() && !time->isVisible();
        const bool resumed = tapItem("voicePauseButton") && !length->isVisible();
        tapItem("voiceDiscardButton");
        tapItem("voiceSendButton");
        const QString panelLog = harness->property("log").toString();
        if (!runningShown || !paused || !resumed || panelLog != QStringLiteral("pause,resume,discard,panelsend,")) {
            qWarning() << "the recording panel: running shown" << runningShown << "paused" << paused
                       << "resumed" << resumed << "reported" << panelLog;
            return WHATSAPPGO_TEST_FAILURE();
        }
        // Without a recorder that can pause there is no Pause to offer.
        harness->findChild<QObject *>(QStringLiteral("fakeRecorder"))->setProperty("canPause", false);
        QCoreApplication::processEvents();
        if (tapItem("voicePauseButton")) {
            qWarning() << "the recording panel offered Pause to a recorder that cannot pause";
            return WHATSAPPGO_TEST_FAILURE();
        }
        return EXIT_SUCCESS;
    }

    if (touchMenuTest) {
        // On a phone a tap outside a menu only closes it. Let through, it
        // also reached what lay under the menu: closing the chat menu by
        // tapping the chat opened a photo. A desktop click still goes through.
        {
            struct Finger : QTest::QTouchEventSequence {
                Finger(QWindow *window, QPointingDevice *device) : QTest::QTouchEventSequence(window, device, false) {}
            };
            QPointingDevice *finger = QTest::createTouchDevice();
            for (const bool touchFirst : {true, false}) {
                QQmlComponent menuComponent(&engine);
                menuComponent.setData(R"QML(
import QtQuick
import QtQuick.Window
import org.whatsappgo
Window {
    id: top
    width: 400; height: 400; visible: true
    property alias menu: menu
    property int taps: 0
    MouseArea { anchors.fill: parent; onClicked: top.taps++ }
    WhatsAppMenuPopup { id: menu; x: 10; y: 10; Item { width: 100; height: 40 } }
}
)QML", QUrl(QStringLiteral("qrc:/menu-outside-tap-test.qml")));
                std::unique_ptr<QObject> menuWindow(menuComponent.create());
                auto *window = qobject_cast<QQuickWindow *>(menuWindow.get());
                auto *menu = window ? window->property("menu").value<QObject *>() : nullptr;
                if (!menu) {
                    qWarning() << "the menu test window did not load" << menuComponent.errorString();
                    return WHATSAPPGO_TEST_FAILURE();
                }
                menu->setProperty("touchFirst", touchFirst);
                QMetaObject::invokeMethod(menu, "open");
                for (int waited = 0; waited < 40 && !menu->property("opened").toBool(); ++waited) {
                    QEventLoop pause;
                    QTimer::singleShot(25, &pause, &QEventLoop::quit);
                    pause.exec();
                }
                Finger(window, finger).press(0, QPoint(300, 300), window).commit();
                QCoreApplication::processEvents();
                Finger(window, finger).release(0, QPoint(300, 300), window).commit();
                QCoreApplication::processEvents();
                const int taps = window->property("taps").toInt();
                if (menu->property("opened").toBool() || taps != (touchFirst ? 0 : 1)) {
                    qWarning() << "a tap outside a menu, touch-first" << touchFirst << "left it open"
                               << menu->property("opened").toBool() << "and reached the window" << taps << "times";
                    return WHATSAPPGO_TEST_FAILURE();
                }
            }
        }
        // A message's menu and its reaction row open together. On a phone
        // both swallow a tap outside them, but a tap on a menu row must still
        // run it: a modal row on top took that tap as one outside itself and
        // closed both.
        {
            struct Finger : QTest::QTouchEventSequence {
                Finger(QWindow *window, QPointingDevice *device) : QTest::QTouchEventSequence(window, device, false) {}
            };
            QPointingDevice *finger = QTest::createTouchDevice();
            const auto waitFor = [](const std::function<bool()> &done) {
                for (int waited = 0; waited < 40 && !done(); ++waited) {
                    QEventLoop pause;
                    QTimer::singleShot(25, &pause, &QEventLoop::quit);
                    pause.exec();
                }
                return done();
            };
            QQmlComponent harnessComponent(&engine);
            harnessComponent.setData(R"QML(
import QtQuick
import QtQuick.Controls
import org.whatsappgo
ApplicationWindow {
    id: harness
    width: 500; height: 700; visible: true
    property string infoMessageId: ""
    property int behindTaps: 0
    MouseArea { anchors.fill: parent; onClicked: harness.behindTaps++ }
    MessageDelegate {
        objectName: "touchDelegate"
        y: 40; width: 500
        touchFirst: true
        modelData: ({ id: "touch-menu-test", kind: "text", body: "Hello", from_me: true, timestamp: 0, status: "read" })
        onInfoRequested: message => harness.infoMessageId = String(message.id || "")
    }
}
)QML", QUrl(QStringLiteral("qrc:/touch-menu-test.qml")));
            std::unique_ptr<QObject> harness(harnessComponent.create());
            auto *window = qobject_cast<QQuickWindow *>(harness.get());
            auto *delegate = harness ? harness->findChild<QObject *>(QStringLiteral("touchDelegate")) : nullptr;
            if (!window || !delegate) {
                qWarning() << "the message menu test window did not load" << harnessComponent.errorString();
                return WHATSAPPGO_TEST_FAILURE();
            }
            QCoreApplication::processEvents();
            const auto tap = [&](QPoint at) {
                Finger(window, finger).press(0, at, window).commit();
                QCoreApplication::processEvents();
                Finger(window, finger).release(0, at, window).commit();
                QCoreApplication::processEvents();
            };
            QObject *menu = nullptr;
            QObject *tray = nullptr;
            const auto openPair = [&] {
                QMetaObject::invokeMethod(delegate, "openMessageMenuAt", Q_ARG(QVariant, 150), Q_ARG(QVariant, 250));
                return waitFor([&] {
                    menu = delegate->findChild<QObject *>(QStringLiteral("messageContextMenu"));
                    tray = delegate->findChild<QObject *>(QStringLiteral("quickReactionPopup"));
                    return menu && tray && menu->property("opened").toBool() && tray->property("opened").toBool();
                });
            };
            const auto pairClosed = [&] {
                return waitFor([&] { return !menu->property("visible").toBool() && !tray->property("visible").toBool(); });
            };
            // A tap on a menu row runs it and closes both.
            if (!openPair()) {
                qWarning() << "the message menu and its reaction row did not open";
                return WHATSAPPGO_TEST_FAILURE();
            }
            auto *info = qobject_cast<QQuickItem *>(delegate->findChild<QObject *>(QStringLiteral("messageInfoAction")));
            if (!info || !info->isVisible()) {
                qWarning() << "the message menu has no Info row";
                return WHATSAPPGO_TEST_FAILURE();
            }
            tap(info->mapToScene(QPointF(info->width() / 2, info->height() / 2)).toPoint());
            const bool rowRan = waitFor([&] { return harness->property("infoMessageId").toString() == QStringLiteral("touch-menu-test"); });
            if (!rowRan || !pairClosed()) {
                qWarning() << "a tap on the menu's Info row ran it" << rowRan << "menu open" << menu->property("visible").toBool()
                           << "reaction row open" << tray->property("visible").toBool();
                return WHATSAPPGO_TEST_FAILURE();
            }
            // A tap on a reaction sends it and closes both: the tray closes
            // only through the reaction, so a closed pair means it ran.
            if (!openPair()) {
                qWarning() << "the message menu did not open for the reaction";
                return WHATSAPPGO_TEST_FAILURE();
            }
            // The tray's buttons are items in the window's overlay, not
            // children of the popup object.
            QQuickItem *reaction = nullptr;
            const std::function<void(QQuickItem *)> find = [&](QQuickItem *item) {
                for (auto *child : item->childItems()) {
                    if (!reaction && child->objectName() == QStringLiteral("quickReactionButton") && child->isVisible())
                        reaction = child;
                    find(child);
                }
            };
            find(window->contentItem()->parentItem() ? window->contentItem()->parentItem() : window->contentItem());
            if (!reaction) {
                qWarning() << "the reaction row has no reaction to tap";
                return WHATSAPPGO_TEST_FAILURE();
            }
            tap(reaction->mapToScene(QPointF(reaction->width() / 2, reaction->height() / 2)).toPoint());
            if (!pairClosed()) {
                qWarning() << "a tap on a reaction left the menu open" << menu->property("visible").toBool()
                           << "and the reaction row open" << tray->property("visible").toBool();
                return WHATSAPPGO_TEST_FAILURE();
            }
            // A tap outside both closes both and reaches nothing under them.
            if (!openPair()) {
                qWarning() << "the message menu did not open a second time";
                return WHATSAPPGO_TEST_FAILURE();
            }
            const int behindBefore = harness->property("behindTaps").toInt();
            tap(QPoint(480, 680));
            if (!pairClosed() || harness->property("behindTaps").toInt() != behindBefore) {
                qWarning() << "a tap outside the message menu: menu open" << menu->property("visible").toBool()
                           << "reaction row open" << tray->property("visible").toBool()
                           << "reached the window" << harness->property("behindTaps").toInt() - behindBefore << "times";
                return WHATSAPPGO_TEST_FAILURE();
            }
            // A mouse click on a row runs it too, on the desktop.
            delegate->setProperty("touchFirst", false);
            harness->setProperty("infoMessageId", QString());
            if (!openPair()) {
                qWarning() << "the message menu did not open for the mouse";
                return WHATSAPPGO_TEST_FAILURE();
            }
            ulong clickTime = 1000000;
            const QPointF infoAt = info->mapToScene(QPointF(info->width() / 2, info->height() / 2));
            qt_handleMouseEvent(window, infoAt, window->mapToGlobal(infoAt.toPoint()), Qt::LeftButton, Qt::LeftButton,
                                QEvent::MouseButtonPress, Qt::NoModifier, clickTime += 16);
            QCoreApplication::processEvents();
            qt_handleMouseEvent(window, infoAt, window->mapToGlobal(infoAt.toPoint()), Qt::NoButton, Qt::LeftButton,
                                QEvent::MouseButtonRelease, Qt::NoModifier, clickTime += 16);
            QCoreApplication::processEvents();
            const bool clickRan = waitFor([&] { return harness->property("infoMessageId").toString() == QStringLiteral("touch-menu-test"); });
            if (!clickRan || !pairClosed()) {
                qWarning() << "a mouse click on the menu's Info row ran it" << clickRan << "menu open" << menu->property("visible").toBool()
                           << "reaction row open" << tray->property("visible").toBool();
                return WHATSAPPGO_TEST_FAILURE();
            }
            // In Web's dark theme a sent bubble's time and ticks take the
            // bubble's green-grey and a read mark is light blue; a phone and
            // the light theme keep the muted grey and blue.
            {
                auto *theme = engine.singletonInstance<QObject *>(QStringLiteral("org.whatsappgo"), QStringLiteral("Theme"));
                auto *time = delegate->findChild<QObject *>(QStringLiteral("messageTime"));
                auto *ticks = delegate->findChild<QObject *>(QStringLiteral("readReceipt"));
                if (!theme || !time || !ticks)
                    return WHATSAPPGO_TEST_FAILURE();
                const QString previousMode = theme->property("preferredMode").toString();
                const bool previousPalette = theme->property("androidPalette").toBool();
                const auto meta = [&] {
                    QCoreApplication::processEvents();
                    const QString read = ticks->property("markColor").value<QColor>().name();
                    ticks->setProperty("status", QStringLiteral("delivered"));
                    const QString delivered = ticks->property("markColor").value<QColor>().name();
                    ticks->setProperty("status", QStringLiteral("read"));
                    return time->property("color").value<QColor>().name() + QLatin1Char(' ') + read + QLatin1Char(' ') + delivered;
                };
                theme->setProperty("preferredMode", QStringLiteral("dark"));
                theme->setProperty("androidPalette", false);
                const QString webDark = meta();
                theme->setProperty("androidPalette", true);
                const QString androidDark = meta();
                theme->setProperty("preferredMode", QStringLiteral("light"));
                theme->setProperty("androidPalette", false);
                const QString webLight = meta();
                theme->setProperty("preferredMode", previousMode);
                theme->setProperty("androidPalette", previousPalette);
                if (webDark != QStringLiteral("#a1b8af #53bdeb #a1b8af") || androidDark != QStringLiteral("#8d9599 #007bfc #8d9599")
                        || webLight != QStringLiteral("#54545a #007bfc #54545a")) {
                    qWarning() << "a sent bubble's time, read mark and unread ticks: Web dark" << webDark << "Android dark" << androidDark
                               << "light" << webLight;
                    return WHATSAPPGO_TEST_FAILURE();
                }
            }
        }
        // A phone draws a message's link, number, address and date as
        // WhatsApp's app does, and holding one of them opens what can be done
        // with it instead of the message's menu.
        {
            auto *theme = engine.singletonInstance<QObject *>(QStringLiteral("org.whatsappgo"), QStringLiteral("Theme"));
            if (!theme)
                return WHATSAPPGO_TEST_FAILURE();
            // Android's dark theme is its own, measured off a phone; the
            // desktop keeps Web's, and the light theme is unchanged.
            {
                const QString previousMode = theme->property("preferredMode").toString();
                const auto colours = [&] {
                    QStringList found;
                    for (const char *name : {"chatBackground", "surface", "incomingBubble", "composer", "outgoingBubble", "primary",
                                             "daySeparator", "textMuted", "unreadSeparator", "unreadSeparatorText"})
                        found << theme->property(name).value<QColor>().name();
                    return found.join(QLatin1Char(' '));
                };
                // Quotes: box in and out, quoted words in and out, "You" name
                // and bar, the other person's name and bar.
                const auto quotes = [&] {
                    QStringList found;
                    for (const char *name : {"replyBackgroundIncoming", "replyBackgroundOutgoing", "replyTextIncoming", "replyTextOutgoing",
                                             "replyOwnName", "replyOwnBar", "replyOtherName", "replyOtherBar"})
                        found << theme->property(name).value<QColor>().name();
                    return found.join(QLatin1Char(' '));
                };
                theme->setProperty("preferredMode", QStringLiteral("dark"));
                theme->setProperty("androidPalette", true);
                const QString androidDark = colours();
                const QString androidDarkQuotes = quotes();
                theme->setProperty("androidPalette", false);
                const QString webDark = colours();
                const QString webDarkQuotes = quotes();
                theme->setProperty("preferredMode", QStringLiteral("light"));
                theme->setProperty("androidPalette", true);
                const QString androidLight = colours();
                const QString androidLightQuotes = quotes();
                theme->setProperty("androidPalette", false);
                const QString webLight = colours();
                const QString webLightQuotes = quotes();
                theme->setProperty("preferredMode", previousMode);
                if (androidDark != QStringLiteral("#0a1014 #0a1014 #20272b #20272b #144d37 #21c063 #12181c #8d9599 #12181c #f7f8fa")
                        || webDark != QStringLiteral("#161717 #161717 #242626 #242626 #144d37 #21c063 #1d1f1f #abacac #1d1f1f #fafafa")
                        || androidLight != webLight
                        || androidDarkQuotes != QStringLiteral("#1d2429 #134333 #8d9599 #a1b4ad #a6e5c0 #21c063 #dbd3ff #a791ff")
                        || webDarkQuotes != QStringLiteral("#1d1e1e #103e2c #a5a5a5 #9fb2ab #fc9775 #fc9775 #53bdeb #53bdeb")
                        || androidLightQuotes != QStringLiteral("#f6f5f4 #d6f3cf #5b6368 #4d5c56 #144634 #1daa61 #28285a #5e47de")
                        || webLightQuotes != QStringLiteral("#f6f5f4 #f0efed #626262 #54545a #c4532d #c4532d #027eb5 #027eb5")) {
                    qWarning() << "palettes: Android dark" << androidDark << "Web dark" << webDark
                               << "Android light" << androidLight << "Web light" << webLight
                               << "quotes" << androidDarkQuotes << "|" << webDarkQuotes << "|" << androidLightQuotes << "|" << webLightQuotes;
                    return WHATSAPPGO_TEST_FAILURE();
                }
            }
            // Names in tooltips are never read as markup, whatever the style.
            for (const QString &name : {QStringLiteral("<img src=\"http://example.invalid/a.png\">"),
                                        QStringLiteral("&lt;b&gt;bold&lt;/b&gt;"), QStringLiteral("Ana <b>Bell</b>")}) {
                QVariant shown;
                QMetaObject::invokeMethod(theme, "toolTipText", Q_RETURN_ARG(QVariant, shown), Q_ARG(QVariant, name));
                if (Qt::mightBeRichText(shown.toString()) || shown.toString().remove(QChar(0x2060)) != name) {
                    qWarning() << "tooltip text" << name << "became" << shown;
                    return WHATSAPPGO_TEST_FAILURE();
                }
            }
            theme->setProperty("touchLinks", true);
            const auto rich = [&](const QString &text) {
                QVariant answer;
                QMetaObject::invokeMethod(theme, "messageRichText", Q_RETURN_ARG(QVariant, answer), Q_ARG(QVariant, text),
                                          Q_ARG(QVariant, QVariant()), Q_ARG(QVariant, false), Q_ARG(QVariant, false));
                return answer.toString();
            };
            const QString sample = QStringLiteral("[TEST links] https://example.com/test?a=1 phone +57 300 1234567 mail test@example.com date 31/12/2026");
            const QString shown = rich(sample);
            const bool allFound = shown.contains(QStringLiteral("href=\"https://example.com/test?a=1\""))
                && shown.contains(QStringLiteral("href=\"tel:+573001234567\""))
                && shown.contains(QStringLiteral("href=\"mailto:test@example.com\""))
                && shown.contains(QStringLiteral("href=\"whatsappgo-date:\""))
                && shown.contains(QStringLiteral("text-decoration:underline"));
            const bool noneWrong = !rich(QStringLiteral("server 192.168.1.1 at 20:14, code 12345, year 2026, v1.2.3"))
                                        .contains(QStringLiteral("href="));
            // A sender writes this text: long hostile runs are answered at once.
            QElapsedTimer hostile;
            hostile.start();
            rich(QStringLiteral("1 ").repeated(50000));
            rich(QString(100000, QLatin1Char('a')) + QLatin1Char('@'));
            rich(QStringLiteral("1-").repeated(50000));
            rich(QStringLiteral("a.").repeated(50000) + QLatin1Char('@'));
            rich(QStringLiteral("1/").repeated(50000));
            const qint64 hostileTook = hostile.elapsed();
            if (!allFound || !noneWrong || hostileTook > 2000) {
                qWarning() << "a message's links on a phone: all found" << allFound << "none wrong" << noneWrong
                           << "long texts took" << hostileTook << "ms" << shown;
                return WHATSAPPGO_TEST_FAILURE();
            }
            // WhatsApp's formatting: the markers go, the styles stay, and text
            // that only looks like it is left as written.
            {
                const QString formatted = rich(QStringLiteral("[TEST fmt] *bold* _italic_ ~strike~ `mono`"));
                const bool styled = formatted.contains(QStringLiteral("<b>bold</b>"))
                    && formatted.contains(QStringLiteral("<i>italic</i>")) && formatted.contains(QStringLiteral("<s>strike</s>"))
                    && formatted.contains(QStringLiteral("background-color:")) && formatted.contains(QStringLiteral("\">mono</code>"))
                    // A phone has none of the families Qt's <code> asks for.
                    && formatted.contains(QStringLiteral("'Droid Sans Mono'"))
                    && !formatted.contains(QLatin1Char('*')) && !formatted.contains(QLatin1Char('`'));
                const bool nested = rich(QStringLiteral("*_both_* and _*both*_")).contains(QStringLiteral("<b><i>both</i></b> and <i><b>both</b></i>"));
                // WhatsApp Web's code is smaller and muted on a faint box; the
                // phone keeps the body's size.
                const QString codeMode = theme->property("preferredMode").toString();
                const bool codePalette = theme->property("androidPalette").toBool();
                theme->setProperty("preferredMode", QStringLiteral("light"));
                theme->setProperty("androidPalette", false);
                const QString webCode = rich(QStringLiteral("`mono`"));
                theme->setProperty("androidPalette", true);
                const QString phoneCode = rich(QStringLiteral("`mono`"));
                theme->setProperty("androidPalette", codePalette);
                theme->setProperty("preferredMode", codeMode);
                const bool codeLook = webCode.contains(QStringLiteral("background-color:#0a0b141a;color:#a60b141a;font-size:13px;\">mono</code>"))
                    && phoneCode.contains(QStringLiteral("background-color:#eceff1;\">mono</code>"));
                const QString block = rich(QStringLiteral("before\n```\nline *one*\n_two_\n```\nafter *x*"));
                const bool blockKept = block.contains(QStringLiteral("line *one*<br>_two_</code>"))
                    && block.contains(QStringLiteral("after <b>x</b>"));
                const bool listed = rich(QStringLiteral("* first\n- second")).startsWith(QStringLiteral("•&nbsp;first<br>•&nbsp;second"));
                // Text after a mention or a block runs on in its line: a dash
                // there is not a list.
                QVariantMap ana;
                ana.insert(QStringLiteral("jid"), QStringLiteral("15550000001@s.whatsapp.net"));
                ana.insert(QStringLiteral("name"), QStringLiteral("Ana"));
                const QVariant mentioned = QVariantList{ana};
                QVariant afterMention;
                QMetaObject::invokeMethod(theme, "mentionRichText", Q_RETURN_ARG(QVariant, afterMention),
                                          Q_ARG(QVariant, QStringLiteral("Thanks @15550000001 - see you * soon, and `x` - y")),
                                          Q_ARG(QVariant, mentioned), Q_ARG(QVariant, -1));
                const bool runsOn = afterMention.toString().contains(QStringLiteral("@Ana"))
                    && !afterMention.toString().contains(QStringLiteral("•"))
                    && !rich(QStringLiteral("a ```b``` - c")).contains(QStringLiteral("•"));
                bool untouched = true;
                for (const auto &plain : {QStringLiteral("snake_case_name"), QStringLiteral("2*3*4"), QStringLiteral("a * b * c"),
                                          QStringLiteral("*not bold *"), QStringLiteral("** __ ~~"), QStringLiteral("``` alone")})
                    untouched = untouched && !rich(plain).contains(QLatin1Char('<'));
                const bool linkWhole = rich(QStringLiteral("see https://example.com/a_b_c/*x*/~y~ now"))
                    .contains(QStringLiteral("href=\"https://example.com/a_b_c/*x*/~y~\""));
                QElapsedTimer formatting;
                formatting.start();
                rich(QStringLiteral("*a ").repeated(40000));
                rich(QString(100000, QLatin1Char('_')));
                rich(QStringLiteral("*a_b~c`").repeated(15000));
                rich(QStringLiteral(" *x").repeated(30000) + QStringLiteral("x* ").repeated(30000));
                rich(QStringLiteral("```").repeated(30001));
                const qint64 formattingTook = formatting.elapsed();
                if (!styled || !nested || !codeLook || !blockKept || !listed || !runsOn || !untouched || !linkWhole || formattingTook > 2000) {
                    qWarning() << "WhatsApp formatting: styled" << styled << "nested" << nested << "code" << webCode << phoneCode << "block" << blockKept
                               << "list" << listed << "no list after a mention" << runsOn << afterMention.toString()
                               << "plain text untouched" << untouched << "link whole" << linkWhole
                               << "long texts took" << formattingTook << "ms" << formatted << block;
                    return WHATSAPPGO_TEST_FAILURE();
                }
            }

            struct Finger : QTest::QTouchEventSequence {
                Finger(QWindow *window, QPointingDevice *device) : QTest::QTouchEventSequence(window, device, false) {}
            };
            QPointingDevice *finger = QTest::createTouchDevice();
            const auto wait = [](int milliseconds) {
                QEventLoop pause;
                QTimer::singleShot(milliseconds, &pause, &QEventLoop::quit);
                pause.exec();
            };
            QQmlComponent harnessComponent(&engine);
            harnessComponent.setData(R"QML(
import QtQuick
import QtQuick.Controls
import org.whatsappgo
ApplicationWindow {
    id: linksWindow
    width: 500; height: 700; visible: true
    property string replied: ""
    property string selected: ""
    MessageDelegate {
        objectName: "linksDelegate"
        y: 40; width: 500
        touchFirst: true
        onReplyRequested: (messageId, body) => linksWindow.replied += messageId + ","
        onSelectionStarted: message => linksWindow.selected += message.id + ","
        modelData: ({ id: "touch-links-test", kind: "text", from_me: false, timestamp: 0, status: "read",
                      body: "[TEST links] https://example.com/test?a=1 phone +57 300 1234567 mail test@example.com date 31/12/2026" })
    }
}
)QML", QUrl(QStringLiteral("qrc:/touch-links-test.qml")));
            std::unique_ptr<QObject> harness(harnessComponent.create());
            auto *window = qobject_cast<QQuickWindow *>(harness.get());
            auto *delegate = harness ? harness->findChild<QObject *>(QStringLiteral("linksDelegate")) : nullptr;
            auto *body = delegate ? delegate->findChild<QQuickItem *>(QStringLiteral("messageBodyText")) : nullptr;
            auto *editor = body ? body->findChild<QQuickItem *>(QStringLiteral("messageBody")) : nullptr;
            if (!window || !body || !editor) {
                qWarning() << "the message links test window did not load" << harnessComponent.errorString();
                return WHATSAPPGO_TEST_FAILURE();
            }
            wait(100);
            const int dottedLines = body->property("dottedRuns").toList().size();
            // The middle of a word of the message, as a point in the window.
            const auto pointAt = [&](const QString &word) {
                QString plain;
                QMetaObject::invokeMethod(editor, "getText", Q_RETURN_ARG(QString, plain), Q_ARG(int, 0), Q_ARG(int, 1000));
                const int index = plain.indexOf(word) + word.size() / 2;
                QRectF at;
                QMetaObject::invokeMethod(editor, "positionToRectangle", Q_RETURN_ARG(QRectF, at), Q_ARG(int, index));
                return editor->mapToScene(at.center()).toPoint();
            };
            const auto hold = [&](QPoint where) {
                Finger(window, finger).press(0, where, window).commit();
                QCoreApplication::processEvents();
                wait(int(QGuiApplication::styleHints()->mousePressAndHoldInterval()) + 400);
                Finger(window, finger).release(0, where, window).commit();
                QCoreApplication::processEvents();
                wait(50);
            };
            const auto opened = [&](const char *name) {
                auto *popup = delegate->findChild<QObject *>(QLatin1String(name));
                return popup && popup->property("visible").toBool();
            };
            const auto closeAll = [&] {
                if (auto *sheet = delegate->findChild<QObject *>(QStringLiteral("detectedItemSheet")))
                    QMetaObject::invokeMethod(sheet, "close");
                QMetaObject::invokeMethod(delegate, "closeActionPopups");
                wait(400);
            };
            hold(pointAt(QStringLiteral("1234567")));
            auto *sheet = delegate->findChild<QObject *>(QStringLiteral("detectedItemSheet"));
            const bool numberSheet = sheet && sheet->property("visible").toBool()
                && sheet->property("kind").toString() == QStringLiteral("phone")
                && sheet->property("value").toString() == QStringLiteral("+57 300 1234567")
                && !opened("messageContextMenu");
            closeAll();
            hold(pointAt(QStringLiteral("test@example")));
            const bool emailSheet = sheet && sheet->property("visible").toBool()
                && sheet->property("kind").toString() == QStringLiteral("email") && !opened("messageContextMenu");
            closeAll();
            hold(pointAt(QStringLiteral("example.com/test")));
            const bool linkSheet = sheet && sheet->property("visible").toBool()
                && sheet->property("kind").toString() == QStringLiteral("link") && !opened("messageContextMenu");
            closeAll();
            hold(pointAt(QStringLiteral("phone")));
            // No text is selected in a bubble on a phone: the hold selects
            // the message, with its reactions and no menu.
            const bool wordMenu = harness->property("selected").toString() == QStringLiteral("touch-links-test,")
                && opened("quickReactionPopup") && !opened("messageContextMenu")
                && !(sheet && sheet->property("visible").toBool())
                && !editor->property("selectByMouse").toBool() && editor->property("selectedText").toString().isEmpty();
            closeAll();
            hold(pointAt(QStringLiteral("31/12")));
            const bool dateMenu = harness->property("selected").toString() == QStringLiteral("touch-links-test,touch-links-test,")
                && !opened("messageContextMenu") && !(sheet && sheet->property("visible").toBool());
            closeAll();
            // Pulled to the right past the arrow, a bubble starts a reply; a
            // short pull springs back and does nothing.
            const auto pull = [&](QPoint from, int dx, int dy) {
                Finger(window, finger).press(0, from, window).commit();
                QCoreApplication::processEvents();
                for (int step = 1; step <= 10; ++step) {
                    Finger(window, finger).move(0, from + QPoint(dx * step / 10, dy * step / 10), window).commit();
                    QCoreApplication::processEvents();
                    wait(16);
                }
                Finger(window, finger).release(0, from + QPoint(dx, dy), window).commit();
                QCoreApplication::processEvents();
                wait(250);
            };
            harness->setProperty("replied", QString());
            pull(pointAt(QStringLiteral("phone")), 30, 0);
            const bool shortPullIgnored = harness->property("replied").toString().isEmpty()
                && qFuzzyIsNull(delegate->property("swipeOffset").toReal());
            pull(pointAt(QStringLiteral("phone")), 110, 0);
            const bool swipeReplied = harness->property("replied").toString() == QStringLiteral("touch-links-test,")
                && qFuzzyIsNull(delegate->property("swipeOffset").toReal());
            closeAll();
            if (!shortPullIgnored || !swipeReplied) {
                theme->setProperty("touchLinks", false);
                qWarning() << "swipe to reply: a short pull ignored" << shortPullIgnored << "a long one replied" << swipeReplied
                           << harness->property("replied").toString() << "offset" << delegate->property("swipeOffset");
                return WHATSAPPGO_TEST_FAILURE();
            }
            // In a list the same bubbles still scroll up and down.
            {
                QQmlComponent listComponent(&engine);
                listComponent.setData(R"QML(
import QtQuick
import QtQuick.Controls
import org.whatsappgo
ApplicationWindow {
    id: listWindow
    width: 400; height: 400; visible: true
    property string replied: ""
    ListView {
        objectName: "swipeList"
        anchors.fill: parent
        model: 30
        delegate: MessageDelegate {
            required property int index
            width: 400
            touchFirst: true
            modelData: ({ id: "row-" + index, kind: "text", from_me: index % 2 === 0, timestamp: 0, status: "read",
                          body: "A row of text to scroll past, number " + index })
            onReplyRequested: (messageId, body) => listWindow.replied += messageId + ","
        }
    }
}
)QML", QUrl(QStringLiteral("qrc:/swipe-list-test.qml")));
                std::unique_ptr<QObject> listHarness(listComponent.create());
                auto *listWindow = qobject_cast<QQuickWindow *>(listHarness.get());
                auto *list = listHarness ? listHarness->findChild<QQuickItem *>(QStringLiteral("swipeList")) : nullptr;
                if (!listWindow || !list) {
                    qWarning() << "the swipe list test window did not load" << listComponent.errorString();
                    return WHATSAPPGO_TEST_FAILURE();
                }
                wait(100);
                const QPoint start(200, 300);
                Finger(listWindow, finger).press(0, start, listWindow).commit();
                QCoreApplication::processEvents();
                for (int step = 1; step <= 12; ++step) {
                    Finger(listWindow, finger).move(0, start + QPoint(step, -20 * step), listWindow).commit();
                    QCoreApplication::processEvents();
                    wait(16);
                }
                Finger(listWindow, finger).release(0, start + QPoint(12, -240), listWindow).commit();
                QCoreApplication::processEvents();
                wait(300);
                const qreal scrolled = list->property("contentY").toReal();
                const QString listReplies = listHarness->property("replied").toString();
                if (scrolled < 100 || !listReplies.isEmpty()) {
                    qWarning() << "a vertical drag over bubbles scrolled" << scrolled << "and replied to" << listReplies;
                    return WHATSAPPGO_TEST_FAILURE();
                }
            }
            theme->setProperty("touchLinks", false);
            if (dottedLines < 3 || !numberSheet || !emailSheet || !linkSheet || !wordMenu || !dateMenu) {
                qWarning() << "holding a message's link, number or address: dotted lines" << dottedLines
                           << "number" << numberSheet << "address" << emailSheet << "link" << linkSheet
                           << "a word selects the message" << wordMenu << "a date too" << dateMenu;
                return WHATSAPPGO_TEST_FAILURE();
            }
        }
        return EXIT_SUCCESS;
    }
    if (voiceSeekTest) {
        // A file chosen on a desktop is already a path the daemon can read;
        // only Android's content:// addresses are copied.
        {
            QString picked;
            const auto chosen = QUrl::fromLocalFile(QDir::tempPath() + QStringLiteral("/chosen.png")).toString();
            if (!QMetaObject::invokeMethod(&backend, "pickedFile", Q_RETURN_ARG(QString, picked), Q_ARG(QString, chosen))
                    || picked != chosen)
                return WHATSAPPGO_TEST_FAILURE();
        }
        // A video's picture is painted on the CPU on the desktop and drawn by
        // the GPU on Android, where a decoder's frame is a GPU texture. Either
        // way the player's frames reach it, and the thumbnail over a GIF
        // gives way once the first one does.
        for (const bool gpu : {false, true}) {
            QQmlComponent pictureComponent(&engine, QUrl(QStringLiteral("qrc:/qt/qml/org/whatsappgo/qml/VideoPicture.qml")));
            std::unique_ptr<QObject> picture(pictureComponent.createWithInitialProperties({{QStringLiteral("gpu"), gpu}}));
            auto *output = picture ? picture->property("output").value<QObject *>() : nullptr;
            auto *sink = output ? output->property("videoSink").value<QVideoSink *>() : nullptr;
            if (!sink || QByteArray(output->metaObject()->className()).contains("VideoSurface") == gpu
                    || picture->property("hasFrame").toBool()) {
                qWarning() << "VideoPicture gave no sink, or the wrong one, for gpu" << gpu << pictureComponent.errorString();
                return WHATSAPPGO_TEST_FAILURE();
            }
            QVideoFrame frame(QVideoFrameFormat(QSize(16, 8), QVideoFrameFormat::Format_RGBX8888));
            if (frame.map(QVideoFrame::WriteOnly)) {
                memset(frame.bits(0), 0x80, frame.mappedBytes(0));
                frame.unmap();
            }
            sink->setVideoFrame(frame);
            if (!picture->property("hasFrame").toBool()) {
                qWarning() << "VideoPicture did not see its first frame, gpu" << gpu;
                return WHATSAPPGO_TEST_FAILURE();
            }
        }
        // A number keeps its order when the keyboard writes right to left. A
        // text field takes the keyboard's direction for text without letters,
        // and with a Hebrew keyboard "+57 300 1234567" read "1234567 300 57+".
        {
            QQmlComponent infoComponent(&engine);
            infoComponent.setData(R"QML(
import QtQuick
import org.whatsappgo
CopyableInfoText { objectName: "number"; width: 300; height: 40; text: "+57 300 1234567" }
)QML", QUrl(QStringLiteral("qrc:/number-direction-test.qml")));
            std::unique_ptr<QObject> info(infoComponent.create());
            auto *editor = info ? info->findChild<QQuickItem *>(QStringLiteral("numberText")) : nullptr;
            auto *document = editor ? editor->property("textDocument").value<QQuickTextDocument *>() : nullptr;
            if (!document || !document->textDocument()) {
                qWarning() << "the number test field did not load" << infoComponent.errorString();
                return WHATSAPPGO_TEST_FAILURE();
            }
            QTextOption rightToLeft = document->textDocument()->defaultTextOption();
            rightToLeft.setTextDirection(Qt::RightToLeft);
            document->textDocument()->setDefaultTextOption(rightToLeft);
            const QString shown = editor->property("text").toString();
            const auto xAt = [&](int position) {
                QRectF at;
                QMetaObject::invokeMethod(editor, "positionToRectangle", Q_RETURN_ARG(QRectF, at), Q_ARG(int, position));
                return at.x();
            };
            // Carets inside the digit runs, between 5|7 and 6|7: the ends of
            // a run sit on a direction boundary, where the caret may go either way.
            const qreal countryAt = xAt(shown.indexOf(QStringLiteral("57")) + 1);
            const qreal lastDigitsAt = xAt(shown.lastIndexOf(QLatin1Char('7')));
            if (countryAt >= lastDigitsAt) {
                qWarning() << "a number in a right-to-left field is drawn backwards: 5|7 at" << countryAt << "6|7 at" << lastDigitsAt;
                return WHATSAPPGO_TEST_FAILURE();
            }
            // Which texts count as a number, and a sender's long text is
            // answered at once rather than by backtracking through it.
            auto *theme = engine.singletonInstance<QObject *>(QStringLiteral("org.whatsappgo"), QStringLiteral("Theme"));
            const auto numberOnly = [&](const QString &text) {
                QVariant answer;
                QMetaObject::invokeMethod(theme, "numberOnly", Q_RETURN_ARG(QVariant, answer), Q_ARG(QVariant, text));
                return answer.toBool();
            };
            QElapsedTimer hostile;
            hostile.start();
            const bool longTextRefused = !numberOnly(QString(200000, QLatin1Char('1')) + QLatin1Char('a'));
            if (!theme || !numberOnly(QStringLiteral("+57 300 1234567")) || !numberOnly(QStringLiteral("(03) 555-0100"))
                    || numberOnly(QStringLiteral("call 555 0100")) || numberOnly(QStringLiteral("+ - ( )"))
                    || numberOnly(QString()) || !longTextRefused || hostile.elapsed() > 500) {
                qWarning() << "Theme.numberOnly answers wrongly, or took" << hostile.elapsed() << "ms on a long text";
                return WHATSAPPGO_TEST_FAILURE();
            }
            // The same number sent as a message.
            QQmlComponent bodyComponent(&engine);
            bodyComponent.setData(R"QML(
import QtQuick
import org.whatsappgo
SelectableMessageText { width: 300; height: 40; plainText: "+57 300 1234567" }
)QML", QUrl(QStringLiteral("qrc:/message-number-direction-test.qml")));
            std::unique_ptr<QObject> body(bodyComponent.create());
            auto *bodyEditor = body ? body->findChild<QQuickItem *>(QStringLiteral("messageBody")) : nullptr;
            auto *bodyDocument = bodyEditor ? bodyEditor->property("textDocument").value<QQuickTextDocument *>() : nullptr;
            if (!bodyDocument || !bodyDocument->textDocument()) {
                qWarning() << "the message number test did not load" << bodyComponent.errorString();
                return WHATSAPPGO_TEST_FAILURE();
            }
            bodyDocument->textDocument()->setDefaultTextOption(rightToLeft);
            const QString bodyShown = bodyDocument->textDocument()->toPlainText();
            const auto bodyXAt = [&](int position) {
                QRectF at;
                QMetaObject::invokeMethod(bodyEditor, "positionToRectangle", Q_RETURN_ARG(QRectF, at), Q_ARG(int, position));
                return at.x();
            };
            const qreal bodyCountryAt = bodyXAt(bodyShown.indexOf(QStringLiteral("57")) + 1);
            const qreal bodyLastDigitsAt = bodyXAt(bodyShown.lastIndexOf(QLatin1Char('7')));
            if (bodyShown.contains(QChar(0x2066)) || bodyCountryAt >= bodyLastDigitsAt) {
                qWarning() << "a number sent as a message is drawn backwards: 5|7 at" << bodyCountryAt << "6|7 at" << bodyLastDigitsAt << bodyShown;
                return WHATSAPPGO_TEST_FAILURE();
            }
        }
        // The recorder makes its microphone at the first recording, not when
        // it is created: on Android it is created just before the permission
        // is asked, and an input made then never records.
        {
            QQmlComponent recorderComponent(&engine, QUrl(QStringLiteral("qrc:/qt/qml/org/whatsappgo/qml/VoiceRecorder.qml")));
            std::unique_ptr<QObject> recorder(recorderComponent.create());
            if (!recorder || recorder->property("microphone").value<QObject *>() != nullptr)
                return WHATSAPPGO_TEST_FAILURE();
            if (!QMetaObject::invokeMethod(recorder.get(), "begin")
                    || recorder->property("microphone").value<QObject *>() == nullptr)
                return WHATSAPPGO_TEST_FAILURE();
            QMetaObject::invokeMethod(recorder.get(), "cancel");
            QCoreApplication::processEvents();
        }
        // A recording is made in the cache's own folder, readable by this user
        // only, never the shared temporary one, and only files of that folder
        // can be discarded.
        {
            const auto made = backend.newVoiceRecordingPath();
            const QFileInfo folder(QFileInfo(made).absolutePath());
            bool privateFolder = !made.isEmpty()
                && folder.absoluteFilePath() == QDir(QStandardPaths::writableLocation(QStandardPaths::CacheLocation)).filePath(QStringLiteral("voice"));
#ifndef Q_OS_WIN
            // Windows keeps access in lists Qt does not read back; the folder
            // is in the user's own AppData there.
            privateFolder = privateFolder
                && folder.permissions() == (QFileDevice::ReadOwner | QFileDevice::WriteOwner | QFileDevice::ExeOwner
                                            | QFileDevice::ReadUser | QFileDevice::WriteUser | QFileDevice::ExeUser);
#endif
            QFile ours(made);
            const bool wrote = ours.open(QIODevice::WriteOnly) && ours.write("OggS") == 4;
            ours.close();
            QTemporaryDir elsewhere;
            const auto outside = elsewhere.filePath(QStringLiteral("whatsappgo-voice-1.ogg"));
            QFile other(outside);
            const bool wroteOther = other.open(QIODevice::WriteOnly) && other.write("OggS") == 4;
            other.close();
            backend.discardVoiceRecording(QUrl::fromLocalFile(made).toString());
            backend.discardVoiceRecording(outside);
            // Nor through the folder: a ".." that climbs out of it.
            const auto climbing = QFileInfo(made).absolutePath() + QStringLiteral("/../../")
                + QDir(QFileInfo(made).absolutePath() + QStringLiteral("/../..")).relativeFilePath(outside);
            backend.discardVoiceRecording(climbing);
            if (!privateFolder || !wrote || !wroteOther || QFile::exists(made) || !QFile::exists(outside)) {
                qWarning() << "voice recording folder" << made << privateFolder << QFile::exists(made) << QFile::exists(outside);
                return WHATSAPPGO_TEST_FAILURE();
            }
        }
        // Dragging the handle of a recording that is not playing asks for a
        // position before the player has a length to measure it against. The
        // position is kept and placed once it does, and placing it makes the
        // decoder report what it skipped - which is where this crashed.
        // A real voice note if one was named, otherwise a recording made here:
        // the suite cannot carry an account's audio, and every encoder it
        // could call may be absent. Plain PCM needs neither.
        QTemporaryDir madeRecording;
        auto recording = parser.value(voiceSeekFileOption);
        if (recording.isEmpty()) {
            if (!madeRecording.isValid())
                return WHATSAPPGO_TEST_FAILURE();
            recording = madeRecording.filePath(QStringLiteral("voice-seek.wav"));
            QFile file(recording);
            if (!file.open(QIODevice::WriteOnly))
                return WHATSAPPGO_TEST_FAILURE();
            const quint32 rate = 8000;
            const quint32 seconds = 20;
            const quint32 samples = rate * seconds;
            const quint32 dataBytes = samples * 2;
            QDataStream out(&file);
            out.setByteOrder(QDataStream::LittleEndian);
            file.write("RIFF");
            out << quint32(36 + dataBytes);
            file.write("WAVEfmt ");
            out << quint32(16) << quint16(1) << quint16(1) << rate
                << quint32(rate * 2) << quint16(2) << quint16(16);
            file.write("data");
            out << dataBytes;
            for (quint32 sample = 0; sample < samples; ++sample)
                out << qint16(8000 * qSin(2 * M_PI * 440.0 * sample / rate));
            file.close();
        }
        if (!QFileInfo::exists(recording)) {
            qWarning().noquote() << QStringLiteral("no recording at ") + recording;
            return WHATSAPPGO_TEST_FAILURE();
        }
        QQmlEngine playbackEngine;
        auto *playback = playbackEngine.singletonInstance<QObject *>(
            QStringLiteral("org.whatsappgo"), QStringLiteral("Playback"));
        if (playback == nullptr)
            return WHATSAPPGO_TEST_FAILURE();
        const auto settlePlayback = [](int milliseconds) {
            QEventLoop loop;
            QTimer::singleShot(milliseconds, &loop, &QEventLoop::quit);
            loop.exec();
        };
        // Start somewhere other than the beginning, the way letting go of a
        // dragged handle does.
        if (!QMetaObject::invokeMethod(playback, "seekFraction",
                                       Q_ARG(QVariant, QVariant(QStringLiteral("voice-seek"))),
                                       Q_ARG(QVariant, QVariant(recording)),
                                       Q_ARG(QVariant, QVariant(0.6))))
            return WHATSAPPGO_TEST_FAILURE();
        settlePlayback(1500);
        const auto measured = playback->property("duration").toInt();
        const auto landed = playback->property("position").toInt();
        qInfo().noquote() << QStringLiteral("after the first drag: duration=%1 position=%2 playing=%3")
                                 .arg(measured).arg(landed)
                                 .arg(playback->property("playing").toBool());
        // A recording dragged to six tenths and let go must play from there.
        // Placing the position against a file that was not open yet threw it
        // away, and the recording started from the beginning instead.
        if (measured <= 0) {
            qWarning().noquote() << QStringLiteral("the recording was never measured");
            return WHATSAPPGO_TEST_FAILURE();
        }
        if (landed < measured * 0.45) {
            qWarning().noquote() << QStringLiteral("dragged to six tenths, started at %1 of %2")
                                        .arg(landed).arg(measured);
            return WHATSAPPGO_TEST_FAILURE();
        }
        // The voice speed reaches the player while it plays.
        {
            QObject *player = nullptr;
            for (auto *child : playback->findChildren<QObject *>())
                if (QByteArray(child->metaObject()->className()).contains("MediaPlayer"))
                    player = child;
            playback->setProperty("voiceRate", 1.5);
            QCoreApplication::processEvents();
            const qreal applied = player ? player->property("playbackRate").toReal() : 0;
            playback->setProperty("voiceRate", 1.0);
            if (!qFuzzyCompare(applied, 1.5)) {
                qWarning() << "a voice note at 1.5x plays at" << applied << (player ? "" : "(no player found)");
                return WHATSAPPGO_TEST_FAILURE();
            }
        }
        // And keep moving through it, which is what a second drag does.
        for (const double fraction : {0.2, 0.9, 0.45, 0.05}) {
            QMetaObject::invokeMethod(playback, "seekFraction",
                                      Q_ARG(QVariant, QVariant(QStringLiteral("voice-seek"))),
                                      Q_ARG(QVariant, QVariant(recording)),
                                      Q_ARG(QVariant, QVariant(fraction)));
            settlePlayback(250);
        }
        // Moving through one recording and then another, quickly, which is
        // what a reader who wants a particular moment actually does. Each
        // change of recording opens a decoder of its own.
        for (int round = 0; round < 8; ++round) {
            const auto id = round % 2 == 0 ? QStringLiteral("voice-seek") : QStringLiteral("voice-seek-again");
            QMetaObject::invokeMethod(playback, "seekFraction",
                                      Q_ARG(QVariant, QVariant(id)),
                                      Q_ARG(QVariant, QVariant(recording)),
                                      Q_ARG(QVariant, QVariant(0.1 * (round + 1))));
            settlePlayback(120);
        }
        QMetaObject::invokeMethod(playback, "stop");
        settlePlayback(150);
        QMetaObject::invokeMethod(playback, "seekFraction",
                                  Q_ARG(QVariant, QVariant(QStringLiteral("voice-seek"))),
                                  Q_ARG(QVariant, QVariant(recording)),
                                  Q_ARG(QVariant, QVariant(0.75)));
        settlePlayback(800);
        // A kept position must not still be waiting once the recording has
        // been measured, or every later change re-applies it.
        if (playback->property("startFraction").toReal() > 0.0) {
            qWarning().noquote() << QStringLiteral("a kept position was never placed");
            return WHATSAPPGO_TEST_FAILURE();
        }
        QMetaObject::invokeMethod(playback, "stop");
        settlePlayback(100);
        return EXIT_SUCCESS;
    }

    if (stickerGridTest) {
        // A sticker that moves must move in the picker's grid, not only in the
        // preview under it: the reader chooses from the grid, and a wall of
        // still first frames is the same picture as a wall of static stickers.
        QTemporaryDir stickerDir;
        if (!stickerDir.isValid())
            return WHATSAPPGO_TEST_FAILURE();
        // The two-frame lossless animation the sticker-animation test uses.
        static const unsigned char animation[] = {
            0x52, 0x49, 0x46, 0x46, 0x80, 0x00, 0x00, 0x00, 0x57, 0x45, 0x42, 0x50, 0x56, 0x50,
            0x38, 0x58, 0x0A, 0x00, 0x00, 0x00, 0x12, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
            0x00, 0x00, 0x41, 0x4E, 0x49, 0x4D, 0x06, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
            0x00, 0x00, 0x41, 0x4E, 0x4D, 0x46, 0x26, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
            0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x64, 0x00, 0x00, 0x00, 0x56, 0x50,
            0x38, 0x4C, 0x0D, 0x00, 0x00, 0x00, 0x2F, 0x00, 0x00, 0x00, 0x10, 0x07, 0x10, 0x11,
            0x11, 0x88, 0x88, 0xFE, 0x07, 0x00, 0x41, 0x4E, 0x4D, 0x46, 0x26, 0x00, 0x00, 0x00,
            0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x96, 0x00,
            0x00, 0x00, 0x56, 0x50, 0x38, 0x4C, 0x0D, 0x00, 0x00, 0x00, 0x2F, 0x00, 0x00, 0x00,
            0x10, 0x07, 0x10, 0x11, 0x11, 0x88, 0x88, 0xFE, 0x07, 0x00,
        };
        const auto movingPath = stickerDir.filePath(QStringLiteral("moving.webp"));
        {
            QFile file(movingPath);
            if (!file.open(QIODevice::WriteOnly)
                || file.write(reinterpret_cast<const char *>(animation), sizeof(animation))
                    != qint64(sizeof(animation)))
                return WHATSAPPGO_TEST_FAILURE();
        }
        // A still sticker, so the grid can be asked to tell the two apart.
        const auto stillPath = stickerDir.filePath(QStringLiteral("still.png"));
        {
            QImage still(32, 32, QImage::Format_ARGB32);
            still.fill(QColor(0, 160, 120));
            if (!still.save(stillPath, "PNG"))
                return WHATSAPPGO_TEST_FAILURE();
        }

        QQmlComponent component(&engine);
        component.setData(R"QML(
            import QtQuick
            import QtQuick.Controls
            import org.whatsappgo
            ApplicationWindow {
                id: harness
                width: 520
                height: 640
                visible: true
                property string movingSource: ""
                property string stillSource: ""
                // Only what the panel reads to draw its grid.
                QtObject {
                    id: stubClient
                    property var stickers: [
                        { id: "moving", chat_jid: "1@s.whatsapp.net", chat_title: "Moving",
                          kind: "sticker", media_path: harness.stillSource,
                          sticker_animated: true, sticker_source: harness.movingSource },
                        { id: "still", chat_jid: "1@s.whatsapp.net", chat_title: "Still",
                          kind: "sticker", media_path: harness.stillSource,
                          sticker_animated: false, sticker_source: "" },
                        // Marked animated, but the file is not on this
                        // computer. The decoder refuses it the instant the
                        // source is set, which is while the grid is still
                        // deciding whether to build the item, and the tile has
                        // to give up rather than hold a decoder that will
                        // never draw. It prints a warning saying so.
                        { id: "remote", chat_jid: "1@s.whatsapp.net", chat_title: "Remote",
                          kind: "sticker", media_path: harness.stillSource,
                          sticker_animated: true,
                          sticker_source: "https://example.invalid/sticker.webp" }
                    ]
                    property bool stickersLoading: false
                    property string stickersError: ""
                    property bool stickersHasMore: false
                    function loadStickers(favorites) {}
                }
                ExpressionPanel {
                    objectName: "stickerGridPanel"
                    anchors.fill: parent
                    kind: "sticker"
                    client: stubClient
                }
            }
        )QML", QUrl(QStringLiteral("qrc:/sticker-grid-test.qml")));
        std::unique_ptr<QObject> harness(component.create());
        if (!harness) {
            qWarning().noquote() << component.errorString();
            return WHATSAPPGO_TEST_FAILURE();
        }
        harness->setProperty("movingSource", movingPath);
        harness->setProperty("stillSource", stillPath);
        QCoreApplication::processEvents();

        auto *window = qobject_cast<QQuickWindow *>(harness.get());
        if (!window)
            return WHATSAPPGO_TEST_FAILURE();
        // Grid delegates are not QObject children of the view, so findChild
        // does not reach them; the visual tree is walked instead.
        const auto collect = [](auto &&self, QQuickItem *parent, const QString &name,
                                QList<QQuickItem *> &found) -> void {
            if (parent == nullptr)
                return;
            if (parent->objectName() == name)
                found.append(parent);
            for (auto *child : parent->childItems())
                self(self, child, name, found);
        };
        const auto gather = [&](const QString &name) {
            QList<QQuickItem *> found;
            collect(collect, window->contentItem(), name, found);
            return found;
        };

        // Decoding happens off the interface thread, so the frame is waited
        // for rather than read.
        int active = 0;
        bool movingDrew = false;
        for (int elapsed = 0; elapsed < 5000; elapsed += 50) {
            active = 0;
            movingDrew = false;
            for (auto *loader : gather(QStringLiteral("stickerTileAnimation"))) {
                if (!loader->property("active").toBool())
                    continue;
                ++active;
                if (auto *item = loader->property("item").value<QQuickItem *>())
                    movingDrew = movingDrew || item->property("hasFrame").toBool();
            }
            // All three present, a frame drawn, and exactly one tile still
            // animating: the refused one let go. The refusal arrives on the
            // next turn of the loop, which may be after the first frame, and
            // the grid may not have built every tile by then either.
            //
            // This does not prove the refusal is reported through the event
            // loop. Reported from inside the item's construction instead, the
            // tile still gives up here, because something else re-evaluates
            // the binding soon afterwards. What catches that is this same test
            // on a build configured with WHATSAPPGO_DISABLE_WEBP=ON, where no
            // frame ever arrives to race it; CI builds that variant too.
            if (gather(QStringLiteral("stickerTileImage")).size() == 3 && movingDrew && active == 1)
                break;
            QEventLoop loop;
            QTimer::singleShot(50, &loop, &QEventLoop::quit);
            loop.exec();
        }
        const auto tiles = gather(QStringLiteral("stickerTileImage"));
        int stillImagesShown = 0;
        for (auto *image : tiles) {
            if (image->property("visible").toBool())
                ++stillImagesShown;
        }
        qInfo().noquote() << QStringLiteral("sticker grid: tiles=%1 animating=%2 drew=%3 stillShown=%4")
                                 .arg(tiles.size()).arg(active).arg(movingDrew).arg(stillImagesShown);

        auto *probe = new StickerAnimation;
        const bool decoder = probe->supported();
        delete probe;
        if (!decoder) {
            // A build with no decoder must not pretend: no tile may animate.
            if (active != 0) {
                qWarning().noquote() << QStringLiteral("a build with no decoder still started a tile");
                return WHATSAPPGO_TEST_FAILURE();
            }
            return EXIT_SUCCESS;
        }
        return
            tiles.size() == 3
            // Exactly the animated sticker animates. Animating the still one
            // would mean a decoder per tile for nothing.
            && active == 1
            && movingDrew
            // The still sticker and the refused one keep their picture, and
            // the moving one hands its tile over to the animation once there
            // is a frame to show.
            && stillImagesShown == 2
            ? EXIT_SUCCESS
            : EXIT_FAILURE;
    }
    if (gifGridTest) {
        // GIF results move in the picker's grid, as they do in WhatsApp's.
        // The tile's bytes go through the same step a download does, so no
        // provider or network is involved.
        static const unsigned char moving[] = { // 2x2, two frames, 100 ms each
            0x47, 0x49, 0x46, 0x38, 0x39, 0x61, 0x02, 0x00, 0x02, 0x00, 0xF0, 0x00, 0x00, 0xFF,
            0x00, 0x00, 0x00, 0x00, 0x00, 0x21, 0xFF, 0x0B, 0x4E, 0x45, 0x54, 0x53, 0x43, 0x41,
            0x50, 0x45, 0x32, 0x2E, 0x30, 0x03, 0x01, 0x00, 0x00, 0x00, 0x21, 0xF9, 0x04, 0x00,
            0x0A, 0x00, 0x00, 0x00, 0x2C, 0x00, 0x00, 0x00, 0x00, 0x02, 0x00, 0x02, 0x00, 0x00,
            0x02, 0x02, 0x84, 0x51, 0x00, 0x21, 0xF9, 0x04, 0x00, 0x0A, 0x00, 0x00, 0x00, 0x2C,
            0x00, 0x00, 0x00, 0x00, 0x02, 0x00, 0x02, 0x00, 0x80, 0x00, 0x00, 0xFF, 0x00, 0x00,
            0x00, 0x02, 0x02, 0x84, 0x51, 0x00, 0x3B,
        };
        static const unsigned char still[] = { // 2x2, one frame
            0x47, 0x49, 0x46, 0x38, 0x39, 0x61, 0x02, 0x00, 0x02, 0x00, 0xF0, 0x00, 0x00, 0xFF,
            0x00, 0x00, 0x00, 0x00, 0x00, 0x21, 0xF9, 0x04, 0x00, 0x00, 0x00, 0x00, 0x00, 0x2C,
            0x00, 0x00, 0x00, 0x00, 0x02, 0x00, 0x02, 0x00, 0x00, 0x02, 0x02, 0x84, 0x51, 0x00,
            0x3B,
        };
        QQmlComponent component(&engine);
        component.setData(R"QML(
            import QtQuick
            import QtQuick.Controls
            import org.whatsappgo
            ApplicationWindow {
                width: 520
                height: 640
                visible: true
                ExpressionPanel {
                    objectName: "gifGridPanel"
                    anchors.fill: parent
                    kind: "gif"
                    client: null
                }
            }
        )QML", QUrl(QStringLiteral("qrc:/gif-grid-test.qml")));
        std::unique_ptr<QObject> harness(component.create());
        auto *window = qobject_cast<QQuickWindow *>(harness.get());
        auto *catalog = harness ? harness->findChild<GifCatalog *>() : nullptr;
        if (!window || !catalog) {
            qWarning().noquote() << component.errorString();
            return WHATSAPPGO_TEST_FAILURE();
        }
        window->requestActivate();
        for (const auto &title : {QStringLiteral("moving"), QStringLiteral("still"), QStringLiteral("broken")})
            catalog->addResult({{QStringLiteral("title"), title}, {QStringLiteral("image"), QString()},
                                {QStringLiteral("animation"), QString()}, {QStringLiteral("mp4"), QString()},
                                {QStringLiteral("loading"), true}});
        const bool movingStored = catalog->storeTile(0, QByteArray(reinterpret_cast<const char *>(moving), sizeof(moving)));
        const bool stillStored = catalog->storeTile(1, QByteArray(reinterpret_cast<const char *>(still), sizeof(still)));
        // An error page in place of a GIF is refused, so the caller can fall
        // back to the provider's still.
        const bool brokenStored = catalog->storeTile(2, QByteArrayLiteral("<html>not a gif</html>"));
        const auto results = catalog->results();
        const auto field = [&](int index, const char *name) { return results.at(index).toMap().value(QLatin1String(name)).toString(); };
        const bool movingKept = !field(0, "animation").isEmpty() && !field(0, "image").isEmpty()
            && QFileInfo::exists(QUrl(field(0, "animation")).toLocalFile());
        // A single frame is not worth a decoder: it gets a still and no file.
        const bool stillOnly = field(1, "animation").isEmpty() && !field(1, "image").isEmpty();

        const auto collect = [](auto &&self, QQuickItem *parent, const QString &name, QList<QQuickItem *> &found) -> void {
            if (parent == nullptr)
                return;
            if (parent->objectName() == name)
                found.append(parent);
            for (auto *child : parent->childItems())
                self(self, child, name, found);
        };
        const auto gather = [&](const QString &name) {
            QList<QQuickItem *> found;
            collect(collect, window->contentItem(), name, found);
            return found;
        };
        // The animation decodes off the interface thread: wait for it to show
        // a frame and then move on to the next one.
        int animating = 0, firstFrame = -1;
        bool advanced = false;
        for (int elapsed = 0; elapsed < 5000 && !advanced; elapsed += 50) {
            const auto animations = gather(QStringLiteral("gifTileAnimation"));
            animating = animations.size();
            if (animating == 1 && animations.first()->property("hasFrame").toBool()) {
                const int frame = animations.first()->property("currentFrame").toInt();
                if (firstFrame < 0) firstFrame = frame;
                else advanced = frame != firstFrame;
            }
            QEventLoop loop;
            QTimer::singleShot(50, &loop, &QEventLoop::quit);
            loop.exec();
        }
        qInfo().noquote() << QStringLiteral("gif grid: movingStored=%1 stillStored=%2 brokenStored=%3 movingKept=%4 stillOnly=%5 animating=%6 advanced=%7 active=%8")
                                 .arg(movingStored).arg(stillStored).arg(brokenStored).arg(movingKept).arg(stillOnly)
                                 .arg(animating).arg(advanced).arg(window->isActive());
        return movingStored && stillStored && !brokenStored && movingKept && stillOnly
            // Only the moving result gets a decoder, and it draws more than
            // its first frame.
            && animating == 1 && advanced
            ? EXIT_SUCCESS
            : WHATSAPPGO_TEST_FAILURE();
    }
    if (stickerAnimationTest) {
        // An animated sticker is decoded here rather than by an optional Qt
        // image plugin, so nothing outside this program proves it works.
        // A real sticker if one was named, otherwise one written here: the
        // suite cannot carry an account's stickers, and libwebp can decode an
        // animation without being able to build one - that needs libwebpmux,
        // which is not linked. These are the bytes of a two-frame lossless
        // animation, a VP8X canvas followed by ANIM and two ANMF frames.
        QTemporaryDir madeSticker;
        auto sticker = parser.value(stickerAnimationFileOption);
        if (sticker.isEmpty()) {
            if (!madeSticker.isValid())
                return WHATSAPPGO_TEST_FAILURE();
            static const unsigned char animation[] = {
                0x52, 0x49, 0x46, 0x46, 0x80, 0x00, 0x00, 0x00, 0x57, 0x45, 0x42, 0x50, 0x56, 0x50,
                0x38, 0x58, 0x0A, 0x00, 0x00, 0x00, 0x12, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
                0x00, 0x00, 0x41, 0x4E, 0x49, 0x4D, 0x06, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
                0x00, 0x00, 0x41, 0x4E, 0x4D, 0x46, 0x26, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
                0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x64, 0x00, 0x00, 0x00, 0x56, 0x50,
                0x38, 0x4C, 0x0D, 0x00, 0x00, 0x00, 0x2F, 0x00, 0x00, 0x00, 0x10, 0x07, 0x10, 0x11,
                0x11, 0x88, 0x88, 0xFE, 0x07, 0x00, 0x41, 0x4E, 0x4D, 0x46, 0x26, 0x00, 0x00, 0x00,
                0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x96, 0x00,
                0x00, 0x00, 0x56, 0x50, 0x38, 0x4C, 0x0D, 0x00, 0x00, 0x00, 0x2F, 0x00, 0x00, 0x00,
                0x10, 0x07, 0x10, 0x11, 0x11, 0x88, 0x88, 0xFE, 0x07, 0x00,
            };
            sticker = madeSticker.filePath(QStringLiteral("sticker.webp"));
            QFile file(sticker);
            if (!file.open(QIODevice::WriteOnly)
                || file.write(reinterpret_cast<const char *>(animation), sizeof(animation))
                    != qint64(sizeof(animation)))
                return WHATSAPPGO_TEST_FAILURE();
            file.close();
        }
        if (!QFileInfo::exists(sticker)) {
            qWarning().noquote() << QStringLiteral("no sticker at ") + sticker;
            return WHATSAPPGO_TEST_FAILURE();
        }
        QQmlComponent component(&engine);
        component.setData(R"QML(
            import QtQuick
            import QtQuick.Controls
            import org.whatsappgo
            ApplicationWindow {
                id: harness
                width: 256
                height: 256
                visible: true
                property url file
                property string failure: ""
                InlineAnimation {
                    id: animation
                    objectName: "stickerAnimationHarness"
                    anchors.fill: parent
                    sticker: true
                    source: harness.file
                    onFailed: message => harness.failure = message
                }
                // The same item the conversation builds, asked on its own
                // whether this program was built with a decoder at all.
                StickerAnimation { id: probe; visible: false }
                function play(path) { harness.failure = ""; harness.file = path; return true }
                function drawn() { return animation.hasFrame }
                function failureText() { return harness.failure }
                function decoderPresent() { return probe.supported }
            }
        )QML", QUrl(QStringLiteral("qrc:/sticker-animation-test.qml")));
        std::unique_ptr<QObject> harness(component.create());
        if (!harness) {
            qWarning().noquote() << component.errorString();
            return WHATSAPPGO_TEST_FAILURE();
        }
        const auto ask = [&harness](const char *name) {
            QVariant answer;
            if (!QMetaObject::invokeMethod(harness.get(), name, Q_RETURN_ARG(QVariant, answer)))
                return QVariant();
            return answer;
        };
        QVariant started;
        if (!QMetaObject::invokeMethod(harness.get(), "play", Q_RETURN_ARG(QVariant, started),
                                       Q_ARG(QVariant, QVariant(QUrl::fromLocalFile(sticker).toString())))
            || !started.toBool())
            return WHATSAPPGO_TEST_FAILURE();
        // Decoding happens off the interface thread and reports back through
        // the event loop, so the answer is waited for rather than read.
        for (int elapsed = 0; elapsed < 5000; elapsed += 50) {
            if (ask("drawn").toBool() || !ask("failureText").toString().isEmpty())
                break;
            QEventLoop loop;
            QTimer::singleShot(50, &loop, &QEventLoop::quit);
            loop.exec();
        }
        const auto decoder = ask("decoderPresent").toBool();
        const auto drawn = ask("drawn").toBool();
        const auto failure = ask("failureText").toString();
        qInfo().noquote() << QStringLiteral("sticker=%1 decoder=%2 drawn=%3 failure=%4")
                                 .arg(sticker).arg(decoder).arg(drawn).arg(failure);
        if (!decoder) {
            // A build without libwebp cannot play one, and must say so rather
            // than sit on a still frame with no explanation.
            if (failure.isEmpty()) {
                qWarning().noquote() << QStringLiteral("a build with no decoder said nothing");
                return WHATSAPPGO_TEST_FAILURE();
            }
            return EXIT_SUCCESS;
        }
        if (!failure.isEmpty()) {
            qWarning().noquote() << QStringLiteral("an animated sticker was refused: ") + failure;
            return WHATSAPPGO_TEST_FAILURE();
        }
        if (!drawn) {
            qWarning().noquote() << QStringLiteral("an animated sticker never drew a frame");
            return WHATSAPPGO_TEST_FAILURE();
        }
        return EXIT_SUCCESS;
    }

    if (channelPostsTest) {
        if (applicationWindow == nullptr)
            return WHATSAPPGO_TEST_FAILURE();
        const auto settle = [](int milliseconds) {
            QEventLoop loop;
            QTimer::singleShot(milliseconds, &loop, &QEventLoop::quit);
            loop.exec();
        };
        QMetaObject::invokeMethod(&backend, "refreshChannels");
        settle(400);

        QQmlComponent harnessComponent(&engine);
        harnessComponent.setData(R"QML(
            import QtQuick
            import QtQuick.Controls
            import org.whatsappgo
            // A window, because a list only builds the rows it can show, and
            // an item with no window shows nothing.
            ApplicationWindow {
                id: harness
                width: 1200
                height: 800
                visible: true
                property string requestedJid: ""
                property string requestedName: ""
                FeatureSection {
                    id: channelsSection
                    anchors.fill: parent
                    section: "channels"
                    onChannelRequested: (jid, name) => {
                        harness.requestedJid = jid
                        harness.requestedName = name
                    }
                }
            }
        )QML", QUrl(QStringLiteral("qrc:/channel-posts-test.qml")));
        std::unique_ptr<QObject> harness(harnessComponent.create());
        if (!harness) {
            qWarning().noquote() << harnessComponent.errorString();
            return WHATSAPPGO_TEST_FAILURE();
        }
        QCoreApplication::processEvents();
        // The followed channel and the one this account runs.
        auto *list = qobject_cast<QQuickItem *>(harness->findChild<QObject *>(QStringLiteral("featureSectionList")));
        if (list == nullptr || list->property("count").toInt() != 2)
            return WHATSAPPGO_TEST_FAILURE();

        // The row a reader clicks. It used to do nothing at all, which is what
        // "the channel is empty" looked like from the outside.
        // Offscreen, nothing is drawn unless it is asked for, and a list that
        // has not laid out has built no rows to click.
        QMetaObject::invokeMethod(list, "forceLayout");
        QCoreApplication::processEvents();
        QQuickItem *row = nullptr;
        if (!QMetaObject::invokeMethod(list, "itemAtIndex", Q_RETURN_ARG(QQuickItem *, row), Q_ARG(int, 0))
                || row == nullptr) {
            qWarning().noquote() << QStringLiteral("channel row missing: count=%1 size=%2x%3")
                                        .arg(list->property("count").toInt())
                                        .arg(list->width()).arg(list->height());
            return WHATSAPPGO_TEST_FAILURE();
        }
        if (!QMetaObject::invokeMethod(row, "clicked"))
            return WHATSAPPGO_TEST_FAILURE();
        QCoreApplication::processEvents();
        if (harness->property("requestedJid").toString() != fixtureChannel
                || harness->property("requestedName").toString() != QStringLiteral("Labtop"))
            return WHATSAPPGO_TEST_FAILURE();

        QVariant opened;
        if (!QMetaObject::invokeMethod(applicationWindow, "openChannelConversation", Q_RETURN_ARG(QVariant, opened),
                                       Q_ARG(QVariant, fixtureChannel), Q_ARG(QVariant, QStringLiteral("Labtop")))
                || !opened.toBool())
            return WHATSAPPGO_TEST_FAILURE();
        settle(500);

        // The channel is read where every other conversation is read, so a
        // post with a picture or a link already draws correctly.
        if (backend.selectedChat().value(QStringLiteral("jid")).toString() != fixtureChannel)
            return WHATSAPPGO_TEST_FAILURE();
        // A followed channel is left from its own menu, as on Web.
        auto *unfollow = applicationWindow->findChild<QObject *>(QStringLiteral("conversationUnfollowItem"));
        if (unfollow == nullptr || !unfollow->property("offered").toBool()) {
            qWarning("a followed channel's menu offers no Unfollow");
            return WHATSAPPGO_TEST_FAILURE();
        }
        if (applicationWindow->property("activeSection").toString() != QStringLiteral("chats"))
            return WHATSAPPGO_TEST_FAILURE();
        // Posts from before linking never arrive unasked. Opening the channel
        // has to ask.
        if (channelPostRequests < 1)
            return WHATSAPPGO_TEST_FAILURE();
        auto *messages = applicationWindow->findChild<QObject *>(QStringLiteral("messageList"));
        if (messages == nullptr || messages->property("count").toInt() != 1)
            return WHATSAPPGO_TEST_FAILURE();

        // Only the people who run a channel may post in it. A composer here
        // would fail on every send.
        auto *composerBar = applicationWindow->findChild<QObject *>(QStringLiteral("composerBar"));
        auto *readOnlyBar = applicationWindow->findChild<QObject *>(QStringLiteral("readOnlyBar"));
        if (composerBar == nullptr || readOnlyBar == nullptr)
            return WHATSAPPGO_TEST_FAILURE();
        if (composerBar->property("visible").toBool() || !readOnlyBar->property("visible").toBool())
            return WHATSAPPGO_TEST_FAILURE();

        // A channel this account runs has a composer for text, and what is
        // written in it goes out as a post, not as a message.
        if (!QMetaObject::invokeMethod(applicationWindow, "openChannelConversation", Q_RETURN_ARG(QVariant, opened),
                                       Q_ARG(QVariant, ownedChannel), Q_ARG(QVariant, QStringLiteral("Opening hours")))
                || !opened.toBool())
            return WHATSAPPGO_TEST_FAILURE();
        settle(500);
        if (!composerBar->property("visible").toBool() || readOnlyBar->property("visible").toBool()) {
            qWarning("an owned channel has no composer");
            return WHATSAPPGO_TEST_FAILURE();
        }
        if (unfollow->property("offered").toBool()) {
            qWarning("an owned channel's menu offers Unfollow");
            return WHATSAPPGO_TEST_FAILURE();
        }
        auto *attach = applicationWindow->findChild<QObject *>(QStringLiteral("attachmentButton"));
        auto *composerText = applicationWindow->findChild<QObject *>(QStringLiteral("messageComposer"));
        auto *send = applicationWindow->findChild<QObject *>(QStringLiteral("messageSendButton"));
        if (attach == nullptr || composerText == nullptr || send == nullptr || attach->property("visible").toBool())
            return WHATSAPPGO_TEST_FAILURE();
        composerText->setProperty("text", QStringLiteral("Open on Monday from nine"));
        settle(100);
        if (!send->property("visible").toBool() || !QMetaObject::invokeMethod(send, "clicked"))
            return WHATSAPPGO_TEST_FAILURE();
        settle(500);
        // Nothing but the text goes to a channel: no file can be dropped in,
        // and no typing is reported.
        auto *dropArea = applicationWindow->findChild<QObject *>(QStringLiteral("fileDropArea"));
        if (dropArea == nullptr || dropArea->property("enabled").toBool())
            return WHATSAPPGO_TEST_FAILURE();
        if (channelTypingReports != 0) {
            qWarning("typing was reported to a channel %d times", channelTypingReports);
            return WHATSAPPGO_TEST_FAILURE();
        }
        if (lastChannelPost.value(QStringLiteral("jid")).toString() != ownedChannel
                || lastChannelPost.value(QStringLiteral("text")).toString() != QStringLiteral("Open on Monday from nine")
                || channelMessageSends != 0) {
            qWarning().noquote() << "post:" << QJsonDocument(lastChannelPost).toJson(QJsonDocument::Compact)
                                 << "message sends to a channel:" << channelMessageSends;
            return WHATSAPPGO_TEST_FAILURE();
        }

        // WhatsApp refuses a message from anybody but an admin in a group
        // where only admins send, so there is no box to write one in there,
        // nor a file to drop, and the window says why.
        QMetaObject::invokeMethod(&backend, "openChat", Q_ARG(QString, QStringLiteral("120363000000000003@g.us")),
                                  Q_ARG(QString, QStringLiteral("Announcements")));
        settle(300);
        auto *readOnlyItem = qobject_cast<QQuickItem *>(readOnlyBar);
        const auto said = readOnlyItem != nullptr && !readOnlyItem->childItems().isEmpty()
            ? readOnlyItem->childItems().first()->property("text").toString() : QString();
        if (composerBar->property("visible").toBool() || !readOnlyBar->property("visible").toBool()
                || said != QStringLiteral("Only admins can send messages.") || dropArea->property("enabled").toBool()) {
            qWarning().noquote() << "admins-only group: composer" << composerBar->property("visible").toBool()
                                 << "bar" << readOnlyBar->property("visible").toBool() << "says" << said;
            return WHATSAPPGO_TEST_FAILURE();
        }
        // A group anybody may write in keeps its box.
        QMetaObject::invokeMethod(&backend, "openChat", Q_ARG(QString, QStringLiteral("120363000000000004@g.us")),
                                  Q_ARG(QString, QStringLiteral("Friends")));
        settle(300);
        if (!composerBar->property("visible").toBool() || readOnlyBar->property("visible").toBool()
                || !dropArea->property("enabled").toBool())
            return WHATSAPPGO_TEST_FAILURE();
        // Under a group's name WhatsApp's app lists who is in it: the people
        // this phone saved by first name, then "~" and the others' own names,
        // then numbers, with this account last.
        {
            auto *subtitle = applicationWindow->findChild<QObject *>(QStringLiteral("contactPresenceLabel"));
            const QString line = subtitle ? subtitle->property("text").toString() : QString();
            if (line != QStringLiteral("\u2068Ana\u2069, \u2068Zoe\u2069, \u2068~\u00a0Carl\u2069, \u2068+573001234567\u2069, You")
                    || subtitle->property("elide").toInt() != Qt::ElideRight) {
                qWarning() << "group subtitle:" << line;
                return WHATSAPPGO_TEST_FAILURE();
            }
            // With no picture, WhatsApp's app and Web both draw a group as
            // the outline of people on grey, not as its letter.
            auto *avatar = applicationWindow->findChild<QObject *>(QStringLiteral("conversationAvatar"));
            auto *theme = engine.singletonInstance<QObject *>(QStringLiteral("org.whatsappgo"), QStringLiteral("Theme"));
            const bool desktopIcon = avatar && avatar->property("groupIcon").toBool() && avatar->property("personIcon").toBool()
                && !avatar->property("paletted").toBool();
            theme->setProperty("androidPalette", true);
            settle(50);
            const bool phoneIcon = avatar && avatar->property("groupIcon").toBool() && avatar->property("personIcon").toBool()
                && !avatar->property("paletted").toBool();
            theme->setProperty("androidPalette", false);
            if (!desktopIcon || !phoneIcon) {
                qWarning() << "group placeholder: desktop icon" << desktopIcon << "phone icon" << phoneIcon;
                return WHATSAPPGO_TEST_FAILURE();
            }
        }

        // And an ordinary conversation still has one.
        QMetaObject::invokeMethod(&backend, "openChat", Q_ARG(QString, QStringLiteral("972500000000@s.whatsapp.net")),
                                  Q_ARG(QString, QStringLiteral("Someone")));
        settle(300);
        if (!composerBar->property("visible").toBool() || readOnlyBar->property("visible").toBool())
            return WHATSAPPGO_TEST_FAILURE();
        return EXIT_SUCCESS;
    }

    if (statusStoriesTest) {
        const QVariantList aliceItems{
            QVariantMap{{QStringLiteral("id"), QStringLiteral("alice-1")},
                        {QStringLiteral("kind"), QStringLiteral("text")},
                        {QStringLiteral("body"), QStringLiteral("first")},
                        {QStringLiteral("timestamp"), 1}},
            QVariantMap{{QStringLiteral("id"), QStringLiteral("alice-2")},
                        {QStringLiteral("kind"), QStringLiteral("image")},
                        {QStringLiteral("media_thumbnail"), QStringLiteral("qrc:/qt/qml/org/whatsappgo/qml/assets/chat-background.png")},
                        {QStringLiteral("timestamp"), 2}},
        };
        const QVariantList statusGroups{
            QVariantMap{{QStringLiteral("sender_jid"), QStringLiteral("alice@lid")},
                        {QStringLiteral("sender_name"), QStringLiteral("Alice")},
                        {QStringLiteral("avatar_path"), QStringLiteral("/tmp/alice.jpg")},
                        {QStringLiteral("latest_at"), 2},
                        {QStringLiteral("items"), aliceItems}},
            QVariantMap{{QStringLiteral("sender_jid"), QStringLiteral("bob@lid")},
                        {QStringLiteral("sender_name"), QStringLiteral("Bob")},
                        {QStringLiteral("latest_at"), 3},
                        {QStringLiteral("items"), QVariantList{
                            QVariantMap{{QStringLiteral("id"), QStringLiteral("bob-1")},
                                        {QStringLiteral("kind"), QStringLiteral("text")},
                                        {QStringLiteral("body"), QStringLiteral("look at this https://example.com/watch")},
                                        {QStringLiteral("timestamp"), 3}},
                        }}},
        };

        QQmlComponent pageComponent(&engine, QUrl(QStringLiteral("qrc:/qt/qml/org/whatsappgo/qml/StatusPage.qml")));
        std::unique_ptr<QObject> page(pageComponent.createWithInitialProperties({
            {QStringLiteral("width"), 1200}, {QStringLiteral("height"), 800},
            {QStringLiteral("groups"), statusGroups},
        }));
        QQmlComponent viewerComponent(&engine, QUrl(QStringLiteral("qrc:/qt/qml/org/whatsappgo/qml/StatusViewer.qml")));
        std::unique_ptr<QObject> viewer(viewerComponent.createWithInitialProperties({
            {QStringLiteral("width"), 1200}, {QStringLiteral("height"), 800},
            {QStringLiteral("groups"), statusGroups}, {QStringLiteral("opened"), true},
        }));
        QQmlComponent chatStatusComponent(&engine,
            QUrl(QStringLiteral("qrc:/qt/qml/org/whatsappgo/qml/ChatListDelegate.qml")));
        std::unique_ptr<QObject> chatStatus(chatStatusComponent.createWithInitialProperties({
            {QStringLiteral("width"), 436}, {QStringLiteral("height"), 72},
            {QStringLiteral("modelData"), QVariantMap{
                {QStringLiteral("jid"), QStringLiteral("bob@lid")},
                {QStringLiteral("title"), QStringLiteral("Bob")},
                {QStringLiteral("unread_count"), 0},
            }},
            {QStringLiteral("current"), false},
            {QStringLiteral("statusGroupIndex"), 1},
            {QStringLiteral("statusItemCount"), 2},
        }));
        if (!page || !viewer || !chatStatus)
            return WHATSAPPGO_TEST_FAILURE();
        QCoreApplication::processEvents();
        auto *list = page->findChild<QObject *>(QStringLiteral("statusGroupList"));
        // Pausing for a reply must preserve both the progress and its clock.
        QEventLoop statusProgressLoop;
        QTimer::singleShot(180, &statusProgressLoop, &QEventLoop::quit);
        statusProgressLoop.exec();
        const auto progressBeforeReply = viewer->property("progress").toReal();
        viewer->setProperty("replyPending", true);
        QTimer::singleShot(80, &statusProgressLoop, &QEventLoop::quit);
        statusProgressLoop.exec();
        const bool stayedPaused = qAbs(viewer->property("progress").toReal() - progressBeforeReply) < 0.001;
        viewer->setProperty("replyPending", false);
        QCoreApplication::processEvents();
        const bool resumedWithoutReset = progressBeforeReply > 0.005 && stayedPaused
            && viewer->property("progress").toReal() >= progressBeforeReply - 0.001;
        auto *statusAvatar = qobject_cast<QQuickItem *>(chatStatus->findChild<QObject *>(QStringLiteral("chatStatusAvatar")));
        auto *statusButton = qobject_cast<QQuickItem *>(chatStatus->findChild<QObject *>(QStringLiteral("chatStatusButton")));
        const bool openedStatusFromChat = statusButton && QMetaObject::invokeMethod(statusButton, "click");
        QCoreApplication::processEvents();
        const bool firstAdvance = QMetaObject::invokeMethod(viewer.get(), "advance");
        QCoreApplication::processEvents();
        const bool stayedWithAlice = viewer->property("groupIndex").toInt() == 0
            && viewer->property("itemIndex").toInt() == 1;
        const bool secondAdvance = QMetaObject::invokeMethod(viewer.get(), "advance");
        QCoreApplication::processEvents();
        const bool movedToBob = viewer->property("groupIndex").toInt() == 1
            && viewer->property("itemIndex").toInt() == 0;
        auto *replyComposer = viewer->findChild<QObject *>(QStringLiteral("statusReplyComposer"));
        viewer->setProperty("replyText", QStringLiteral("Looks great"));
        const bool submittedReply = QMetaObject::invokeMethod(viewer.get(), "submitReply");
        QCoreApplication::processEvents();
        // A status is often just a link. Rendering it as plain text leaves the
        // reader retyping a URL by hand off the screen.
        auto *statusBody = viewer->findChild<QObject *>(QStringLiteral("statusBodyText"));
        const auto renderedStatus = statusBody == nullptr ? QString() : statusBody->property("text").toString();
        const bool statusLinkIsClickable =
            renderedStatus.contains(QStringLiteral("<a href=\"https://example.com/watch\""))
            // White and underlined: the chat's link green is unreadable on the
            // status background.
            && renderedStatus.contains(QStringLiteral("color:#FFFFFF;text-decoration:underline"));
        const bool replyTargetsCurrentStatus = viewer->property("lastReplyRecipient").toString() == QStringLiteral("bob@lid")
            && viewer->property("lastReplyStatusId").toString() == QStringLiteral("bob-1")
            && viewer->property("lastReplyText").toString() == QStringLiteral("Looks great");
        return list && list->property("count").toInt() == 2
                && firstAdvance && stayedWithAlice && secondAdvance && movedToBob
                && replyComposer && replyComposer->property("visible").toBool()
                && submittedReply && replyTargetsCurrentStatus
                && statusAvatar && statusAvatar->isVisible()
                && statusButton->width() >= 44 && statusButton->height() >= 44
                && openedStatusFromChat && chatStatus->property("statusGroupIndex").toInt() == 1
                && statusLinkIsClickable && resumedWithoutReset
            ? EXIT_SUCCESS : EXIT_FAILURE;
    }
    if (channelRowTest) {
        // A followed channel's name and description must stay inside the
        // panel. Each label fills the row, and a label that does not also
        // allow itself to shrink makes its own text the layout's minimum
        // width, so a long name pushes the row past the edge of the list
        // instead of eliding inside it.
        backend.refreshChannels();
        QEventLoop channelLoop;
        QTimer::singleShot(400, &channelLoop, &QEventLoop::quit);
        channelLoop.exec();
        QQmlComponent component(&engine,
            QUrl(QStringLiteral("qrc:/qt/qml/org/whatsappgo/qml/FeatureSection.qml")));
        std::unique_ptr<QObject> panel(component.createWithInitialProperties({
            {QStringLiteral("width"), 456},
            {QStringLiteral("height"), 700},
            {QStringLiteral("section"), QStringLiteral("channels")},
        }));
        if (!panel) {
            qWarning().noquote() << component.errorString();
            return WHATSAPPGO_TEST_FAILURE();
        }
        QCoreApplication::processEvents();
        auto *panelItem = qobject_cast<QQuickItem *>(panel.get());
        if (panelItem == nullptr)
            return WHATSAPPGO_TEST_FAILURE();
        // The list only builds rows once the panel belongs to a scene that
        // lays it out, so give it a window rather than measuring an item that
        // was never arranged.
        QQuickView panelView(&engine, nullptr);
        panelView.resize(456, 700);
        panelItem->setParentItem(panelView.contentItem());
        panelView.show();
        for (int pass = 0; pass < 5; ++pass) {
            QCoreApplication::processEvents();
            QEventLoop settle;
            QTimer::singleShot(60, &settle, &QEventLoop::quit);
            settle.exec();
        }
        auto *list = qobject_cast<QQuickItem *>(
            panel->findChild<QObject *>(QStringLiteral("featureSectionList")));
        // A list that has never been rendered has no delegates to measure.
        if (list != nullptr)
            QMetaObject::invokeMethod(list, "forceLayout");
        panelView.grabWindow();
        QCoreApplication::processEvents();
        // A list delegate is not a QObject child of the view, so findChild does
        // not reach it. Walk the visual tree instead.
        const std::function<QQuickItem *(QQuickItem *, const QString &)> findVisual =
            [&findVisual](QQuickItem *from, const QString &name) -> QQuickItem * {
                if (from == nullptr)
                    return nullptr;
                if (from->objectName() == name)
                    return from;
                for (auto *child : from->childItems()) {
                    if (auto *found = findVisual(child, name))
                        return found;
                }
                return nullptr;
            };
        auto *title = findVisual(panelItem, QStringLiteral("featureRowTitle"));
        auto *subtitle = findVisual(panelItem, QStringLiteral("featureRowSubtitle"));
        auto *rowTime = findVisual(panelItem, QStringLiteral("channelRowTime"));
        auto *unreadBadge = findVisual(panelItem, QStringLiteral("channelUnreadBadge"));
        if (title == nullptr || subtitle == nullptr || rowTime == nullptr || unreadBadge == nullptr) {
            qWarning() << "channel row was not built: title" << title
                       << "subtitle" << subtitle << "time" << rowTime << "badge" << unreadBadge;
            return WHATSAPPGO_TEST_FAILURE();
        }
        const auto edgeOf = [panelItem](QQuickItem *item) {
            return item->mapToItem(panelItem, QPointF(item->width(), 0)).x();
        };
        const auto startOf = [panelItem](QQuickItem *item) {
            return item->mapToItem(panelItem, QPointF(0, 0)).x();
        };
        bool passed = true;
        const auto require = [&passed](bool condition, const QString &description) {
            if (!condition) {
                passed = false;
                qInfo().noquote() << QStringLiteral("FAIL: ") + description;
            }
        };
        // Call rows say which day, not only a time, and which way the call
        // went. Asserted on the return value: invokeMethod also "succeeds"
        // for a function the QML no longer has.
        const auto callText = [&panel](const char *function, const QVariant &argument) {
            QVariant result;
            if (!QMetaObject::invokeMethod(panel.get(), function, Q_RETURN_ARG(QVariant, result), Q_ARG(QVariant, argument)))
                return QStringLiteral("<no %1>").arg(QLatin1String(function));
            return result.toString();
        };
        const QVariantMap missedCall{{QStringLiteral("incoming"), true}, {QStringLiteral("result"), QStringLiteral("missed")},
                                     {QStringLiteral("video"), false}};
        const QVariantMap outgoingCall{{QStringLiteral("incoming"), false}, {QStringLiteral("result"), QStringLiteral("connected")},
                                       {QStringLiteral("video"), true}};
        const auto missedSummary = callText("callSummary", missedCall);
        const auto outgoingSummary = callText("callSummary", outgoingCall);
        require(missedSummary == QString(QChar(0x2199)) + QStringLiteral(" Missed voice call"),
                QStringLiteral("a missed call reads ") + missedSummary);
        require(outgoingSummary == QString(QChar(0x2197)) + QStringLiteral(" Outgoing video call"),
                QStringLiteral("an outgoing call reads ") + outgoingSummary);
        const auto olderCall = callText("callTime",
            QVariant::fromValue<double>(QDateTime::currentDateTime().addDays(-10).toMSecsSinceEpoch()));
        const auto todaysCall = callText("callTime", QVariant::fromValue<double>(QDateTime::currentMSecsSinceEpoch()));
        require(!olderCall.isEmpty() && !olderCall.contains(QLatin1Char(':')),
                QStringLiteral("a call from ten days ago shows a time instead of its date: ") + olderCall);
        require(todaysCall.contains(QLatin1Char(':')), QStringLiteral("a call from today shows no time: ") + todaysCall);
        qInfo().noquote() << QStringLiteral("channel row: panel=%1 title=[%2,%3] subtitle=[%4,%5] time at %6")
                             .arg(panelItem->width()).arg(startOf(title)).arg(edgeOf(title))
                             .arg(startOf(subtitle)).arg(edgeOf(subtitle)).arg(startOf(rowTime));
        require(startOf(title) >= 0.0 && edgeOf(title) <= panelItem->width(),
                QStringLiteral("the channel name leaves the panel"));
        require(startOf(subtitle) >= 0.0 && edgeOf(subtitle) <= panelItem->width(),
                QStringLiteral("the channel description leaves the panel"));
        // The text column stops before the time and the unread count rather
        // than running under them, and those stay inside the panel. As on
        // Web the row has no buttons of its own: Mute and Unfollow are in the
        // channel's menu.
        require(edgeOf(title) <= startOf(rowTime) && edgeOf(subtitle) <= startOf(unreadBadge),
                QStringLiteral("the channel text runs under the time and the unread count"));
        require(edgeOf(rowTime) <= panelItem->width() && edgeOf(unreadBadge) <= panelItem->width(),
                QStringLiteral("the time or the unread count leaves the panel"));
        require(!findVisual(panelItem, QStringLiteral("channelLeaveButton")) && !findVisual(panelItem, QStringLiteral("channelMuteButton")),
                QStringLiteral("the channel row still carries its own buttons"));
        // As in WhatsApp Web the row shows the newest post, not the
        // description, with its time and the unread count, at a chat row's
        // size.
        require(subtitle->property("plain").toString().startsWith(QStringLiteral("\u05D4\u05D7\u05D3\u05E9\u05D5\u05EA")),
                QStringLiteral("the channel row shows ") + subtitle->property("plain").toString() + QStringLiteral(", not its newest post"));
        require(rowTime->isVisible() && rowTime->property("text").toString().contains(QLatin1Char(':')),
                QStringLiteral("the channel row has no time for its newest post"));
        require(unreadBadge->isVisible(), QStringLiteral("the channel row has no unread badge"));
        auto *row = title;
        while (row && row->parentItem() && !row->inherits("QQuickItemDelegate"))
            row = row->parentItem();
        require(row && qFuzzyCompare(row->height(), 72.0), QStringLiteral("the channel row is not a chat row's 72 high"));
        // The fixture has to be too long to fit, or the checks above would pass
        // on text that never needed constraining. implicitWidth is the width
        // the label would take if nothing stopped it.
        require(title->implicitWidth() > title->width(),
                QStringLiteral("the fixture channel name is not wider than its label"));
        require(subtitle->implicitWidth() > subtitle->width(),
                QStringLiteral("the fixture channel description is not wider than its label"));
        return passed ? EXIT_SUCCESS : EXIT_FAILURE;
    }
    if (resizeRenderingTest) {
        if (engine.rootObjects().isEmpty())
            return WHATSAPPGO_TEST_FAILURE();
        auto *window = qobject_cast<QQuickWindow *>(engine.rootObjects().constFirst());
        if (window == nullptr)
            return WHATSAPPGO_TEST_FAILURE();
        const auto initialGeneration = window->property("_resizeRepaintGeneration").toInt();
        window->resize(window->width() - 37, window->height() - 23);
        // Waited for rather than read once after a fixed delay. The repaint
        // lands in a few milliseconds on an idle machine and later than 150 ms
        // on one busy with a serial build, and the second case failed the test
        // with no output at all, for a reason that had nothing to do with
        // whether resizing schedules a repaint.
        QTimer repaintWatch;
        repaintWatch.setInterval(25);
        QElapsedTimer waited;
        waited.start();
        QObject::connect(&repaintWatch, &QTimer::timeout, &app, [window, initialGeneration, &waited] {
            if (window->property("_resizeRepaintGeneration").toInt() > initialGeneration) {
                QCoreApplication::exit(EXIT_SUCCESS);
            } else if (waited.elapsed() > 5000) {
                qInfo().noquote() << QStringLiteral("FAIL: resizing scheduled no repaint within 5 seconds");
                QCoreApplication::exit(EXIT_FAILURE);
            }
        });
        repaintWatch.start();
        return app.exec();
    }
    if (searchNavigationTest) {
        if (engine.rootObjects().isEmpty())
            return WHATSAPPGO_TEST_FAILURE();
        auto *root = engine.rootObjects().constFirst();
        root->setProperty("activeSection", QStringLiteral("communities"));
        const bool invoked = QMetaObject::invokeMethod(root, "openChatSearch");
        QCoreApplication::processEvents();
        auto *field = root->findChild<QObject *>(QStringLiteral("chatSearchField"));
        return invoked && root->property("activeSection").toString() == QStringLiteral("chats")
                && field != nullptr && field->property("activeFocus").toBool()
            ? EXIT_SUCCESS
            : EXIT_FAILURE;
    }
    if (fileUrlTest) {
        // Every image in the interface is addressed by building a URL out of a
        // path the daemon cached. "file://" + path is right on Unix and wrong
        // on Windows, where it yields file://C:/... - C parsed as a host name -
        // and the Windows CI job showed the result: 'QML QQuickImage: Cannot
        // open: file://c/Users/runneradmin/...' for thumbnails and avatars.
        QQmlEngine probeEngine;
        QQmlComponent probeComponent(&probeEngine);
        probeComponent.setData(R"(import QtQuick
import org.whatsappgo
QtObject {
    property string posix: Theme.fileUrl("/home/user/a b.png")
    property string windows: Theme.fileUrl("C:\\Users\\user\\a.png")
    property string scheme: Theme.fileUrl("qrc:/x.png")
    property string already: Theme.fileUrl("file:///home/user/a.png")
    property string blank: Theme.fileUrl("")
    property string windowsBack: Theme.localPath("file:///C:/Users/user/a%20b.png")
    property string posixBack: Theme.localPath("file:///home/user/a%20b.png")
})", QUrl());
        const QScopedPointer<QObject> probe(probeComponent.create());
        if (probe.isNull()) {
            qWarning() << "file url probe failed:" << probeComponent.errorString();
            return WHATSAPPGO_TEST_FAILURE();
        }
        const auto expectations = QList<QPair<const char *, QString>>{
            {"posix", QStringLiteral("file:///home/user/a b.png")},
            {"windows", QStringLiteral("file:///C:/Users/user/a.png")},
            {"scheme", QStringLiteral("qrc:/x.png")},
            {"already", QStringLiteral("file:///home/user/a.png")},
            {"blank", QString()},
            {"windowsBack", QStringLiteral("C:/Users/user/a b.png")},
            {"posixBack", QStringLiteral("/home/user/a b.png")},
        };
        for (const auto &expectation : expectations) {
            const auto actual = probe->property(expectation.first).toString();
            if (actual != expectation.second) {
                qWarning("%s: expected %s, got %s", expectation.first,
                         qPrintable(expectation.second), qPrintable(actual));
                return WHATSAPPGO_TEST_FAILURE();
            }
            // Qt has to agree that the URL names the path it was built from.
            if (expectation.second.startsWith(QLatin1String("file://"))
                && QUrl(expectation.second).toLocalFile().isEmpty()) {
                return WHATSAPPGO_TEST_FAILURE();
            }
        }

        // A link in a message was written by somebody else. xdg-open dispatches
        // by scheme and a desktop can register a handler for almost anything,
        // so only the schemes a conversation legitimately carries are followed.
        // A refused address must not reach the desktop at all.
        for (const auto &refused : {
                 QStringLiteral("file:///etc/passwd"),
                 QStringLiteral("ssh://someone@example.com"),
                 QStringLiteral("javascript:alert(1)"),
                 QStringLiteral("smb://example.com/share"),
                 QStringLiteral("steam://run/1"),
                 QStringLiteral("/etc/passwd"),
                 QStringLiteral("example.com"),
                 QString(),
             }) {
            if (backend.openExternally(refused)) {
                qWarning().noquote() << QStringLiteral("a link with a scheme this client does not follow was opened: %1")
                                            .arg(refused);
                return WHATSAPPGO_TEST_FAILURE();
            }
        }
        // Whether the browser actually starts depends on the desktop, so the
        // addresses a conversation does carry are only checked for acceptance.
        for (const auto &accepted : {
                 QStringLiteral("https://example.com/path?q=1"),
                 QStringLiteral("http://example.com"),
                 QStringLiteral("mailto:someone@example.com"),
                 QStringLiteral("tel:+15551234567"),
                 QStringLiteral("geo:32.08,34.78"),
             }) {
            const QUrl parsed(accepted, QUrl::StrictMode);
            if (!parsed.isValid() || parsed.isRelative()) {
                qWarning().noquote() << QStringLiteral("a web address was rejected before it reached the desktop: %1")
                                            .arg(accepted);
                return WHATSAPPGO_TEST_FAILURE();
            }
        }
        return EXIT_SUCCESS;
    }

    if (styleDetectionTest) {
        // The Fedora CI container has no qqc2-desktop-style, which is how the
        // unconditional setStyle call was found: every window-opening test
        // failed with 'module "org.kde.desktop" is not installed'.
        QTemporaryDir importRoot;
        if (!importRoot.isValid())
            return WHATSAPPGO_TEST_FAILURE();
        const QStringList roots{importRoot.path()};
        if (styleModuleInstalled(QStringLiteral("org.kde.desktop"), roots))
            return WHATSAPPGO_TEST_FAILURE();
        if (!QDir(importRoot.path()).mkpath(QStringLiteral("org/kde/desktop")))
            return WHATSAPPGO_TEST_FAILURE();
        QFile qmldir(QDir(importRoot.path()).filePath(QStringLiteral("org/kde/desktop/qmldir")));
        if (!qmldir.open(QIODevice::WriteOnly))
            return WHATSAPPGO_TEST_FAILURE();
        qmldir.write("module org.kde.desktop\n");
        qmldir.close();
        if (!styleModuleInstalled(QStringLiteral("org.kde.desktop"), roots))
            return WHATSAPPGO_TEST_FAILURE();
        // A module directory without a qmldir is not an importable module.
        if (styleModuleInstalled(QStringLiteral("org.kde.plasma"), roots))
            return WHATSAPPGO_TEST_FAILURE();
        // A style named in the environment: Plasma Mobile names
        // org.kde.breeze, which an AppImage does not carry. Qt's own styles
        // are modules under QtQuick.Controls; a path is left to Qt.
        if (quickStyleAvailable(QStringLiteral("org.kde.breeze"), roots)
                || !quickStyleAvailable(QStringLiteral("org.kde.desktop"), roots)
                || quickStyleAvailable(QStringLiteral("Fusion"), roots)
                || !quickStyleAvailable(QStringLiteral("/opt/styles/Custom"), roots))
            return WHATSAPPGO_TEST_FAILURE();
        if (!QDir(importRoot.path()).mkpath(QStringLiteral("QtQuick/Controls/Fusion")))
            return WHATSAPPGO_TEST_FAILURE();
        QFile fusion(QDir(importRoot.path()).filePath(QStringLiteral("QtQuick/Controls/Fusion/qmldir")));
        if (!fusion.open(QIODevice::WriteOnly))
            return WHATSAPPGO_TEST_FAILURE();
        fusion.write("module QtQuick.Controls.Fusion\n");
        fusion.close();
        if (!quickStyleAvailable(QStringLiteral("Fusion"), roots))
            return WHATSAPPGO_TEST_FAILURE();
        return EXIT_SUCCESS;
    }

    if (bundledFontTest) {
        // The interface is measured against WhatsApp Web in Roboto. If the
        // bundled faces stop being packaged the application keeps running and
        // silently draws in whatever the system offers, which is exactly the
        // regression that is hard to notice in review.
        const auto families = QFontDatabase::families();
        const bool robotoPresent = families.contains(QStringLiteral("Roboto"));
        const auto resolved = QFontInfo(QGuiApplication::font()).family();
        const auto styles = QFontDatabase::styles(QStringLiteral("Roboto"));

        // A sample per bundled script. `QFontMetrics::inFont` asks whether the
        // resolved font can actually draw the character, so a font that is
        // packaged but never reached still fails here.
        const QList<QPair<QString, QChar>> scriptSamples{
            {QStringLiteral("Hebrew"), QChar(0x05D0)},      {QStringLiteral("Arabic"), QChar(0x0627)},
            {QStringLiteral("Devanagari"), QChar(0x0915)},  {QStringLiteral("Bengali"), QChar(0x0995)},
            {QStringLiteral("Tamil"), QChar(0x0B95)},       {QStringLiteral("Telugu"), QChar(0x0C15)},
            {QStringLiteral("Kannada"), QChar(0x0C95)},     {QStringLiteral("Malayalam"), QChar(0x0D15)},
            {QStringLiteral("Gujarati"), QChar(0x0A95)},    {QStringLiteral("Gurmukhi"), QChar(0x0A15)},
            {QStringLiteral("Oriya"), QChar(0x0B15)},       {QStringLiteral("Sinhala"), QChar(0x0D9A)},
            {QStringLiteral("Thai"), QChar(0x0E01)},        {QStringLiteral("Lao"), QChar(0x0E81)},
            {QStringLiteral("Khmer"), QChar(0x1780)},       {QStringLiteral("Myanmar"), QChar(0x1000)},
            {QStringLiteral("Ethiopic"), QChar(0x1200)},    {QStringLiteral("Armenian"), QChar(0x0531)},
            {QStringLiteral("Georgian"), QChar(0x10D0)},    {QStringLiteral("Thaana"), QChar(0x0780)},
            {QStringLiteral("Cherokee"), QChar(0x13A0)},    {QStringLiteral("Syriac"), QChar(0x0710)},
            {QStringLiteral("Mongolian"), QChar(0x1820)},
            // CJK: a Han ideograph, Japanese kana, and Hangul all come from the
            // one bundled collection, so each is checked separately.
            {QStringLiteral("Han"), QChar(0x4E2D)},         {QStringLiteral("Kana"), QChar(0x3042)},
            {QStringLiteral("Hangul"), QChar(0xAC00)},
        };
        QStringList uncovered;
        for (const auto &[script, sample] : scriptSamples) {
            QFont probe = QGuiApplication::font();
            if (!QFontMetrics(probe).inFont(sample))
                uncovered.append(script);
        }
        // Linux bundles its emoji face: a machine without one drew every emoji
        // as a box. It must draw an emoji, and it must not be one of the
        // interface's text families - it has digits of its own for keycaps.
        bool emojiBundled = true;
#if defined(Q_OS_LINUX)
        const QString emojiFamily = QStringLiteral("WhatsAppGo Emoji");
        QFont emojiProbe(emojiFamily);
        emojiBundled = families.contains(emojiFamily)
            && QFontInfo(emojiProbe).family() == emojiFamily
            && QFontMetrics(emojiProbe).inFontUcs4(0x1F600)
            && !QGuiApplication::font().families().contains(emojiFamily);
#endif
        qInfo().noquote() << QStringLiteral("bundled font: present=%1 resolved=%2 styles=%3 scripts=%4/%5 uncovered=%6 emoji=%7")
                                 .arg(robotoPresent).arg(resolved).arg(styles.join(QLatin1Char(',')))
                                 .arg(scriptSamples.size() - uncovered.size()).arg(scriptSamples.size())
                                 .arg(uncovered.isEmpty() ? QStringLiteral("none") : uncovered.join(QLatin1Char(',')))
                                 .arg(emojiBundled);
        return robotoPresent && resolved == QStringLiteral("Roboto") && styles.size() >= 3
                && uncovered.isEmpty() && emojiBundled
            ? EXIT_SUCCESS
            : EXIT_FAILURE;
    }
    if (interactiveMethodsTest) {
        // FeatureRequest.run() hands the method to RpcClient, which drops any
        // method not on its list and says nothing: no request, no error, no
        // sign at all. message.answer_prompt was missing from that list, so a
        // question drew its answers, the press reached the client, and
        // pressing did nothing whatever. Nothing had held the two sides
        // together, so this does: every method the QML asks for has to be one
        // the client will actually send.
        QStringList requested;
        QDirIterator qml(QStringLiteral(":/qt/qml/org/whatsappgo/qml"), QStringList{QStringLiteral("*.qml")},
                         QDir::Files, QDirIterator::Subdirectories);
        static const QRegularExpression asked(QStringLiteral("\\.run\\(\\s*\"([^\"]+)\""));
        while (qml.hasNext()) {
            QFile file(qml.next());
            if (!file.open(QIODevice::ReadOnly))
                return WHATSAPPGO_TEST_FAILURE();
            const auto source = QString::fromUtf8(file.readAll());
            auto matches = asked.globalMatch(source);
            while (matches.hasNext())
                requested << matches.next().captured(1);
        }
        requested.removeDuplicates();
        requested.sort();
        // An empty list would pass this test while proving nothing, which is
        // the one result it must not report as success.
        if (requested.size() < 5) {
            qInfo().noquote() << QStringLiteral("FAIL: only %1 interactive methods found in the QML; the search is broken")
                                     .arg(requested.size());
            return WHATSAPPGO_TEST_FAILURE();
        }
        bool allSendable = true;
        for (const auto &method : std::as_const(requested)) {
            if (!RpcClient::supportsInteractiveFeature(method)) {
                qInfo().noquote() << QStringLiteral("FAIL: the interface asks for %1, which the client drops without a word")
                                         .arg(method);
                allSendable = false;
            }
        }
        if (!allSendable)
            return WHATSAPPGO_TEST_FAILURE();
        qInfo().noquote() << QStringLiteral("%1 interactive methods, all sendable: %2")
                                 .arg(requested.size()).arg(requested.join(QStringLiteral(", ")));
        return EXIT_SUCCESS;
    }
    if (promptChoicesTest) {
        // A question somebody else asked with tappable answers. The phone drew
        // one of these on 2026-10-21 and this client showed nothing at all,
        // because the daemon never mapped the shape; now that it does, the
        // bubble has to draw the answers and say which one was pressed.
        QQmlComponent component(&engine);
        component.setData(R"QML(
            import QtQuick
            import QtQuick.Controls
            import org.whatsappgo
            ApplicationWindow {
                id: harness
                width: 900
                height: 700
                visible: true
                property var askedMessage
                property var ownMessage
                property var plainMessage
                property string pressedMessage: ""
                property string pressedChoice: ""
                MessageDelegate {
                    objectName: "askedDelegate"
                    width: 800
                    modelData: harness.askedMessage
                    onPromptAnswered: (messageId, choiceId) => {
                        harness.pressedMessage = messageId; harness.pressedChoice = choiceId
                    }
                }
                MessageDelegate {
                    objectName: "ownDelegate"
                    width: 800
                    y: 220
                    modelData: harness.ownMessage
                    onPromptAnswered: (messageId, choiceId) => {
                        harness.pressedMessage = "own:" + messageId; harness.pressedChoice = choiceId
                    }
                }
                MessageDelegate {
                    objectName: "plainDelegate"
                    width: 800
                    y: 440
                    modelData: harness.plainMessage
                }
            }
        )QML", QUrl(QStringLiteral("qrc:/prompt-choices-test.qml")));
        const QVariantMap prompt{
            {QStringLiteral("footer"), QStringLiteral("from the agent")},
            {QStringLiteral("choices"), QVariantList{
                QVariantMap{{QStringLiteral("id"), QStringLiteral("yes")},
                            {QStringLiteral("title"), QStringLiteral("Approve")}},
                QVariantMap{{QStringLiteral("id"), QStringLiteral("no")},
                            {QStringLiteral("title"), QStringLiteral("Cancel")},
                            {QStringLiteral("description"), QStringLiteral("nothing happens")}},
            }},
        };
        const QVariantMap asked{
            {QStringLiteral("id"), QStringLiteral("question-1")},
            {QStringLiteral("kind"), QStringLiteral("text")},
            {QStringLiteral("body"), QStringLiteral("Approve?")},
            {QStringLiteral("from_me"), false},
            {QStringLiteral("timestamp"), QDateTime::currentMSecsSinceEpoch()},
            {QStringLiteral("prompt"), prompt},
        };
        QVariantMap own = asked;
        own[QStringLiteral("id")] = QStringLiteral("question-2");
        own[QStringLiteral("from_me")] = true;
        const QVariantMap plain{
            {QStringLiteral("id"), QStringLiteral("plain-1")},
            {QStringLiteral("kind"), QStringLiteral("text")},
            {QStringLiteral("body"), QStringLiteral("just a message")},
            {QStringLiteral("from_me"), false},
            {QStringLiteral("timestamp"), QDateTime::currentMSecsSinceEpoch()},
        };
        std::unique_ptr<QObject> harness(component.create());
        if (!harness) {
            qWarning().noquote() << component.errorString();
            return WHATSAPPGO_TEST_FAILURE();
        }
        harness->setProperty("askedMessage", asked);
        harness->setProperty("ownMessage", own);
        harness->setProperty("plainMessage", plain);
        QCoreApplication::processEvents();

        auto *window = qobject_cast<QQuickWindow *>(harness.get());
        if (!window)
            return WHATSAPPGO_TEST_FAILURE();
        const auto collect = [](auto &&self, QQuickItem *parent, const QString &name,
                                QList<QQuickItem *> &found) -> void {
            if (parent == nullptr)
                return;
            if (parent->objectName() == name)
                found.append(parent);
            for (auto *child : parent->childItems())
                self(self, child, name, found);
        };
        const auto within = [&](const QString &delegateName, const QString &name) {
            QList<QQuickItem *> delegates;
            collect(collect, window->contentItem(), delegateName, delegates);
            QList<QQuickItem *> found;
            for (auto *delegate : delegates)
                collect(collect, delegate, name, found);
            return found;
        };

        const auto titles = within(QStringLiteral("askedDelegate"), QStringLiteral("promptChoiceTitle"));
        QStringList drawn;
        for (auto *title : titles)
            drawn << title->property("text").toString();
        const auto descriptions = within(QStringLiteral("askedDelegate"), QStringLiteral("promptChoiceDescription"));
        int shownDescriptions = 0;
        for (auto *description : descriptions) {
            if (description->property("visible").toBool())
                ++shownDescriptions;
        }
        const auto footers = within(QStringLiteral("askedDelegate"), QStringLiteral("promptFooter"));
        const bool footerShown = !footers.isEmpty() && footers.first()->property("visible").toBool()
            && footers.first()->property("text").toString() == QStringLiteral("from the agent");
        const auto plainChoices = within(QStringLiteral("plainDelegate"), QStringLiteral("promptChoiceTitle"));

        // A question this account asked is drawn but not pressable: the asker
        // is not the one being asked, and the daemon refuses it anyway.
        const auto ownAreas = within(QStringLiteral("ownDelegate"), QStringLiteral("promptChoiceArea"));
        bool ownPressable = false;
        for (auto *area : ownAreas)
            ownPressable = ownPressable || area->property("enabled").toBool();

        // Pressed the way a pointer would, not by calling the handler: a row
        // that draws but cannot be reached by a click is the failure this is
        // here to catch.
        const auto areas = within(QStringLiteral("askedDelegate"), QStringLiteral("promptChoiceArea"));
        if (areas.size() != 2) {
            qWarning().noquote() << QStringLiteral("pressable rows = %1, want 2").arg(areas.size());
            return WHATSAPPGO_TEST_FAILURE();
        }
        const auto sendMouse = [window](QEvent::Type type, const QPointF &scenePosition,
                                        Qt::MouseButton button, Qt::MouseButtons buttons) {
            QMouseEvent event(type, scenePosition, window->mapToGlobal(scenePosition.toPoint()),
                              button, buttons, Qt::NoModifier);
            QCoreApplication::sendEvent(window, &event);
            QCoreApplication::processEvents();
        };
        auto *second = areas.at(1);
        const QPointF centre = second->mapToScene(QPointF(second->width() / 2.0, second->height() / 2.0));
        sendMouse(QEvent::MouseButtonPress, centre, Qt::LeftButton, Qt::LeftButton);
        sendMouse(QEvent::MouseButtonRelease, centre, Qt::LeftButton, Qt::NoButton);
        QCoreApplication::processEvents();
        const auto pressedMessage = harness->property("pressedMessage").toString();
        const auto pressedChoice = harness->property("pressedChoice").toString();

        qInfo().noquote() << QStringLiteral("prompt: drawn=%1 descriptions=%2 footer=%3 plain=%4 ownPressable=%5 pressed=%6/%7")
                                 .arg(drawn.join(QLatin1Char(','))).arg(shownDescriptions).arg(footerShown)
                                 .arg(plainChoices.size()).arg(ownPressable).arg(pressedMessage, pressedChoice);
        return
            drawn == QStringList{QStringLiteral("Approve"), QStringLiteral("Cancel")}
            // Only the choice that carries one shows a description.
            && shownDescriptions == 1
            && footerShown
            // An ordinary message grows no controls.
            && plainChoices.isEmpty()
            && !ownPressable
            // The press names the question and the choice, which is what the
            // daemon needs to check one against the other.
            && pressedMessage == QStringLiteral("question-1")
            && pressedChoice == QStringLiteral("no")
            ? EXIT_SUCCESS
            : EXIT_FAILURE;
    }
    if (messageHistoryTest) {
        // A corrected message and a deleted one both have a past. The menu has
        // to offer it in each case, and the dialog has to read as a sequence:
        // what the message said first, what replaced it, and what stands now -
        // which for a deleted message is the tombstone, its text surviving only
        // in the versions above it.
        QQmlComponent component(&engine);
        component.setData(R"QML(
            import QtQuick
            import QtQuick.Controls
            import org.whatsappgo
            ApplicationWindow {
                id: harness
                width: 900
                height: 700
                visible: true
                property var editedMessage
                property var deletedMessage
                property var plainMessage
                property string requestedId: ""
                MessageDelegate {
                    objectName: "editedHistoryDelegate"
                    width: 800
                    modelData: harness.editedMessage
                    onHistoryRequested: message => harness.requestedId = String(message.id || "")
                }
                MessageDelegate {
                    objectName: "deletedHistoryDelegate"
                    width: 800
                    y: 160
                    modelData: harness.deletedMessage
                    onHistoryRequested: message => harness.requestedId = String(message.id || "")
                }
                MessageDelegate {
                    objectName: "plainHistoryDelegate"
                    width: 800
                    y: 320
                    modelData: harness.plainMessage
                }
                MessageHistoryDialog {
                    objectName: "historyDialogHarness"
                }
            }
        )QML", QUrl(QStringLiteral("qrc:/message-history-test.qml")));
        const QVariantMap editedMessage{
            {QStringLiteral("id"), QStringLiteral("edited-message")},
            {QStringLiteral("kind"), QStringLiteral("text")},
            {QStringLiteral("body"), QStringLiteral("what it says now")},
            {QStringLiteral("from_me"), true},
            {QStringLiteral("timestamp"), 1000},
            {QStringLiteral("status"), QStringLiteral("received")},
            {QStringLiteral("edited"), true},
        };
        const QVariantMap deletedMessage{
            {QStringLiteral("id"), QStringLiteral("deleted-message")},
            {QStringLiteral("kind"), QStringLiteral("revoked")},
            {QStringLiteral("body"), QString()},
            {QStringLiteral("from_me"), false},
            {QStringLiteral("timestamp"), 1000},
            {QStringLiteral("status"), QStringLiteral("received")},
            {QStringLiteral("revoked"), true},
        };
        const QVariantMap plainMessage{
            {QStringLiteral("id"), QStringLiteral("plain-message")},
            {QStringLiteral("kind"), QStringLiteral("text")},
            {QStringLiteral("body"), QStringLiteral("never touched")},
            {QStringLiteral("from_me"), false},
            {QStringLiteral("timestamp"), 1000},
            {QStringLiteral("status"), QStringLiteral("received")},
        };
        std::unique_ptr<QObject> harness(component.createWithInitialProperties({
            {QStringLiteral("editedMessage"), editedMessage},
            {QStringLiteral("deletedMessage"), deletedMessage},
            {QStringLiteral("plainMessage"), plainMessage},
        }));
        if (!harness) {
            qWarning().noquote() << component.errorString();
            return WHATSAPPGO_TEST_FAILURE();
        }
        QCoreApplication::processEvents();
        // The menu builds its actions when it is opened, not while the bubble
        // sits idle, so each delegate is asked for its menu first.
        const auto historyActionOf = [](QObject *delegate) -> QObject * {
            auto *button = qobject_cast<QQuickItem *>(
                delegate->findChild<QObject *>(QStringLiteral("messageMenuButton")));
            if (button == nullptr || !QMetaObject::invokeMethod(button, "click"))
                return nullptr;
            QCoreApplication::processEvents();
            return delegate->findChild<QObject *>(QStringLiteral("messageHistoryAction"));
        };
        auto *editedDelegate = harness->findChild<QObject *>(QStringLiteral("editedHistoryDelegate"));
        auto *deletedDelegate = harness->findChild<QObject *>(QStringLiteral("deletedHistoryDelegate"));
        auto *plainDelegate = harness->findChild<QObject *>(QStringLiteral("plainHistoryDelegate"));
        if (editedDelegate == nullptr || deletedDelegate == nullptr || plainDelegate == nullptr)
            return WHATSAPPGO_TEST_FAILURE();
        // WhatsApp's app and Web both write "Edited" before the time.
        {
            auto *mark = editedDelegate->findChild<QQuickItem *>(QStringLiteral("editedMark"));
            const QString desktopWord = mark ? mark->property("text").toString() : QString();
            editedDelegate->setProperty("touchFirst", true);
            QCoreApplication::processEvents();
            const QString phoneWord = mark ? mark->property("text").toString() : QString();
            editedDelegate->setProperty("touchFirst", false);
            QCoreApplication::processEvents();
            if (!mark || !mark->isVisible() || desktopWord != QStringLiteral("Edited") || phoneWord != QStringLiteral("Edited")) {
                qWarning() << "the edited mark reads" << desktopWord << "on a desktop and" << phoneWord << "on a phone";
                return WHATSAPPGO_TEST_FAILURE();
            }
        }
        // A deleted message says so, as in WhatsApp's apps, in the sender's
        // words or the reader's; it showed "Unsupported message".
        {
            auto *deletedBody = deletedDelegate->findChild<QQuickItem *>(QStringLiteral("messageBodyText"));
            const auto deletedText = [&] { return deletedBody ? deletedBody->property("plainText").toString() : QString(); };
            const bool readerWords = deletedBody && deletedBody->isVisible()
                && deletedText() == QStringLiteral("This message was deleted");
            auto ownDeleted = deletedMessage;
            ownDeleted.insert(QStringLiteral("from_me"), true);
            deletedDelegate->setProperty("modelData", ownDeleted);
            QCoreApplication::processEvents();
            const bool senderWords = deletedBody && deletedBody->isVisible()
                && deletedText() == QStringLiteral("You deleted this message");
            // Without the ticks it had before it was deleted.
            auto *deletedTicks = deletedDelegate->findChild<QQuickItem *>(QStringLiteral("readReceipt"));
            const bool tickless = deletedTicks && !deletedTicks->isVisible();
            deletedDelegate->setProperty("modelData", deletedMessage);
            QCoreApplication::processEvents();
            bool unsupportedShown = false;
            for (auto *label : deletedDelegate->findChildren<QQuickItem *>()) {
                if (label->property("text").toString() == QStringLiteral("Unsupported message") && label->isVisible())
                    unsupportedShown = true;
            }
            // WhatsApp's no-entry mark sits before the words, not over them.
            auto *icon = deletedDelegate->findChild<QQuickItem *>(QStringLiteral("deletedMessageIcon"));
            auto *deletedEditor = deletedBody ? deletedBody->findChild<QQuickItem *>(QStringLiteral("messageBody")) : nullptr;
            const bool marked = icon && icon->isVisible() && deletedEditor
                && deletedEditor->property("leftPadding").toReal() >= icon->x() + icon->width();
            auto *plainIcon = plainDelegate->findChild<QQuickItem *>(QStringLiteral("deletedMessageIcon"));
            const bool plainUnmarked = !plainIcon || !plainIcon->isVisible();
            if (!readerWords || !senderWords || !tickless || unsupportedShown || !marked || !plainUnmarked) {
                qWarning() << "a deleted message: reader's words" << readerWords << "sender's words" << senderWords
                           << "ticks hidden" << tickless
                           << "shown as unsupported" << unsupportedShown << "marked" << marked
                           << "an ordinary message unmarked" << plainUnmarked << deletedText();
                return WHATSAPPGO_TEST_FAILURE();
            }
        }
        auto *editedAction = historyActionOf(editedDelegate);
        const bool offeredOnEdited = editedAction != nullptr && editedAction->property("visible").toBool();
        const bool editedAsked = editedAction != nullptr && QMetaObject::invokeMethod(editedAction, "click");
        QCoreApplication::processEvents();
        const auto editedRequested = harness->property("requestedId").toString();
        harness->setProperty("requestedId", QString());
        auto *deletedAction = historyActionOf(deletedDelegate);
        const bool offeredOnDeleted = deletedAction != nullptr && deletedAction->property("visible").toBool();
        const bool deletedAsked = deletedAction != nullptr && QMetaObject::invokeMethod(deletedAction, "click");
        QCoreApplication::processEvents();
        const auto deletedRequested = harness->property("requestedId").toString();
        auto *plainAction = historyActionOf(plainDelegate);
        const bool hiddenOnPlain = plainAction != nullptr && !plainAction->property("visible").toBool();

        auto *dialog = harness->findChild<QObject *>(QStringLiteral("historyDialogHarness"));
        if (dialog == nullptr)
            return WHATSAPPGO_TEST_FAILURE();
        const QVariantList corrections{
            QVariantMap{{QStringLiteral("revision"), 0},
                        {QStringLiteral("body"), QStringLiteral("what it said first")},
                        {QStringLiteral("recorded_at"), 2000},
                        {QStringLiteral("reason"), QStringLiteral("edited")}},
            QVariantMap{{QStringLiteral("revision"), 1},
                        {QStringLiteral("body"), QStringLiteral("what it said next")},
                        {QStringLiteral("recorded_at"), 3000},
                        {QStringLiteral("reason"), QStringLiteral("edited")}},
        };
        dialog->setProperty("message", editedMessage);
        dialog->setProperty("revisions", corrections);
        const bool dialogOpened = QMetaObject::invokeMethod(dialog, "open");
        QCoreApplication::processEvents();
        const auto editedEntries = dialog->property("entries").toList();
        auto *list = dialog->findChild<QObject *>(QStringLiteral("messageHistoryList"));
        const int listedVersions = list != nullptr ? list->property("count").toInt() : -1;
        dialog->setProperty("message", deletedMessage);
        dialog->setProperty("revisions", QVariantList{
            QVariantMap{{QStringLiteral("revision"), 0},
                        {QStringLiteral("body"), QStringLiteral("the text that was deleted")},
                        {QStringLiteral("recorded_at"), 5000},
                        {QStringLiteral("reason"), QStringLiteral("deleted")}},
        });
        QCoreApplication::processEvents();
        const auto deletedEntries = dialog->property("entries").toList();
        // A message corrected before versions were kept has none stored. What
        // stands is still not what was first written, so it must not be called
        // the original.
        dialog->setProperty("message", editedMessage);
        dialog->setProperty("revisions", QVariantList{});
        QCoreApplication::processEvents();
        const auto unkeptEntries = dialog->property("entries").toList();
        const auto entryAt = [](const QVariantList &entries, int index) {
            return index >= 0 && index < entries.size() ? entries.at(index).toMap() : QVariantMap{};
        };
        const auto original = entryAt(editedEntries, 0);
        const auto correction = entryAt(editedEntries, 1);
        const auto current = entryAt(editedEntries, 2);
        const auto deletedOriginal = entryAt(deletedEntries, 0);
        const auto tombstone = entryAt(deletedEntries, 1);
        qInfo().noquote() << QStringLiteral("message history: edited=%1/%2 deleted=%3/%4 plainHidden=%5 listed=%6 entries=%7,%8")
                                 .arg(offeredOnEdited).arg(editedRequested)
                                 .arg(offeredOnDeleted).arg(deletedRequested)
                                 .arg(hiddenOnPlain).arg(listedVersions)
                                 .arg(editedEntries.size()).arg(deletedEntries.size());
        return offeredOnEdited && editedAsked
                && editedRequested == QStringLiteral("edited-message")
                && offeredOnDeleted && deletedAsked
                && deletedRequested == QStringLiteral("deleted-message")
                && hiddenOnPlain && dialogOpened
                // Three versions: what was written, what replaced it, what stands.
                && editedEntries.size() == 3 && listedVersions == 3
                && original.value(QStringLiteral("label")).toString() == QStringLiteral("Original")
                && original.value(QStringLiteral("body")).toString() == QStringLiteral("what it said first")
                && original.value(QStringLiteral("at")).toLongLong() == 1000
                && correction.value(QStringLiteral("label")).toString() == QStringLiteral("Edited")
                && correction.value(QStringLiteral("body")).toString() == QStringLiteral("what it said next")
                && correction.value(QStringLiteral("at")).toLongLong() == 2000
                && current.value(QStringLiteral("label")).toString() == QStringLiteral("Current")
                && current.value(QStringLiteral("body")).toString() == QStringLiteral("what it says now")
                && current.value(QStringLiteral("at")).toLongLong() == 3000
                // A deleted message keeps its text here and nowhere else.
                && deletedEntries.size() == 2
                && deletedOriginal.value(QStringLiteral("body")).toString() == QStringLiteral("the text that was deleted")
                && deletedOriginal.value(QStringLiteral("at")).toLongLong() == 1000
                && tombstone.value(QStringLiteral("label")).toString() == QStringLiteral("Deleted")
                && tombstone.value(QStringLiteral("deleted")).toBool()
                && tombstone.value(QStringLiteral("at")).toLongLong() == 5000
                && unkeptEntries.size() == 1
                && entryAt(unkeptEntries, 0).value(QStringLiteral("label")).toString() == QStringLiteral("Current")
            ? EXIT_SUCCESS
            : EXIT_FAILURE;
    }

    if (messageReceiptsTest) {
        // A message sent to a group says who has it and who read it, one
        // member at a time, the way the phone's Message info does: each member
        // once, under the furthest they got, newest first, with a count of the
        // members still to come.
        QQmlComponent component(&engine);
        component.setData(R"QML(
            import QtQuick
            import QtQuick.Controls
            import org.whatsappgo
            ApplicationWindow {
                width: 600
                height: 900
                visible: true
                MessageInfoDrawer {
                    objectName: "receiptsDrawer"
                    anchors.top: parent.top
                    anchors.bottom: parent.bottom
                    anchors.right: parent.right
                }
            }
        )QML", QUrl(QStringLiteral("qrc:/message-receipts-test.qml")));
        std::unique_ptr<QObject> harness(component.create());
        if (!harness) {
            qWarning().noquote() << component.errorString();
            return WHATSAPPGO_TEST_FAILURE();
        }
        auto *drawer = harness->findChild<QObject *>(QStringLiteral("receiptsDrawer"));
        if (drawer == nullptr)
            return WHATSAPPGO_TEST_FAILURE();
        // Shown from the start, as in the window: Qt picks the edge a Hebrew
        // name sits on as it first lays the row out, which a hidden drawer
        // does not do.
        drawer->setProperty("visible", true);
        const auto group = QStringLiteral("120363000000000000@g.us");
        const auto receipt = [](const QString &jid, qint64 delivered, qint64 read, qint64 played) {
            return QVariantMap{{QStringLiteral("jid"), jid}, {QStringLiteral("delivered_at"), delivered},
                               {QStringLiteral("read_at"), read}, {QStringLiteral("played_at"), played}};
        };
        drawer->setProperty("chatJid", group);
        drawer->setProperty("members", QVariantList{
            QVariantMap{{QStringLiteral("jid"), QStringLiteral("me@lid")}, {QStringLiteral("is_self"), true}},
            QVariantMap{{QStringLiteral("jid"), QStringLiteral("alice@lid")}, {QStringLiteral("name"), QStringLiteral("Alice")},
                        {QStringLiteral("aliases"), QStringList{QStringLiteral("15550000001@s.whatsapp.net")}}},
            // Somebody else picks this name; markup in it is text.
            QVariantMap{{QStringLiteral("jid"), QStringLiteral("bob@lid")},
                        {QStringLiteral("name"), QStringLiteral("<img src=\"https://example.invalid/x.png\">Bob")}},
            QVariantMap{{QStringLiteral("jid"), QStringLiteral("carol@lid")}, {QStringLiteral("phone"), QStringLiteral("15550000003")}},
            // A Hebrew name, which Qt would push to the far edge on its own.
            QVariantMap{{QStringLiteral("jid"), QStringLiteral("dave@lid")}, {QStringLiteral("name"), QStringLiteral("\u05D3\u05D5\u05D3")}},
        });
        drawer->setProperty("message", QVariantMap{
            {QStringLiteral("id"), QStringLiteral("sent-1")}, {QStringLiteral("kind"), QStringLiteral("text")},
            {QStringLiteral("body"), QStringLiteral("hello")}, {QStringLiteral("from_me"), true},
            {QStringLiteral("timestamp"), 1000}, {QStringLiteral("status"), QStringLiteral("read")}});
        drawer->setProperty("receipts", QVariantList{
            // Alice's receipt came under her phone number; the roster knows it.
            receipt(QStringLiteral("15550000001@s.whatsapp.net"), 2000, 4000, 0),
            receipt(QStringLiteral("bob@lid"), 2500, 5000, 0),
            receipt(QStringLiteral("carol@lid"), 3000, 0, 0),
            // This account is in the roster too, and is nobody to list.
            receipt(QStringLiteral("me@lid"), 1500, 1500, 0),
        });
        QCoreApplication::processEvents();
        const auto sectionAt = [](const QVariantList &sections, int index) {
            return index >= 0 && index < sections.size() ? sections.at(index).toMap() : QVariantMap{};
        };
        const auto keysOf = [](const QVariantMap &section) {
            QStringList keys;
            for (const auto &person : section.value(QStringLiteral("people")).toList())
                keys.append(person.toMap().value(QStringLiteral("key")).toString());
            return keys.join(QLatin1Char(','));
        };
        const auto textSections = drawer->property("receiptSections").toList();
        const auto readBy = sectionAt(textSections, 0);
        const auto deliveredTo = sectionAt(textSections, 1);
        // Repeater rows hang off the item tree, not the object tree.
        const auto findItem = [](auto &&self, QQuickItem *parent, const QString &name) -> QQuickItem * {
            if (parent == nullptr || parent->objectName() == name)
                return parent;
            for (auto *child : parent->childItems())
                if (auto *found = self(self, child, name))
                    return found;
            return nullptr;
        };
        auto *drawerItem = qobject_cast<QQuickItem *>(drawer);
        const auto itemNamed = [&](const QString &name) { return findItem(findItem, drawerItem, name); };
        const auto nameOf = [&](const QString &key) {
            auto *row = itemNamed(QStringLiteral("messageInfoReceipt_") + key);
            return row ? row->property("name").toString() : QStringLiteral("missing");
        };
        auto *readRemaining = itemNamed(QStringLiteral("messageInfoRemaining_read"));
        const auto aliceName = nameOf(QStringLiteral("alice@lid"));
        const auto carolName = nameOf(QStringLiteral("carol@lid"));
        const bool selfListed = itemNamed(QStringLiteral("messageInfoReceipt_me@lid")) != nullptr;
        auto *bobLabel = itemNamed(QStringLiteral("messageInfoReceiptName_bob@lid"));
        const bool bobPlain = bobLabel != nullptr
            && bobLabel->property("textFormat").toInt() == Qt::PlainText
            && bobLabel->property("text").toString().startsWith(QStringLiteral("<img"));
        const auto remainingText = readRemaining ? readRemaining->property("text").toString() : QString();
        // "2 remaining" opens into who they are: everybody in the group but
        // this account who has not read it, in the group's own order.
        const auto waitingOf = [](const QVariantMap &section) {
            QStringList keys;
            for (const auto &person : section.value(QStringLiteral("waiting")).toList())
                keys.append(person.toMap().value(QStringLiteral("key")).toString());
            return keys.join(QLatin1Char(','));
        };
        auto *readToggle = itemNamed(QStringLiteral("messageInfoRemainingToggle_read"));
        const bool toggled = readToggle != nullptr && QMetaObject::invokeMethod(readToggle, "click");
        QCoreApplication::processEvents();
        if (auto *window = qobject_cast<QQuickWindow *>(harness.get()))
            window->grabWindow();
        const bool carolWaiting = itemNamed(QStringLiteral("messageInfoWaiting_read_carol@lid")) != nullptr;
        const bool daveWaiting = itemNamed(QStringLiteral("messageInfoWaiting_read_dave@lid")) != nullptr;
        const bool readerWaiting = itemNamed(QStringLiteral("messageInfoWaiting_read_alice@lid")) != nullptr
            || itemNamed(QStringLiteral("messageInfoWaiting_read_me@lid")) != nullptr;
        auto *daveLabel = itemNamed(QStringLiteral("messageInfoWaitingName_dave@lid"));
        const bool daveBesidePicture = daveLabel != nullptr
            && daveLabel->property("effectiveHorizontalAlignment").toInt() == Qt::AlignLeft
            && daveLabel->property("text").toString() == QStringLiteral("\u05D3\u05D5\u05D3");
        // --screenshot keeps a picture of the open drawer to compare with the phone.
        if (!screenshotPath.isEmpty()) {
            drawer->setProperty("opened", true);
            QCoreApplication::processEvents();
            auto *window = qobject_cast<QQuickWindow *>(harness.get());
            if (window == nullptr || !window->grabWindow().save(screenshotPath))
                return WHATSAPPGO_TEST_FAILURE();
            drawer->setProperty("opened", false);
        }
        const bool foldClicked = readToggle != nullptr && QMetaObject::invokeMethod(readToggle, "click");
        QCoreApplication::processEvents();
        const bool foldedAgain = foldClicked
            && itemNamed(QStringLiteral("messageInfoWaiting_read_dave@lid")) == nullptr;

        // A voice note adds who played it; a member who played it is not
        // listed again under read.
        drawer->setProperty("message", QVariantMap{
            {QStringLiteral("id"), QStringLiteral("voice-1")}, {QStringLiteral("kind"), QStringLiteral("audio")},
            {QStringLiteral("from_me"), true}, {QStringLiteral("timestamp"), 1000}, {QStringLiteral("status"), QStringLiteral("read")}});
        drawer->setProperty("receipts", QVariantList{
            receipt(QStringLiteral("bob@lid"), 2500, 5000, 6000),
            receipt(QStringLiteral("alice@lid"), 2000, 4000, 0),
        });
        QCoreApplication::processEvents();
        const auto voiceSections = drawer->property("receiptSections").toList();

        // Opening asks for the list, and a receipt for this message asks again.
        const int before = drawer->property("serial").toInt();
        drawer->setProperty("opened", true);
        QCoreApplication::processEvents();
        const int afterOpen = drawer->property("serial").toInt();
        emit backend.messageReceiptReported(group, QStringList{QStringLiteral("voice-1")});
        emit backend.messageReceiptReported(group, QStringList{QStringLiteral("another")});
        emit backend.messageReceiptReported(QStringLiteral("15550000009@s.whatsapp.net"), QStringList{QStringLiteral("voice-1")});
        QCoreApplication::processEvents();
        const int afterReceipts = drawer->property("serial").toInt();

        // The answer lands only under the token last asked for, and a failed
        // answer leaves the list on screen. The handlers run as each signal is
        // emitted, so nothing here waits on the event loop: where a daemon is
        // reachable, as on CI, its own answer to the requests above would
        // otherwise land in between and replace the list.
        const auto token = drawer->property("loadToken").toString();
        drawer->setProperty("receipts", QVariantList{
            receipt(QStringLiteral("bob@lid"), 2500, 5000, 6000),
            receipt(QStringLiteral("alice@lid"), 2000, 4000, 0),
        });
        const QVariantList fresh{receipt(QStringLiteral("dave@lid"), 8000, 9000, 0)};
        emit backend.messageReceiptsLoaded(QStringLiteral("receipts-stale"), fresh, QString());
        emit backend.messageReceiptsLoaded(token, QVariantList{}, QStringLiteral("not connected"));
        const int keptAfterNoise = drawer->property("receipts").toList().size();
        emit backend.messageReceiptsLoaded(token, fresh, QString());
        const auto loadedSections = drawer->property("receiptSections").toList();
        QString loadedRead;
        for (const auto &entry : loadedSections)
            if (entry.toMap().value(QStringLiteral("kind")).toString() == QStringLiteral("read"))
                loadedRead = keysOf(entry.toMap());

        // Outside a group there is nobody to list.
        drawer->setProperty("chatJid", QStringLiteral("15550000009@s.whatsapp.net"));
        drawer->setProperty("receipts", QVariantList{receipt(QStringLiteral("15550000009@s.whatsapp.net"), 2000, 3000, 0)});
        QCoreApplication::processEvents();
        const auto directSections = drawer->property("receiptSections").toList();

        qInfo().noquote() << QStringLiteral("message receipts: text=%1 read=%2/%3 delivered=%4/%5 names=%6,%7 self=%8 '%9' voice=%10 serial=%11,%12,%13 direct=%14")
                                 .arg(textSections.size()).arg(keysOf(readBy)).arg(readBy.value(QStringLiteral("remaining")).toInt())
                                 .arg(keysOf(deliveredTo)).arg(deliveredTo.value(QStringLiteral("remaining")).toInt())
                                 .arg(aliceName, carolName).arg(selfListed).arg(remainingText)
                                 .arg(voiceSections.size()).arg(before).arg(afterOpen).arg(afterReceipts).arg(directSections.size())
                             + QStringLiteral(" plain=%1 kept=%2 loaded=%3").arg(bobPlain).arg(keptAfterNoise).arg(loadedRead)
                             + QStringLiteral(" waiting=%1/%2 shown=%3,%4,%5 hebrewLeft=%6 folded=%7")
                                   .arg(waitingOf(readBy), waitingOf(deliveredTo))
                                   .arg(carolWaiting && toggled).arg(daveWaiting).arg(readerWaiting)
                                   .arg(daveBesidePicture).arg(foldedAgain)
                             + QStringLiteral(" align=%1/%2").arg(daveLabel ? daveLabel->property("horizontalAlignment").toInt() : -1)
                                   .arg(daveLabel ? daveLabel->property("effectiveHorizontalAlignment").toInt() : -1);
        return textSections.size() == 2
                && readBy.value(QStringLiteral("kind")).toString() == QStringLiteral("read")
                && keysOf(readBy) == QStringLiteral("bob@lid,alice@lid")
                && readBy.value(QStringLiteral("remaining")).toInt() == 2
                && deliveredTo.value(QStringLiteral("kind")).toString() == QStringLiteral("delivered")
                && keysOf(deliveredTo) == QStringLiteral("carol@lid")
                && deliveredTo.value(QStringLiteral("remaining")).toInt() == 1
                && aliceName == QStringLiteral("Alice") && carolName == QStringLiteral("+15550000003")
                && !selfListed && remainingText == QStringLiteral("2 remaining")
                && voiceSections.size() == 3
                && sectionAt(voiceSections, 0).value(QStringLiteral("kind")).toString() == QStringLiteral("played")
                && keysOf(sectionAt(voiceSections, 0)) == QStringLiteral("bob@lid")
                && keysOf(sectionAt(voiceSections, 1)) == QStringLiteral("alice@lid")
                && afterOpen == before + 1 && afterReceipts == afterOpen + 1
                && bobPlain && !token.isEmpty() && keptAfterNoise == 2
                && waitingOf(readBy) == QStringLiteral("carol@lid,dave@lid")
                && waitingOf(deliveredTo) == QStringLiteral("dave@lid")
                && toggled && carolWaiting && daveWaiting && !readerWaiting
                && daveBesidePicture && foldedAgain
                && loadedRead == QStringLiteral("dave@lid")
                && directSections.isEmpty()
            ? EXIT_SUCCESS
            : EXIT_FAILURE;
    }
    if (scheduleSendTest) {
        QQmlComponent component(&engine);
        component.setData(R"QML(
            import QtQuick
            import QtQuick.Controls
            import org.whatsappgo
            ApplicationWindow {
                id: harness
                width: 700
                height: 700
                visible: true
                // Friday 2026-09-25, 21:30 local time. Late enough that
                // "tonight at 20:00" has to mean tomorrow.
                readonly property date fixedNow: new Date(2026, 8, 25, 21, 30, 0)
                property real requested: 0
                property string cancelled: ""
                ScheduleSendDialog {
                    id: scheduleDialog
                    objectName: "scheduleDialogHarness"
                    clock: function () { return harness.fixedNow }
                    onScheduleRequested: sendAt => harness.requested = sendAt
                }
                ScheduledMessagesDialog {
                    id: scheduledList
                    objectName: "scheduledListHarness"
                    chatScoped: false
                    messages: [
                        {id: "one", text: "Waiting", send_at: new Date(2026, 8, 26, 9, 0, 0).getTime(), error: ""},
                    ]
                    onCancelRequested: id => harness.cancelled = id
                }
                function openDialog() { return scheduleDialog.openFor("Happy birthday", "Alice") }
                function chosen() { return scheduleDialog.sendAt }
                function chooseTonight() { return scheduleDialog.chooseHour(0, 20) }
                function typeFields(date, time) { return scheduleDialog.applyFields(date, time) }
                function accept() { scheduleDialog.accept(); return true }
                function canAccept() { return scheduleDialog.acceptEnabled }
                // The dialog belongs to the conversation it was opened from
                // and refuses to fire anywhere else. This harness has no
                // conversation at all, so the guard is checked first and then
                // lifted to test the moment it hands on.
                function liftChatScope() { scheduleDialog.chatScoped = false; return true }
                // A list inside a closed popup has no rows: nothing is built
                // until it is on screen.
                function openList() { scheduledList.open(); return true }
                // The wait shown beside a scheduled message, asked for at a
                // fixed moment so the answer does not depend on when the
                // test runs.
                function waitLabel(sendAt, now) { return RowTime.untilLabel(sendAt, now) }
                // A day long gone, written with the phone's pattern when there is one.
                function oldDay(format) {
                    RowTime.shortDateFormat = format
                    const shown = RowTime.daySeparator(new Date(2020, 10, 29).getTime())
                    RowTime.shortDateFormat = ""
                    return shown
                }
                function currentDay() { return RowTime.daySeparator(new Date(2020, 10, 29).getTime()) }
                function clockAt(hour, minute) { return RowTime.clock(new Date(2020, 10, 29, hour, minute)) }
                // WhatsApp Web's default avatars: the last digit of the address
                // picks the colour; a broadcast list stays grey.
                Avatar { id: lidAvatar; jid: "123456789012347@lid"; title: "Maily" }
                Avatar { id: listAvatar; jid: "123456789@broadcast"; title: "List" }
                Avatar { id: bareAvatar; title: "" }
                // Web's letter: a chat titled by its number takes the name the
                // person gave themselves, and a username skips its "@".
                Avatar { id: numberAvatar; title: "+57 324 2966276"; fallbackIdentity: true; letterName: "maily" }
                Avatar { id: usernameAvatar; title: "@juan_mp29" }
                Avatar { id: anonymousAvatar; title: "+57 324 2966276"; fallbackIdentity: true }
                function avatarColours() {
                    return [Theme.dark, String(lidAvatar.background), String(lidAvatar.foreground), lidAvatar.personIcon,
                            String(listAvatar.background) === String(Theme.avatar), bareAvatar.personIcon,
                            numberAvatar.letter + usernameAvatar.letter + lidAvatar.letter, anonymousAvatar.personIcon]
                }
            }
        )QML", QUrl(QStringLiteral("qrc:/schedule-send-test.qml")));
        std::unique_ptr<QObject> harness(component.create());
        if (!harness) {
            qWarning().noquote() << component.errorString();
            return WHATSAPPGO_TEST_FAILURE();
        }
        QCoreApplication::processEvents();
        const auto call = [&harness](const char *name) {
            QVariant answer;
            if (!QMetaObject::invokeMethod(harness.get(), name, Q_RETURN_ARG(QVariant, answer)))
                return QVariant();
            return answer;
        };
        if (!call("openDialog").toBool())
            return WHATSAPPGO_TEST_FAILURE();
        QCoreApplication::processEvents();

        // How long there is still to wait, which is what somebody looking at
        // the strip above the composer actually wants to know.
        const auto waitLabel = [&harness](qint64 sendAt, qint64 now) {
            QVariant answer;
            if (!QMetaObject::invokeMethod(harness.get(), "waitLabel", Q_RETURN_ARG(QVariant, answer),
                                           Q_ARG(QVariant, double(sendAt)), Q_ARG(QVariant, double(now))))
                return QString();
            return answer.toString();
        };
        const qint64 minute = 60 * 1000;
        const qint64 hour = 60 * minute;
        const qint64 day = 24 * hour;
        const qint64 noon = QDateTime(QDate(2026, 9, 25), QTime(12, 0, 0)).toMSecsSinceEpoch();
        struct Wait {
            qint64 sendAt;
            const char *expected;
        };
        const QList<Wait> waits{
            {0, ""},
            {noon - minute, "any moment now"},
            {noon + 30 * 1000, "in under a minute"},
            {noon + 5 * minute, "in 5 minutes"},
            {noon + minute, "in 1 minute"},
            // Rounding picks the unit, so just under an hour is an hour rather
            // than sixty minutes, and just under a day is a day.
            {noon + 59 * minute + 40 * 1000, "in about 1 hour"},
            {noon + 8 * hour, "in about 8 hours"},
            {noon + 23 * hour + 40 * minute, "in about 1 day"},
            {noon + 3 * day, "in about 3 days"},
        };
        for (const auto &wait : waits) {
            const auto got = waitLabel(wait.sendAt, noon);
            if (got != QString::fromUtf8(wait.expected)) {
                qWarning().noquote() << QStringLiteral("wait label for %1 is \"%2\", want \"%3\"")
                                            .arg(wait.sendAt).arg(got).arg(QString::fromUtf8(wait.expected));
                return WHATSAPPGO_TEST_FAILURE();
            }
        }

        // Dates follow the phone's own pattern on Android, where Qt's locale
        // data has no entry for the phone's language and region.
        for (const auto &[java, qt] : {std::pair{"d/MM/yy", "d/MM/yy"}, std::pair{"M/d/y", "M/d/yyyy"},
                                       std::pair{"dd.MM.yyyy", "dd.MM.yyyy"}, std::pair{"d/LL/y", "d/MM/yyyy"},
                                       std::pair{"HH:mm", ""}}) {
            if (qtDateFormatFromJava(QString::fromLatin1(java)) != QString::fromLatin1(qt)) {
                qWarning() << "Java date pattern" << java << "became" << qtDateFormatFromJava(QString::fromLatin1(java));
                return WHATSAPPGO_TEST_FAILURE();
            }
        }
        // WhatsApp Web writes "7:04", never "07:04", whether the locale
        // counts 12 hours or 24.
        QVariant morning;
        if (!QMetaObject::invokeMethod(harness.get(), "clockAt", Q_RETURN_ARG(QVariant, morning),
                                       Q_ARG(QVariant, 7), Q_ARG(QVariant, 4))
            || morning.toString().startsWith(QLatin1Char('0')) || !morning.toString().contains(QStringLiteral("7:04"))) {
            qWarning() << "seven past four in the morning reads" << morning;
            return WHATSAPPGO_TEST_FAILURE();
        }
        QVariant avatars;
        if (!QMetaObject::invokeMethod(harness.get(), "avatarColours", Q_RETURN_ARG(QVariant, avatars))) {
            qWarning() << "no avatarColours";
            return WHATSAPPGO_TEST_FAILURE();
        }
        const auto colours = avatars.toList();
        if (colours.size() != 8 || (!colours.at(0).toBool()
                && (colours.at(1).toString() != QStringLiteral("#f4ded1") || colours.at(2).toString() != QStringLiteral("#855538")
                    || colours.at(3).toBool() || !colours.at(4).toBool()))
            || !colours.at(5).toBool() || colours.at(6).toString() != QStringLiteral("MJM") || !colours.at(7).toBool()) {
            qWarning() << "default avatars are" << colours << "; want brown for a LID ending in 7, grey for a list,"
                       << "the letters M, J and M, and the person icon with no name";
            return WHATSAPPGO_TEST_FAILURE();
        }
        QVariant oldDay;
        if (!QMetaObject::invokeMethod(harness.get(), "oldDay", Q_RETURN_ARG(QVariant, oldDay),
                                       Q_ARG(QVariant, QStringLiteral("d/MM/yy")))
            || oldDay.toString() != QStringLiteral("29/11/20")) {
            qWarning() << "a day separator with the phone's pattern reads" << oldDay;
            return WHATSAPPGO_TEST_FAILURE();
        }
        // The path Android takes: the pattern reaches the singleton from C++.
        QVariant shownDay;
        if (!applyShortDateFormat(engine, QStringLiteral("d/MM/y"))
            || !QMetaObject::invokeMethod(harness.get(), "currentDay", Q_RETURN_ARG(QVariant, shownDay))
            || shownDay.toString() != QStringLiteral("29/11/2020")) {
            qWarning() << "the phone's pattern set from C++ did not reach RowTime:" << shownDay;
            return WHATSAPPGO_TEST_FAILURE();
        }
        if (auto *rowTime = engine.singletonInstance<QObject *>(QStringLiteral("org.whatsappgo"), QStringLiteral("RowTime")))
            rowTime->setProperty("shortDateFormat", QString());

        // The dialog opens on an hour from now, to the minute.
        const QDateTime expectedDefault(QDate(2026, 9, 25), QTime(22, 30, 0));
        if (qint64(call("chosen").toDouble()) != expectedDefault.toMSecsSinceEpoch())
            return WHATSAPPGO_TEST_FAILURE();

        // "Tonight, 20:00" chosen at half past nine means tomorrow evening,
        // not an hour and a half ago.
        call("chooseTonight");
        const QDateTime expectedTonight(QDate(2026, 9, 26), QTime(20, 0, 0));
        if (qint64(call("chosen").toDouble()) != expectedTonight.toMSecsSinceEpoch())
            return WHATSAPPGO_TEST_FAILURE();

        // Typed fields are read as local time, which is the only reading of
        // "nine o'clock" anybody means.
        QVariant applied;
        if (!QMetaObject::invokeMethod(harness.get(), "typeFields", Q_RETURN_ARG(QVariant, applied),
                                       Q_ARG(QVariant, QStringLiteral("2026-12-24")),
                                       Q_ARG(QVariant, QStringLiteral("07:45")))
                || !applied.toBool())
            return WHATSAPPGO_TEST_FAILURE();
        const QDateTime expectedTyped(QDate(2026, 12, 24), QTime(7, 45, 0));
        if (qint64(call("chosen").toDouble()) != expectedTyped.toMSecsSinceEpoch())
            return WHATSAPPGO_TEST_FAILURE();

        // A moment that has passed cannot be confirmed: the daemon refuses it
        // anyway, and a button that looks available is a promise.
        QMetaObject::invokeMethod(harness.get(), "typeFields", Q_RETURN_ARG(QVariant, applied),
                                  Q_ARG(QVariant, QStringLiteral("2020-01-01")),
                                  Q_ARG(QVariant, QStringLiteral("07:45")));
        QCoreApplication::processEvents();
        if (call("canAccept").toBool())
            return WHATSAPPGO_TEST_FAILURE();

        // And a moment in the future is handed on exactly as chosen.
        QMetaObject::invokeMethod(harness.get(), "typeFields", Q_RETURN_ARG(QVariant, applied),
                                  Q_ARG(QVariant, QStringLiteral("2026-12-24")),
                                  Q_ARG(QVariant, QStringLiteral("07:45")));
        QCoreApplication::processEvents();
        if (!call("canAccept").toBool())
            return WHATSAPPGO_TEST_FAILURE();

        // Belonging to a conversation is part of what this dialog is: with
        // none open, confirming it sends nothing.
        call("accept");
        QCoreApplication::processEvents();
        if (harness->property("requested").toDouble() != 0)
            return WHATSAPPGO_TEST_FAILURE();

        call("liftChatScope");
        call("accept");
        QCoreApplication::processEvents();
        if (qint64(harness->property("requested").toDouble()) != expectedTyped.toMSecsSinceEpoch())
            return WHATSAPPGO_TEST_FAILURE();

        // A waiting message can be taken back, which is the only way back once
        // it is written.
        call("openList");
        // A row built by a Repeater hangs off the repeater, not off the
        // window: ask the repeater for it rather than searching the tree.
        const auto settle = [] {
            QEventLoop loop;
            QTimer::singleShot(120, &loop, &QEventLoop::quit);
            loop.exec();
        };
        settle();
        auto *repeater = harness->findChild<QObject *>(QStringLiteral("scheduledMessagesList"));
        if (!repeater || repeater->property("count").toInt() != 1)
            return WHATSAPPGO_TEST_FAILURE();
        QQuickItem *scheduledRow = nullptr;
        if (!QMetaObject::invokeMethod(repeater, "itemAt", Q_RETURN_ARG(QQuickItem *, scheduledRow), Q_ARG(int, 0))
                || !scheduledRow)
            return WHATSAPPGO_TEST_FAILURE();
        auto *cancelButton = scheduledRow->findChild<QObject *>(QStringLiteral("cancelScheduledButton"));
        if (!cancelButton)
            return WHATSAPPGO_TEST_FAILURE();
        if (!QMetaObject::invokeMethod(cancelButton, "clicked"))
            return WHATSAPPGO_TEST_FAILURE();
        settle();
        if (harness->property("cancelled").toString() != QStringLiteral("one"))
            return WHATSAPPGO_TEST_FAILURE();
        return EXIT_SUCCESS;
    }

    if (messageInteractionTest) {
        // The image branch of this test needs a real file on disk: a delegate
        // whose picture fails to load never builds the preview control the
        // assertions below reach for. Write the fixture rather than relying on
        // one left behind by an earlier run.
        const QString imageFixturePath = QDir::temp().filePath(QStringLiteral("whatsappgo-image-test.jpg"));
        {
            QImage imageFixture(64, 48, QImage::Format_RGB32);
            imageFixture.fill(QColor(0, 160, 120));
            if (!imageFixture.save(imageFixturePath, "JPEG")) {
                qWarning().noquote() << QStringLiteral("could not write %1").arg(imageFixturePath);
                return WHATSAPPGO_TEST_FAILURE();
            }
        }
        QQmlComponent component(&engine);
        component.setData(R"QML(
            import QtQuick
            import QtQuick.Controls
            import org.whatsappgo
            ApplicationWindow {
                id: harness
                width: 900
                height: 600
                visible: true
                property var testMessage
                property var selfReactedMessage
                property var imageMessage
                property var forwardedMessage
                property var longQuoteMessage
                property var wallQuoteMessage
                property var longBodyMessage
                property bool longBodyExpanded: false
                property string toggledMessageId: ""
                property string previewedMessageId: ""
                property string previewedMediaPath: ""
                property string quotedMessageId: ""
                property string openedChatJid: ""
                property var senderDetails: null
                property string openedChatName: ""
                property var groupMessage
                property var directMessage
                property string infoMessageId: ""
				property var infoMessage: ({})
                MessageDelegate {
                    objectName: "messageInteractionDelegate"
                    width: 800
                    modelData: harness.testMessage
                    onQuotedMessageRequested: messageId => harness.quotedMessageId = messageId
				onInfoRequested: message => {
					harness.infoMessageId = String(message.id || "")
					harness.infoMessage = message
				}
                }
				MessageInfoDrawer {
					objectName: "messageInfoDrawerHarness"
					anchors.top: parent.top
					anchors.right: parent.right
					anchors.bottom: parent.bottom
					opened: Boolean(harness.infoMessage.id)
					message: harness.infoMessage
				}
                MessageDelegate {
                    // The same message, reacted to by this account: WhatsApp
                    // Web draws that badge exactly like anybody else's.
                    objectName: "selfReactedInteractionDelegate"
                    width: 800
                    selfUserPart: "me"
                    modelData: harness.selfReactedMessage
                }
                MessageDelegate {
                    objectName: "forwardedInteractionDelegate"
                    width: 800
                    modelData: harness.forwardedMessage
                }
                MessageDelegate {
                    objectName: "groupSenderDelegate"
                    width: 800
                    modelData: harness.groupMessage
                    onMentionRequested: (jid, name) => {
                        harness.openedChatJid = jid
                        harness.openedChatName = name
                    }
                    onSenderDetailsRequested: details => harness.senderDetails = details
                }
                MessageDelegate {
                    objectName: "directSenderDelegate"
                    width: 800
                    modelData: harness.directMessage
                    onMentionRequested: (jid, name) => {
                        harness.openedChatJid = "one-to-one:" + jid
                    }
                }
                MessageDelegate {
                    // Answering a long message must quote an excerpt of it.
                    objectName: "longQuoteInteractionDelegate"
                    width: 800
                    modelData: harness.longQuoteMessage
                }
                MessageDelegate {
                    // The same, for a wall of text with no line breaks at all.
                    objectName: "wallQuoteInteractionDelegate"
                    width: 800
                    modelData: harness.wallQuoteMessage
                }
                MessageDelegate {
                    // A message long enough to fill the window is collapsed
                    // until the reader asks for the rest of it.
                    objectName: "longBodyDelegate"
                    width: 800
                    modelData: harness.longBodyMessage
                    bodyExpanded: harness.longBodyExpanded
                    onReadMoreToggled: messageId => {
                        harness.toggledMessageId = messageId
                        harness.longBodyExpanded = !harness.longBodyExpanded
                    }
                }
                MessageDelegate {
                    // Nothing sets bodyExpanded here. A long message has to
                    // arrive collapsed on its own, without a window telling it
                    // to: being shown whole is what the reader asks for.
                    objectName: "untouchedBodyDelegate"
                    width: 800
                    modelData: harness.longBodyMessage
                }
                MessageDelegate {
                    objectName: "imageInteractionDelegate"
                    width: 800
                    modelData: harness.imageMessage
                    onImagePreviewRequested: message => {
                        harness.previewedMessageId = String(message.id || "")
                        harness.previewedMediaPath = String(message.media_path || "")
                    }
                }
            }
        )QML", QUrl(QStringLiteral("qrc:/message-interaction-test.qml")));
        QStringList quotedMenu;
        for (int i = 0; i < 40; ++i)
            quotedMenu << QStringLiteral("Chorizos de la Casa %1").arg(i);
        const auto longQuotedText = quotedMenu.join(QLatin1Char('\n'));
        const auto wallQuotedText = QStringList(120, QStringLiteral("chorizo")).join(QLatin1Char(' '));
        const QVariantMap message{
            {QStringLiteral("id"), QStringLiteral("message-test")},
            {QStringLiteral("body"), QStringLiteral("Copy this https://example.com/path?q=1")},
            {QStringLiteral("kind"), QStringLiteral("text")},
            {QStringLiteral("from_me"), true},
            {QStringLiteral("timestamp"), 0},
            {QStringLiteral("status"), QStringLiteral("received")},
            {QStringLiteral("reply_to"), QStringLiteral("quoted-message-test")},
            {QStringLiteral("reply_sender"), QStringLiteral("Alice")},
            {QStringLiteral("reply_preview"), QStringLiteral("Original message")},
            {QStringLiteral("reactions"), QVariantList{
                QVariantMap{{QStringLiteral("sender_jid"), QStringLiteral("someone@lid")},
                            {QStringLiteral("emoji"), QStringLiteral("🙏")}},
                QVariantMap{{QStringLiteral("sender_jid"), QStringLiteral("another@lid")},
                            {QStringLiteral("emoji"), QStringLiteral("👍")}},
                QVariantMap{{QStringLiteral("sender_jid"), QStringLiteral("third@lid")},
                            {QStringLiteral("emoji"), QStringLiteral("👍")}},
            }},
        };
        QVariantMap selfReacted = message;
        selfReacted.insert(QStringLiteral("id"), QStringLiteral("self-reacted-test"));
        selfReacted.insert(QStringLiteral("reactions"), QVariantList{
            QVariantMap{{QStringLiteral("sender_jid"), QStringLiteral("me@lid")},
                        {QStringLiteral("emoji"), QStringLiteral("❤️")}},
        });
        std::unique_ptr<QObject> harness(component.createWithInitialProperties({
            {QStringLiteral("testMessage"), message},
            {QStringLiteral("selfReactedMessage"), selfReacted},
            {QStringLiteral("forwardedMessage"), QVariantMap{
                {QStringLiteral("id"), QStringLiteral("forwarded-test")},
                {QStringLiteral("kind"), QStringLiteral("text")},
                {QStringLiteral("body"), QStringLiteral("Passed along")},
                {QStringLiteral("from_me"), false},
                {QStringLiteral("timestamp"), 0},
                {QStringLiteral("status"), QStringLiteral("received")},
                {QStringLiteral("starred"), true},
                {QStringLiteral("forwarding_score"), 6},
            }},
            {QStringLiteral("groupMessage"), QVariantMap{
                {QStringLiteral("id"), QStringLiteral("group-sender-test")},
                {QStringLiteral("kind"), QStringLiteral("text")},
                {QStringLiteral("body"), QStringLiteral("In the group")},
                {QStringLiteral("chat_jid"), QStringLiteral("120363000000000000@g.us")},
                {QStringLiteral("sender_jid"), QStringLiteral("123456789012345@lid")},
                {QStringLiteral("sender_name"), QStringLiteral("Daniel Shtrasman")},
                {QStringLiteral("from_me"), false},
                {QStringLiteral("timestamp"), 0},
                {QStringLiteral("status"), QStringLiteral("received")},
            }},
            {QStringLiteral("directMessage"), QVariantMap{
                {QStringLiteral("id"), QStringLiteral("direct-sender-test")},
                {QStringLiteral("kind"), QStringLiteral("text")},
                {QStringLiteral("body"), QStringLiteral("On our own")},
                {QStringLiteral("chat_jid"), QStringLiteral("123456789012345@lid")},
                {QStringLiteral("sender_jid"), QStringLiteral("123456789012345@lid")},
                {QStringLiteral("sender_name"), QStringLiteral("Daniel Shtrasman")},
                {QStringLiteral("from_me"), false},
                {QStringLiteral("timestamp"), 0},
                {QStringLiteral("status"), QStringLiteral("received")},
            }},
            {QStringLiteral("longQuoteMessage"), QVariantMap{
                {QStringLiteral("id"), QStringLiteral("long-quote-test")},
                {QStringLiteral("kind"), QStringLiteral("text")},
                {QStringLiteral("body"), QStringLiteral("nada de eso?")},
                {QStringLiteral("from_me"), true},
                {QStringLiteral("timestamp"), 0},
                {QStringLiteral("status"), QStringLiteral("sent")},
                {QStringLiteral("reply_to"), QStringLiteral("quoted-message-test")},
                {QStringLiteral("reply_sender"), QStringLiteral("Alice")},
                {QStringLiteral("reply_preview"), longQuotedText},
            }},
            {QStringLiteral("wallQuoteMessage"), QVariantMap{
                {QStringLiteral("id"), QStringLiteral("wall-quote-test")},
                {QStringLiteral("kind"), QStringLiteral("text")},
                {QStringLiteral("body"), QStringLiteral("nada de eso?")},
                {QStringLiteral("from_me"), true},
                {QStringLiteral("timestamp"), 0},
                {QStringLiteral("status"), QStringLiteral("sent")},
                {QStringLiteral("reply_to"), QStringLiteral("quoted-message-test")},
                {QStringLiteral("reply_sender"), QStringLiteral("Alice")},
                {QStringLiteral("reply_preview"), wallQuotedText},
            }},
            {QStringLiteral("longBodyMessage"), QVariantMap{
                {QStringLiteral("id"), QStringLiteral("long-body-test")},
                {QStringLiteral("kind"), QStringLiteral("text")},
                {QStringLiteral("body"), longQuotedText},
                {QStringLiteral("from_me"), false},
                {QStringLiteral("timestamp"), 0},
                {QStringLiteral("status"), QStringLiteral("received")},
            }},
            {QStringLiteral("imageMessage"), QVariantMap{
                {QStringLiteral("id"), QStringLiteral("image-test")},
                {QStringLiteral("kind"), QStringLiteral("image")},
                {QStringLiteral("media_path"), imageFixturePath},
                {QStringLiteral("from_me"), false},
                {QStringLiteral("timestamp"), 0},
                {QStringLiteral("status"), QStringLiteral("received")},
            }},
        }));
        if (!harness)
            return WHATSAPPGO_TEST_FAILURE();
        QCoreApplication::processEvents();
        // The name above a group bubble is a way to that person's conversation.
    {
        auto *groupDelegate = harness->findChild<QObject *>(QStringLiteral("groupSenderDelegate"));
        if (!groupDelegate)
            return WHATSAPPGO_TEST_FAILURE();
        auto *senderButton = groupDelegate->findChild<QObject *>(QStringLiteral("senderNameButton"));
        if (!senderButton || !senderButton->property("enabled").toBool())
            return WHATSAPPGO_TEST_FAILURE();
        // A width of zero is a control nobody can hit, which is the same as
        // not having one.
        if (senderButton->property("width").toReal() <= 0)
            return WHATSAPPGO_TEST_FAILURE();
        // The name is in its writer's own colour (#48). This address falls on
        // the ninth colour, in the light theme or the dark; the terminal
        // client's test pins the same address to the same colour.
        auto *senderName = groupDelegate->findChild<QObject *>(QStringLiteral("senderLabel"));
        const QColor senderColor = senderName ? senderName->property("color").value<QColor>() : QColor();
        if (senderColor != QColor(QStringLiteral("#5B6B00")) && senderColor != QColor(QStringLiteral("#B5D33D")))
            return WHATSAPPGO_TEST_FAILURE();
        // The answer comes back as a QVariant: that is what a QML function
        // returns, and asking for a bool refuses the call outright.
        QVariant opened;
        if (!QMetaObject::invokeMethod(groupDelegate, "openSenderChat", Q_RETURN_ARG(QVariant, opened)) || !opened.toBool())
            return WHATSAPPGO_TEST_FAILURE();
        QCoreApplication::processEvents();
        if (harness->property("openedChatJid").toString() != QStringLiteral("123456789012345@lid")
                || harness->property("openedChatName").toString() != QStringLiteral("Daniel Shtrasman"))
            return WHATSAPPGO_TEST_FAILURE();
        // The name the phone saved them under wins over their own; someone
        // not saved reads, on a phone, "~ name" with the number after it.
        {
            const QVariantMap original = groupDelegate->property("modelData").toMap();
            auto *phoneLabel = groupDelegate->findChild<QQuickItem *>(QStringLiteral("senderPhoneLabel"));
            const auto shows = [&](const QVariantMap &extra, bool phone) {
                QVariantMap data = original;
                data.insert(extra);
                groupDelegate->setProperty("touchFirst", phone);
                groupDelegate->setProperty("modelData", data);
                QCoreApplication::processEvents();
                return std::make_pair(senderName->property("text").toString(),
                                      phoneLabel && phoneLabel->isVisible() ? phoneLabel->property("text").toString() : QString());
            };
            const auto saved = shows({{QStringLiteral("sender_contact"), QStringLiteral("Dani from work")},
                                      {QStringLiteral("sender_phone"), QStringLiteral("+57 300 1234567")}}, true);
            const auto unsavedPhone = shows({{QStringLiteral("sender_phone"), QStringLiteral("+57 300 1234567")}}, true);
            // The grey number is a target too, as wide as the number.
            auto *phoneButton = phoneLabel ? phoneLabel->findChild<QQuickItem *>(QStringLiteral("senderPhoneButton")) : nullptr;
            const bool phoneTappable = phoneButton && phoneButton->isEnabled() && phoneButton->width() > 0
                && qAbs(phoneButton->width() - phoneLabel->width()) < 0.5;
            const auto unsavedDesktop = shows({{QStringLiteral("sender_phone"), QStringLiteral("+57 300 1234567")}}, false);
            groupDelegate->setProperty("modelData", original);
            QCoreApplication::processEvents();
            if (saved != std::make_pair(QStringLiteral("Dani from work"), QString())
                    || unsavedPhone != std::make_pair(QStringLiteral("~\u00a0Daniel Shtrasman"), QStringLiteral("+57 300 1234567"))
                    || unsavedDesktop != std::make_pair(QStringLiteral("Daniel Shtrasman"), QString())
                    || !phoneTappable
                    // A name is typed by its owner and is never markup.
                    || senderName->property("textFormat").toInt() != 0 /* Text.PlainText */) {
                qWarning() << "group sender names: saved" << saved << "unsaved on a phone" << unsavedPhone << "on a desktop" << unsavedDesktop
                           << "number tappable" << phoneTappable;
                return WHATSAPPGO_TEST_FAILURE();
            }
        }

        // On a phone the writer's picture sits beside the first bubble of
        // their run, 28 across and 6 from the edge, and each of their bubbles
        // starts 48 in; the rest of a run has no picture and no name. A
        // desktop draws no picture.
        {
            const QVariantMap original = groupDelegate->property("modelData").toMap();
            auto *picture = groupDelegate->findChild<QQuickItem *>(QStringLiteral("senderAvatar"));
            auto *bubble = groupDelegate->findChild<QQuickItem *>(QStringLiteral("messageBubble"));
            const QString path = QStringLiteral("/nonexistent/avatars/daniel.jpg");
            const auto layout = [&](bool phone, bool continues) {
                QVariantMap data = original;
                data.insert(QStringLiteral("continues_run"), continues);
                data.insert(QStringLiteral("sender_avatar_path"), path);
                groupDelegate->setProperty("touchFirst", phone);
                groupDelegate->setProperty("modelData", data);
                QCoreApplication::processEvents();
                const bool shown = picture && picture->isVisible();
                return QStringLiteral("%1 %2 %3 %4 %5 %6")
                    .arg(shown ? QStringLiteral("picture") : QStringLiteral("none"))
                    .arg(shown ? picture->x() : -1).arg(shown ? picture->width() : -1)
                    .arg(shown && picture->property("source").toUrl().toLocalFile() == path)
                    .arg(bubble ? bubble->x() : -1)
                    .arg(senderName->property("visible").toBool() ? QStringLiteral("named") : QStringLiteral("unnamed"));
            };
            const QString first = layout(true, false);
            const QString rest = layout(true, true);
            const QString desktop = layout(false, false);
            groupDelegate->setProperty("modelData", original);
            QCoreApplication::processEvents();
            if (first != QStringLiteral("picture 6 28 1 48 named") || rest != QStringLiteral("none -1 -1 0 48 unnamed")
                    || desktop != QStringLiteral("none -1 -1 0 40 named")) {
                qWarning() << "group sender pictures: first" << first << "rest" << rest << "desktop" << desktop;
                return WHATSAPPGO_TEST_FAILURE();
            }
        }

        // On a phone the name, like the picture, opens a sheet about the
        // writer rather than their chat, as WhatsApp's app does.
        {
            const QVariant openedBefore = harness->property("openedChatJid");
            harness->setProperty("openedChatJid", QString());
            groupDelegate->setProperty("touchFirst", true);
            QCoreApplication::processEvents();
            QVariant opened;
            QMetaObject::invokeMethod(groupDelegate, "openSenderChat", Q_RETURN_ARG(QVariant, opened));
            groupDelegate->setProperty("touchFirst", false);
            QCoreApplication::processEvents();
            const QVariantMap details = harness->property("senderDetails").toMap();
            if (!opened.toBool() || details.value(QStringLiteral("jid")).toString() != QStringLiteral("123456789012345@lid")
                    || details.value(QStringLiteral("ownName")).toString() != QStringLiteral("Daniel Shtrasman")
                    || !harness->property("openedChatJid").toString().isEmpty()) {
                qWarning() << "a phone's tap on a group writer:" << opened << details << harness->property("openedChatJid");
                return WHATSAPPGO_TEST_FAILURE();
            }
            harness->setProperty("openedChatJid", openedBefore);
        }

        // The message a search or a quote led to: on a phone a green band
        // across the whole row, as in WhatsApp's app; a desktop rings the
        // bubble instead.
        {
            auto *band = groupDelegate->findChild<QQuickItem *>(QStringLiteral("messageJumpBand"));
            auto *bubble = groupDelegate->findChild<QQuickItem *>(QStringLiteral("messageBubble"));
            auto *row = qobject_cast<QQuickItem *>(groupDelegate);
            const auto flash = [&](bool phone) {
                groupDelegate->setProperty("touchFirst", phone);
                groupDelegate->setProperty("navigationHighlighted", true);
                QElapsedTimer waited;
                waited.start();
                while (waited.elapsed() < 450)
                    QCoreApplication::processEvents(QEventLoop::AllEvents, 10);
                const QString seen = QStringLiteral("%1 %2").arg(band && band->isVisible() && qFuzzyCompare(band->width(), row->width()) ? QStringLiteral("band") : QStringLiteral("none"))
                    .arg(bubble ? bubble->property("border").value<QObject *>()->property("width").toInt() : -1);
                groupDelegate->setProperty("navigationHighlighted", false);
                return seen;
            };
            const QString phone = flash(true);
            const QString desktop = flash(false);
            if (phone != QStringLiteral("band 1") || desktop != QStringLiteral("none 2")) {
                qWarning() << "the message a jump led to: phone" << phone << "desktop" << desktop;
                return WHATSAPPGO_TEST_FAILURE();
            }
        }

        // One-to-one bubbles carry no name at all, so there is nothing to
        // click and nothing to open: the conversation is already this person.
        auto *directDelegate = harness->findChild<QObject *>(QStringLiteral("directSenderDelegate"));
        if (!directDelegate)
            return WHATSAPPGO_TEST_FAILURE();
        QVariant directOpened;
        if (!QMetaObject::invokeMethod(directDelegate, "openSenderChat", Q_RETURN_ARG(QVariant, directOpened)) || directOpened.toBool())
            return WHATSAPPGO_TEST_FAILURE();
        QCoreApplication::processEvents();
        if (harness->property("openedChatJid").toString() != QStringLiteral("123456789012345@lid"))
            return WHATSAPPGO_TEST_FAILURE();
    }

    auto *delegate = harness->findChild<QObject *>(QStringLiteral("messageInteractionDelegate"));
        if (!delegate)
            return WHATSAPPGO_TEST_FAILURE();
        auto *body = delegate->findChild<QObject *>(QStringLiteral("messageBody"));
        if (!body)
            return WHATSAPPGO_TEST_FAILURE();
        auto *menuButton = qobject_cast<QQuickItem *>(delegate->findChild<QObject *>(QStringLiteral("messageMenuButton")));
        auto *reactionButton = qobject_cast<QQuickItem *>(delegate->findChild<QObject *>(QStringLiteral("messageReactionButton")));
        auto *menuIcon = qobject_cast<QQuickItem *>(delegate->findChild<QObject *>(QStringLiteral("messageMenuIcon")));
        auto *reactionIcon = qobject_cast<QQuickItem *>(delegate->findChild<QObject *>(QStringLiteral("messageReactionIcon")));
        auto *menuBackground = delegate->findChild<QObject *>(QStringLiteral("messageMenuBackground"));
        auto *reactionBadge = qobject_cast<QQuickItem *>(delegate->findChild<QObject *>(QStringLiteral("messageReactionBadge")));
        auto *reactionSummary = delegate->findChild<QObject *>(QStringLiteral("messageReactionSummary"));
        auto *reactionCount = delegate->findChild<QObject *>(QStringLiteral("messageReactionCount"));
        auto *bubble = qobject_cast<QQuickItem *>(delegate->findChild<QObject *>(QStringLiteral("messageBubble")));
		auto *infoDrawer = qobject_cast<QQuickItem *>(harness->findChild<QObject *>(QStringLiteral("messageInfoDrawerHarness")));
        auto *quotedMessagePreview = qobject_cast<QQuickItem *>(
            delegate->findChild<QObject *>(QStringLiteral("quotedMessagePreview")));
        // A quoted message is an excerpt. The label is rich text, where Qt
        // honours neither elide nor maximumLineCount, so the cut has to happen
        // before the markup or a quoted list fills the whole conversation.
        auto *longQuoteDelegate = qobject_cast<QQuickItem *>(
            harness->findChild<QObject *>(QStringLiteral("longQuoteInteractionDelegate")));
        auto *longQuoteBox = longQuoteDelegate ? qobject_cast<QQuickItem *>(
            longQuoteDelegate->findChild<QObject *>(QStringLiteral("quotedMessagePreview"))) : nullptr;
        const qreal longQuoteHeight = longQuoteBox ? longQuoteBox->height() : 0.0;
        const qreal shortQuoteHeight = quotedMessagePreview ? quotedMessagePreview->height() : 0.0;
        // Room for the sender's name and five lines of excerpt, no more. Forty
        // lines would be several hundred pixels taller than this.
        auto *wallQuoteDelegate = qobject_cast<QQuickItem *>(
            harness->findChild<QObject *>(QStringLiteral("wallQuoteInteractionDelegate")));
        auto *wallQuoteBox = wallQuoteDelegate ? qobject_cast<QQuickItem *>(
            wallQuoteDelegate->findChild<QObject *>(QStringLiteral("quotedMessagePreview"))) : nullptr;
        const qreal wallQuoteHeight = wallQuoteBox ? wallQuoteBox->height() : 0.0;
        const bool quoteStaysAnExcerpt = longQuoteBox != nullptr && quotedMessagePreview != nullptr
            && wallQuoteBox != nullptr
            && longQuoteHeight > shortQuoteHeight
            && longQuoteHeight <= shortQuoteHeight + 6.0 * 18.0
            && wallQuoteHeight <= shortQuoteHeight + 6.0 * 18.0;
        if (!quoteStaysAnExcerpt)
            qWarning() << "A quoted long message was not cut to an excerpt:"
                       << "lines" << longQuoteHeight << "wall" << wallQuoteHeight
                       << "short" << shortQuoteHeight;
        auto *forwardedDelegate = harness->findChild<QObject *>(QStringLiteral("forwardedInteractionDelegate"));
        auto *forwardedMark = qobject_cast<QQuickItem *>(
            forwardedDelegate ? forwardedDelegate->findChild<QObject *>(QStringLiteral("forwardedMark")) : nullptr);
        auto *forwardedLabel =
            forwardedDelegate ? forwardedDelegate->findChild<QObject *>(QStringLiteral("forwardedLabel")) : nullptr;
        auto *starredMark = qobject_cast<QQuickItem *>(
            forwardedDelegate ? forwardedDelegate->findChild<QObject *>(QStringLiteral("starredMark")) : nullptr);
        // A message long enough to fill the window opens behind "Read more",
        // and closes again behind "Read less". Collapsed is the default: the
        // reader has to ask before one message takes over the conversation.
        auto *longBodyDelegate = harness->findChild<QObject *>(QStringLiteral("longBodyDelegate"));
        auto *longBodyText = longBodyDelegate
            ? longBodyDelegate->findChild<QObject *>(QStringLiteral("messageBodyText")) : nullptr;
        auto *readMoreLink = qobject_cast<QQuickItem *>(
            longBodyDelegate ? longBodyDelegate->findChild<QObject *>(QStringLiteral("readMoreLink")) : nullptr);
        auto *readMoreArea = qobject_cast<QQuickItem *>(
            longBodyDelegate ? longBodyDelegate->findChild<QObject *>(QStringLiteral("readMoreArea")) : nullptr);
        const auto collapsedBody = longBodyText ? longBodyText->property("plainText").toString() : QString();
        const bool startsCollapsed = longBodyDelegate
            && longBodyDelegate->property("bodyTruncatable").toBool()
            && !longBodyDelegate->property("bodyExpanded").toBool()
            && collapsedBody.length() < longQuotedText.length()
            && collapsedBody.endsWith(QChar(0x2026))
            && collapsedBody.count(QLatin1Char('\n')) < 12
            && readMoreLink && readMoreLink->isVisible()
            && readMoreLink->property("text").toString() == QStringLiteral("Read more")
            // A label nobody can hit is the same as not offering one.
            && readMoreArea && readMoreArea->width() > 0 && readMoreArea->height() > 0;
        auto *untouchedDelegate = harness->findChild<QObject *>(QStringLiteral("untouchedBodyDelegate"));
        auto *untouchedLink = untouchedDelegate
            ? untouchedDelegate->findChild<QObject *>(QStringLiteral("readMoreLink")) : nullptr;
        const bool collapsedByDefault = untouchedDelegate
            && !untouchedDelegate->property("bodyExpanded").toBool()
            && untouchedLink
            && untouchedLink->property("text").toString() == QStringLiteral("Read more");
        const bool expandRequested = longBodyDelegate
            && QMetaObject::invokeMethod(longBodyDelegate, "readMoreToggled",
                                         Q_ARG(QString, QStringLiteral("long-body-test")));
        QCoreApplication::processEvents();
        const bool opensInFull = expandRequested
            && harness->property("toggledMessageId").toString() == QStringLiteral("long-body-test")
            && longBodyDelegate->property("bodyExpanded").toBool()
            && longBodyText->property("plainText").toString() == longQuotedText
            && readMoreLink->property("text").toString() == QStringLiteral("Read less");
        // A message that already fits is not given a control it does not need.
        auto *shortReadMore = qobject_cast<QQuickItem *>(
            delegate ? delegate->findChild<QObject *>(QStringLiteral("readMoreLink")) : nullptr);
        const bool shortMessageHasNoLink = shortReadMore && !shortReadMore->isVisible();
        if (!startsCollapsed || !opensInFull || !shortMessageHasNoLink || !collapsedByDefault)
            qWarning() << "read more:" << startsCollapsed << opensInFull << shortMessageHasNoLink
                       << collapsedByDefault
                       << "collapsed length" << collapsedBody.length();
        auto *imageDelegate = harness->findChild<QObject *>(QStringLiteral("imageInteractionDelegate"));
        const bool imagePreviewInvoked = imageDelegate
            && QMetaObject::invokeMethod(imageDelegate, "openVisualMedia");
        QCoreApplication::processEvents();
        const auto rendered = body->property("text").toString();
        const bool selected = QMetaObject::invokeMethod(body, "selectAll")
            && !body->property("selectedText").toString().isEmpty();
        // Exercise the bottom-edge path that previously let the menu extend
        // below the window and visibly cut off its final actions.
        delegate->setProperty("y", 380.0);
        const bool menuOpened = menuButton && QMetaObject::invokeMethod(menuButton, "click");
        QCoreApplication::processEvents();
		QEventLoop popupPositioningLoop;
		QTimer::singleShot(20, &popupPositioningLoop, &QEventLoop::quit);
		popupPositioningLoop.exec();
        // Menus are created by the click, not while an idle bubble is built.
        auto *menu = delegate->findChild<QObject *>(QStringLiteral("messageContextMenu"));
        auto *quickReactions = delegate->findChild<QObject *>(QStringLiteral("quickReactionPopup"));
        auto *infoAction = delegate->findChild<QObject *>(QStringLiteral("messageInfoAction"));
        auto *starAction = qobject_cast<QQuickItem *>(delegate->findChild<QObject *>(QStringLiteral("messageStarAction")));
        auto *forwardAction = qobject_cast<QQuickItem *>(delegate->findChild<QObject *>(QStringLiteral("messageForwardAction")));
		auto *menuParent = menu ? menu->property("parent").value<QObject *>() : nullptr;
		auto *reactionParent = quickReactions ? quickReactions->property("parent").value<QObject *>() : nullptr;
		const bool menuFitsWindow = menu && menuParent
			&& menu->property("y").toReal() >= 8.0
			&& menu->property("y").toReal() + menu->property("height").toReal()
				<= menuParent->property("height").toReal() - 7.5;
		const bool reactionsFitWindow = quickReactions && reactionParent
			&& quickReactions->property("y").toReal() >= 8.0
			&& quickReactions->property("y").toReal() + quickReactions->property("height").toReal()
				<= reactionParent->property("height").toReal() - 7.5;
		// Both popups are on screen at this point and the clicks below dismiss
		// them: choosing an action closes the menu and the reaction row with
		// it. Record what is on screen now rather than asserting on it after
		// the popups have done their job.
		const bool menuShown = menu && menu->property("visible").toBool();
		const bool reactionsShown = quickReactions && quickReactions->property("visible").toBool();
        // WhatsApp Web's order: Reply, Copy, React, Forward, Pin, Star, then
        // Delete under a line, in the menu's ordinary colour.
        QStringList menuOrder;
        if (auto *column = starAction ? starAction->parentItem() : nullptr) {
            auto rows = column->childItems();
            std::sort(rows.begin(), rows.end(), [](QQuickItem *a, QQuickItem *b) { return a->y() < b->y(); });
            for (auto *row : std::as_const(rows))
                if (row->isVisible() && row->height() > 0)
                    menuOrder << (row->property("text").toString().isEmpty() ? QStringLiteral("|") : row->property("text").toString());
        }
        auto *deleteAction = delegate->findChild<QObject *>(QStringLiteral("messageDeleteAction"));
        const QString shownOrder = menuOrder.join(QLatin1Char(','));
        const bool webOrder = shownOrder.contains(QRegularExpression(
                QStringLiteral("^(Message info,)?Reply,Copy( selected text)?,React,Forward,Pin,(Star|Unstar),(Edit,)?\\|,Delete$")))
            && deleteAction && !deleteAction->property("destructive").toBool();
        if (!webOrder)
            qWarning().noquote() << "the message menu reads" << shownOrder;
		const bool infoClicked = infoAction && QMetaObject::invokeMethod(infoAction, "click");
		QCoreApplication::processEvents();
		auto *infoPreview = infoDrawer ? infoDrawer->findChild<QObject *>(QStringLiteral("messageInfoPreview")) : nullptr;
        const bool quoteClicked = quotedMessagePreview
            && QMetaObject::invokeMethod(quotedMessagePreview, "click");
        QCoreApplication::processEvents();

        // A reaction the reader left themselves is drawn like everybody
        // else's: WhatsApp Web says which one is yours in the panel, not by
        // colouring the badge on the bubble.
        auto *selfReactedDelegate = harness->findChild<QObject *>(QStringLiteral("selfReactedInteractionDelegate"));
        auto *selfReactedBadge = selfReactedDelegate == nullptr ? nullptr
            : qobject_cast<QQuickItem *>(selfReactedDelegate->findChild<QObject *>(QStringLiteral("messageReactionBadge")));
        const bool ownReactionIsMarked = selfReactedDelegate != nullptr
            && selfReactedDelegate->property("reactedByMe").toBool();
        const bool ownBadgeLooksTheSame = selfReactedBadge != nullptr && reactionBadge != nullptr
            && selfReactedBadge->property("color").value<QColor>() == reactionBadge->property("color").value<QColor>()
            && QQmlProperty(selfReactedBadge, QStringLiteral("border.color")).read().value<QColor>()
                == QQmlProperty(reactionBadge, QStringLiteral("border.color")).read().value<QColor>();
        qInfo().noquote() << QStringLiteral("own reaction: marked=%1 same=%2 colour=%3")
                                 .arg(ownReactionIsMarked).arg(ownBadgeLooksTheSame)
                                 .arg(selfReactedBadge ? selfReactedBadge->property("color").value<QColor>().name()
                                                       : QStringLiteral("missing"));

        // WhatsApp Web opens the badge into the list of who reacted, with a
        // heading per emoji that narrows the list to the people who left it.
        const bool detailsOpened = QMetaObject::invokeMethod(delegate, "openReactionDetails");
        QCoreApplication::processEvents();
        auto *reactionDetails = delegate->findChild<QObject *>(QStringLiteral("reactionDetailsPopup"));
        auto *reactionDetailsList = delegate->findChild<QObject *>(QStringLiteral("reactionDetailsList"));
        auto *reactionDetailsTitle = delegate->findChild<QObject *>(QStringLiteral("reactionDetailsTitle"));
        const int listedEverybody = reactionDetailsList ? reactionDetailsList->property("count").toInt() : -1;
        if (reactionDetails != nullptr)
            reactionDetails->setProperty("shownEmoji", QStringLiteral("👍"));
        QCoreApplication::processEvents();
        const int listedThumbs = reactionDetailsList ? reactionDetailsList->property("count").toInt() : -1;
        qInfo().noquote() << QStringLiteral("reaction details: opened=%1 visible=%2 title=%3 everybody=%4 thumbs=%5")
                                 .arg(detailsOpened)
                                 .arg(reactionDetails && reactionDetails->property("visible").toBool())
                                 .arg(reactionDetailsTitle ? reactionDetailsTitle->property("text").toString() : QStringLiteral("missing"))
                                 .arg(listedEverybody).arg(listedThumbs);
        qInfo().noquote() << QStringLiteral("message interaction: selected=%1 link=%2 menuButton=%3 reactionButton=%4 badge=%5 summary=%6 badgeY=%7 bubbleH=%8 implicitH=%9 invoked=%10 menu=%11 reactions=%12")
                                 .arg(selected).arg(rendered.contains(QStringLiteral("href=\"https://example.com/path?q=1\"")))
                                 .arg(menuButton != nullptr).arg(reactionButton != nullptr)
                                 .arg(reactionBadge && reactionBadge->isVisible())
                                 .arg(reactionSummary ? reactionSummary->property("text").toString() : QStringLiteral("missing"))
                                 .arg(reactionBadge ? reactionBadge->y() : -1).arg(bubble ? bubble->height() : -1)
                                 .arg(delegate->property("implicitHeight").toReal()).arg(menuOpened)
                                 .arg(menu ? QStringLiteral("opened:%1 visible:%2 parent:%3 popupType:%4")
                                                 .arg(menu->property("opened").toBool())
                                                 .arg(menu->property("visible").toBool())
                                                 .arg(menu->property("parent").value<QObject *>() != nullptr)
                                                 .arg(menu->property("popupType").toInt())
                                           : QStringLiteral("missing"))
                                 .arg(quickReactions ? QStringLiteral("opened:%1 visible:%2 parent:%3 y:%4 h:%5 implicitH:%6 w:%7 parentH:%8 parentW:%9")
                                                          .arg(quickReactions->property("opened").toBool())
                                                          .arg(quickReactions->property("visible").toBool())
                                                          .arg(quickReactions->property("parent").value<QObject *>() != nullptr)
                                                          .arg(quickReactions->property("y").toReal())
                                                          .arg(quickReactions->property("height").toReal())
                                                          .arg(quickReactions->property("implicitHeight").toReal())
                                                          .arg(quickReactions->property("width").toReal())
                                                          .arg(reactionParent ? reactionParent->property("height").toReal() : -1)
                                                          .arg(reactionParent ? reactionParent->property("width").toReal() : -1)
                                                          + QStringLiteral(" popupType:%1 opacity:%2 enabled:%3")
                                                                .arg(quickReactions->property("popupType").toInt())
                                                                .arg(quickReactions->property("opacity").toReal())
                                                                .arg(quickReactions->property("enabled").toBool())
                                                    : QStringLiteral("missing"));
        qInfo().noquote() << QStringLiteral("message interaction: on screen when the menu opened - menu=%1 reactions=%2")
                                 .arg(menuShown).arg(reactionsShown);
        return body->property("selectByMouse").toBool()
                && selected
                && rendered.contains(QStringLiteral("href=\"https://example.com/path?q=1\""))
                && menuButton && menuButton->width() >= 32 && menuButton->height() >= 32
                && reactionButton && reactionButton->width() >= 36 && reactionButton->height() >= 36
                && menuIcon && menuIcon->width() <= 18 && menuIcon->height() <= 18
                && reactionIcon && reactionIcon->width() <= 22 && reactionIcon->height() <= 22
                && menuBackground && menuBackground->property("color").value<QColor>().alpha() == 0
                && reactionBadge && reactionBadge->isVisible() && bubble
                // The badge is the faces plus how many people there were, the
                // way WhatsApp Web writes it, not a count beside each emoji.
                && reactionSummary && reactionSummary->property("text").toString() == QStringLiteral("🙏👍")
                && reactionCount && reactionCount->property("text").toString() == QStringLiteral("3")
                && detailsOpened && reactionDetails && reactionDetails->property("visible").toBool()
                && reactionDetailsTitle
                && reactionDetailsTitle->property("text").toString() == QStringLiteral("3 reactions")
                // The account has to recognise its own reaction for the
                // comparison beside it to mean anything.
                && ownReactionIsMarked && ownBadgeLooksTheSame
                && listedEverybody == 3 && listedThumbs == 2
                && reactionBadge->y() >= bubble->height() - 6 && delegate->property("implicitHeight").toReal() > bubble->height()
                // Measured off WhatsApp Web: a 30 device-pixel badge carrying a
                // 20 device-pixel emoji. Ours read as a smaller ring with a
                // shrunken face inside it.
                && qAbs(reactionBadge->height() - 24.0) < 0.01
                && reactionSummary->property("font").value<QFont>().pixelSize() == 16
                && menuOpened && menuShown && webOrder
				&& qAbs(menu->property("width").toReal() - 196.0) < 0.01
				&& menuFitsWindow && reactionsFitWindow
				&& infoClicked && harness->property("infoMessageId").toString() == QStringLiteral("message-test")
				&& infoDrawer && infoDrawer->isVisible() && infoDrawer->width() <= 540 && infoPreview
                && reactionsShown
                && quoteStaysAnExcerpt
                && quotedMessagePreview && quotedMessagePreview->isVisible()
                && quotedMessagePreview->height() >= 44 && quoteClicked
                && harness->property("quotedMessageId").toString() == QStringLiteral("quoted-message-test")
                // Star and Forward apply to any message that has not been
                // deleted, so both must be offered here.
                && starAction && starAction->isVisible()
                && forwardAction && forwardAction->isVisible()
                // A forwarded message says so in the bubble, and a long chain
                // says how long, the way WhatsApp Web labels one. A star is
                // only visible in the meta row once the menu is closed.
                && forwardedMark && forwardedMark->isVisible() && forwardedLabel
                && forwardedLabel->property("text").toString() == QStringLiteral("Forwarded many times")
                && starredMark && starredMark->isVisible()
                && startsCollapsed && opensInFull && shortMessageHasNoLink && collapsedByDefault
                && imagePreviewInvoked
                && harness->property("previewedMessageId").toString() == QStringLiteral("image-test")
                && harness->property("previewedMediaPath").toString() == imageFixturePath
            ? EXIT_SUCCESS
            : EXIT_FAILURE;
    }
    if (layoutRegressionTest) {
        QQmlComponent accountComponent(&engine, QUrl(QStringLiteral("qrc:/qt/qml/org/whatsappgo/qml/AccountSwitcherButton.qml")));
        std::unique_ptr<QObject> accountChip(accountComponent.createWithInitialProperties({
            {QStringLiteral("profiles"), QStringList{QStringLiteral("default"), QStringLiteral("work")}},
            {QStringLiteral("currentProfile"), QStringLiteral("work")},
            {QStringLiteral("displayNames"), QVariantMap{{QStringLiteral("default"), QStringLiteral("Personal")},
                                                          {QStringLiteral("work"), QStringLiteral("Support")}}},
            {QStringLiteral("unreadCounts"), QVariantMap{{QStringLiteral("default"), 12}, {QStringLiteral("work"), 0}}},
        }));
        if (!accountChip)
            return WHATSAPPGO_TEST_FAILURE();
        {
            // An account nobody has named reads as its WhatsApp name, not "default".
            std::unique_ptr<QObject> unnamed(accountComponent.createWithInitialProperties({
                {QStringLiteral("profiles"), QStringList{QStringLiteral("default"), QStringLiteral("work")}},
                {QStringLiteral("currentProfile"), QStringLiteral("default")},
                {QStringLiteral("currentAccountName"), QStringLiteral("Ana")},
            }));
            QVariant current, other;
            if (!unnamed
                || !QMetaObject::invokeMethod(unnamed.get(), "displayName", Q_RETURN_ARG(QVariant, current),
                                              Q_ARG(QVariant, QStringLiteral("default")))
                || !QMetaObject::invokeMethod(unnamed.get(), "displayName", Q_RETURN_ARG(QVariant, other),
                                              Q_ARG(QVariant, QStringLiteral("work")))
                || current.toString() != QStringLiteral("Ana") || other.toString() != QStringLiteral("work")) {
                qWarning() << "unnamed account shown as" << current << "and" << other;
                return WHATSAPPGO_TEST_FAILURE();
            }
        }
        QQuickWindow accountWindow;
        accountWindow.resize(640, 480);
        if (auto *accountItem = qobject_cast<QQuickItem *>(accountChip.get()))
            accountItem->setParentItem(accountWindow.contentItem());
        accountWindow.show();
        QCoreApplication::processEvents();
        auto *accountUnreadBadge = qobject_cast<QQuickItem *>(accountChip->findChild<QObject *>(QStringLiteral("accountSwitcherUnreadBadge")));
        auto *accountIcon = qobject_cast<QQuickItem *>(accountChip->findChild<QObject *>(QStringLiteral("accountSwitcherIcon")));
        auto *accountChipItem = qobject_cast<QQuickItem *>(accountChip.get());
        // ToolButton content has style-specific padding. Badges belong to the
        // outer control, not that inset box, at both header/control sizes.
        bool accountBadgeAtCorner = accountUnreadBadge && accountChipItem && accountIcon;
        if (accountBadgeAtCorner) {
            for (const int size : {40, 44}) {
                accountChipItem->setSize(QSizeF(size, size));
                for (const int count : {1, 12, 100}) {
                    accountChip->setProperty("unreadCounts", QVariantMap{{QStringLiteral("default"), count}});
                    QCoreApplication::processEvents();
                    const auto topRight = accountUnreadBadge->mapToItem(accountChipItem, QPointF(accountUnreadBadge->width(), 0));
                    // user.svg's head starts at y=4 in its 24-unit view box.
                    const auto headTop = accountIcon->mapToItem(accountChipItem, QPointF(0, accountIcon->height() / 6.0)).y();
                    accountBadgeAtCorner = accountBadgeAtCorner && topRight.x() >= size && topRight.y() <= 0
                        && topRight.x() <= size + 3 && topRight.y() >= -6
                        && accountUnreadBadge->height() == 19
                        && topRight.y() + accountUnreadBadge->height() <= headTop;
                }
            }
            accountChip->setProperty("unreadCounts", QVariantMap{{QStringLiteral("default"), 12}, {QStringLiteral("work"), 0}});
        }
        auto *accountMenu = accountChip->findChild<QObject *>(QStringLiteral("accountSwitcherMenu"));
        const bool accountClicked = QMetaObject::invokeMethod(accountChip.get(), "click");
        QCoreApplication::processEvents();
        QEventLoop accountMenuTransition;
        QTimer::singleShot(120, &accountMenuTransition, &QEventLoop::quit);
        accountMenuTransition.exec();
        const bool standaloneAccountMenuOpened = accountMenu
            && accountMenu->property("opened").toBool();
        const auto findVisualItem = [](auto &&self, QQuickItem *parent, const QString &name) -> QQuickItem * {
            if (parent == nullptr)
                return nullptr;
            if (parent->objectName() == name)
                return parent;
            for (auto *child : parent->childItems()) {
                if (auto *match = self(self, child, name))
                    return match;
            }
            return nullptr;
        };
        auto *accountMenuItem = findVisualItem(findVisualItem, accountWindow.contentItem(), QStringLiteral("accountSwitcherMenuItem"));
        auto *accountEditButton = findVisualItem(findVisualItem, accountWindow.contentItem(), QStringLiteral("accountRenameButton"));
        const bool customAccountNameShown = accountMenuItem
            && accountMenuItem->property("text").toString() == QStringLiteral("Personal");
        // The ring an open menu draws says "this is where you are". It used to
        // land on whichever account came first, which contradicted the tick on
        // the account actually in use. "Personal" is first here; "Support" is
        // the current one, and is the one that must carry both marks.
        const auto collectVisualItems = [](auto &&self, QQuickItem *parent, const QString &name,
                                           QList<QQuickItem *> &found) -> void {
            if (parent == nullptr)
                return;
            if (parent->objectName() == name)
                found.append(parent);
            for (auto *child : parent->childItems())
                self(self, child, name, found);
        };
        QList<QQuickItem *> accountItems;
        collectVisualItems(collectVisualItems, accountWindow.contentItem(),
                           QStringLiteral("accountSwitcherMenuItem"), accountItems);
        QString focusedAccount, tickedAccount;
        for (auto *item : accountItems) {
            if (item->property("activeFocus").toBool())
                focusedAccount = item->property("text").toString();
            if (item->property("checked").toBool())
                tickedAccount = item->property("text").toString();
        }
        qInfo().noquote() << QStringLiteral("account menu: items=%1 focused=%2 ticked=%3")
                                 .arg(accountItems.size()).arg(focusedAccount).arg(tickedAccount);
        const bool currentAccountIsTheMarkedOne = accountItems.size() == 2
            && tickedAccount == QStringLiteral("Support")
            && focusedAccount == QStringLiteral("Support");
        const bool accountEditAvailable = accountEditButton && accountEditButton->isVisible()
            && accountEditButton->width() >= 32.0 && accountEditButton->width() <= 36.0
            && accountEditButton->height() >= 32.0 && accountEditButton->height() <= 36.0;
        if (accountMenu)
            QMetaObject::invokeMethod(accountMenu, "close");
        QCoreApplication::processEvents();

        QQmlComponent chatComponent(&engine, QUrl(QStringLiteral("qrc:/qt/qml/org/whatsappgo/qml/ChatListDelegate.qml")));
        const QVariantMap chat{
            {QStringLiteral("jid"), QStringLiteral("123@s.whatsapp.net")},
            {QStringLiteral("title"), QStringLiteral("Unread chat")},
            {QStringLiteral("last_message_at"), QDateTime::currentMSecsSinceEpoch()},
            {QStringLiteral("last_message_preview"), QStringLiteral("First preview line\nSecond preview line\nThird preview line")},
            {QStringLiteral("unread_count"), 12},
        };
        std::unique_ptr<QObject> chatDelegate(chatComponent.createWithInitialProperties({
            {QStringLiteral("width"), 436},
            {QStringLiteral("modelData"), chat},
            {QStringLiteral("current"), false},
        }));
        if (!chatDelegate)
            return WHATSAPPGO_TEST_FAILURE();
        QCoreApplication::processEvents();
        // A conversation holding a message that has not gone yet says so, and a
        // conversation with nothing waiting says nothing. Only this computer
        // knows about a scheduled message, so the row is the one place it
        // shows outside the conversation itself.
        const auto scheduledRow = [&](int waiting, const QString &draft) {
            QVariantMap scheduledChat = chat;
            scheduledChat[QStringLiteral("scheduled_count")] = waiting;
            std::unique_ptr<QObject> row(chatComponent.createWithInitialProperties({
                {QStringLiteral("width"), 436},
                {QStringLiteral("modelData"), scheduledChat},
                {QStringLiteral("current"), false},
                {QStringLiteral("draftText"), draft},
            }));
            QCoreApplication::processEvents();
            QString label;
            bool iconShown = false;
            if (row) {
                if (auto *mark = qobject_cast<QQuickItem *>(
                        row->findChild<QObject *>(QStringLiteral("chatScheduledLabel"))))
                    label = mark->isVisible() ? mark->property("text").toString() : QString();
                if (auto *icon = qobject_cast<QQuickItem *>(
                        row->findChild<QObject *>(QStringLiteral("chatScheduledIcon"))))
                    iconShown = icon->isVisible();
            }
            return QPair<QString, bool>{label, iconShown};
        };
        const auto noneWaiting = scheduledRow(0, QString());
        const auto oneWaiting = scheduledRow(1, QString());
        const auto threeWaiting = scheduledRow(3, QString());
        // An unsent draft is the more immediate thing to say about a row, and
        // WhatsApp shows one line, not two.
        const auto waitingBehindADraft = scheduledRow(1, QStringLiteral("half a thought"));
        qInfo().noquote() << QStringLiteral("scheduled row: none=%1 one=%2 three=%3 draft=%4")
                             .arg(noneWaiting.first, oneWaiting.first, threeWaiting.first,
                                  waitingBehindADraft.first);

        auto *timestamp = qobject_cast<QQuickItem *>(chatDelegate->findChild<QObject *>(QStringLiteral("chatTimestamp")));
        auto *badge = qobject_cast<QQuickItem *>(chatDelegate->findChild<QObject *>(QStringLiteral("unreadBadge")));
        auto *preview = qobject_cast<QQuickItem *>(chatDelegate->findChild<QObject *>(QStringLiteral("chatPreview")));
        auto *rowBackground = qobject_cast<QQuickItem *>(chatDelegate->findChild<QObject *>(QStringLiteral("chatRowBackground")));
        auto *chatItem = qobject_cast<QQuickItem *>(chatDelegate.get());
        if (!timestamp || !badge || !preview || !chatItem || !rowBackground)
            return WHATSAPPGO_TEST_FAILURE();
        const auto timestampRight = timestamp->mapToItem(chatItem, QPointF(timestamp->width(), 0)).x();
        const auto badgeRight = badge->mapToItem(chatItem, QPointF(badge->width(), 0)).x();

        // A chat holding a recording nobody has listened to says so in the
        // list, and stops saying it once the recording has been played.
        const auto voiceChat = [&](bool mine, const QString &status) {
            QVariantMap row = chat;
            row[QStringLiteral("last_message_kind")] = QStringLiteral("audio");
            row[QStringLiteral("last_message_preview")] = QStringLiteral("0:01");
            row[QStringLiteral("last_message_from_me")] = mine;
            row[QStringLiteral("last_message_status")] = status;
            return row;
        };
        const auto micTint = [&](const QVariantMap &row) {
            std::unique_ptr<QObject> delegate(chatComponent.createWithInitialProperties({
                {QStringLiteral("width"), 436},
                {QStringLiteral("modelData"), row},
                {QStringLiteral("current"), false},
            }));
            if (!delegate)
                return QColor();
            QCoreApplication::processEvents();
            auto *icon = delegate->findChild<QObject *>(QStringLiteral("chatPreviewKindIcon"));
            return icon == nullptr ? QColor() : icon->property("tint").value<QColor>();
        };
        const auto waitingGreen = micTint(voiceChat(false, QStringLiteral("received")));
        const bool unplayedVoiceMarked = waitingGreen == QColor(QStringLiteral("#1DAA61"))
            || waitingGreen == QColor(QStringLiteral("#00A884"));
        const bool playedVoiceUnmarked = micTint(voiceChat(false, QStringLiteral("played"))) != waitingGreen;
        const bool ownVoiceUnmarked = micTint(voiceChat(true, QStringLiteral("delivered"))) != waitingGreen;
        // A deleted last message carries the conversation's no-entry mark.
        bool deletedMarked = false;
        {
            QVariantMap row = chat;
            row[QStringLiteral("last_message_kind")] = QStringLiteral("revoked");
            row[QStringLiteral("last_message_preview")] = QStringLiteral("This message was deleted");
            std::unique_ptr<QObject> delegate(chatComponent.createWithInitialProperties({
                {QStringLiteral("width"), 436}, {QStringLiteral("modelData"), row}, {QStringLiteral("current"), false}}));
            QCoreApplication::processEvents();
            auto *icon = delegate ? qobject_cast<QQuickItem *>(delegate->findChild<QObject *>(QStringLiteral("chatPreviewKindIcon"))) : nullptr;
            deletedMarked = icon && icon->isVisible() && icon->property("source").toUrl().toString().endsWith(QStringLiteral("icons/block.svg"));
        }
        // A timer notice as a group's last message names who changed it in
        // its own words: no "You:" in front and no ticks after.
        bool noticePlain = false;
        {
            QVariantMap row = chat;
            row[QStringLiteral("jid")] = QStringLiteral("120363000000000001@g.us");
            row[QStringLiteral("is_group")] = true;
            row[QStringLiteral("last_message_kind")] = QStringLiteral("timer");
            row[QStringLiteral("last_message_preview")] = QStringLiteral("You turned off disappearing messages");
            row[QStringLiteral("last_message_from_me")] = true;
            row[QStringLiteral("last_message_status")] = QStringLiteral("sent");
            std::unique_ptr<QObject> delegate(chatComponent.createWithInitialProperties({
                {QStringLiteral("width"), 436}, {QStringLiteral("modelData"), row}, {QStringLiteral("current"), false}}));
            QCoreApplication::processEvents();
            auto *ticks = delegate ? qobject_cast<QQuickItem *>(delegate->findChild<QObject *>(QStringLiteral("chatPreviewReceipt"))) : nullptr;
            noticePlain = delegate && ticks && !ticks->isVisible() && delegate->property("previewSender").toString().isEmpty();
        }

        QQmlComponent messageComponent(&engine, QUrl(QStringLiteral("qrc:/qt/qml/org/whatsappgo/qml/MessageDelegate.qml")));
        // A group's timer notice names someone by their number when this
        // phone has not saved them, even when their address hides it.
        QString groupNotice;
        {
            std::unique_ptr<QObject> notice(messageComponent.createWithInitialProperties({
                {QStringLiteral("width"), 800},
                {QStringLiteral("modelData"), QVariantMap{
                    {QStringLiteral("id"), QStringLiteral("timer-3000000-604800")},
                    {QStringLiteral("chat_jid"), QStringLiteral("120363000000000001@g.us")},
                    {QStringLiteral("sender_jid"), QStringLiteral("100000000000099@lid")},
                    {QStringLiteral("sender_phone"), QStringLiteral("+1 555-000-0003")},
                    {QStringLiteral("kind"), QStringLiteral("timer")},
                    {QStringLiteral("timer_seconds"), 604800},
                    {QStringLiteral("timestamp"), 0},
                    {QStringLiteral("status"), QStringLiteral("received")}}}}));
            QCoreApplication::processEvents();
            groupNotice = notice ? notice->property("timerNoticeWords").toString() : QString();
        }
        const auto shortLine = QStringLiteral("This is one short quoted line.");
        const auto multiline = QStringList(10, shortLine).join(QLatin1Char('\n'));
        const QVariantMap message{
            {QStringLiteral("id"), QStringLiteral("layout-message")},
            {QStringLiteral("body"), multiline},
            {QStringLiteral("kind"), QStringLiteral("text")},
            {QStringLiteral("from_me"), true},
            {QStringLiteral("timestamp"), 0},
            {QStringLiteral("status"), QStringLiteral("read")},
        };
        std::unique_ptr<QObject> messageDelegate(messageComponent.createWithInitialProperties({
            {QStringLiteral("width"), 800},
            {QStringLiteral("modelData"), message},
        }));
        if (!messageDelegate)
            return WHATSAPPGO_TEST_FAILURE();
        QCoreApplication::processEvents();
        auto *bubble = qobject_cast<QQuickItem *>(messageDelegate->findChild<QObject *>(QStringLiteral("messageBubble")));
        auto *tail = qobject_cast<QQuickItem *>(messageDelegate->findChild<QObject *>(QStringLiteral("messageTail")));
        // Only the first bubble of a run from one writer has a tail, and its
        // corner is round again without one.
        bool runTailHidden = false;
        if (tail && bubble) {
            const bool tailFirst = tail->isVisible();
            QVariantMap continuing = message;
            continuing.insert(QStringLiteral("continues_run"), true);
            messageDelegate->setProperty("modelData", continuing);
            QCoreApplication::processEvents();
            runTailHidden = tailFirst && !tail->isVisible() && bubble->property("topRightRadius").toReal() > 0;
            messageDelegate->setProperty("modelData", message);
            QCoreApplication::processEvents();
        }
        // Name and preview sit on consecutive lines, so the gap between them is
        // small; the row is no taller than WhatsApp Web's.
        const auto titleBottom = timestamp->mapToItem(chatItem, QPointF(0, timestamp->height())).y();
        const auto previewTop = preview->mapToItem(chatItem, QPointF(0, 0)).y();
        qInfo().noquote() << QStringLiteral("chat row height=%1 name/preview gap=%2")
                                 .arg(chatItem->height()).arg(previewTop - titleBottom);
        auto *mainRoot = engine.rootObjects().isEmpty() ? nullptr : engine.rootObjects().constFirst();
        auto *chatViewport = mainRoot ? qobject_cast<QQuickItem *>(mainRoot->findChild<QObject *>(QStringLiteral("chatListViewport"))) : nullptr;
        auto *chatListItem = mainRoot ? qobject_cast<QQuickItem *>(mainRoot->findChild<QObject *>(QStringLiteral("chatList"))) : nullptr;
        auto *chatScrollBar = mainRoot ? qobject_cast<QQuickItem *>(mainRoot->findChild<QObject *>(QStringLiteral("chatListScrollBar"))) : nullptr;
        auto *actualAccountButton = mainRoot ? mainRoot->findChild<QObject *>(QStringLiteral("accountSwitcherButton")) : nullptr;
        const bool actualAccountClicked = actualAccountButton && QMetaObject::invokeMethod(actualAccountButton, "click");
        QCoreApplication::processEvents();
        const bool sidebarUsesStableModel = chatListItem
            && qvariant_cast<QObject *>(chatListItem->property("model")) == backend.chatListModel();
        const auto note = [](bool condition, const char *what) {
            if (!condition)
                qInfo().noquote() << QStringLiteral("FAIL: ") + QString::fromUtf8(what);
            return condition;
        };
        return note(accountUnreadBadge && accountUnreadBadge->isVisible(), "account unread badge")
                && note(accountChipItem != nullptr, "account chip item")
                && note(accountClicked, "account chip click")
                && note(standaloneAccountMenuOpened, "standalone account menu opened")
                && note(customAccountNameShown, "custom account name")
                && note(currentAccountIsTheMarkedOne, "current account carries both marks")
                && note(accountEditAvailable, "account edit action")
                && note(accountMenu->property("height").toReal() >= 76.0, "account menu height")
                && note(accountMenu->property("width").toReal() == 244.0, "account menu width")
                && note(accountMenu->property("x").toReal() >= 0.0, "account menu x")
                && note(accountMenu->property("y").toReal() >= accountChip->property("height").toReal(), "account menu y")
                && note(actualAccountClicked, "window account chip click")
                && note(accountUnreadBadge->width() >= 19.0, "unread badge width")
                && note(accountBadgeAtCorner, "account badge upper-right placement")
                && note(accountChip->property("width").toReal() == 44.0, "account chip width")
                && note(accountChip->property("totalUnread").toInt() == 12, "account total unread")
                && note(qAbs(timestampRight - badgeRight) <= 2.0, "timestamp/badge alignment")
                && note(chatItem->height() <= 76.0, "chat row height")
                && note(chatItem->x() >= 8.0, "chat row inset")
                && note(rowBackground->property("radius").toReal() >= 10.0, "chat row radius")
                && note(chatViewport && chatListItem && chatScrollBar, "sidebar list parts")
                && note(chatListItem->width() + chatScrollBar->width() <= chatViewport->width(), "sidebar list width")
                && note(chatScrollBar->width() <= 8.0, "sidebar scrollbar width")
                && note(sidebarUsesStableModel, "sidebar model")
                && note(noneWaiting.first.isEmpty() && !noneWaiting.second,
                        "a chat with nothing waiting claims a scheduled message")
                && note(oneWaiting.first == QStringLiteral("Scheduled") && oneWaiting.second,
                        "a chat with one message waiting does not say so")
                && note(threeWaiting.first == QStringLiteral("3 scheduled"),
                        "a chat with several waiting does not say how many")
                && note(waitingBehindADraft.first.isEmpty() && !waitingBehindADraft.second,
                        "a draft and a scheduled message are claimed at once")
                && note((previewTop - titleBottom) <= 8.0, "name/preview gap")
                && note(preview->implicitHeight() <= 22.0, "preview height")
                && note(!preview->property("text").toString().contains(QStringLiteral("<br>")), "preview line break")
                && note(preview->property("text").toString().contains(QStringLiteral("line Second")), "preview text")
                && note(unplayedVoiceMarked, "unplayed voice note marked in the list")
                && note(playedVoiceUnmarked, "played voice note no longer marked in the list")
                && note(ownVoiceUnmarked, "our own recording not marked as waiting")
                && note(deletedMarked, "a deleted last message has no no-entry mark in the list")
                && note(noticePlain, "a timer notice in the list has a \"You:\" or ticks")
                && note(groupNotice.startsWith(QStringLiteral("+1 555-000-0003 turned on disappearing messages. New messages will disappear from this chat 7 days")),
                        "a group's timer notice does not name an unsaved member by number")
                && note(bubble && bubble->width() < 360.0, "bubble width")
                && note(tail && qFuzzyIsNull(tail->rotation()) && tail->z() >= 0.0, "bubble tail")
                && note(runTailHidden, "a bubble that continues a run has a tail or a square corner")
                // WhatsApp Web's tail is 8 device pixels wide and 14 tall, and
                // it starts exactly where the bubble ends: a rounded corner
                // behind it left a notch between the two.
                && note(tail && qAbs(tail->width() - 6.4) < 0.01 && qAbs(tail->height() - 11.2) < 0.01,
                        "tail measurements")
                // This delegate is one of the reader's own messages, so the
                // tail is on the right and that corner is the square one.
                && note(bubble && qAbs(tail->x() - bubble->width()) < 0.01
                            && qFuzzyIsNull(bubble->property("topRightRadius").toReal())
                            && bubble->property("topLeftRadius").toReal() > 0.0,
                        "tail joins a square corner")
            ? EXIT_SUCCESS
            : EXIT_FAILURE;
    }
    if (messageLayoutTest) {
        QQmlComponent component(&engine, QUrl(QStringLiteral("qrc:/qt/qml/org/whatsappgo/qml/MessageDelegate.qml")));
        const qreal paneWidth = 1000;
        bool passed = true;
        const auto require = [&passed](bool condition, const QString &description) {
            if (!condition) {
                passed = false;
                qInfo().noquote() << QStringLiteral("FAIL: ") + description;
            }
        };

        // A long unbroken line must wrap inside a bubble that stays a fraction
        // of the conversation width instead of stretching across the pane.
        QVariantMap longMessage{
            {QStringLiteral("id"), QStringLiteral("long-line")},
            {QStringLiteral("body"), QStringLiteral("https://en.wikipedia.org/wiki/B4-4 %1").arg(QString(400, QLatin1Char('x')))},
            {QStringLiteral("kind"), QStringLiteral("text")},
            {QStringLiteral("from_me"), true},
            {QStringLiteral("timestamp"), 0},
            {QStringLiteral("status"), QStringLiteral("read")},
        };
        std::unique_ptr<QObject> longDelegate(component.createWithInitialProperties({
            {QStringLiteral("width"), paneWidth},
            {QStringLiteral("modelData"), longMessage},
        }));
        if (!longDelegate)
            return WHATSAPPGO_TEST_FAILURE();
        QCoreApplication::processEvents();
        auto *longBubble = qobject_cast<QQuickItem *>(longDelegate->findChild<QObject *>(QStringLiteral("messageBubble")));
        auto *longBody = qobject_cast<QQuickItem *>(longDelegate->findChild<QObject *>(QStringLiteral("messageBody")));
        if (!longBubble || !longBody)
            return WHATSAPPGO_TEST_FAILURE();
        qInfo().noquote() << QStringLiteral("long-line bubble width=%1 pane=%2 ratio=%3")
                                 .arg(longBubble->width()).arg(paneWidth).arg(longBubble->width() / paneWidth);
        require(longBubble->width() <= paneWidth * 0.70,
                QStringLiteral("bubble %1 exceeds 70%% of the %2 pane").arg(longBubble->width()).arg(paneWidth));
        require(longBubble->width() >= 200.0,
                QStringLiteral("bubble %1 collapsed below a readable width").arg(longBubble->width()));
        require(longDelegate->property("bodyFontSize").toInt() >= 15,
                QStringLiteral("message body text is smaller than 15 px"));
        require(longDelegate->property("horizontalPadding").toReal() >= 11.0,
                QStringLiteral("message bubble horizontal padding is below 11 px"));

        const auto bodyLeft = longBody->mapToItem(longBubble, QPointF(0, 0)).x();
        const auto bodyRight = longBody->mapToItem(longBubble, QPointF(longBody->width(), 0)).x();
        qInfo().noquote() << QStringLiteral("body left=%1 right=%2 bubble=%3").arg(bodyLeft).arg(bodyRight).arg(longBubble->width());
        require(bodyLeft >= 8.0, QStringLiteral("left padding %1 is below 8").arg(bodyLeft));
        require(longBubble->width() - bodyRight >= 8.0,
                QStringLiteral("right padding %1 is below 8").arg(longBubble->width() - bodyRight));

        // Right-to-left text must keep the same padding on the side it starts from.
        QVariantMap rtlMessage = longMessage;
        rtlMessage[QStringLiteral("id")] = QStringLiteral("rtl-line");
        rtlMessage[QStringLiteral("body")] = QStringLiteral("אני ממש שוקל לפטר אותה בעקבות הסרטון שראיתי אתמול בערב על כל הנושא הזה");
        std::unique_ptr<QObject> rtlDelegate(component.createWithInitialProperties({
            {QStringLiteral("width"), paneWidth},
            {QStringLiteral("modelData"), rtlMessage},
        }));
        if (!rtlDelegate)
            return WHATSAPPGO_TEST_FAILURE();
        QCoreApplication::processEvents();
        auto *rtlBubble = qobject_cast<QQuickItem *>(rtlDelegate->findChild<QObject *>(QStringLiteral("messageBubble")));
        auto *rtlBody = qobject_cast<QQuickItem *>(rtlDelegate->findChild<QObject *>(QStringLiteral("messageBody")));
        if (!rtlBubble || !rtlBody)
            return WHATSAPPGO_TEST_FAILURE();
        const auto rtlRight = rtlBody->mapToItem(rtlBubble, QPointF(rtlBody->width(), 0)).x();
        qInfo().noquote() << QStringLiteral("rtl bubble width=%1 body right=%2").arg(rtlBubble->width()).arg(rtlRight);
        require(rtlBubble->width() <= paneWidth * 0.70,
                QStringLiteral("RTL bubble %1 exceeds 70%% of the pane").arg(rtlBubble->width()));
        require(rtlBubble->width() - rtlRight >= 8.0,
                QStringLiteral("RTL right padding %1 is below 8").arg(rtlBubble->width() - rtlRight));

        // A message that is nothing but emoji is drawn at twice body size, the
        // way WhatsApp Web draws one. Sent on its own an emoji is the message
        // rather than punctuation in it.
        const auto bodyPixelSize = [](QObject *delegate) {
            auto *body = delegate->findChild<QObject *>(QStringLiteral("messageBody"));
            return body ? qvariant_cast<QFont>(body->property("font")).pixelSize() : -1;
        };
        QVariantMap emojiMessage{
            {QStringLiteral("id"), QStringLiteral("emoji-only")},
            {QStringLiteral("kind"), QStringLiteral("text")},
            {QStringLiteral("body"), QStringLiteral("\U0001F60D")},
            {QStringLiteral("timestamp"), 0},
        };
        std::unique_ptr<QObject> emojiDelegate(component.createWithInitialProperties({
            {QStringLiteral("width"), paneWidth},
            {QStringLiteral("modelData"), emojiMessage},
        }));
        if (!emojiDelegate)
            return WHATSAPPGO_TEST_FAILURE();
        QCoreApplication::processEvents();
        const int ordinarySize = longDelegate->property("bodyFontSize").toInt();
        require(emojiDelegate->property("emojiOnlyBody").toBool(),
                QStringLiteral("a message holding only an emoji was not recognised as one"));
        require(bodyPixelSize(emojiDelegate.get()) == ordinarySize * 2,
                QStringLiteral("an emoji on its own is drawn at %1 px, want %2")
                    .arg(bodyPixelSize(emojiDelegate.get())).arg(ordinarySize * 2));

        // An emoji among words is punctuation, and enlarging the sentence
        // around it would be worse than leaving the emoji small.
        QVariantMap emojiWithWords = emojiMessage;
        emojiWithWords[QStringLiteral("id")] = QStringLiteral("emoji-and-words");
        emojiWithWords[QStringLiteral("body")] = QStringLiteral("\U0001F60D lovely");
        std::unique_ptr<QObject> mixedDelegate(component.createWithInitialProperties({
            {QStringLiteral("width"), paneWidth},
            {QStringLiteral("modelData"), emojiWithWords},
        }));
        if (!mixedDelegate)
            return WHATSAPPGO_TEST_FAILURE();
        QCoreApplication::processEvents();
        require(!mixedDelegate->property("emojiOnlyBody").toBool()
                    && bodyPixelSize(mixedDelegate.get()) == ordinarySize,
                QStringLiteral("a sentence containing an emoji was enlarged too"));

        // Bubbles must hug their text. Emoji, links, and quoted replies are
        // the shapes that previously stretched to the full conversation width.
        struct Shape {
            const char *name;
            QVariantMap message;
        };
        const QList<Shape> shapes{
            {"emoji", {{QStringLiteral("id"), QStringLiteral("s1")}, {QStringLiteral("kind"), QStringLiteral("text")},
                       {QStringLiteral("body"), QStringLiteral("\U0001F60A")}}},
            {"short", {{QStringLiteral("id"), QStringLiteral("s2")}, {QStringLiteral("kind"), QStringLiteral("text")},
                       {QStringLiteral("body"), QStringLiteral("ok")}}},
            {"link", {{QStringLiteral("id"), QStringLiteral("s3")}, {QStringLiteral("kind"), QStringLiteral("text")},
                      {QStringLiteral("body"), QStringLiteral("https://www.youtube.com/watch?v=5DdABvSTA0I")}}},
            {"reply", {{QStringLiteral("id"), QStringLiteral("s4")}, {QStringLiteral("kind"), QStringLiteral("text")},
                       {QStringLiteral("body"), QStringLiteral("yes")},
                       {QStringLiteral("reply_to"), QStringLiteral("s3")},
                       {QStringLiteral("reply_preview"), QStringLiteral("https://www.youtube.com/watch?v=5DdABvSTA0I")}}},
            {"reaction", {{QStringLiteral("id"), QStringLiteral("s5")}, {QStringLiteral("kind"), QStringLiteral("text")},
                          {QStringLiteral("body"), QStringLiteral("hi")},
                          {QStringLiteral("reactions"), QVariantList{QVariantMap{{QStringLiteral("emoji"), QStringLiteral("\U0001F44D")}}}}}},
        };
        for (const auto &shape : shapes) {
            auto payload = shape.message;
            payload.insert(QStringLiteral("timestamp"), 0);
            payload.insert(QStringLiteral("status"), QStringLiteral("received"));
            payload.insert(QStringLiteral("from_me"), false);
            std::unique_ptr<QObject> shapeDelegate(component.createWithInitialProperties({
                {QStringLiteral("width"), paneWidth},
                {QStringLiteral("modelData"), payload},
            }));
            if (!shapeDelegate)
                return WHATSAPPGO_TEST_FAILURE();
            QCoreApplication::processEvents();
            auto *shapeBubble = qobject_cast<QQuickItem *>(shapeDelegate->findChild<QObject *>(QStringLiteral("messageBubble")));
            if (shapeBubble == nullptr)
                return WHATSAPPGO_TEST_FAILURE();
            qInfo().noquote() << QStringLiteral("shape %1 bubble=%2").arg(QString::fromLatin1(shape.name)).arg(shapeBubble->width());
            require(shapeBubble->width() <= 460.0,
                    QStringLiteral("%1 bubble is %2 px wide; it should hug its text")
                        .arg(QString::fromLatin1(shape.name)).arg(shapeBubble->width()));
        }

        // A delegate is reused for messages from either side. Rebinding it must
        // not leave the bubble stretched across the conversation.
        QVariantMap outgoing{
            {QStringLiteral("id"), QStringLiteral("reuse-1")}, {QStringLiteral("kind"), QStringLiteral("text")},
            {QStringLiteral("body"), QStringLiteral("a message that is long enough to need most of the bubble width")},
            {QStringLiteral("from_me"), true}, {QStringLiteral("timestamp"), 0}, {QStringLiteral("status"), QStringLiteral("read")},
        };
        std::unique_ptr<QObject> reused(component.createWithInitialProperties({
            {QStringLiteral("width"), paneWidth},
            {QStringLiteral("modelData"), outgoing},
        }));
        if (!reused)
            return WHATSAPPGO_TEST_FAILURE();
        QCoreApplication::processEvents();
        auto *reusedBubble = qobject_cast<QQuickItem *>(reused->findChild<QObject *>(QStringLiteral("messageBubble")));
        if (reusedBubble == nullptr)
            return WHATSAPPGO_TEST_FAILURE();
        const auto outgoingWidth = reusedBubble->width();
        const auto twoLetterMessage = [](int round) {
            return QVariantMap{
                {QStringLiteral("id"), QStringLiteral("reuse-%1").arg(round + 2)},
                {QStringLiteral("kind"), QStringLiteral("text")},
                {QStringLiteral("body"), QStringLiteral("ok")},
                {QStringLiteral("from_me"), round % 2 == 0},
                {QStringLiteral("timestamp"), 0},
                {QStringLiteral("status"), QStringLiteral("received")},
            };
        };
        // The same message drawn by a fresh delegate is the width to match.
        // A fixed number would depend on the clock: "7:00 PM" is wider than
        // "19:00", and macOS and Windows runners use a 12-hour clock. Without
        // a window nothing polishes the meta row, so the reused one keeps the
        // first message's ticks: allow those few pixels, not a stretch.
        qreal freshWidth[2] = {0, 0};
        for (int side = 0; side < 2; ++side) {
            std::unique_ptr<QObject> fresh(component.createWithInitialProperties({
                {QStringLiteral("width"), paneWidth},
                {QStringLiteral("modelData"), twoLetterMessage(side)},
            }));
            QCoreApplication::processEvents();
            auto *freshBubble = fresh ? qobject_cast<QQuickItem *>(fresh->findChild<QObject *>(QStringLiteral("messageBubble"))) : nullptr;
            if (freshBubble == nullptr)
                return WHATSAPPGO_TEST_FAILURE();
            freshWidth[side] = freshBubble->width();
        }
        for (int round = 0; round < 4; ++round) {
            reused->setProperty("modelData", twoLetterMessage(round));
            QCoreApplication::processEvents();
            qInfo().noquote() << QStringLiteral("reuse round %1 from_me=%2 bubble=%3 fresh=%4")
                                     .arg(round).arg(round % 2 == 0).arg(reusedBubble->width()).arg(freshWidth[round % 2]);
            require(reusedBubble->width() <= qMax(freshWidth[0], freshWidth[1]) + 8.0 && freshWidth[round % 2] < outgoingWidth,
                    QStringLiteral("after reuse the bubble is %1 px wide for a two-letter message; fresh it is %2")
                        .arg(reusedBubble->width()).arg(freshWidth[round % 2]));
        }

        // A photo that has only its inline thumbnail must still be shown,
        // rather than reduced to a download row.
        QImage thumbnail(64, 48, QImage::Format_ARGB32_Premultiplied);
        thumbnail.fill(QColor(QStringLiteral("#25D366")));
        const auto thumbnailPath = QDir(QDir::tempPath()).filePath(QStringLiteral("whatsappgo-layout-thumb.jpg"));
        if (!thumbnail.save(thumbnailPath, "JPG"))
            return WHATSAPPGO_TEST_FAILURE();
        const QVariantMap photo{
            {QStringLiteral("id"), QStringLiteral("photo-1")},
            {QStringLiteral("kind"), QStringLiteral("image")},
            {QStringLiteral("body"), QStringLiteral("caption")},
            {QStringLiteral("media_thumbnail"), thumbnailPath},
            {QStringLiteral("media_mime"), QStringLiteral("image/jpeg")},
            {QStringLiteral("from_me"), true},
            {QStringLiteral("timestamp"), 0},
            {QStringLiteral("status"), QStringLiteral("read")},
        };
        std::unique_ptr<QObject> photoDelegate(component.createWithInitialProperties({
            {QStringLiteral("width"), paneWidth},
            {QStringLiteral("modelData"), photo},
        }));
        if (!photoDelegate)
            return WHATSAPPGO_TEST_FAILURE();
        QCoreApplication::processEvents();
        auto *photoImage = qobject_cast<QQuickItem *>(photoDelegate->findChild<QObject *>(QStringLiteral("messageMedia")));
        auto *photoBubble = qobject_cast<QQuickItem *>(photoDelegate->findChild<QObject *>(QStringLiteral("messageBubble")));
        require(photoImage != nullptr && photoImage->isVisible(),
                QStringLiteral("photo thumbnail is not displayed"));
        require(photoBubble != nullptr && photoBubble->width() <= paneWidth * 0.70,
                QStringLiteral("photo bubble is wider than 70%% of the pane"));

        // A video with a thumbnail shows the same preview plus a play control.
        QVariantMap video = photo;
        video[QStringLiteral("id")] = QStringLiteral("video-1");
        video[QStringLiteral("kind")] = QStringLiteral("video");
        video[QStringLiteral("body")] = QString();
        std::unique_ptr<QObject> videoDelegate(component.createWithInitialProperties({
            {QStringLiteral("width"), paneWidth},
            {QStringLiteral("modelData"), video},
        }));
        if (!videoDelegate)
            return WHATSAPPGO_TEST_FAILURE();
        QCoreApplication::processEvents();
        auto *videoImage = qobject_cast<QQuickItem *>(videoDelegate->findChild<QObject *>(QStringLiteral("messageMedia")));
        auto *playBadge = qobject_cast<QQuickItem *>(videoDelegate->findChild<QObject *>(QStringLiteral("mediaPlayBadge")));
        require(videoImage != nullptr && videoImage->isVisible(),
                QStringLiteral("video thumbnail is not displayed"));
        require(playBadge != nullptr && playBadge->isVisible(),
                QStringLiteral("video play badge is missing"));
        // Its length sits in the corner, as in WhatsApp; a video with no
        // known length shows none.
        auto *noLength = qobject_cast<QQuickItem *>(videoDelegate->findChild<QObject *>(QStringLiteral("videoDuration")));
        require(noLength != nullptr && !noLength->isVisible(), QStringLiteral("a video with no length shows one"));
        video[QStringLiteral("media_duration")] = 60;
        videoDelegate->setProperty("modelData", video);
        QCoreApplication::processEvents();
        auto *length = qobject_cast<QQuickItem *>(videoDelegate->findChild<QObject *>(QStringLiteral("videoDuration")));
        QStringList lengthTexts;
        if (length != nullptr) {
            for (auto *child : length->findChildren<QQuickItem *>())
                if (child->property("text").isValid())
                    lengthTexts << child->property("text").toString();
        }
        require(length != nullptr && length->isVisible() && lengthTexts.contains(QStringLiteral("1:00")),
                QStringLiteral("a one-minute video does not show 1:00: %1").arg(lengthTexts.join(QLatin1Char(','))));

        // A stored video on screen is drawn from the poster made from its own
        // file, at the poster's shape, even with no still in the message: a
        // video this device sent had none and was an empty box. The poster is
        // put in the cache here, since a decoder is not on every machine.
        {
            QTemporaryDir videoDir;
            auto *posters = engine.singletonInstance<VideoPosters *>(QStringLiteral("org.whatsappgo"), QStringLiteral("VideoPosters"));
            const auto storedVideo = videoDir.filePath(QStringLiteral("sent.mp4"));
            QFile videoFile(storedVideo);
            const bool written = videoDir.isValid() && videoFile.open(QIODevice::WriteOnly) && videoFile.write("not decoded here") > 0;
            videoFile.close();
            const auto posterPath = posters ? posters->cachePath(QFileInfo(storedVideo)) : QString();
            QImage tallFrame(360, 640, QImage::Format_RGB32);
            tallFrame.fill(Qt::darkCyan);
            const bool seeded = written && !posterPath.isEmpty() && QDir().mkpath(QFileInfo(posterPath).path())
                && tallFrame.save(posterPath, "JPEG");
            require(seeded, QStringLiteral("the poster fixture could not be written"));
            QQmlComponent posterListComponent(&engine);
            posterListComponent.setData(R"QML(
                import QtQuick
                import org.whatsappgo
                ListView {
                    id: list
                    width: 1000
                    height: 2000
                    delegate: MessageDelegate { width: list.width }
                }
            )QML", QUrl(QStringLiteral("qrc:/video-poster-test.qml")));
            std::unique_ptr<QObject> posterList(posterListComponent.create());
            QVariantMap sentVideo{
                {QStringLiteral("id"), QStringLiteral("video-sent")},
                {QStringLiteral("chat_jid"), QStringLiteral("123@s.whatsapp.net")},
                {QStringLiteral("kind"), QStringLiteral("video")},
                {QStringLiteral("from_me"), true},
                {QStringLiteral("timestamp"), 1000},
                {QStringLiteral("status"), QStringLiteral("read")},
                {QStringLiteral("media_path"), storedVideo},
                {QStringLiteral("media_duration"), 60},
            };
            if (posterList)
                posterList->setProperty("model", QVariantList{sentVideo});
            QCoreApplication::processEvents();
            QQuickItem *row = nullptr;
            if (posterList) {
                QMetaObject::invokeMethod(posterList.get(), "forceLayout");
                QMetaObject::invokeMethod(posterList.get(), "itemAtIndex", Q_RETURN_ARG(QQuickItem *, row), Q_ARG(int, 0));
            }
            auto *posterImage = row ? qobject_cast<QQuickItem *>(row->findChild<QObject *>(QStringLiteral("messageMedia"))) : nullptr;
            const auto shownSource = posterImage ? posterImage->property("source").toUrl().toLocalFile() : QString();
            require(posterImage != nullptr && posterImage->isVisible() && shownSource == posterPath,
                    QStringLiteral("a stored video is not drawn from its poster: %1").arg(shownSource));
            // 170 is the height for a picture of unknown shape; a tall one
            // takes the tallest frame the conversation allows.
            require(posterImage != nullptr && posterImage->height() >= 300,
                    QStringLiteral("a tall video is not drawn at the poster's shape: %1x%2")
                        .arg(posterImage ? posterImage->width() : 0).arg(posterImage ? posterImage->height() : 0));
            QFile::remove(posterPath);
        }

        // A GIF in view plays by itself, as in WhatsApp, with no click. One
        // whose file is not here yet keeps its play badge, and none plays
        // while chat animations are not allowed. What is checked is that its
        // player is asked for, not that it draws: a frame from a video
        // decoder is not something every machine running this can give.
        QQmlComponent gifListComponent(&engine);
        gifListComponent.setData(R"QML(
            import QtQuick
            import org.whatsappgo
            ListView {
                id: list
                width: 1000
                height: 2000
                property bool allowed: true
                delegate: MessageDelegate { width: list.width; gifAutoplay: list.allowed }
            }
        )QML", QUrl(QStringLiteral("qrc:/gif-autoplay-test.qml")));
        QVariantMap storedGif = video;
        storedGif[QStringLiteral("id")] = QStringLiteral("gif-stored");
        storedGif[QStringLiteral("gif_playback")] = true;
        storedGif[QStringLiteral("media_path")] = QStringLiteral("/nonexistent/whatsappgo-gif-test.mp4");
        QVariantMap remoteGif = video;
        remoteGif[QStringLiteral("id")] = QStringLiteral("gif-remote");
        remoteGif[QStringLiteral("gif_playback")] = true;
        std::unique_ptr<QObject> gifList(gifListComponent.create());
        if (!gifList) {
            qWarning().noquote() << gifListComponent.errorString();
            return WHATSAPPGO_TEST_FAILURE();
        }
        gifList->setProperty("model", QVariantList{storedGif, remoteGif});
        QMetaObject::invokeMethod(gifList.get(), "forceLayout");
        QCoreApplication::processEvents();
        const auto gifPart = [&](int index, const QString &name) -> QQuickItem * {
            QQuickItem *row = nullptr;
            QMetaObject::invokeMethod(gifList.get(), "itemAtIndex", Q_RETURN_ARG(QQuickItem *, row), Q_ARG(int, index));
            return row ? qobject_cast<QQuickItem *>(row->findChild<QObject *>(name)) : nullptr;
        };
        const auto gifPlays = [&](int index) {
            auto *loader = gifPart(index, QStringLiteral("messageAnimation"));
            return loader != nullptr && loader->property("active").toBool();
        };
        require(gifPlays(0), QStringLiteral("a stored GIF in view does not play by itself"));
        require(!gifPlays(1), QStringLiteral("a GIF with no file asked for a player"));
        auto *remoteBadge = gifPart(1, QStringLiteral("mediaPlayBadge"));
        require(remoteBadge != nullptr && remoteBadge->isVisible(),
                QStringLiteral("a GIF with no file lost its play badge"));
        gifList->setProperty("allowed", false);
        QCoreApplication::processEvents();
        require(!gifPlays(0), QStringLiteral("a GIF kept playing while chat animations were not allowed"));

        // WhatsApp Web draws a sticker straight onto the conversation: no
        // panel behind it, no border, and no tail. Ours arrived in a bubble,
        // which framed a transparent image in a white box.
        QVariantMap stickerMessage = photo;
        stickerMessage[QStringLiteral("id")] = QStringLiteral("sticker-1");
        stickerMessage[QStringLiteral("kind")] = QStringLiteral("sticker");
        stickerMessage[QStringLiteral("body")] = QString();
        stickerMessage[QStringLiteral("from_me")] = false;
        std::unique_ptr<QObject> stickerDelegate(component.createWithInitialProperties({
            {QStringLiteral("width"), paneWidth},
            {QStringLiteral("modelData"), stickerMessage},
        }));
        if (!stickerDelegate)
            return WHATSAPPGO_TEST_FAILURE();
        QCoreApplication::processEvents();
        auto *stickerBubble = qobject_cast<QQuickItem *>(stickerDelegate->findChild<QObject *>(QStringLiteral("messageBubble")));
        auto *stickerTail = qobject_cast<QQuickItem *>(stickerDelegate->findChild<QObject *>(QStringLiteral("messageTail")));
        auto *stickerImage = qobject_cast<QQuickItem *>(stickerDelegate->findChild<QObject *>(QStringLiteral("messageMedia")));
        if (stickerBubble == nullptr || stickerTail == nullptr)
            return WHATSAPPGO_TEST_FAILURE();
        const auto stickerBackground = qvariant_cast<QColor>(stickerBubble->property("color"));
        const auto stickerBorder = QQmlProperty(stickerBubble, QStringLiteral("border.width")).read().toReal();
        qInfo().noquote() << QStringLiteral("sticker background alpha=%1 border=%2 tail=%3")
                                 .arg(stickerBackground.alpha()).arg(stickerBorder).arg(stickerTail->isVisible());
        require(stickerBackground.alpha() == 0, QStringLiteral("a sticker is drawn on a bubble"));
        require(stickerBorder == 0.0, QStringLiteral("a sticker has a bubble border"));
        require(!stickerTail->isVisible(), QStringLiteral("a sticker has a bubble tail"));
        require(stickerImage != nullptr && stickerImage->isVisible(),
                QStringLiteral("the sticker image is not displayed"));
        // A photo keeps its bubble; only stickers lose it.
        require(qvariant_cast<QColor>(photoBubble->property("color")).alpha() > 0,
                QStringLiteral("a photo lost its bubble as well"));

        // WhatsApp's Lottie stickers (application/was) are no picture Qt can
        // read. One with the PNG thumbnail WhatsApp may send shows that, never
        // the animation file; one without says what it is, with no Retry that
        // could never help. A WebP sticker whose file is gone still offers it.
        const auto stickerWith = [&](const QString &id, const QString &mime, const QString &path,
                                     const QString &thumbnail) {
            QVariantMap message = stickerMessage;
            message[QStringLiteral("id")] = id;
            message[QStringLiteral("media_mime")] = mime;
            message[QStringLiteral("media_path")] = path;
            message[QStringLiteral("media_thumbnail")] = thumbnail;
            return std::unique_ptr<QObject>(component.createWithInitialProperties({
                {QStringLiteral("width"), paneWidth},
                {QStringLiteral("modelData"), message},
            }));
        };
        const auto stickerPart = [](const std::unique_ptr<QObject> &delegate, const QString &name) {
            return qobject_cast<QQuickItem *>(delegate->findChild<QObject *>(name));
        };
        const auto settle = [](const std::function<bool()> &done) {
            QElapsedTimer waited;
            waited.start();
            while (!done() && waited.elapsed() < 3000)
                QCoreApplication::processEvents(QEventLoop::AllEvents, 20);
            return done();
        };
        const auto missingWas = QDir(QDir::tempPath()).filePath(QStringLiteral("whatsappgo-layout-missing.was"));
        auto lottieThumbnail = stickerWith(QStringLiteral("lottie-1"), QStringLiteral("application/was"),
                                           missingWas, thumbnailPath);
        auto lottieBare = stickerWith(QStringLiteral("lottie-2"), QStringLiteral("application/was"), missingWas, QString());
        auto lostWebp = stickerWith(QStringLiteral("webp-lost"), QStringLiteral("image/webp"),
                                    QDir(QDir::tempPath()).filePath(QStringLiteral("whatsappgo-layout-missing.webp")),
                                    QString());
        if (!lottieThumbnail || !lottieBare || !lostWebp)
            return WHATSAPPGO_TEST_FAILURE();
        auto *lottieImage = stickerPart(lottieThumbnail, QStringLiteral("messageMedia"));
        require(settle([&] { return lottieImage != nullptr && lottieImage->isVisible(); })
                    && lottieImage->property("source").toUrl().toLocalFile() == thumbnailPath,
                QStringLiteral("a Lottie sticker with a thumbnail does not show it"));
        auto *bareLabel = stickerPart(lottieBare, QStringLiteral("stickerUnavailable"));
        auto *bareRetry = stickerPart(lottieBare, QStringLiteral("stickerRetry"));
        require(settle([&] { return bareLabel != nullptr && bareLabel->isVisible(); })
                    && bareLabel->property("text").toString() == QStringLiteral("Animated sticker")
                    && bareRetry != nullptr && !bareRetry->isVisible(),
                QStringLiteral("a Lottie sticker with nothing to show is not called an animated sticker without Retry"));
        auto *lostLabel = stickerPart(lostWebp, QStringLiteral("stickerUnavailable"));
        auto *lostRetry = stickerPart(lostWebp, QStringLiteral("stickerRetry"));
        require(settle([&] { return lostLabel != nullptr && lostLabel->isVisible(); })
                    && lostLabel->property("text").toString() == QStringLiteral("Sticker unavailable")
                    && lostRetry != nullptr && lostRetry->isVisible(),
                QStringLiteral("a WebP sticker whose file is gone no longer offers Retry"));

        // Playback is a lazy singleton. A video must wait until Main's overlay
        // has supplied its VideoOutput; starting the decoder against a null
        // surface produces audio with a permanently blank video pane.
        QQmlEngine isolatedPlaybackEngine;
        auto *playback = isolatedPlaybackEngine.singletonInstance<QObject *>(
            QStringLiteral("org.whatsappgo"), QStringLiteral("Playback"));
        require(playback != nullptr, QStringLiteral("video playback singleton is unavailable"));
        if (playback != nullptr) {
            const bool started = QMetaObject::invokeMethod(
                playback, "start",
                Q_ARG(QVariant, QVariant(QStringLiteral("layout-video"))),
                Q_ARG(QVariant, QVariant(QStringLiteral("/tmp/not-opened-before-surface.mp4"))),
                Q_ARG(QVariant, QVariant(true)));
            require(started, QStringLiteral("video playback start function is unavailable"));
            require(playback->property("waitingForVideoSurface").toBool(),
                    QStringLiteral("video playback started before its display surface existed"));
            QMetaObject::invokeMethod(playback, "stop");

            // Asking for a recording that is not on disk yet waits for the
            // download. One recording reaching its end used to throw that
            // request away, and the recording the reader had asked for then
            // never played at all.
            QMetaObject::invokeMethod(
                playback, "start",
                Q_ARG(QVariant, QVariant(QStringLiteral("waiting-voice-note"))),
                Q_ARG(QVariant, QVariant(QString())),
                Q_ARG(QVariant, QVariant(false)));
            require(playback->property("pendingId").toString() == QStringLiteral("waiting-voice-note"),
                    QStringLiteral("a recording that has to be downloaded is not waiting for its file"));
            require(QMetaObject::invokeMethod(playback, "finishCurrent"),
                    QStringLiteral("playback cannot end a recording without cancelling a download"));
            require(playback->property("pendingId").toString() == QStringLiteral("waiting-voice-note"),
                    QStringLiteral("the recording that ended cancelled the download of the next one"));
            // Closing the player deliberately does put the request down.
            QMetaObject::invokeMethod(playback, "stop");
            require(playback->property("pendingId").toString().isEmpty(),
                    QStringLiteral("stopping playback left a download request behind"));
        }

        // The other person's name belongs above group messages only.
        for (const auto &chatJid : {QStringLiteral("123@s.whatsapp.net"), QStringLiteral("456@g.us")}) {
            const bool group = chatJid.endsWith(QStringLiteral("@g.us"));
            const QVariantMap incoming{
                {QStringLiteral("id"), QStringLiteral("sender-%1").arg(chatJid)},
                {QStringLiteral("chat_jid"), chatJid},
                {QStringLiteral("kind"), QStringLiteral("text")},
                {QStringLiteral("body"), QStringLiteral("hello")},
                {QStringLiteral("sender_name"), QStringLiteral("Zone Yalo")},
                {QStringLiteral("from_me"), false},
                {QStringLiteral("timestamp"), 0},
                {QStringLiteral("status"), QStringLiteral("received")},
            };
            std::unique_ptr<QObject> senderDelegate(component.createWithInitialProperties({
                {QStringLiteral("width"), paneWidth},
                {QStringLiteral("modelData"), incoming},
            }));
            if (!senderDelegate)
                return WHATSAPPGO_TEST_FAILURE();
            QCoreApplication::processEvents();
            bool shown = false;
            for (auto *label : senderDelegate->findChildren<QQuickItem *>()) {
                if (label->property("text").toString() == QStringLiteral("Zone Yalo") && label->isVisible())
                    shown = true;
            }
            qInfo().noquote() << QStringLiteral("sender name in %1 shown=%2").arg(chatJid).arg(shown);
            require(shown == group,
                    group ? QStringLiteral("a group message does not name its sender")
                          : QStringLiteral("a one-to-one message repeats the other person's name"));
        }

        // A message that is only emoji is drawn large, the way WhatsApp draws
        // it. The size steps down as the count grows and returns to the body
        // size once a run of them reads as text rather than as a reaction.
        const auto bodySizeFor = [&](const QString &body, const QString &kind) {
            QVariantMap emojiMessage{
                {QStringLiteral("id"), QStringLiteral("emoji-") + body},
                {QStringLiteral("kind"), kind},
                {QStringLiteral("body"), body},
                {QStringLiteral("from_me"), false},
                {QStringLiteral("timestamp"), 0},
                {QStringLiteral("status"), QStringLiteral("received")},
            };
            std::unique_ptr<QObject> emojiDelegate(component.createWithInitialProperties({
                {QStringLiteral("width"), paneWidth},
                {QStringLiteral("modelData"), emojiMessage},
            }));
            if (!emojiDelegate)
                return -1;
            QCoreApplication::processEvents();
            auto *emojiBody = emojiDelegate->findChild<QObject *>(QStringLiteral("messageBody"));
            return emojiBody ? qvariant_cast<QFont>(emojiBody->property("font")).pixelSize() : -1;
        };
        // An enlarged emoji message still sits on one line. The bubble is
        // sized from a hidden measurer, and if that measures the text
        // differently from the way the editor draws it, the message wraps.
        const auto lineCountFor = [&](const QString &body) {
            QVariantMap emojiMessage{
                {QStringLiteral("id"), QStringLiteral("emoji-lines-") + body},
                {QStringLiteral("kind"), QStringLiteral("text")},
                {QStringLiteral("body"), body},
                {QStringLiteral("from_me"), false},
                {QStringLiteral("timestamp"), 0},
                {QStringLiteral("status"), QStringLiteral("received")},
            };
            std::unique_ptr<QObject> emojiDelegate(component.createWithInitialProperties({
                {QStringLiteral("width"), paneWidth},
                {QStringLiteral("modelData"), emojiMessage},
            }));
            if (!emojiDelegate)
                return -1;
            QCoreApplication::processEvents();
            auto *emojiBody = emojiDelegate->findChild<QObject *>(QStringLiteral("messageBody"));
            return emojiBody ? emojiBody->property("lineCount").toInt() : -1;
        };
        const int twoEmojiLines = lineCountFor(QStringLiteral("\U0001F641\U0001F641"));
        const int fourEmojiLines = lineCountFor(QStringLiteral("\U0001F642\U0001F642\U0001F642\U0001F642"));
        const int sentenceLines = lineCountFor(QStringLiteral("Bueno, kangaloni"));
        qInfo().noquote() << QStringLiteral("emoji lines two=%1 four=%2 sentence=%3")
                             .arg(twoEmojiLines).arg(fourEmojiLines).arg(sentenceLines);
        require(twoEmojiLines == 1, QStringLiteral("two enlarged emoji wrap onto a second line"));
        require(fourEmojiLines == 1, QStringLiteral("four enlarged emoji wrap onto a second line"));
        require(sentenceLines == 1, QStringLiteral("a short sentence wraps onto a second line"));

        const int plainSize = bodySizeFor(QStringLiteral("Bueno, kangaloni"), QStringLiteral("text"));
        const int twoEmoji = bodySizeFor(QStringLiteral("\U0001F641\U0001F641"), QStringLiteral("text"));
        const int fiveEmoji = bodySizeFor(QStringLiteral("\U0001F600\U0001F600\U0001F600\U0001F600\U0001F600"),
                                          QStringLiteral("text"));
        const int manyEmoji = bodySizeFor(QStringLiteral("\U0001F600\U0001F600\U0001F600\U0001F600"
                                                         "\U0001F600\U0001F600\U0001F600\U0001F600"),
                                          QStringLiteral("text"));
        const int mixedText = bodySizeFor(QStringLiteral("nada de eso? \U0001F641"), QStringLiteral("text"));
        const int photoCaption = bodySizeFor(QStringLiteral("\U0001F641\U0001F641"), QStringLiteral("image"));
        qInfo().noquote() << QStringLiteral("emoji sizes plain=%1 two=%2 five=%3 many=%4 mixed=%5 caption=%6")
                             .arg(plainSize).arg(twoEmoji).arg(fiveEmoji)
                             .arg(manyEmoji).arg(mixedText).arg(photoCaption);
        require(plainSize > 0, QStringLiteral("the message body has no font size"));
        require(twoEmoji == plainSize * 2,
                QStringLiteral("a message of two emoji is not drawn at twice the body size"));
        require(fiveEmoji == plainSize * 2,
                QStringLiteral("five emoji are not drawn at twice the body size"));
        require(manyEmoji == plainSize * 2,
                QStringLiteral("a run of emoji is not drawn at twice the body size"));
        require(mixedText == plainSize,
                QStringLiteral("emoji alongside words are drawn large"));
        require(photoCaption == plainSize,
                QStringLiteral("a photo caption of emoji is drawn large"));

        // A shared contact and a shared place get cards, not bare rows.
        const QVariantMap sharedContact{
            {QStringLiteral("id"), QStringLiteral("contact-1")},
            {QStringLiteral("kind"), QStringLiteral("contact")},
            {QStringLiteral("body"), QStringLiteral("Jamie Doe")},
            {QStringLiteral("contact_name"), QStringLiteral("Jamie Doe")},
            {QStringLiteral("contact_phone"), QStringLiteral("+57 300 1234567")},
            {QStringLiteral("contact_count"), 1},
            {QStringLiteral("from_me"), false},
            {QStringLiteral("timestamp"), 0},
            {QStringLiteral("status"), QStringLiteral("received")},
        };
        std::unique_ptr<QObject> contactDelegate(component.createWithInitialProperties({
            {QStringLiteral("width"), paneWidth},
            {QStringLiteral("modelData"), sharedContact},
        }));
        if (!contactDelegate)
            return WHATSAPPGO_TEST_FAILURE();
        QCoreApplication::processEvents();
        auto *sharedCard = qobject_cast<QQuickItem *>(contactDelegate->findChild<QObject *>(QStringLiteral("contactCard")));
        auto *sharedCardAction = qobject_cast<QQuickItem *>(contactDelegate->findChild<QObject *>(QStringLiteral("contactAction")));
        auto *contactFallback = qobject_cast<QQuickItem *>(contactDelegate->findChild<QObject *>(QStringLiteral("mediaAction")));
        require(sharedCard != nullptr && sharedCard->isVisible() && sharedCard->height() > 40.0,
                QStringLiteral("shared contact has no card"));
        require(sharedCardAction != nullptr && sharedCardAction->isVisible(),
                QStringLiteral("shared contact offers no way to message them"));
        // WhatsApp Web puts both actions under a rule across the card, each
        // taking half of it. A card that only offers one of them, or one whose
        // actions are a different size from each other, is not that card.
        auto *sharedCardSave = qobject_cast<QQuickItem *>(contactDelegate->findChild<QObject *>(QStringLiteral("contactSaveAction")));
        require(sharedCardSave != nullptr && sharedCardSave->isVisible(),
                QStringLiteral("shared contact offers no way to keep them"));
        require(sharedCardAction->isEnabled() && sharedCardSave->isEnabled(),
                QStringLiteral("shared contact with a number refuses both of its actions"));
        require(qAbs(sharedCardAction->width() - sharedCardSave->width()) < 1.0,
                QStringLiteral("the two contact actions are not the same width"));
        // Both sit in a row of their own, so their own y is that row's: the
        // question is where they are on the card, which is what the reader
        // sees.
        const auto messageOnCard = sharedCardAction->mapToItem(sharedCard, QPointF(0, 0));
        const auto saveOnCard = sharedCardSave->mapToItem(sharedCard, QPointF(0, 0));
        require(messageOnCard.y() > sharedCard->height() / 2
                    && qAbs(messageOnCard.y() - saveOnCard.y()) < 1.0
                    && saveOnCard.x() > messageOnCard.x(),
                QStringLiteral("the contact actions are not side by side under the name"));
        require(contactFallback == nullptr || !contactFallback->isVisible(),
                QStringLiteral("shared contact still shows the plain attachment row"));

        QImage mapThumb(120, 80, QImage::Format_ARGB32_Premultiplied);
        mapThumb.fill(QColor(QStringLiteral("#8FBF7F")));
        const auto mapPath = QDir(QDir::tempPath()).filePath(QStringLiteral("whatsappgo-map.jpg"));
        if (!mapThumb.save(mapPath, "JPG"))
            return WHATSAPPGO_TEST_FAILURE();
        const QVariantMap sharedPlace{
            {QStringLiteral("id"), QStringLiteral("place-1")},
            {QStringLiteral("kind"), QStringLiteral("location")},
            {QStringLiteral("body"), QStringLiteral("Bogot\u00E1")},
            {QStringLiteral("latitude"), 4.60971},
            {QStringLiteral("longitude"), -74.08175},
            {QStringLiteral("media_thumbnail"), mapPath},
            {QStringLiteral("from_me"), false},
            {QStringLiteral("timestamp"), 0},
            {QStringLiteral("status"), QStringLiteral("received")},
        };
        std::unique_ptr<QObject> placeDelegate(component.createWithInitialProperties({
            {QStringLiteral("width"), paneWidth},
            {QStringLiteral("modelData"), sharedPlace},
        }));
        if (!placeDelegate)
            return WHATSAPPGO_TEST_FAILURE();
        QCoreApplication::processEvents();
        auto *placeCard = qobject_cast<QQuickItem *>(placeDelegate->findChild<QObject *>(QStringLiteral("locationCard")));
        auto *placeMap = qobject_cast<QQuickItem *>(placeDelegate->findChild<QObject *>(QStringLiteral("locationMap")));
        require(placeCard != nullptr && placeCard->isVisible() && placeCard->height() > 100.0,
                QStringLiteral("shared place has no card"));
        require(placeMap != nullptr && placeMap->isVisible(), QStringLiteral("shared place shows no map"));
        QFile::remove(mapPath);

        // A short message keeps its timestamp on the same line.
        const QVariantMap shortMessage{
            {QStringLiteral("id"), QStringLiteral("short-1")},
            {QStringLiteral("kind"), QStringLiteral("text")},
            {QStringLiteral("body"), QStringLiteral("No")},
            {QStringLiteral("from_me"), false},
            {QStringLiteral("timestamp"), 0},
            {QStringLiteral("status"), QStringLiteral("received")},
        };
        std::unique_ptr<QObject> shortDelegate(component.createWithInitialProperties({
            {QStringLiteral("width"), paneWidth},
            {QStringLiteral("modelData"), shortMessage},
        }));
        if (!shortDelegate)
            return WHATSAPPGO_TEST_FAILURE();
        QCoreApplication::processEvents();
        auto *shortBubble = qobject_cast<QQuickItem *>(shortDelegate->findChild<QObject *>(QStringLiteral("messageBubble")));
        auto *shortBody = qobject_cast<QQuickItem *>(shortDelegate->findChild<QObject *>(QStringLiteral("messageBody")));
        if (shortBubble != nullptr && shortBody != nullptr) {
            qInfo().noquote() << QStringLiteral("short message bubble=%1 height=%2 body height=%3")
                                     .arg(shortBubble->width()).arg(shortBubble->height()).arg(shortBody->height());
            // One line of text plus padding, not two lines.
            require(shortBubble->height() <= shortBody->height() + 26.0,
                    QStringLiteral("a short message spends a second line on its timestamp"));
        }

        // Delivery marks are one overlapping symbol, not two spaced ticks.
        struct ReceiptCase {
            const char *status;
            bool doubleTick;
            bool blue;
        };
        for (const auto &receiptCase : {ReceiptCase{"sent", false, false}, ReceiptCase{"delivered", true, false},
                                        ReceiptCase{"read", true, true}, ReceiptCase{"played", true, true}}) {
            const QVariantMap sent{
                {QStringLiteral("id"), QStringLiteral("receipt-%1").arg(QString::fromLatin1(receiptCase.status))},
                {QStringLiteral("kind"), QStringLiteral("text")},
                {QStringLiteral("body"), QStringLiteral("ok")},
                {QStringLiteral("from_me"), true},
                {QStringLiteral("timestamp"), 0},
                {QStringLiteral("status"), QString::fromLatin1(receiptCase.status)},
            };
            std::unique_ptr<QObject> receiptDelegate(component.createWithInitialProperties({
                {QStringLiteral("width"), paneWidth},
                {QStringLiteral("modelData"), sent},
            }));
            if (!receiptDelegate)
                return WHATSAPPGO_TEST_FAILURE();
            QCoreApplication::processEvents();
            auto *mark = qobject_cast<QQuickItem *>(receiptDelegate->findChild<QObject *>(QStringLiteral("readReceipt")));
            if (mark == nullptr) {
                require(false, QStringLiteral("delivery mark is missing"));
                continue;
            }
            const auto width = mark->width();
            const auto seen = mark->property("seen").toBool();
            const auto separation = mark->property("tickSeparation").toReal();
            qInfo().noquote() << QStringLiteral("receipt %1 width=%2 seen=%3")
                                     .arg(QString::fromLatin1(receiptCase.status)).arg(width).arg(seen);
            // WhatsApp's double mark is a compact, overlapping symbol. Keeping
            // it at 13 px or less catches the visually separated "✓ ✓" shape
            // while still leaving the second stroke distinct at 1x scale.
            require(receiptCase.doubleTick ? (width > 11.0 && width <= 13.0) : qFuzzyCompare(width, 11.0),
                    QStringLiteral("%1 mark is %2 px wide").arg(QString::fromLatin1(receiptCase.status)).arg(width));
            require(receiptCase.doubleTick ? (separation > 0.0 && separation <= 3.0) : qFuzzyIsNull(separation),
                    QStringLiteral("%1 tick separation is %2 px")
                        .arg(QString::fromLatin1(receiptCase.status)).arg(separation));
            require(seen == receiptCase.blue,
                    QStringLiteral("%1 mark colour is wrong").arg(QString::fromLatin1(receiptCase.status)));
        }

        // A link preview shows the page the sender's client resolved.
        QImage linkThumb(120, 63, QImage::Format_ARGB32_Premultiplied);
        linkThumb.fill(QColor(QStringLiteral("#1DAA61")));
        const auto linkThumbPath = QDir(QDir::tempPath()).filePath(QStringLiteral("whatsappgo-link.jpg"));
        if (!linkThumb.save(linkThumbPath, "JPG"))
            return WHATSAPPGO_TEST_FAILURE();
        const QVariantMap linkMessage{
            {QStringLiteral("id"), QStringLiteral("link-1")},
            {QStringLiteral("kind"), QStringLiteral("text")},
            {QStringLiteral("body"), QStringLiteral("https://claude.ai/code/artifact/fcd8ee2f-d34e-47c0-a99c-d1487b78202d")},
            {QStringLiteral("link_url"), QStringLiteral("https://claude.ai/code/artifact/fcd8ee2f-d34e-47c0-a99c-d1487b78202d")},
            {QStringLiteral("link_title"), QStringLiteral("A video title")},
            {QStringLiteral("link_description"), QStringLiteral("The description the sender's client resolved.")},
            {QStringLiteral("link_thumbnail"), linkThumbPath},
            {QStringLiteral("from_me"), false},
            {QStringLiteral("timestamp"), 0},
            {QStringLiteral("status"), QStringLiteral("received")},
        };
        std::unique_ptr<QObject> linkDelegate(component.createWithInitialProperties({
            {QStringLiteral("width"), paneWidth},
            {QStringLiteral("modelData"), linkMessage},
        }));
        if (!linkDelegate)
            return WHATSAPPGO_TEST_FAILURE();
        QCoreApplication::processEvents();
        auto *card = qobject_cast<QQuickItem *>(linkDelegate->findChild<QObject *>(QStringLiteral("linkPreview")));
        auto *cardImage = qobject_cast<QQuickItem *>(linkDelegate->findChild<QObject *>(QStringLiteral("linkPreviewImage")));
        auto *linkHover = linkDelegate->findChild<QObject *>(QStringLiteral("messageLinkHover"));
        auto *linkBubble = qobject_cast<QQuickItem *>(linkDelegate->findChild<QObject *>(QStringLiteral("messageBubble")));
        require(card != nullptr && card->isVisible(), QStringLiteral("link preview card is missing"));
        require(cardImage != nullptr && cardImage->isVisible(), QStringLiteral("link preview picture is missing"));
        if (cardImage != nullptr)
            require(cardImage->height() > 150.0, QStringLiteral("link preview picture is too short"));
        require(linkHover != nullptr, QStringLiteral("message links have no pointing-hand hover handler"));
        if (card != nullptr && linkBubble != nullptr) {
            qInfo().noquote() << QStringLiteral("link card width=%1 height=%2 bubble=%3")
                                     .arg(card->width()).arg(card->height()).arg(linkBubble->width());
            require(card->height() > 60.0, QStringLiteral("link preview card has no height"));
            require(linkBubble->width() <= paneWidth * 0.70, QStringLiteral("link bubble is too wide"));
            require(linkBubble->width() <= 450.0, QStringLiteral("long URL expanded the link bubble"));
        }
        QFile::remove(linkThumbPath);

        // Pasting a URL shows its resolved Open Graph card above the composer
        // before anything is sent.
        QQmlComponent composerPreviewComponent(&engine);
        composerPreviewComponent.setData("import QtQuick\nimport org.whatsappgo\nComposerLinkPreview {}",
                                         QUrl(QStringLiteral("composer-preview-test.qml")));
        std::unique_ptr<QObject> composerPreview(composerPreviewComponent.createWithInitialProperties({
            {QStringLiteral("width"), 720},
            {QStringLiteral("preview"), QVariantMap{
                {QStringLiteral("url"), QStringLiteral("https://yahoo.com")},
                {QStringLiteral("title"), QStringLiteral("Yahoo | Mail, Weather, Search")},
                {QStringLiteral("description"), QStringLiteral("Latest news coverage and more.")},
            }},
        }));
        if (!composerPreview) {
            qWarning().noquote() << composerPreviewComponent.errorString();
            require(false, QStringLiteral("composer link preview could not be created"));
        } else {
            QCoreApplication::processEvents();
            auto *previewItem = qobject_cast<QQuickItem *>(composerPreview.get());
            auto *previewTitle = composerPreview->findChild<QObject *>(QStringLiteral("composerLinkPreviewTitle"));
            require(previewItem != nullptr && previewItem->isVisible() && previewItem->height() >= 90.0,
                    QStringLiteral("pasted link has no composer OG card"));
            require(previewTitle != nullptr
                        && previewTitle->property("text").toString().startsWith(QStringLiteral("Yahoo")),
                    QStringLiteral("composer OG title is missing"));
        }

        // A voice note plays inside the window, so it shows a compact player
        // rather than a row that hands the file to the desktop.
        const QVariantMap voice{
            {QStringLiteral("id"), QStringLiteral("voice-1")},
            {QStringLiteral("kind"), QStringLiteral("audio")},
            {QStringLiteral("media_path"), QStringLiteral("/tmp/whatsappgo-voice.ogg")},
            {QStringLiteral("media_mime"), QStringLiteral("audio/ogg")},
            {QStringLiteral("media_duration"), 9},
            {QStringLiteral("audio_waveform"), QVariantList{10, 40, 90, 55, 20, 70, 35, 80}},
            {QStringLiteral("from_me"), false},
            {QStringLiteral("timestamp"), 0},
            {QStringLiteral("status"), QStringLiteral("received")},
        };
        std::unique_ptr<QObject> voiceDelegate(component.createWithInitialProperties({
            {QStringLiteral("width"), paneWidth},
            {QStringLiteral("modelData"), voice},
        }));
        if (!voiceDelegate)
            return WHATSAPPGO_TEST_FAILURE();
        QCoreApplication::processEvents();
        auto *voiceRow = qobject_cast<QQuickItem *>(voiceDelegate->findChild<QObject *>(QStringLiteral("voiceRow")));
        auto *voicePlay = qobject_cast<QQuickItem *>(voiceDelegate->findChild<QObject *>(QStringLiteral("voicePlayButton")));
        auto *voiceOpen = qobject_cast<QQuickItem *>(voiceDelegate->findChild<QObject *>(QStringLiteral("mediaAction")));
        auto *voiceBubble = qobject_cast<QQuickItem *>(voiceDelegate->findChild<QObject *>(QStringLiteral("messageBubble")));
        require(voiceRow != nullptr && voiceRow->isVisible(), QStringLiteral("voice note has no player row"));
        require(voicePlay != nullptr && voicePlay->isVisible(), QStringLiteral("voice note has no play control"));
        require(voiceOpen == nullptr || !voiceOpen->isVisible(),
                QStringLiteral("voice note still offers the desktop open action"));
        auto *voiceProgress = qobject_cast<QQuickItem *>(voiceDelegate->findChild<QObject *>(QStringLiteral("voiceProgress")));
        auto *voiceAvatar = qobject_cast<QQuickItem *>(voiceDelegate->findChild<QObject *>(QStringLiteral("voiceAvatar")));
        auto *voiceDuration = voiceDelegate->findChild<QObject *>(QStringLiteral("voiceDuration"));
        require(voiceProgress != nullptr && voiceProgress->isVisible(), QStringLiteral("voice note has no waveform"));
        require(voiceAvatar != nullptr && voiceAvatar->isVisible() && voiceAvatar->width() >= 40.0,
                QStringLiteral("voice note has no sender avatar"));
        // While it plays, the picture's place is the speed button's: 1x,
        // 1.5x, 2x and round again, as in WhatsApp.
        {
            auto *playback = engine.singletonInstance<QObject *>(QStringLiteral("org.whatsappgo"), QStringLiteral("Playback"));
            auto *speed = qobject_cast<QQuickItem *>(voiceDelegate->findChild<QObject *>(QStringLiteral("voiceSpeedButton")));
            const bool hiddenIdle = speed && !speed->isVisible();
            QStringList seen;
            bool avatarGone = false;
            if (playback && speed) {
                playback->setProperty("currentId", QStringLiteral("voice-1"));
                QCoreApplication::processEvents();
                avatarGone = speed->isVisible() && voiceAvatar && !voiceAvatar->isVisible();
                for (int tap = 0; tap < 4; ++tap) {
                    seen << speed->property("text").toString();
                    QMetaObject::invokeMethod(speed, "clicked");
                    QCoreApplication::processEvents();
                }
                playback->setProperty("currentId", QString());
                playback->setProperty("voiceRate", 1.0);
                QCoreApplication::processEvents();
            }
            require(hiddenIdle && avatarGone && seen.join(QLatin1Char('|')) == QString::fromUtf8("1\u00d7|1.5\u00d7|2\u00d7|1\u00d7")
                        && voiceAvatar && voiceAvatar->isVisible(),
                    QStringLiteral("voice speed button: hidden while idle %1, in the picture's place while playing %2, steps %3")
                        .arg(hiddenIdle).arg(avatarGone).arg(seen.join(QLatin1Char('|'))));
        }
        auto *waveformRow = qobject_cast<QQuickItem *>(voiceDelegate->findChild<QObject *>(QStringLiteral("voiceWaveform")));
        if (waveformRow != nullptr) {
            // One rounded bar per amplitude the sender recorded.
            const auto bars = waveformRow->childItems();
            int drawn = 0;
            for (auto *bar : bars) {
                if (bar->width() > 0 && bar->height() >= 3)
                    ++drawn;
            }
            qInfo().noquote() << QStringLiteral("waveform row %1x%2 children=%3 drawn=%4")
                                     .arg(waveformRow->width()).arg(waveformRow->height()).arg(bars.size()).arg(drawn);
            require(drawn >= 8, QStringLiteral("waveform drew %1 bars, expected one per amplitude").arg(drawn));
        } else {
            require(false, QStringLiteral("waveform row is missing"));
        }
        require(voiceDuration != nullptr && voiceDuration->property("visible").toBool()
                    && voiceDuration->property("text").toString() == QStringLiteral("0:09"),
                QStringLiteral("voice note does not show its length"));

        // The handle. Without one a recording gives no sign that it can be
        // moved through, and no sign of where it has reached.
        auto *voiceHandle = qobject_cast<QQuickItem *>(voiceDelegate->findChild<QObject *>(QStringLiteral("voiceHandle")));
        auto *voiceScrub = qobject_cast<QQuickItem *>(voiceDelegate->findChild<QObject *>(QStringLiteral("voiceScrubArea")));
        require(voiceHandle != nullptr && voiceHandle->isVisible() && voiceHandle->width() >= 10.0,
                QStringLiteral("voice note has no handle to move"));
        require(voiceScrub != nullptr && voiceScrub->isEnabled()
                    && voiceProgress != nullptr && voiceScrub->width() >= voiceProgress->width() - 0.5,
                QStringLiteral("the handle cannot be dragged across the whole waveform"));
        if (voiceHandle != nullptr && voiceProgress != nullptr) {
            require(voiceHandle->x() <= 1.0,
                    QStringLiteral("a recording nobody has played starts its handle at %1, not at the beginning")
                        .arg(voiceHandle->x()));
            // A drag has to show where it is going while it is happening.
            voiceDelegate->setProperty("voiceScrub", 0.5);
            QCoreApplication::processEvents();
            const auto wanted = voiceProgress->width() / 2 - voiceHandle->width() / 2;
            require(qAbs(voiceHandle->x() - wanted) <= 1.5,
                    QStringLiteral("dragging to the middle put the handle at %1, expected %2")
                        .arg(voiceHandle->x()).arg(wanted));
            voiceDelegate->setProperty("voiceScrub", -1.0);
            QCoreApplication::processEvents();
        }

        // The play mark is solid here, while every other one in the interface
        // is an outline. An outlined triangle on a recording reads as some
        // other control.
        require(voicePlay != nullptr
                    && voicePlay->property("iconSource").toUrl().fileName() == QStringLiteral("play-filled.svg"),
                QStringLiteral("the play mark on a recording is an outline"));

        // A recording that has been listened to says so with a blue handle,
        // whoever listened. These are the two colours the web client uses, not
        // the blue on a read message, which reports a different thing.
        const QColor unplayedGreen(QStringLiteral("#09D261"));
        const QColor listenedBlue(QStringLiteral("#4FC3F7"));
        require(voiceHandle != nullptr && voiceHandle->property("color").value<QColor>() == unplayedGreen,
                QStringLiteral("a recording nobody has played is not marked as waiting to be"));

        const auto voiceWith = [&](bool mine, const QString &status) {
            QVariantMap message = voice;
            message[QStringLiteral("id")] = QStringLiteral("voice-") + status
                + (mine ? QStringLiteral("-mine") : QString());
            message[QStringLiteral("from_me")] = mine;
            message[QStringLiteral("status")] = status;
            return message;
        };
        const auto delegateFor = [&](const QVariantMap &message) {
            return std::unique_ptr<QObject>(component.createWithInitialProperties({
                {QStringLiteral("width"), paneWidth},
                {QStringLiteral("modelData"), message},
            }));
        };
        auto heardDelegate = delegateFor(voiceWith(true, QStringLiteral("played")));
        auto deliveredDelegate = delegateFor(voiceWith(true, QStringLiteral("delivered")));
        // Theirs, played here: the reader's own listening turns this one.
        auto listenedDelegate = delegateFor(voiceWith(false, QStringLiteral("played")));
        auto arrivedDelegate = delegateFor(voiceWith(false, QStringLiteral("received")));
        if (!heardDelegate || !deliveredDelegate || !listenedDelegate || !arrivedDelegate)
            return WHATSAPPGO_TEST_FAILURE();
        QCoreApplication::processEvents();
        const auto handleColour = [](const std::unique_ptr<QObject> &delegate) {
            auto *handle = delegate->findChild<QObject *>(QStringLiteral("voiceHandle"));
            return handle == nullptr ? QColor() : handle->property("color").value<QColor>();
        };
        const auto playTint = [](const std::unique_ptr<QObject> &delegate) {
            auto *play = delegate->findChild<QObject *>(QStringLiteral("voicePlayButton"));
            return play == nullptr ? QColor() : play->property("iconTint").value<QColor>();
        };
        require(handleColour(heardDelegate) == listenedBlue,
                QStringLiteral("a recording of ours that was listened to does not mark its handle"));
        require(playTint(heardDelegate) == listenedBlue,
                QStringLiteral("a recording of ours that was listened to does not mark its play control"));
        require(handleColour(deliveredDelegate) == unplayedGreen,
                QStringLiteral("a recording of ours that only arrived is shown as listened to"));
        require(playTint(deliveredDelegate) != listenedBlue,
                QStringLiteral("a recording of ours that only arrived marks its play control as heard"));
        require(handleColour(listenedDelegate) == listenedBlue,
                QStringLiteral("a recording this reader has played is still marked as waiting"));
        // The reader knows they pressed it. Only the handle reports it back.
        require(playTint(listenedDelegate) != listenedBlue,
                QStringLiteral("a recording this reader played marks its own play control"));
        require(handleColour(arrivedDelegate) == unplayedGreen,
                QStringLiteral("a recording that arrived and was never played is marked as heard"));
        if (voiceRow != nullptr) {
            qInfo().noquote() << QStringLiteral("voice row height=%1").arg(voiceRow->height());
            require(voiceRow->height() <= 56.0,
                    QStringLiteral("voice row is %1 px tall, expected a compact control").arg(voiceRow->height()));
        }
        if (voiceBubble != nullptr) {
            require(voiceBubble->width() <= paneWidth * 0.70,
                    QStringLiteral("voice bubble %1 exceeds 70%% of the pane").arg(voiceBubble->width()));
        }

        // Without any local file a document still offers its download action.
        const QVariantMap document{
            {QStringLiteral("id"), QStringLiteral("doc-1")},
            {QStringLiteral("kind"), QStringLiteral("document")},
            {QStringLiteral("media_name"), QStringLiteral("report.pdf")},
            {QStringLiteral("from_me"), false},
            {QStringLiteral("timestamp"), 0},
            {QStringLiteral("status"), QStringLiteral("received")},
        };
        std::unique_ptr<QObject> documentDelegate(component.createWithInitialProperties({
            {QStringLiteral("width"), paneWidth},
            {QStringLiteral("modelData"), document},
        }));
        if (!documentDelegate)
            return WHATSAPPGO_TEST_FAILURE();
        QCoreApplication::processEvents();
        auto *documentAction = qobject_cast<QQuickItem *>(documentDelegate->findChild<QObject *>(QStringLiteral("mediaAction")));
        require(documentAction != nullptr && documentAction->isVisible(),
                QStringLiteral("document download action is missing"));
        QFile::remove(thumbnailPath);
        return passed ? EXIT_SUCCESS : EXIT_FAILURE;
    }
    if (messageScrollTest) {
        auto *mainRoot = engine.rootObjects().isEmpty() ? nullptr : engine.rootObjects().constFirst();
        auto *messageList = mainRoot
            ? qobject_cast<QQuickItem *>(mainRoot->findChild<QObject *>(QStringLiteral("messageList")))
            : nullptr;
        auto *messages = qobject_cast<MessageListModel *>(backend.messages());
        if (messageList == nullptr || messages == nullptr)
            return WHATSAPPGO_TEST_FAILURE();

        bool passed = true;
        const auto require = [&passed](bool condition, const QString &description) {
            if (!condition) {
                passed = false;
                qInfo().noquote() << QStringLiteral("FAIL: ") + description;
            }
        };
        const auto settle = [] {
            QEventLoop loop;
            QTimer::singleShot(80, &loop, &QEventLoop::quit);
            loop.exec();
        };
        QTemporaryDir scrollMediaDirectory;
        const auto scrollPreviewPath = scrollMediaDirectory.filePath(QStringLiteral("scroll-preview.jpg"));
        QImage scrollPreview(640, 360, QImage::Format_RGB32);
        scrollPreview.fill(QColor(QStringLiteral("#25D366")));
        require(scrollPreview.save(scrollPreviewPath),
                QStringLiteral("the mixed-height scroll fixture could not be written"));
        // Today's, one day for all, and recent enough to delete for everyone,
        // but past WhatsApp's 15 minutes for an edit: just after midnight
        // today's messages would still be editable, so yesterday's are used.
        const QDate fixtureDay = QTime::currentTime() < QTime(0, 20) ? QDate::currentDate().addDays(-1) : QDate::currentDate();
        const qint64 today = QDateTime(fixtureDay, QTime(0, 0)).toMSecsSinceEpoch();
        const auto makeMessage = [&scrollPreviewPath, today](int index) {
            QVariantMap result{
                {QStringLiteral("id"), QStringLiteral("scroll-%1").arg(index)},
                {QStringLiteral("kind"), QStringLiteral("text")},
                {QStringLiteral("body"), QStringLiteral("Message %1 with enough text to exercise row layout").arg(index)},
                {QStringLiteral("from_me"), index % 2 == 0},
                {QStringLiteral("timestamp"), today + index * 1000},
                {QStringLiteral("status"), QStringLiteral("read")},
            };
            if (index > 0 && index % 9 == 0) {
                result.insert(QStringLiteral("kind"), QStringLiteral("image"));
                result.insert(QStringLiteral("media_path"), scrollPreviewPath);
                result.insert(QStringLiteral("media_thumbnail"), scrollPreviewPath);
            } else if (index > 0 && index % 7 == 0) {
                result.insert(QStringLiteral("body"),
                              QStringLiteral("A deliberately taller message %1\nwith several lines\n"
                                             "so the wheel test crosses mixed delegate heights\n"
                                             "without changing its logical direction.").arg(index));
            }
            return result;
        };

        messageList->setProperty("initialPositionPending", true);
        messages->reset(QVariantList{makeMessage(0)});
        settle();
        require(messageList->property("contentY").toReal()
                    >= messageList->property("originY").toReal()
                        + messageList->property("contentHeight").toReal()
                        - messageList->height() - 48.0,
                QStringLiteral("a short conversation did not open at its tail"));
        require(messageList->property("topMargin").toReal() > messageList->height() / 2.0,
                QStringLiteral("a short conversation starts at the top instead of growing upward from the composer"));

        QVariantList history;
        for (int index = 0; index < 80; ++index)
            history.append(makeMessage(index));
        messageList->setProperty("initialPositionPending", true);
        messages->reset(history);
        settle();
        require(messageList->property("contentY").toReal()
                    >= messageList->property("originY").toReal()
                        + messageList->property("contentHeight").toReal()
                        - messageList->height() - 48.0,
                QStringLiteral("a full conversation did not open at its newest message"));
        // A long chat opens with Web's room between its newest row and the
        // composer, as a short one does.
        {
            QQuickItem *newest = nullptr;
            QMetaObject::invokeMethod(messageList, "forceLayout");
            QMetaObject::invokeMethod(messageList, "itemAtIndex", Q_RETURN_ARG(QQuickItem *, newest), Q_ARG(int, 0));
            const bool narrowWindow = applicationWindow && applicationWindow->property("narrow").toBool();
            const bool touchWindow = applicationWindow && applicationWindow->property("touchFirst").toBool();
            const qreal room = newest ? messageList->height() - newest->mapToItem(messageList, QPointF(0, newest->height())).y() : -1;
            require(qAbs(room - (narrowWindow ? 10 : touchWindow ? 18 : 16)) <= 1,
                    QStringLiteral("a long chat's newest row ends %1 px above the list's bottom").arg(room));
        }

        // Exercise the same event path as a physical mouse wheel, delivered
        // directly to WhatsAppGo's QQuickWindow so desktop focus or another
        // application cannot affect the result.
        //
        // With no daemon to talk to the window sits on the pairing page, which
        // leaves the conversation split hidden, so the ListView is not
        // hit-testable and the wheel would land on nothing. The reveal goes
        // through QQmlProperty because a plain setVisible leaves the
        // `visible: backend.loggedIn` binding in place, and the next failed
        // reconnect re-hides the split mid-test.
        for (QQuickItem *ancestor = messageList; ancestor != nullptr; ancestor = ancestor->parentItem())
            QQmlProperty(ancestor, QStringLiteral("visible")).write(true);
        QCoreApplication::processEvents();
        settle();

        // Both taken after the reveal: showing the split relays out the list, so a
        // point or a tail captured before it would no longer describe the list the
        // wheel lands on.
        const qreal wheelTailY = messageList->property("contentY").toReal();
        const QPointF wheelPosition = messageList->mapToScene(
            QPointF(messageList->width() / 2.0, messageList->height() / 2.0));
        const QPointF globalWheelPosition = applicationWindow != nullptr
            ? QPointF(applicationWindow->mapToGlobal(wheelPosition.toPoint()))
            : wheelPosition;
        qreal previousWheelY = wheelTailY;
        bool wheelWasMonotonic = true;
        for (int tick = 0; tick < 16; ++tick) {
            if (applicationWindow != nullptr)
                qt_handleWheelEvent(applicationWindow, wheelPosition, globalWheelPosition,
                                    QPoint(), QPoint(0, 120), Qt::NoModifier,
                                    Qt::NoScrollPhase);
            QEventLoop wheelTickLoop;
            QTimer::singleShot(40, &wheelTickLoop, &QEventLoop::quit);
            wheelTickLoop.exec();
            const qreal currentWheelY = messageList->property("contentY").toReal();
            if (currentWheelY - 1.0 > previousWheelY)
                wheelWasMonotonic = false;
            previousWheelY = currentWheelY;
        }
        settle();
        require(wheelWasMonotonic,
                QStringLiteral("mixed-height rows made physical mouse-wheel scrolling jump backwards"));
        require(messageList->property("contentY").toReal() < wheelTailY - 400.0,
                QStringLiteral("physical mouse-wheel events stalled before reaching older messages"));

        QMetaObject::invokeMethod(messageList, "cancelFlick");
        messageList->setProperty("followTail", true);
        QMetaObject::invokeMethod(messageList, "scheduleTailPosition");
        settle();

        messageList->setProperty("followTail", true);
        messages->upsert(makeMessage(80));
        settle();
        require(messageList->property("contentY").toReal()
                    >= messageList->property("originY").toReal()
                        + messageList->property("contentHeight").toReal()
                        - messageList->height() - 48.0,
                QStringLiteral("an appended message moved a tail-following conversation away from the bottom"));

        const qreal tailY = messageList->property("contentY").toReal();
        messageList->setProperty("followTail", false);
        messageList->setProperty("contentY", tailY - 220.0);
        const qreal readingY = messageList->property("contentY").toReal();
        messages->upsert(makeMessage(81));
        settle();
        require(qAbs(messageList->property("contentY").toReal() - readingY) < 2.0,
                QStringLiteral("an appended message interrupted a reader browsing older history"));

        // A wheel gesture can begin in the same event-loop turn as an
        // appended row or a late media-size update. Reader movement must win
        // over that already queued tail position instead of being snapped
        // back to the newest message.
        messageList->setProperty("followTail", true);
        QMetaObject::invokeMethod(messageList, "scheduleTailPosition");
        settle();
        const qreal gestureTailY = messageList->property("contentY").toReal();
        messages->upsert(makeMessage(82));
        const bool movementStarted = QMetaObject::invokeMethod(messageList, "movementStarted");
        messageList->setProperty("contentY", gestureTailY - 220.0);
        const qreal gestureReadingY = messageList->property("contentY").toReal();
        settle();
        require(movementStarted,
                QStringLiteral("the message list did not expose its movement-start signal"));
        require(!messageList->property("followTail").toBool(),
                QStringLiteral("starting reader movement did not release the tail anchor"));
        require(qAbs(messageList->property("contentY").toReal() - gestureReadingY) < 2.0,
                QStringLiteral("a queued tail update snapped an active reader gesture back to the bottom"));

        // The timer marks its one-frame tail correction as positioningTail.
        // A wheel event can land during that exact frame; it must still cancel
        // tail following instead of being undone by the queued callLater.
        messageList->setProperty("followTail", true);
        messageList->setProperty("positioningTail", true);
        const bool releasedDuringPositioning = QMetaObject::invokeMethod(messageList, "releaseTail");
        require(releasedDuringPositioning,
                QStringLiteral("the message list did not expose its tail-release function"));
        require(!messageList->property("followTail").toBool(),
                QStringLiteral("a wheel gesture during tail positioning did not release the tail anchor"));
        messageList->setProperty("positioningTail", false);

        // Avatar/title refreshes emit selectedChatChanged for the chat that is
        // already open. They must not arm another initial tail jump, otherwise
        // the next incoming row snaps a reader out of older history.
        messages->clear();
        const bool preparedChat = QMetaObject::invokeMethod(
            messageList, "prepareForChat", Q_ARG(QVariant, QVariant(QStringLiteral("stable@lid"))),
            Q_ARG(QVariant, QVariant(false)));
        require(preparedChat, QStringLiteral("the message list did not expose its chat-position function"));
        messageList->setProperty("initialPositionPending", false);
        QMetaObject::invokeMethod(
            messageList, "prepareForChat", Q_ARG(QVariant, QVariant(QStringLiteral("stable@lid"))),
            Q_ARG(QVariant, QVariant(false)));
        require(!messageList->property("initialPositionPending").toBool(),
                QStringLiteral("refreshing metadata for the open chat re-armed its initial tail jump"));

        // Entering the top threshold must request another local history page
        // without installing a WheelHandler in front of ListView. The latter
        // consumes physical mouse-wheel ticks on Qt 6.8 even when configured
        // with blocking=false.
        auto *olderMessagesTimer = messageList->findChild<QObject *>(QStringLiteral("olderMessagesTimer"));
        messages->reset(history);
        settle();
        if (olderMessagesTimer != nullptr)
            QMetaObject::invokeMethod(olderMessagesTimer, "stop");
        messageList->setProperty("positioningTail", false);
        const qreal historyStart = messageList->property("originY").toReal();
        messageList->setProperty("contentY", historyStart + 200.0);
        messageList->setProperty("contentY", historyStart + 40.0);
        require(olderMessagesTimer != nullptr && olderMessagesTimer->property("running").toBool(),
                QStringLiteral("entering the top boundary did not request older messages"));
        if (olderMessagesTimer != nullptr)
            QMetaObject::invokeMethod(olderMessagesTimer, "stop");

        // Returning to a chat in the same session must paint its last local
        // page synchronously instead of showing an empty conversation while
        // another RPC round trip completes.
        backend.openChat(QStringLiteral("cache-a@s.whatsapp.net"), QStringLiteral("Cache A"));
        messages->reset(QVariantList{makeMessage(90)});
        backend.openChat(QStringLiteral("cache-b@s.whatsapp.net"), QStringLiteral("Cache B"));
        backend.openChat(QStringLiteral("cache-a@s.whatsapp.net"), QStringLiteral("Cache A"));
        require(messages->count() == 1
                    && messages->at(0).value(QStringLiteral("id")).toString() == QStringLiteral("scroll-90"),
                QStringLiteral("returning to a viewed chat did not restore its messages immediately"));

        // Check the newest delegate itself, not Qt's estimated contentHeight:
        // an estimate can say "near tail" while the final lines are clipped.
        // The row ends the list's header above the composer: flush with the
        // viewport sat it on the composer, and overshoot clips it.
        const auto newestAtBottom = [&] {
            QQmlExpression bottom(qmlContext(messageList), messageList, QStringLiteral(
                "(function() { var row = itemAtIndex(0); if (!row) return -1; "
                "var edge = mapFromItem(row, 0, row.height).y; "
                "return Math.abs(height - (headerItem ? headerItem.height : 0) - edge); })()"));
            const auto distance = bottom.evaluate().toDouble();
            if (bottom.hasError() || distance < 0 || distance > 2.0) {
                qInfo() << "Newest row outside bottom padding:" << distance;
                return false;
            }
            return true;
        };
        const auto browseOlder = [&] {
            QMetaObject::invokeMethod(messageList, "releaseTail");
            messageList->setProperty("contentY", messageList->property("contentY").toReal() - 240.0);
            settle();
        };
        backend.openChat(QStringLiteral("tail-send@lid"), QStringLiteral("Tail send"));
        messages->reset(history);
        settle();
        require(newestAtBottom(), QStringLiteral("opening a chat clips the newest message"));
        browseOlder();
        auto *composer = qobject_cast<QQuickItem *>(mainRoot->findChild<QObject *>(QStringLiteral("messageComposer")));
        if (!composer || !applicationWindow)
            return WHATSAPPGO_TEST_FAILURE();
        // The message box is WhatsApp Web's: a 52-high pill, round at 26, with
        // round 40-pixel buttons and 15-pixel text 6 after the emoji button.
        auto *pill = qobject_cast<QQuickItem *>(mainRoot->findChild<QObject *>(QStringLiteral("composerPill")));
        auto *attach = qobject_cast<QQuickItem *>(mainRoot->findChild<QObject *>(QStringLiteral("attachmentButton")));
        auto *emoji = qobject_cast<QQuickItem *>(mainRoot->findChild<QObject *>(QStringLiteral("emojiButton")));
        if (!pill || !attach || !emoji)
            return WHATSAPPGO_TEST_FAILURE();
        require(qFuzzyCompare(pill->height(), 52.0) && qFuzzyCompare(pill->property("radius").toReal(), 26.0),
                QStringLiteral("the message box is %1 high, radius %2, not 52 and 26")
                    .arg(pill->height()).arg(pill->property("radius").toReal()));
        require(qFuzzyCompare(attach->width(), 40.0) && qFuzzyCompare(emoji->width(), 40.0)
                    && qFuzzyCompare(emoji->x(), attach->x() + 40.0),
                QStringLiteral("the attach and emoji buttons are not 40 wide and side by side"));
        require(qvariant_cast<QFont>(composer->property("font")).pixelSize() == 15
                    && qFuzzyCompare(composer->property("leftPadding").toReal(), 6.0),
                QStringLiteral("the message text is not 15 px, 6 after the emoji button"));
        // A phone has WhatsApp's round green button beside the box, and a
        // locked recording takes the box's place; a desktop keeps its own.
        {
            const auto item = [mainRoot](const char *name) {
                return qobject_cast<QQuickItem *>(mainRoot->findChild<QObject *>(QLatin1String(name)));
            };
            auto *hold = item("voiceHoldButton");
            auto *send = item("messageSendButton");
            auto *panel = item("voiceRecordingPanel");
            require(hold && send && panel && pill->isVisible(), QStringLiteral("the composer's voice controls are missing"));
            const bool desktopFirst = !hold->isVisible() && send->isVisible() && !panel->isVisible();
            mainRoot->setProperty("touchFirst", true);
            settle();
            const bool phoneButtons = hold->isVisible() && !send->isVisible() && qFuzzyCompare(hold->width(), 52.0)
                && pill->mapToScene(QPointF(pill->width(), 0)).x() + 6 <= hold->mapToScene(QPointF(0, 0)).x() + 0.5
                && qAbs(pill->mapToScene(QPointF(0, pill->height())).y() - hold->mapToScene(QPointF(0, hold->height())).y()) < 0.5;
            // A send from the green button keeps the box ready for typing.
            // A button that took the focus left the keyboard open with
            // nowhere for the next words to go.
            bool sentFromButton = false;
            const auto buttonSent = QObject::connect(&backend, &RpcClient::textSendFinished, &app,
                [&sentFromButton](const QString &, const QString &, const QString &, const QString &, bool) { sentFromButton = true; });
            composer->setProperty("text", QStringLiteral("A message sent with the green button"));
            composer->forceActiveFocus();
            settle();
            // The clock beside the box is the desktop's; a phone schedules
            // from the chat menu.
            auto *scheduleButton = item("messageScheduleButton");
            auto *scheduleItem = mainRoot->findChild<QObject *>(QStringLiteral("conversationScheduleItem"));
            const bool scheduleMoved = scheduleButton && !scheduleButton->isVisible()
                && scheduleItem && scheduleItem->property("offered").toBool();
            {
                struct Thumb : QTest::QTouchEventSequence {
                    Thumb(QWindow *window, QPointingDevice *device) : QTest::QTouchEventSequence(window, device, false) {}
                };
                QPointingDevice *thumb = QTest::createTouchDevice();
                const QPoint centre = hold->mapToScene(QPointF(hold->width() / 2, hold->height() / 2)).toPoint();
                Thumb(applicationWindow, thumb).press(0, centre, applicationWindow).commit();
                settle();
                Thumb(applicationWindow, thumb).release(0, centre, applicationWindow).commit();
                settle();
            }
            for (int waited = 0; waited < 40 && !sentFromButton; ++waited)
                settle();
            QObject::disconnect(buttonSent);
            const bool keptTyping = sentFromButton && composer->hasActiveFocus()
                && composer->property("text").toString().isEmpty();
            mainRoot->setProperty("voiceMode", QStringLiteral("locked"));
            settle();
            const bool lockedShown = panel->isVisible() && !pill->isVisible() && !hold->isVisible() && panel->width() > 300;
            mainRoot->setProperty("voiceMode", QString());
            mainRoot->setProperty("touchFirst", false);
            settle();
            const bool desktopBack = !hold->isVisible() && send->isVisible() && pill->isVisible() && !panel->isVisible();
            require(scheduleMoved, QStringLiteral("on a phone the calendar is still beside the box, or not in the chat menu"));
            require(desktopFirst && phoneButtons && lockedShown && desktopBack && keptTyping,
                    QStringLiteral("the composer's voice controls: desktop %1, phone %2, locked recording %3, desktop again %4, "
                                   "box kept for typing after a send %5")
                        .arg(desktopFirst).arg(phoneButtons).arg(lockedShown).arg(desktopBack).arg(keptTyping));
        }
        // On a phone, holding a message selects it, as in WhatsApp's app: the
        // header turns into a bar with the count and the message's actions,
        // reactions float above it, and no menu opens. A tap adds the next
        // message, letting go of the last one ends it, and Back ends it too.
        {
            const auto item = [mainRoot](const char *name) {
                return qobject_cast<QQuickItem *>(mainRoot->findChild<QObject *>(QLatin1String(name)));
            };
            const auto pump = [](int milliseconds) {
                QElapsedTimer pumping;
                pumping.start();
                while (pumping.elapsed() < milliseconds)
                    QCoreApplication::processEvents(QEventLoop::AllEvents, 10);
            };
            struct Thumb : QTest::QTouchEventSequence {
                Thumb(QWindow *window, QPointingDevice *device) : QTest::QTouchEventSequence(window, device, false) {}
            };
            QPointingDevice *thumb = QTest::createTouchDevice();
            // A phone: no text selection in bubbles either (Theme.touchLinks).
            auto *touchTheme = engine.singletonInstance<QObject *>(QStringLiteral("org.whatsappgo"), QStringLiteral("Theme"));
            mainRoot->setProperty("touchFirst", true);
            touchTheme->setProperty("touchLinks", true);
            QMetaObject::invokeMethod(messageList, "positionViewAtEnd");
            QMetaObject::invokeMethod(messageList, "forceLayout");
            settle();
            // As on Android, the chat shows no scroll bar while it is still.
            {
                auto *bar = mainRoot->findChild<QObject *>(QStringLiteral("messageScrollBar"));
                auto *handle = bar ? bar->property("contentItem").value<QQuickItem *>() : nullptr;
                pump(300);
                require(bar && handle && !bar->property("active").toBool() && qFuzzyIsNull(handle->opacity())
                            && !bar->property("interactive").toBool(),
                        QStringLiteral("a phone's chat shows its scroll bar at rest (opacity %1)").arg(handle ? handle->opacity() : -1));
            }
            const auto rowAt = [&](int index) {
                QQuickItem *row = nullptr;
                QMetaObject::invokeMethod(messageList, "itemAtIndex", Q_RETURN_ARG(QQuickItem *, row), Q_ARG(int, index));
                return row;
            };
            // One's own text message and someone else's, both wholly on screen.
            const QRectF listArea(messageList->mapToScene(QPointF(0, 0)), messageList->size());
            int ownIndex = -1;
            int theirIndex = -1;
            const auto pickRows = [&] {
                ownIndex = theirIndex = -1;
                for (int index = messageList->property("count").toInt() - 1; index >= 0; --index) {
                    auto *row = rowAt(index);
                    if (!row)
                        continue;
                    const QRectF at(row->mapToScene(QPointF(0, 0)), row->size());
                    const auto data = row->property("modelData").toMap();
                    if (!listArea.contains(at) || data.value(QStringLiteral("kind")).toString() != QStringLiteral("text"))
                        continue;
                    int &slot = data.value(QStringLiteral("from_me")).toBool() ? ownIndex : theirIndex;
                    if (slot < 0)
                        slot = index;
                }
            };
            pickRows();
            auto *own = ownIndex >= 0 ? rowAt(ownIndex) : nullptr;
            auto *theirs = theirIndex >= 0 ? rowAt(theirIndex) : nullptr;
            auto *bar = item("messageSelectionBar");
            auto *count = item("messageSelectionCountLabel");
            require(own && theirs && bar && count, QStringLiteral("the selection test rows or bar are missing"));
            if (own && theirs && bar && count) {
                const auto centre = [](QQuickItem *row) {
                    return row->mapToScene(QPointF(row->width() / 2, row->height() / 2)).toPoint();
                };
                const auto tap = [&](QPoint at) {
                    Thumb(applicationWindow, thumb).press(0, at, applicationWindow).commit();
                    pump(30);
                    Thumb(applicationWindow, thumb).release(0, at, applicationWindow).commit();
                    pump(200);
                };
                const auto shown = [&](const char *name) {
                    auto *found = item(name);
                    return found && found->isVisible();
                };
                const auto popupOpen = [](QQuickItem *row, const char *name) {
                    auto *popup = row->findChild<QObject *>(QLatin1String(name));
                    return popup && popup->property("visible").toBool();
                };
                Thumb(applicationWindow, thumb).press(0, centre(own), applicationWindow).commit();
                pump(int(QGuiApplication::styleHints()->mousePressAndHoldInterval()) + 300);
                Thumb(applicationWindow, thumb).release(0, centre(own), applicationWindow).commit();
                pump(300);
                const bool heldOne = mainRoot->property("messageSelectionActive").toBool() && bar->isVisible()
                    && count->property("text").toString() == QStringLiteral("1");
                const bool noMenu = !popupOpen(own, "messageContextMenu");
                const bool pill = popupOpen(own, "quickReactionPopup");
                const bool ownBar = shown("messageSelectionReplyButton") && shown("messageSelectionStarButton")
                    && shown("messageSelectionPhoneDeleteButton") && shown("messageSelectionForwardButton")
                    && shown("messageSelectionMenuButton") && !shown("messageSelectionDeleteButton")
                    && !shown("messageSelectionEditButton");
                require(heldOne && noMenu && pill && ownBar,
                        QStringLiteral("holding a message on a phone: selected one %1, no menu %2, reactions above it %3, "
                                       "Reply/Star/Delete/Forward/menu bar %4").arg(heldOne).arg(noMenu).arg(pill).arg(ownBar));
                // The reactions float over the next row, and a tap on one of
                // them reacts. Fonts decide where they land, so the tap goes
                // to a point of the other bubble that they leave free.
                QPoint theirPoint = centre(theirs);
                if (auto *reactions = own->findChild<QObject *>(QStringLiteral("quickReactionPopup")); reactions && popupOpen(own, "quickReactionPopup")) {
                    const QRectF covered = QRectF(reactions->property("x").toReal(), reactions->property("y").toReal(),
                                                  reactions->property("width").toReal(), reactions->property("height").toReal())
                                               .adjusted(-6, -6, 6, 6);
                    auto *theirBubble = theirs->findChild<QQuickItem *>(QStringLiteral("messageBubble"));
                    for (const QPointF &at : {QPointF(0.5, 0.5), QPointF(0.15, 0.5), QPointF(0.15, 0.15), QPointF(0.15, 0.85),
                                              QPointF(0.5, 0.15), QPointF(0.5, 0.85)}) {
                        const QPoint point = theirBubble
                            ? theirBubble->mapToScene(QPointF(theirBubble->width() * at.x(), theirBubble->height() * at.y())).toPoint()
                            : theirPoint;
                        if (!covered.contains(point)) {
                            theirPoint = point;
                            break;
                        }
                    }
                }
                tap(theirPoint);
                const bool addedOne = count->property("text").toString() == QStringLiteral("2")
                    && !shown("messageSelectionReplyButton") && !shown("messageSelectionMenuButton")
                    && shown("messageSelectionStarButton") && shown("messageSelectionForwardButton")
                    // Any message can be deleted, for oneself at least.
                    && shown("messageSelectionPhoneDeleteButton") && !popupOpen(own, "quickReactionPopup");
                require(addedOne, QStringLiteral("one tap on another message did not add it (count %1, reply %2, menu %3, delete %4)")
                                      .arg(count->property("text").toString()).arg(shown("messageSelectionReplyButton"))
                                      .arg(shown("messageSelectionMenuButton")).arg(shown("messageSelectionPhoneDeleteButton")));
                // The list still scrolls under a selection. The view shows the
                // oldest messages here, so the drag goes towards newer ones:
                // the other way has only a few pixels left before the bound.
                const qreal before = messageList->property("contentY").toReal();
                const QPoint from = centre(theirs);
                Thumb(applicationWindow, thumb).press(0, from, applicationWindow).commit();
                for (int step = 1; step <= 10; ++step) {
                    Thumb(applicationWindow, thumb).move(0, from - QPoint(0, 20 * step), applicationWindow).commit();
                    pump(20);
                }
                Thumb(applicationWindow, thumb).release(0, from - QPoint(0, 200), applicationWindow).commit();
                pump(400);
                const qreal scrolled = messageList->property("contentY").toReal() - before;
                require(scrolled > 60 && count->property("text").toString() == QStringLiteral("2"),
                        QStringLiteral("a drag over a selection scrolled %1 and left %2 selected").arg(scrolled).arg(count->property("text").toString()));
                // The fling would carry on under the next taps.
                QMetaObject::invokeMethod(messageList, "cancelFlick");
                QMetaObject::invokeMethod(messageList, "positionViewAtEnd");
                QMetaObject::invokeMethod(messageList, "forceLayout");
                settle();
                // The same two rows, wherever the scroll left them.
                own = ownIndex >= 0 ? rowAt(ownIndex) : nullptr;
                theirs = theirIndex >= 0 ? rowAt(theirIndex) : nullptr;
                if (own && theirs) {
                    tap(centre(theirs));
                    tap(centre(own));
                }
                require(own && theirs && !mainRoot->property("messageSelectionActive").toBool(),
                        QStringLiteral("letting go of the last selected message did not end the selection"));
                const auto holdOwn = [&] {
                    Thumb(applicationWindow, thumb).press(0, centre(own), applicationWindow).commit();
                    pump(int(QGuiApplication::styleHints()->mousePressAndHoldInterval()) + 300);
                    Thumb(applicationWindow, thumb).release(0, centre(own), applicationWindow).commit();
                    pump(300);
                    return mainRoot->property("messageSelectionActive").toBool();
                };
                const auto tapItem = [&](QQuickItem *target) {
                    if (target)
                        tap(target->mapToScene(QPointF(target->width() / 2, target->height() / 2)).toPoint());
                };
                const QString ownId = own ? own->property("modelData").toMap().value(QStringLiteral("id")).toString() : QString();
                // The bar's Reply answers the message and ends the selection.
                if (own && holdOwn()) {
                    tapItem(item("messageSelectionReplyButton"));
                    pump(100);
                    // The strip above the box names the author, as WhatsApp's app does.
                    auto *replySender = item("replyStripSender");
                    require(replySender && replySender->isVisible() && replySender->property("text").toString() == QStringLiteral("You"),
                            QStringLiteral("the reply strip names \"%1\", not \"You\"")
                                .arg(replySender ? replySender->property("text").toString() : QString()));
                    require(mainRoot->property("replyTargetId").toString() == ownId
                                && !mainRoot->property("messageSelectionActive").toBool(),
                            QStringLiteral("the bar's Reply answered \"%1\", not \"%2\", or left the selection")
                                .arg(mainRoot->property("replyTargetId").toString(), ownId));
                    mainRoot->setProperty("replyTargetId", QString());
                    mainRoot->setProperty("replyPreview", QString());
                    // In a one-to-one chat the strip uses the saved contact
                    // name, as the chat's title does, not the person's own.
                    const QVariantMap chat = backend.selectedChat();
                    const QVariant incoming = QVariantMap{{QStringLiteral("from_me"), false},
                                                          {QStringLiteral("sender_name"), QStringLiteral("Self-given name")},
                                                          {QStringLiteral("sender_jid"), chat.value(QStringLiteral("jid"))}};
                    QVariant author;
                    QMetaObject::invokeMethod(mainRoot, "replyAuthorOf", Q_RETURN_ARG(QVariant, author),
                                              Q_ARG(QVariant, QString()), Q_ARG(QVariant, incoming));
                    const QString authorName = author.toMap().value(QStringLiteral("name")).toString();
                    require(!chat.value(QStringLiteral("is_group")).toBool() && !chat.value(QStringLiteral("title")).toString().isEmpty()
                                && authorName == chat.value(QStringLiteral("title")).toString(),
                            QStringLiteral("the reply strip names \"%1\", not the contact name \"%2\"")
                                .arg(authorName, chat.value(QStringLiteral("title")).toString()));
                }
                // The bar's Delete asks first, as WhatsApp's "Delete message?":
                // one's own message offers "for everyone" and "for me".
                auto *question = mainRoot->findChild<QObject *>(QStringLiteral("deleteMessageDialog"));
                const auto closed = [&] {
                    for (int waited = 0; waited < 30 && question && question->property("visible").toBool(); ++waited)
                        pump(50);
                };
                if (own && holdOwn()) {
                    const int deletesBefore = messageDeletes;
                    tapItem(item("messageSelectionPhoneDeleteButton"));
                    pump(200);
                    const bool asked = question && question->property("visible").toBool() && messageDeletes == deletesBefore
                        && shown("deleteForEveryoneButton") && shown("deleteForMeButton");
                    // WhatsApp's app: plain green words, one under another,
                    // flush with the dialog's right side, inside its 24 of
                    // padding. The dialog's own edge, not its body's: the body
                    // can be narrower than the dialog.
                    QStringList choices;
                    auto *card = question->property("contentItem").value<QQuickItem *>();
                    for (const char *name : {"deleteForEveryoneButton", "deleteForMeButton", "deleteCancelButton"}) {
                        auto *choice = item(name);
                        auto *frame = choice ? choice->property("background").value<QQuickItem *>() : nullptr;
                        const qreal right = choice ? choice->mapToScene(QPointF(choice->width(), 0)).x() : -1;
                        const qreal cardRight = card ? card->mapToScene(QPointF(card->width(), 0)).x() : -2;
                        choices << QStringLiteral("%1/%2").arg(qRound(cardRight - right)).arg(frame ? frame->property("border").value<QObject *>()->property("width").toInt() : -1);
                    }
                    require(choices.join(QLatin1Char(' ')) == QStringLiteral("24/0 24/0 24/0"),
                            QStringLiteral("the phone's delete choices (gap to the right side/border): %1").arg(choices.join(QLatin1Char(' '))));
                    tapItem(item("deleteForEveryoneButton"));
                    for (int waited = 0; waited < 30 && messageDeletes == deletesBefore; ++waited)
                        pump(50);
                    require(asked && messageDeletes == deletesBefore + 1,
                            QStringLiteral("the bar's Delete: asked first with both choices %1, deleted for everyone %2 time(s)")
                                .arg(asked).arg(messageDeletes - deletesBefore));
                    closed();
                }
                // Someone else's message can only be deleted for oneself.
                if (theirs) {
                    const int forMeBefore = messageDeletesForMe;
                    const int everyoneBefore = messageDeletes;
                    Thumb(applicationWindow, thumb).press(0, centre(theirs), applicationWindow).commit();
                    pump(int(QGuiApplication::styleHints()->mousePressAndHoldInterval()) + 300);
                    Thumb(applicationWindow, thumb).release(0, centre(theirs), applicationWindow).commit();
                    pump(300);
                    tapItem(item("messageSelectionPhoneDeleteButton"));
                    pump(200);
                    const bool onlyForMe = question && question->property("visible").toBool()
                        && !shown("deleteForEveryoneButton") && shown("deleteForMeButton");
                    tapItem(item("deleteForMeButton"));
                    for (int waited = 0; waited < 30 && messageDeletesForMe == forMeBefore; ++waited)
                        pump(50);
                    require(onlyForMe && messageDeletesForMe == forMeBefore + 1 && messageDeletes == everyoneBefore,
                            QStringLiteral("deleting someone else's message: only for me offered %1, deleted for me %2, for everyone %3")
                                .arg(onlyForMe).arg(messageDeletesForMe - forMeBefore).arg(messageDeletes - everyoneBefore));
                    closed();
                }
                // "Delete for everyone" only for two days after sending, as
                // WhatsApp's help says; an older message is deleted for oneself.
                {
                    const qint64 now = QDateTime::currentMSecsSinceEpoch();
                    QStringList offered;
                    for (const qint64 hours : {qint64(47), qint64(49)}) {
                        const QVariantList one{QVariantMap{{QStringLiteral("id"), QStringLiteral("age-test")},
                                                           {QStringLiteral("from_me"), true},
                                                           {QStringLiteral("timestamp"), now - hours * 3600 * 1000}}};
                        const bool called = QMetaObject::invokeMethod(mainRoot, "requestDelete", Q_ARG(QVariant, QVariant(one)));
                        pump(100);
                        offered << QStringLiteral("%1h %2%3").arg(hours).arg(called ? QString() : QStringLiteral("not called "))
                                       .arg(question && question->property("visible").toBool() && shown("deleteForMeButton")
                                                ? (shown("deleteForEveryoneButton") ? QStringLiteral("both") : QStringLiteral("for me"))
                                                : QStringLiteral("not asked"));
                        if (question)
                            QMetaObject::invokeMethod(question, "close");
                        closed();
                    }
                    require(offered.join(QStringLiteral(", ")) == QStringLiteral("47h both, 49h for me"),
                            QStringLiteral("delete choices by the message's age: %1").arg(offered.join(QStringLiteral(", "))));
                }
                // A reaction from above the message sends and ends the selection.
                if (own && holdOwn()) {
                    QQuickItem *reaction = nullptr;
                    int reactionsShown = 0;
                    const std::function<void(QQuickItem *)> find = [&](QQuickItem *at) {
                        for (auto *child : at->childItems()) {
                            if (child->objectName() == QStringLiteral("quickReactionButton") && child->isVisible()) {
                                ++reactionsShown;
                                if (!reaction)
                                    reaction = child;
                            }
                            find(child);
                        }
                    };
                    find(applicationWindow->contentItem()->parentItem() ? applicationWindow->contentItem()->parentItem()
                                                                        : applicationWindow->contentItem());
                    // WhatsApp's app offers seven, 🎉 last.
                    require(reactionsShown == 7, QStringLiteral("the phone's reaction pill shows %1 reactions, not 7").arg(reactionsShown));
                    tapItem(reaction);
                    require(reaction && !mainRoot->property("messageSelectionActive").toBool(),
                            QStringLiteral("a reaction above a selected message did not end the selection (found %1)").arg(reaction != nullptr));
                }
                if (own) {
                    Thumb(applicationWindow, thumb).press(0, centre(own), applicationWindow).commit();
                    pump(int(QGuiApplication::styleHints()->mousePressAndHoldInterval()) + 300);
                    Thumb(applicationWindow, thumb).release(0, centre(own), applicationWindow).commit();
                    pump(300);
                    // One Android Back ends it: the reactions above the message
                    // must not take the key first.
                    qt_sendShortcutOverrideEvent(applicationWindow, 0, Qt::Key_Back, Qt::NoModifier);
                    pump(100);
                    const bool wentBack = !mainRoot->property("messageSelectionActive").toBool();
                    // The reactions fade out.
                    for (int waited = 0; waited < 30 && popupOpen(own, "quickReactionPopup"); ++waited)
                        pump(50);
                    require(wentBack && !mainRoot->property("messageSelectionActive").toBool()
                                && !popupOpen(own, "quickReactionPopup"),
                            QStringLiteral("one Back did not end the selection and its reactions"));
                }
            }
            // WhatsApp's app gives a bubble about four fifths of the screen,
            // 14 in from the edge, so a short line keeps its time beside it.
            {
                auto *row = rowAt(messageList->property("count").toInt() - 1);
                auto *bubble = row ? row->findChild<QQuickItem *>(QStringLiteral("messageBubble")) : nullptr;
                const bool mine = row && row->property("modelData").toMap().value(QStringLiteral("from_me")).toBool();
                const qreal edge = bubble ? (mine ? row->width() - bubble->x() - bubble->width() : bubble->x()) : -1;
                const qreal widest = row ? row->property("maxBubbleWidth").toReal() : 0;
                require(bubble && qFuzzyCompare(edge, 14.0) && widest >= row->width() * 0.79,
                        QStringLiteral("a phone's bubble sits %1 from the edge and may be %2 of %3 wide")
                            .arg(edge).arg(widest).arg(row ? row->width() : 0));
            }
            // WhatsApp's app keeps one writer's run tight, about 3 apart, and
            // leaves about 12 before the next writer's run.
            {
                // Two in a row from the other side make a run at the bottom.
                const qint64 now = QDateTime::currentMSecsSinceEpoch();
                for (int index = 0; index < 2; ++index)
                    messages->upsert(QVariantMap{
                        {QStringLiteral("id"), QStringLiteral("scroll-run-%1").arg(index)},
                        {QStringLiteral("kind"), QStringLiteral("text")},
                        {QStringLiteral("body"), QStringLiteral("Same writer")},
                        {QStringLiteral("from_me"), false},
                        {QStringLiteral("timestamp"), now + index * 1000},
                        {QStringLiteral("status"), QStringLiteral("read")},
                    });
                // The list grows upwards, so its beginning is the newest row.
                QMetaObject::invokeMethod(messageList, "positionViewAtBeginning");
                QMetaObject::invokeMethod(messageList, "forceLayout");
                settle();
                qreal widestInRun = -1;
                qreal narrowestNewRun = -1;
                QQuickItem *above = nullptr;
                const auto plainRow = [](QQuickItem *row) {
                    auto *badge = row ? row->findChild<QQuickItem *>(QStringLiteral("messageReactionBadge")) : nullptr;
                    return row && row->property("modelData").toMap().value(QStringLiteral("kind")).toString() != QStringLiteral("system")
                        && !(badge && badge->isVisible());
                };
                // The list grows upwards: the row above has the next index.
                for (int index = messageList->property("count").toInt() - 1; index >= 0; --index) {
                    auto *row = rowAt(index);
                    const auto data = row ? row->property("modelData").toMap() : QVariantMap();
                    if (plainRow(row) && plainRow(above) && !data.value(QStringLiteral("starts_day")).toBool()
                        && row->property("unreadCount").toInt() == 0) {
                        auto *bubble = row->findChild<QQuickItem *>(QStringLiteral("messageBubble"));
                        auto *aboveBubble = above->findChild<QQuickItem *>(QStringLiteral("messageBubble"));
                        const qreal gap = bubble->mapToScene(QPointF(0, 0)).y()
                            - aboveBubble->mapToScene(QPointF(0, aboveBubble->height())).y();
                        if (data.value(QStringLiteral("continues_run")).toBool())
                            widestInRun = std::max(widestInRun, gap);
                        else
                            narrowestNewRun = narrowestNewRun < 0 ? gap : std::min(narrowestNewRun, gap);
                    }
                    above = row;
                }
                messages->remove(QStringLiteral("scroll-run-1"));
                messages->remove(QStringLiteral("scroll-run-0"));
                settle();
                require(widestInRun >= 0 && widestInRun <= 4 && narrowestNewRun >= 10,
                        QStringLiteral("a phone leaves up to %1 inside a run and at least %2 before a new one")
                            .arg(widestInRun).arg(narrowestNewRun));
            }
            // WhatsApp's app edits a message in the box: its words there with
            // the cursor after them, a strip above, a check to save. Back
            // gives up, and the words that were being written come back.
            {
                auto *strip = item("composerEditStrip");
                auto *hold = item("voiceHoldButton");
                auto *dialog = mainRoot->findChild<QObject *>(QStringLiteral("editMessageDialog"));
                const QVariantMap own = messages->lastOwnEditableMessage();
                const QString id = own.value(QStringLiteral("id")).toString();
                const QString body = own.value(QStringLiteral("body")).toString();
                const QString draft = QStringLiteral("half a thought");
                const auto startEdit = [&] {
                    return QMetaObject::invokeMethod(mainRoot, "requestEdit", Q_ARG(QVariant, id), Q_ARG(QVariant, body));
                };
                composer->setProperty("text", draft);
                const bool started = startEdit();
                pump(100);
                const QString inBox = QStringLiteral("%1 %2 %3 %4 %5")
                    .arg(composer->property("text").toString() == body)
                    .arg(composer->property("cursorPosition").toInt() == body.length())
                    .arg(strip && strip->isVisible()).arg(hold && hold->property("editing").toBool())
                    .arg(dialog && dialog->property("visible").toBool());
                qt_sendShortcutOverrideEvent(applicationWindow, 0, Qt::Key_Back, Qt::NoModifier);
                pump(100);
                const bool backed = composer->property("text").toString() == draft && strip && !strip->isVisible();
                const int editsBefore = messageEdits;
                startEdit();
                pump(100);
                composer->setProperty("text", body + QStringLiteral(" and more"));
                const bool saving = QMetaObject::invokeMethod(mainRoot, "saveComposerEdit");
                for (int waited = 0; waited < 30 && strip && strip->isVisible(); ++waited)
                    pump(50);
                const bool saved = messageEdits == editsBefore + 1 && composer->property("text").toString() == draft
                    && strip && !strip->isVisible();
                composer->setProperty("text", QString());
                require(!id.isEmpty() && started && inBox == QStringLiteral("1 1 1 1 0") && backed && saving && saved,
                        QStringLiteral("editing on a phone: started %1, in the box/cursor at end/strip/check/no dialog %2, "
                                       "Back gave the draft back %3, saved once and gave it back %4")
                            .arg(started).arg(inBox).arg(backed).arg(saved));
            }
            // WhatsApp's app: a small button with a double chevron, and a tap
            // only scrolls; it does not open the keyboard.
            {
                messageList->forceActiveFocus();
                browseOlder();
                auto *jump = qobject_cast<QQuickItem *>(mainRoot->findChild<QObject *>(QStringLiteral("jumpToLatestButton")));
                const bool shown = jump && jump->isVisible() && jump->width() <= 36.0
                    && jump->property("iconSource").toUrl().toString().endsWith(QStringLiteral("icons/chevrons-down.svg"));
                if (jump) {
                    const QPoint at = jump->mapToScene(QPointF(jump->width() / 2, jump->height() / 2)).toPoint();
                    Thumb(applicationWindow, thumb).press(0, at, applicationWindow).commit();
                    pump(60);
                    Thumb(applicationWindow, thumb).release(0, at, applicationWindow).commit();
                    settle();
                }
                require(shown && messageList->property("followTail").toBool() && !composer->hasActiveFocus(),
                        QStringLiteral("the phone's scroll-down button: small with two chevrons %1, back at the newest %2, keyboard kept shut %3")
                            .arg(shown).arg(messageList->property("followTail").toBool()).arg(!composer->hasActiveFocus()));
            }
            // A quote of the other person's message in a one-to-one chat names
            // them as the chat's title does, not by the name they gave
            // themselves.
            {
                const QVariantMap chat = backend.selectedChat();
                messages->upsert(QVariantMap{
                    {QStringLiteral("id"), QStringLiteral("scroll-quote")}, {QStringLiteral("kind"), QStringLiteral("text")},
                    {QStringLiteral("chat_jid"), chat.value(QStringLiteral("jid"))},
                    {QStringLiteral("body"), QStringLiteral("An answer")}, {QStringLiteral("from_me"), true},
                    {QStringLiteral("reply_to"), QStringLiteral("scroll-79")}, {QStringLiteral("reply_sender"), QStringLiteral("Pushy")},
                    {QStringLiteral("reply_preview"), QStringLiteral("the question")},
                    {QStringLiteral("timestamp"), QDateTime::currentMSecsSinceEpoch() + 5000}, {QStringLiteral("status"), QStringLiteral("read")}});
                QMetaObject::invokeMethod(messageList, "positionViewAtBeginning");
                QMetaObject::invokeMethod(messageList, "forceLayout");
                settle();
                auto *row = rowAt(0);
                auto *quoted = row ? row->findChild<QObject *>(QStringLiteral("replyQuoteSender")) : nullptr;
                auto *bar = row ? row->findChild<QObject *>(QStringLiteral("replyQuoteBar")) : nullptr;
                const QString named = quoted ? quoted->property("text").toString() : QString();
                // In purple on Android, dark, as WhatsApp's app draws them.
                const QString previousMode = touchTheme->property("preferredMode").toString();
                const bool previousPalette = touchTheme->property("androidPalette").toBool();
                touchTheme->setProperty("preferredMode", QStringLiteral("dark"));
                touchTheme->setProperty("androidPalette", true);
                const QString purple = quoted && bar ? quoted->property("color").value<QColor>().name() + QLatin1Char(' ')
                        + bar->property("color").value<QColor>().name() : QString();
                touchTheme->setProperty("preferredMode", previousMode);
                touchTheme->setProperty("androidPalette", previousPalette);
                messages->remove(QStringLiteral("scroll-quote"));
                settle();
                require(!chat.value(QStringLiteral("title")).toString().isEmpty() && named == chat.value(QStringLiteral("title")).toString()
                            && purple == QStringLiteral("#dbd3ff #a791ff"),
                        QStringLiteral("a quote in a one-to-one chat names its writer \"%1\", not the chat's \"%2\", in %3")
                            .arg(named, chat.value(QStringLiteral("title")).toString(), purple));
            }
            // In a group WhatsApp's app names the quoted writer the way it
            // names the writer: the saved name, or "~" and their own name with
            // their number after it in grey, in the writer's colour, with the
            // bar in that colour too.
            {
                const QString writer = QStringLiteral("573001110002@s.whatsapp.net");
                const auto quoteIn = [&](const QString &contact) {
                    messages->upsert(QVariantMap{
                        {QStringLiteral("id"), QStringLiteral("group-quote")}, {QStringLiteral("kind"), QStringLiteral("text")},
                        {QStringLiteral("chat_jid"), QStringLiteral("120363000000000001@g.us")},
                        {QStringLiteral("body"), QStringLiteral("An answer")}, {QStringLiteral("from_me"), true},
                        {QStringLiteral("reply_to"), QStringLiteral("scroll-79")}, {QStringLiteral("reply_sender"), QStringLiteral("Pushy")},
                        {QStringLiteral("reply_sender_jid"), writer}, {QStringLiteral("reply_sender_contact"), contact},
                        {QStringLiteral("reply_sender_phone"), contact.isEmpty() ? QStringLiteral("+57 300 1110002") : QString()},
                        {QStringLiteral("reply_preview"), QStringLiteral("the question")},
                        {QStringLiteral("timestamp"), QDateTime::currentMSecsSinceEpoch() + 6000}, {QStringLiteral("status"), QStringLiteral("read")}});
                    QMetaObject::invokeMethod(messageList, "positionViewAtBeginning");
                    QMetaObject::invokeMethod(messageList, "forceLayout");
                    settle();
                    auto *row = rowAt(0);
                    auto *quoted = row ? row->findChild<QObject *>(QStringLiteral("replyQuoteSender")) : nullptr;
                    auto *bar = row ? row->findChild<QObject *>(QStringLiteral("replyQuoteBar")) : nullptr;
                    auto *number = row ? row->findChild<QQuickItem *>(QStringLiteral("replyQuoteNumber")) : nullptr;
                    QVariant colour;
                    QMetaObject::invokeMethod(touchTheme, "senderColor", Q_RETURN_ARG(QVariant, colour), Q_ARG(QVariant, writer));
                    const QString expected = colour.value<QColor>().name();
                    return QStringLiteral("%1|%2|%3")
                        .arg(quoted ? quoted->property("text").toString() : QStringLiteral("-"),
                             number && number->isVisible() ? number->property("text").toString() : QString())
                        .arg(quoted && bar && quoted->property("color").value<QColor>().name() == expected
                             && bar->property("color").value<QColor>().name() == expected);
                };
                const QString unsaved = quoteIn(QString());
                const QString saved = quoteIn(QStringLiteral("Roberto"));
                messages->remove(QStringLiteral("group-quote"));
                settle();
                require(unsaved == QStringLiteral("~\u00a0Pushy|+57 300 1110002|1") && saved == QStringLiteral("Roberto||1"),
                        QStringLiteral("a group quote on a phone: someone not saved \"%1\", someone saved \"%2\" (name|number|in the writer's colour)")
                            .arg(unsaved, saved));
            }
            // A deleted message, selected on a phone, offers Delete and the
            // menu alone: no Star or Forward, as in WhatsApp's app.
            {
                const QVariant gone = QVariantMap{
                    {QStringLiteral("id"), QStringLiteral("scroll-gone")}, {QStringLiteral("kind"), QStringLiteral("text")},
                    {QStringLiteral("from_me"), true}, {QStringLiteral("revoked"), true}};
                const bool began = QMetaObject::invokeMethod(mainRoot, "beginTouchSelection", Q_ARG(QVariant, gone));
                pump(100);
                const auto on = [&](const char *name) {
                    auto *button = item(name);
                    return button && button->isVisible() ? QStringLiteral("1") : QStringLiteral("0");
                };
                const QString bar = on("messageSelectionStarButton") + on("messageSelectionForwardButton")
                    + on("messageSelectionPhoneDeleteButton") + on("messageSelectionMenuButton");
                QMetaObject::invokeMethod(mainRoot, "endMessageSelection");
                pump(100);
                require(began && bar == QStringLiteral("0011"),
                        QStringLiteral("a deleted message's bar (star, forward, delete, menu): %1").arg(bar));
            }
            // The sheet about a group's writer: someone not saved is titled by
            // their number with "~" and their own name under it, and may be
            // saved; someone saved by that name alone.
            {
                auto *sheet = mainRoot->findChild<QObject *>(QStringLiteral("senderSheet"));
                const auto shows = [&](const QVariantMap &details) {
                    QMetaObject::invokeMethod(sheet, "show", Q_ARG(QVariant, details));
                    pump(100);
                    const auto text = [&](const char *name) {
                        auto *label = sheet->findChild<QObject *>(QLatin1String(name));
                        return label && label->property("visible").toBool() ? label->property("text").toString() : QString();
                    };
                    auto *save = sheet->findChild<QObject *>(QStringLiteral("senderSheetSave"));
                    auto *message = sheet->findChild<QObject *>(QStringLiteral("senderSheetMessage"));
                    auto *call = sheet->findChild<QObject *>(QStringLiteral("senderSheetCall"));
                    // The tiles share the row equally, whatever their words.
                    const bool even = message && call && qAbs(message->property("width").toReal() - call->property("width").toReal()) <= 1.5;
                    const QString seen = QStringLiteral("%1|%2|%3|%4|%5").arg(sheet->property("visible").toBool())
                        .arg(text("senderSheetTitle"), text("senderSheetSubtitle"))
                        .arg(save && save->property("visible").toBool() && save->property("enabled").toBool()).arg(even);
                    QMetaObject::invokeMethod(sheet, "close");
                    pump(300);
                    return seen;
                };
                const QString stranger = sheet ? shows({{QStringLiteral("jid"), QStringLiteral("100000000000004@lid")},
                                                        {QStringLiteral("ownName"), QStringLiteral("Carl")},
                                                        {QStringLiteral("phone"), QStringLiteral("+57 300 1234567")}}) : QString();
                const QString friendly = sheet ? shows({{QStringLiteral("jid"), QStringLiteral("100000000000001@lid")},
                                                        {QStringLiteral("savedName"), QStringLiteral("Zoe Adams")},
                                                        {QStringLiteral("ownName"), QStringLiteral("Zo")},
                                                        {QStringLiteral("phone"), QStringLiteral("+57 300 1112233")}}) : QString();
                require(stranger == QStringLiteral("1|+57 300 1234567|~\u00a0Carl|1|1")
                            && friendly == QStringLiteral("1|Zoe Adams|+57 300 1112233|0|1"),
                        QStringLiteral("the writer's sheet: someone not saved \"%1\", someone saved \"%2\"").arg(stranger, friendly));
            }
            mainRoot->setProperty("touchFirst", false);
            touchTheme->setProperty("touchLinks", false);
            settle();
        }
        bool enterSent = false;
        const auto sentObservation = QObject::connect(&backend, &RpcClient::textSendFinished, &app,
            [&enterSent](const QString &, const QString &, const QString &, const QString &, bool) { enterSent = true; });
        composer->setProperty("text", QStringLiteral("A message typed while reading older history"));
        composer->forceActiveFocus();
        // Ctrl+Enter sends. Enter alone starts a new line unless "Enter is
        // send" is turned on, which it is not until someone turns it on.
        auto *settingsPane = mainRoot->findChild<QObject *>(QStringLiteral("settingsPane"));
        if (!settingsPane)
            return WHATSAPPGO_TEST_FAILURE();
        require(!settingsPane->property("enterIsSend").toBool(), QStringLiteral("\"Enter is send\" is on by default"));
        QKeyEvent plainPress(QEvent::KeyPress, Qt::Key_Return, Qt::NoModifier);
        QCoreApplication::sendEvent(applicationWindow, &plainPress);
        settle();
        require(!enterSent, QStringLiteral("Enter sent the message with \"Enter is send\" off"));
        QKeyEvent enterPress(QEvent::KeyPress, Qt::Key_Return, Qt::ControlModifier);
        QCoreApplication::sendEvent(applicationWindow, &enterPress);
        settle();
        QObject::disconnect(sentObservation);
        require(enterSent, QStringLiteral("Ctrl+Enter did not reach the send action"));
        require(messageList->property("followTail").toBool() && newestAtBottom(),
                QStringLiteral("pressing Enter while reading history did not jump to the newest message"));
        // A real send's row can arrive later than the key press/acknowledgement.
        messages->upsert(makeMessage(100));
        settle();
        require(newestAtBottom(), QStringLiteral("the sent row arrived below the viewport"));

        // The keycap switch beside the composer makes Enter send, and back.
        auto *sendKeySwitch = mainRoot->findChild<QObject *>(QStringLiteral("composerSendKeySwitch"));
        if (!sendKeySwitch)
            return WHATSAPPGO_TEST_FAILURE();
        require(QMetaObject::invokeMethod(sendKeySwitch, "clicked"), QStringLiteral("the send-key switch could not be clicked"));
        settle();
        require(settingsPane->property("enterIsSend").toBool(), QStringLiteral("the send-key switch did not make Enter send"));
        enterSent = false;
        const auto switchedObservation = QObject::connect(&backend, &RpcClient::textSendFinished, &app,
            [&enterSent](const QString &, const QString &, const QString &, const QString &, bool) { enterSent = true; });
        composer->setProperty("text", QStringLiteral("Sent with Enter"));
        composer->forceActiveFocus();
        QKeyEvent switchedPress(QEvent::KeyPress, Qt::Key_Return, Qt::NoModifier);
        QCoreApplication::sendEvent(applicationWindow, &switchedPress);
        settle();
        QObject::disconnect(switchedObservation);
        require(enterSent, QStringLiteral("Enter did not send after the switch turned it on"));
        // Back off: the setting outlives this run in the test's config folder.
        require(QMetaObject::invokeMethod(sendKeySwitch, "clicked"), QStringLiteral("the send-key switch could not be clicked back"));
        settle();
        require(!settingsPane->property("enterIsSend").toBool(), QStringLiteral("the send-key switch did not turn back to Ctrl+Enter"));

        browseOlder();
        backend.openChat(QStringLiteral("tail-send@lid"), QStringLiteral("Tail send"));
        settle();
        require(messageList->property("followTail").toBool() && newestAtBottom(),
                QStringLiteral("explicitly reopening the selected chat did not return to its bottom"));

        backend.openChat(QStringLiteral("tail-other@lid"), QStringLiteral("Other chat"));
        backend.openChat(QStringLiteral("tail-send@lid"), QStringLiteral("Tail send"));
        settle();
        require(newestAtBottom(), QStringLiteral("returning to a cached chat clips its newest message"));
        auto lateMessage = makeMessage(100);
        lateMessage.insert(QStringLiteral("body"), QStringLiteral("Late-loaded message line\n").repeated(24));
        messages->upsert(lateMessage);
        settle();
        require(newestAtBottom(), QStringLiteral("late row layout left the chat above its final lines"));

        // Metadata signals for the selected chat are not explicit activation.
        browseOlder();
        const auto metadataReadingY = messageList->property("contentY").toReal();
        QMetaObject::invokeMethod(&backend, "selectedChatChanged");
        settle();
        require(!messageList->property("followTail").toBool()
                    && qAbs(messageList->property("contentY").toReal() - metadataReadingY) < 2.0,
                QStringLiteral("a selected-chat metadata refresh interrupted reading history"));

        // A quoted/search target intentionally opens away from the tail.
        backend.openChat(QStringLiteral("tail-other@lid"), QStringLiteral("Other chat"));
        QMetaObject::invokeMethod(mainRoot, "jumpToMessageInChat",
            Q_ARG(QVariant, QVariant(QStringLiteral("tail-send@lid"))),
            Q_ARG(QVariant, QVariant(QStringLiteral("Tail send"))),
            Q_ARG(QVariant, QVariant(QStringLiteral("scroll-50"))));
        settle();
        settle();
        require(mainRoot->property("highlightedMessageId").toString() == QStringLiteral("scroll-50")
                    && !messageList->property("followTail").toBool(),
                QStringLiteral("chat activation overrode a quoted-message navigation target"));

        // A delayed snapshot with unchanged row count must still settle at
        // the tail after an ordinary open, rather than relying on countChanged.
        backend.openChat(QStringLiteral("tail-send@lid"), QStringLiteral("Tail send"));
        settle();
        auto refreshedHistory = history;
        refreshedHistory.append(lateMessage);
        messages->reset(refreshedHistory);
        settle();
        require(newestAtBottom(), QStringLiteral("a delayed snapshot clipped the newest row after opening"));

        // Cancel cached delegate incubation before tearing down the QML engine.
        QMetaObject::invokeMethod(messageList, "releaseTail");
        messages->clear();
        settle();

        return passed ? EXIT_SUCCESS : EXIT_FAILURE;
    }
    if (mediaPreviewTest) {
        if (engine.rootObjects().isEmpty())
            return WHATSAPPGO_TEST_FAILURE();
        // Match the dimensions of the image that exposed the software-layer
        // crop without depending on a user's media cache.
        QImage source(1204, 1091, QImage::Format_ARGB32_Premultiplied);
        source.fill(QColor(QStringLiteral("#25D366")));
        QGuiApplication::clipboard()->setImage(source);
        auto *root = engine.rootObjects().constFirst();
        root->setProperty("width", 1760);
        root->setProperty("height", 1008);
        QCoreApplication::processEvents();

        // The paperclip opens the complete attachment chooser. Keep every
        // WhatsApp-style destination visible even when the linked-device API
        // cannot send that type yet, so unavailable choices can explain
        // themselves instead of disappearing.
        auto *attachmentButton = root->findChild<QObject *>(QStringLiteral("attachmentButton"));
        auto *attachmentMenu = root->findChild<QObject *>(QStringLiteral("attachmentMenu"));
        if (!attachmentButton || !attachmentMenu) {
            qWarning() << "attachment chooser missing" << attachmentButton << attachmentMenu;
            return WHATSAPPGO_TEST_FAILURE();
        }
        if (!QMetaObject::invokeMethod(root, "toggleAttachmentMenu")) {
            qWarning() << "attachment menu could not be toggled";
            return WHATSAPPGO_TEST_FAILURE();
        }
        QCoreApplication::processEvents();
        if (!attachmentMenu->property("visible").toBool()) {
            qWarning() << "attachment chooser did not become visible";
            return WHATSAPPGO_TEST_FAILURE();
        }
        const QStringList attachmentActions{
            QStringLiteral("attachmentDocument"),
            QStringLiteral("attachmentPhotosVideos"),
            QStringLiteral("attachmentCamera"),
            QStringLiteral("attachmentAudio"),
            QStringLiteral("attachmentContact"),
            QStringLiteral("attachmentPoll"),
            QStringLiteral("attachmentEvent"),
            QStringLiteral("attachmentSticker"),
        };
        for (const auto &name : attachmentActions) {
            auto *action = qobject_cast<QQuickItem *>(root->findChild<QObject *>(name));
            if (!action || !action->isVisible() || action->height() < 35 || action->height() > 37) {
                qWarning() << "attachment action invalid" << name << action
                           << (action ? action->isVisible() : false)
                           << (action ? action->height() : 0);
                return WHATSAPPGO_TEST_FAILURE();
            }
        }
        // As on Web the menu starts 57 px left of the paperclip, unless the
        // window's edge stops it 8 px in.
        if (auto *clip = qobject_cast<QQuickItem *>(attachmentButton)) {
            const qreal wanted = clip->mapToScene(QPointF(0, 0)).x() - 57;
            const qreal shownAt = attachmentMenu->property("x").toReal();
            if (wanted >= 8 ? qAbs(shownAt - wanted) > 1 : !qFuzzyCompare(shownAt, 8.0)) {
                qWarning() << "attachment menu opens at" << shownAt << "not" << wanted;
                return WHATSAPPGO_TEST_FAILURE();
            }
        }
        // Every label is whole; the menu widens rather than cut one short.
        for (auto *label : attachmentMenu->findChildren<QQuickItem *>()) {
            if (label->property("truncated").toBool()) {
                qWarning() << "attachment label cut short:" << label->property("text");
                return WHATSAPPGO_TEST_FAILURE();
            }
        }
        QMetaObject::invokeMethod(attachmentMenu, "close");

        // A picked photo opens in the preview first, as in WhatsApp's apps;
        // sending it leaves the reader's own file where it was. A video goes
        // at once. The photo's name has no extension, as an Android copy's
        // may not.
        {
            const auto pickedPath = QDir(QDir::tempPath()).filePath(QStringLiteral("whatsappgo-picked-photo-test"));
            QImage pickedImage(32, 24, QImage::Format_RGB32);
            pickedImage.fill(QColor(QStringLiteral("#25D366")));
            auto *pickedPreview = root->findChild<QObject *>(QStringLiteral("mediaPreviewOverlay"));
            if (!pickedImage.save(pickedPath, "PNG") || !pickedPreview)
                return WHATSAPPGO_TEST_FAILURE();
            const QString pickedUrl = QUrl::fromLocalFile(pickedPath).toString();
            QMetaObject::invokeMethod(root, "attachPickedMedia", Q_ARG(QVariant, pickedUrl));
            QCoreApplication::processEvents();
            const bool pickedOpened = pickedPreview->property("previewActive").toBool()
                && pickedPreview->property("picked").toBool();
            QMetaObject::invokeMethod(pickedPreview, "sendRequested", Q_ARG(QUrl, QUrl(pickedUrl)),
                                      Q_ARG(QString, QStringLiteral("A caption")), Q_ARG(int, 0));
            QCoreApplication::processEvents();
            const bool pickedSent = !pickedPreview->property("previewActive").toBool() && QFileInfo::exists(pickedPath);
            QMetaObject::invokeMethod(root, "attachPickedMedia",
                                      Q_ARG(QVariant, QUrl::fromLocalFile(QDir(QDir::tempPath()).filePath(QStringLiteral("whatsappgo-picked-video-test.mp4"))).toString()));
            QCoreApplication::processEvents();
            const bool videoSkipped = !pickedPreview->property("previewActive").toBool();
            if (!pickedOpened || !pickedSent || !videoSkipped) {
                qWarning() << "a picked photo: opened its preview" << pickedOpened << "sent and kept its file" << pickedSent
                           << "a video skipped the preview" << videoSkipped;
                return WHATSAPPGO_TEST_FAILURE();
            }
            QFile::remove(pickedPath);
        }

        const bool invoked = QMetaObject::invokeMethod(root, "prepareClipboardPaste");
        QCoreApplication::processEvents();
        auto *preview = root->findChild<QObject *>(QStringLiteral("mediaPreviewOverlay"));
        if (!invoked || !preview || !preview->property("previewActive").toBool())
            return WHATSAPPGO_TEST_FAILURE();

        const auto receivedImagePath = QDir(QDir::tempPath()).filePath(
            QStringLiteral("whatsappgo-native-viewer-test.jpg"));
        if (!source.save(receivedImagePath, "JPG"))
            return WHATSAPPGO_TEST_FAILURE();
        QImage thumbnail(40, 40, QImage::Format_ARGB32_Premultiplied);
        thumbnail.fill(QColor(QStringLiteral("#EA0038")));
        const auto thumbnailPath = QDir(QDir::tempPath()).filePath(
            QStringLiteral("whatsappgo-native-viewer-thumbnail.jpg"));
        if (!thumbnail.save(thumbnailPath, "JPG"))
            return WHATSAPPGO_TEST_FAILURE();
        const QVariant imageMessage = QVariantMap{
            {QStringLiteral("id"), QStringLiteral("received-image-test")},
            {QStringLiteral("kind"), QStringLiteral("image")},
            {QStringLiteral("media_thumbnail"), thumbnailPath},
            {QStringLiteral("body"), QStringLiteral("A received photo")},
            {QStringLiteral("from_me"), false},
            {QStringLiteral("timestamp"), QDateTime::currentMSecsSinceEpoch()},
        };
        const bool nativeViewerInvoked = QMetaObject::invokeMethod(
            root, "openChatImage", Q_ARG(QVariant, imageMessage));
        QCoreApplication::processEvents();
        auto *nativeViewer = root->findChild<QObject *>(QStringLiteral("chatMediaViewer"));
        auto *nativeImage = nativeViewer
            ? nativeViewer->findChild<QObject *>(QStringLiteral("chatMediaViewerImage")) : nullptr;
        auto *nativeClose = nativeViewer
            ? qobject_cast<QQuickItem *>(nativeViewer->findChild<QObject *>(QStringLiteral("chatMediaViewerCloseButton"))) : nullptr;
        const bool nativeViewerReady = nativeViewerInvoked && nativeViewer
            && nativeViewer->property("previewActive").toBool()
            && nativeImage && nativeImage->property("source").toUrl().isLocalFile()
            && nativeClose && nativeClose->width() >= 44 && nativeClose->height() >= 44;
        const bool startedWithThumbnail = nativeImage
            && nativeImage->property("source").toUrl().toLocalFile() == thumbnailPath;
        const bool completedDownload = QMetaObject::invokeMethod(
            root, "completeChatImageDownload",
            Q_ARG(QVariant, QStringLiteral("received-image-test")),
            Q_ARG(QVariant, receivedImagePath));
        QCoreApplication::processEvents();
        QEventLoop imageDecodeLoop;
        QTimer::singleShot(150, &imageDecodeLoop, &QEventLoop::quit);
        imageDecodeLoop.exec();
        const bool upgradedToFullImage = nativeImage
            && nativeImage->property("source").toUrl().toLocalFile() == receivedImagePath;
        auto *imageActionMenu = nativeViewer
            ? nativeViewer->findChild<QObject *>(QStringLiteral("chatMediaViewerActionMenu")) : nullptr;
        auto *imageClickHandler = nativeViewer
            ? nativeViewer->findChild<QObject *>(QStringLiteral("chatMediaViewerClickHandler")) : nullptr;
        auto *copyImageAction = nativeViewer
            ? qobject_cast<QQuickItem *>(nativeViewer->findChild<QObject *>(QStringLiteral("chatMediaViewerCopyAction"))) : nullptr;
        auto *saveImageAction = nativeViewer
            ? qobject_cast<QQuickItem *>(nativeViewer->findChild<QObject *>(QStringLiteral("chatMediaViewerSaveAction"))) : nullptr;
        const bool actionMenuOpened = nativeViewer && QMetaObject::invokeMethod(
            nativeViewer, "openActionMenu", Q_ARG(QVariant, 220.0), Q_ARG(QVariant, 180.0));
        QCoreApplication::processEvents();
        const bool imageActionsReady = actionMenuOpened && imageActionMenu && imageActionMenu->property("visible").toBool()
            && imageClickHandler && copyImageAction && saveImageAction
            && copyImageAction->isVisible() && saveImageAction->isVisible()
            && copyImageAction->height() >= 36 && copyImageAction->height() <= 40
            && saveImageAction->height() >= 36 && saveImageAction->height() <= 40;
        if (imageActionMenu)
            QMetaObject::invokeMethod(imageActionMenu, "close");
        QGuiApplication::clipboard()->clear();
        backend.copyImage(QString(), QUrl::fromLocalFile(receivedImagePath).toString());
        const bool viewerCopyWorked = QGuiApplication::clipboard()->image().size() == source.size();
        const auto savedImagePath = QDir(QDir::tempPath()).filePath(
            QStringLiteral("whatsappgo-native-viewer-saved.jpg"));
        QFile::remove(savedImagePath);
        backend.saveImage(QUrl::fromLocalFile(receivedImagePath).toString(),
                          QUrl::fromLocalFile(savedImagePath).toString());
        const bool viewerSaveWorked = QImage(savedImagePath).size() == source.size();
        auto *zoomIn = nativeViewer
            ? qobject_cast<QQuickItem *>(nativeViewer->findChild<QObject *>(QStringLiteral("chatMediaViewerZoomIn"))) : nullptr;
        auto *zoomOut = nativeViewer
            ? qobject_cast<QQuickItem *>(nativeViewer->findChild<QObject *>(QStringLiteral("chatMediaViewerZoomOut"))) : nullptr;
        auto *zoomWheel = nativeViewer
            ? nativeViewer->findChild<QObject *>(QStringLiteral("chatMediaViewerZoomWheel")) : nullptr;
        auto *zoomSurface = nativeViewer
            ? nativeViewer->findChild<QObject *>(QStringLiteral("chatMediaViewerZoomSurface")) : nullptr;
        auto *stageItem = zoomSurface ? qobject_cast<QQuickItem *>(zoomSurface)->parentItem() : nullptr;
        auto *viewerWindow = qobject_cast<QQuickWindow *>(root);
        const auto renderedViewer = viewerWindow ? viewerWindow->grabWindow() : QImage();
        const auto bottomProbe = stageItem
            ? stageItem->mapToScene(QPointF(stageItem->width() / 2, stageItem->height() - 8)) : QPointF();
        const auto bottomColor = renderedViewer.isNull()
            ? QColor() : renderedViewer.pixelColor(bottomProbe.toPoint());
        const auto paintedWidth = nativeImage ? nativeImage->property("paintedWidth").toReal() : 0.0;
        const auto paintedHeight = nativeImage ? nativeImage->property("paintedHeight").toReal() : 0.0;
        const bool fullImageFitsAtMinimumZoom = stageItem && nativeImage
            && nativeImage->property("sourceSize").toSize() == source.size()
            && paintedWidth > 0.0 && paintedHeight > 0.0
            && paintedWidth <= stageItem->width() + 0.5
            && paintedHeight <= stageItem->height() + 0.5
            && bottomColor.isValid() && bottomColor.green() > bottomColor.red()
            && bottomColor.green() > bottomColor.blue();
        // Deliver physical wheel events through the window: invoking the zoom
        // helper directly misses broken QML event properties and hit testing.
        const QPointF imagePointer = stageItem
            ? QPointF(stageItem->width() / 2.0 - 60.0, stageItem->height() / 2.0 - 80.0)
            : QPointF();
        const auto sendViewerWheel = [&](QPoint angleDelta, QPoint pixelDelta = QPoint()) {
            if (!viewerWindow || !stageItem)
                return false;
            const QPointF position = stageItem->mapToScene(imagePointer);
            qt_handleWheelEvent(viewerWindow, position,
                                viewerWindow->mapToGlobal(position.toPoint()),
                                pixelDelta, angleDelta, Qt::NoModifier, Qt::NoScrollPhase);
            QCoreApplication::processEvents();
            return true;
        };
        const auto initialZoom = nativeViewer ? nativeViewer->property("zoomFactor").toReal() : 0.0;
        const bool zoomedIn = sendViewerWheel(QPoint(0, 120));
        const auto enlargedZoom = nativeViewer ? nativeViewer->property("zoomFactor").toReal() : 0.0;
        const auto anchoredPanX = nativeViewer ? nativeViewer->property("panX").toReal() : 0.0;
        const auto anchoredPanY = nativeViewer ? nativeViewer->property("panY").toReal() : 0.0;
        const bool zoomedOut = sendViewerWheel(QPoint(0, -120));
        const auto restoredZoom = nativeViewer ? nativeViewer->property("zoomFactor").toReal() : 0.0;
        const bool nativeZoomReady = zoomIn && zoomOut && zoomWheel && zoomSurface
            && zoomIn->width() >= 44 && zoomIn->height() >= 44
            && zoomOut->width() >= 44 && zoomOut->height() >= 44
            // Qt's software scene graph can crop a transformed cached layer
            // and clear the rest to black. The photo itself is cheap to
            // transform and must stay live so every edge remains available.
            && !zoomSurface->property("renderCached").toBool()
            && fullImageFitsAtMinimumZoom
            && qFuzzyCompare(initialZoom, 1.0) && zoomedIn
            && enlargedZoom > 1.15 && enlargedZoom < 1.25
            // Anchoring the zoom at the pointer is clamped to the photo as well.
            // At this zoom the letterboxed picture still fits the stage width,
            // so no horizontal pan is available, while the height overflows.
            && qFuzzyIsNull(anchoredPanX)
            && qAbs(anchoredPanY - 80.0 * (enlargedZoom - 1.0)) < 0.01
            && zoomedOut && qAbs(restoredZoom - 1.0) < 0.01
            && qFuzzyIsNull(nativeViewer->property("panX").toReal())
            && qFuzzyIsNull(nativeViewer->property("panY").toReal());
        if (!nativeZoomReady)
            qWarning() << "Image viewer wheel zoom failed: initial/enlarged/restored"
                       << initialZoom << enlargedZoom << restoredZoom
                       << "pointer anchor" << anchoredPanX << anchoredPanY;
        bool wheelLimitsReady = false;
        if (nativeViewer) {
            // Pixel-only trackpad deltas must work too; horizontal/empty events
            // must not change zoom, and repeated ticks must respect both limits.
            sendViewerWheel(QPoint(), QPoint(0, 40));
            const qreal pixelZoom = nativeViewer->property("zoomFactor").toReal();
            sendViewerWheel(QPoint(), QPoint(0, -40));
            sendViewerWheel(QPoint(120, 0));
            sendViewerWheel(QPoint());
            const qreal neutralZoom = nativeViewer->property("zoomFactor").toReal();
            sendViewerWheel(QPoint(0, 9600));
            const qreal maximumZoom = nativeViewer->property("zoomFactor").toReal();
            const qreal maximumPanX = nativeViewer->property("panX").toReal();
            const qreal maximumPanY = nativeViewer->property("panY").toReal();
            sendViewerWheel(QPoint(0, 120));
            const bool stayedAtMaximum = qFuzzyCompare(nativeViewer->property("zoomFactor").toReal(), 5.0)
                && qFuzzyCompare(nativeViewer->property("panX").toReal(), maximumPanX)
                && qFuzzyCompare(nativeViewer->property("panY").toReal(), maximumPanY);
            sendViewerWheel(QPoint(0, -9600));
            sendViewerWheel(QPoint(0, -120));
            wheelLimitsReady = pixelZoom > 1.05 && pixelZoom < 1.07
                && qFuzzyCompare(neutralZoom, 1.0) && qFuzzyCompare(maximumZoom, 5.0)
                && stayedAtMaximum && qFuzzyCompare(nativeViewer->property("zoomFactor").toReal(), 1.0)
                && qFuzzyIsNull(nativeViewer->property("panX").toReal())
                && qFuzzyIsNull(nativeViewer->property("panY").toReal());
            if (!wheelLimitsReady)
                qWarning() << "Image viewer wheel delta/limit checks failed"
                           << pixelZoom << neutralZoom << maximumZoom << stayedAtMaximum;
        }
        // Dragging a zoomed photo moves it. The wheel checks above set pan
        // through the pointer anchor; this is the separate path a reader uses.
        bool dragPanReady = false;
        if (nativeViewer && stageItem && viewerWindow) {
            int mouseTimestamp = 0;
            Qt::MouseButtons heldButtons = Qt::NoButton;
            const auto sendViewerMouse = [&](QEvent::Type type, Qt::MouseButton button, QPointF local) {
                if (type == QEvent::MouseButtonPress)
                    heldButtons |= button;
                else if (type == QEvent::MouseButtonRelease)
                    heldButtons &= ~button;
                const QPointF position = stageItem->mapToScene(local);
                qt_handleMouseEvent(viewerWindow, position, viewerWindow->mapToGlobal(position.toPoint()),
                                    heldButtons, button, type, Qt::NoModifier, mouseTimestamp += 16);
                QCoreApplication::processEvents();
            };
            const QPointF grabPoint(stageItem->width() / 2.0, stageItem->height() / 2.0);
            const auto dragBy = [&](qreal dx, qreal dy) {
                sendViewerMouse(QEvent::MouseButtonPress, Qt::LeftButton, grabPoint);
                // Two moves: the first crosses the handler's 8px threshold, the
                // second is the travel a reader expects the photo to follow.
                sendViewerMouse(QEvent::MouseMove, Qt::NoButton, grabPoint + QPointF(dx / 4.0, dy / 4.0));
                sendViewerMouse(QEvent::MouseMove, Qt::NoButton, grabPoint + QPointF(dx, dy));
                sendViewerMouse(QEvent::MouseButtonRelease, Qt::LeftButton, grabPoint + QPointF(dx, dy));
            };

            // At minimum zoom the whole photo is visible and must not move.
            dragBy(70.0, 50.0);
            const bool unzoomedStaysPut = qFuzzyIsNull(nativeViewer->property("panX").toReal())
                && qFuzzyIsNull(nativeViewer->property("panY").toReal());

            QMetaObject::invokeMethod(nativeViewer, "setZoomAt", Q_ARG(QVariant, 3.0),
                                      Q_ARG(QVariant, stageItem->width() / 2.0),
                                      Q_ARG(QVariant, stageItem->height() / 2.0));
            QCoreApplication::processEvents();
            const bool zoomedForDrag = qAbs(nativeViewer->property("zoomFactor").toReal() - 3.0) < 0.01
                && qFuzzyIsNull(nativeViewer->property("panX").toReal())
                && qFuzzyIsNull(nativeViewer->property("panY").toReal());

            dragBy(70.0, 50.0);
            const qreal draggedPanX = nativeViewer->property("panX").toReal();
            const qreal draggedPanY = nativeViewer->property("panY").toReal();
            // The photo follows the pointer one-for-one; the surface is
            // translated after it is scaled, so the delta is not multiplied.
            const bool followedPointer = qAbs(draggedPanX - 70.0) < 0.01 && qAbs(draggedPanY - 50.0) < 0.01;

            // A second drag continues from where the first one stopped.
            dragBy(-40.0, 30.0);
            const bool accumulated = qAbs(nativeViewer->property("panX").toReal() - 30.0) < 0.01
                && qAbs(nativeViewer->property("panY").toReal() - 80.0) < 0.01;

            // Past the edge of the enlarged photo the pan stops at the limit
            // instead of revealing empty space.
            dragBy(4000.0, 4000.0);
            // The photo is letterboxed inside a wider stage, so the reachable
            // limit is set by the drawn picture. Measuring the stage instead
            // would allow the photo to be dragged off its own edge.
            const auto drawn = nativeViewer->property("drawnSize").toSizeF();
            const qreal drawnWidth = drawn.width();
            const qreal drawnHeight = drawn.height();
            const qreal limitX = qMax(0.0, (drawnWidth - stageItem->width()) / 2.0);
            const qreal limitY = qMax(0.0, (drawnHeight - stageItem->height()) / 2.0);
            const bool clampedAtEdge = limitX > 1.0 && limitX < stageItem->width() * (3.0 - 1.0) / 2.0
                && qAbs(nativeViewer->property("panX").toReal() - limitX) < 0.01
                && qAbs(nativeViewer->property("panY").toReal() - limitY) < 0.01;
            // At that limit the picture still covers the stage: a drag can never
            // open a gap of empty surface beside it.
            const bool noEmptyGapAtLimit = drawnWidth / 2.0 - nativeViewer->property("panX").toReal()
                    >= stageItem->width() / 2.0 - 0.01
                && drawnHeight / 2.0 - nativeViewer->property("panY").toReal()
                    >= stageItem->height() / 2.0 - 0.01;

            // A press and release that barely travels is still a click. A hand
            // shifts a pixel or two on the way down, so the menu must open
            // rather than being eaten by the drag guard. Start from the centre:
            // at the clamp limit a stray pan would be absorbed and invisible.
            QMetaObject::invokeMethod(nativeViewer, "setZoomAt", Q_ARG(QVariant, 1.0),
                                      Q_ARG(QVariant, stageItem->width() / 2.0),
                                      Q_ARG(QVariant, stageItem->height() / 2.0));
            QMetaObject::invokeMethod(nativeViewer, "setZoomAt", Q_ARG(QVariant, 3.0),
                                      Q_ARG(QVariant, stageItem->width() / 2.0),
                                      Q_ARG(QVariant, stageItem->height() / 2.0));
            QCoreApplication::processEvents();
            const qreal panBeforeClick = nativeViewer->property("panX").toReal();
            sendViewerMouse(QEvent::MouseButtonPress, Qt::LeftButton, grabPoint);
            sendViewerMouse(QEvent::MouseMove, Qt::NoButton, grabPoint + QPointF(3.0, 2.0));
            sendViewerMouse(QEvent::MouseButtonRelease, Qt::LeftButton, grabPoint + QPointF(3.0, 2.0));
            const bool clickStillOpensMenu = imageActionMenu && imageActionMenu->property("visible").toBool()
                && qFuzzyCompare(nativeViewer->property("panX").toReal(), panBeforeClick);
            if (imageActionMenu)
                QMetaObject::invokeMethod(imageActionMenu, "close");
            QCoreApplication::processEvents();

            QMetaObject::invokeMethod(nativeViewer, "setZoomAt", Q_ARG(QVariant, 1.0),
                                      Q_ARG(QVariant, stageItem->width() / 2.0),
                                      Q_ARG(QVariant, stageItem->height() / 2.0));
            QCoreApplication::processEvents();

            dragPanReady = unzoomedStaysPut && zoomedForDrag && followedPointer && accumulated
                && clampedAtEdge && noEmptyGapAtLimit && clickStillOpensMenu;
            if (!dragPanReady)
                qWarning() << "Image viewer drag panning failed: unzoomed" << unzoomedStaysPut
                           << "zoomed" << zoomedForDrag << "followed" << followedPointer
                           << draggedPanX << draggedPanY << "accumulated" << accumulated
                           << "clamped" << clampedAtEdge << limitX << limitY
                           << "gap" << noEmptyGapAtLimit << "click" << clickStillOpensMenu;
        }
        // A finger zooms as on a phone: two fingers spread the photo, a double
        // tap zooms in and back out, and neither opens the actions menu. The
        // first finger of a pinch used to end as a click on the menu.
        bool touchZoomReady = false;
        if (nativeViewer && stageItem && viewerWindow && imageActionMenu) {
            struct ViewerFinger : QTest::QTouchEventSequence {
                ViewerFinger(QWindow *window, QPointingDevice *device) : QTest::QTouchEventSequence(window, device, false) {}
            };
            QPointingDevice *viewerTouch = QTest::createTouchDevice();
            // The menu the mouse checks opened is still closing; under load
            // its exit transition outlasts a few event loops.
            for (int waited = 0; waited < 40 && imageActionMenu->property("visible").toBool(); ++waited) {
                QEventLoop pause;
                QTimer::singleShot(50, &pause, &QEventLoop::quit);
                pause.exec();
            }
            const bool menuClosedBeforeTouch = !imageActionMenu->property("visible").toBool();
            const QPointF centre(stageItem->width() / 2.0, stageItem->height() / 2.0);
            const auto at = [&](qreal dx) { return stageItem->mapToScene(centre + QPointF(dx, 0)).toPoint(); };
            // Two fingers spread from either side of a point right of the
            // centre, and back in. The photo's point between them stays there.
            // Touch moves are held until the next frame, as on a phone.
            const auto settleTouch = [] {
                QEventLoop pause;
                QTimer::singleShot(20, &pause, &QEventLoop::quit);
                pause.exec();
            };
            // Each step's zoom must be the spread over the starting spread,
            // from the first step: on a phone the pinch did nothing at first
            // and then jumped. Returns the largest miss.
            const auto pinch = [&](qreal middle, qreal from, qreal to) {
                ViewerFinger(viewerWindow, viewerTouch).press(0, at(middle - from), viewerWindow)
                    .press(1, at(middle + from), viewerWindow).commit();
                settleTouch();
                const qreal startZoom = nativeViewer->property("zoomFactor").toReal();
                qreal miss = 0;
                for (int step = 1; step <= 10; ++step) {
                    const qreal spread = from + (to - from) * step / 10.0;
                    ViewerFinger(viewerWindow, viewerTouch).move(0, at(middle - spread), viewerWindow)
                        .move(1, at(middle + spread), viewerWindow).commit();
                    settleTouch();
                    const qreal wanted = qBound(0.75, startZoom * spread / from, 5.0);
                    miss = qMax(miss, qAbs(nativeViewer->property("zoomFactor").toReal() - wanted));
                }
                return miss;
            };
            const auto lift = [&](qreal middle, qreal spread) {
                ViewerFinger(viewerWindow, viewerTouch).release(0, at(middle - spread), viewerWindow)
                    .release(1, at(middle + spread), viewerWindow).commit();
                QCoreApplication::processEvents();
            };
            const qreal spreadMiss = pinch(100, 40, 120);
            const qreal pinchedZoom = nativeViewer->property("zoomFactor").toReal();
            // The photo's point between the fingers stays there while they
            // are down, even past the photo's edge; lifted, it comes back.
            const qreal expectedPan = 100.0 - 100.0 * pinchedZoom;
            const qreal pinchedPan = nativeViewer->property("panX").toReal();
            lift(100, 120);
            const qreal limitX = qMax(0.0, (nativeViewer->property("drawnSize").toSizeF().width() - stageItem->width()) / 2.0);
            const bool backInside = qAbs(nativeViewer->property("panX").toReal()) <= limitX + 0.5;
            const bool pinchOpenedNoMenu = !imageActionMenu->property("visible").toBool();
            const bool heldUnderFingers = qAbs(pinchedPan - expectedPan) < 1.5 && backInside;
            // From that zoom, pinched in past the fitted size: it follows the
            // fingers all the way down with no jump, then springs back.
            const qreal closeMiss = pinch(0, 150, 30);
            const bool wentBelowFit = nativeViewer->property("zoomFactor").toReal() < 1.0;
            lift(0, 30);
            const bool sprangBack = wentBelowFit && qFuzzyCompare(nativeViewer->property("zoomFactor").toReal(), 1.0)
                && qFuzzyIsNull(nativeViewer->property("panX").toReal());
            // A pinch whose first finger has already dragged follows the
            // fingers just the same: the drag must not fight it.
            ViewerFinger(viewerWindow, viewerTouch).press(0, at(-60), viewerWindow).commit();
            QCoreApplication::processEvents();
            for (int step = 1; step <= 4; ++step) {
                ViewerFinger(viewerWindow, viewerTouch).move(0, at(-60 + 10 * step), viewerWindow).commit();
                settleTouch();
            }
            ViewerFinger(viewerWindow, viewerTouch).move(0, at(-20), viewerWindow).press(1, at(60), viewerWindow).commit();
            settleTouch();
            const qreal draggedStart = nativeViewer->property("zoomFactor").toReal();
            const qreal draggedHeld = (20.0 - nativeViewer->property("panX").toReal()) / draggedStart;
            for (int step = 1; step <= 10; ++step) {
                ViewerFinger(viewerWindow, viewerTouch).move(0, at(-20 - 4 * step), viewerWindow)
                    .move(1, at(60 + 4 * step), viewerWindow).commit();
                settleTouch();
            }
            const qreal draggedZoom = nativeViewer->property("zoomFactor").toReal();
            // From 80 apart around +20 to 160 apart around the same point.
            const qreal draggedWanted = draggedStart * 160.0 / 80.0;
            const qreal draggedPan = nativeViewer->property("panX").toReal();
            ViewerFinger(viewerWindow, viewerTouch).release(0, at(-60), viewerWindow)
                .release(1, at(100), viewerWindow).commit();
            QCoreApplication::processEvents();
            const bool draggedFollowed = qAbs(draggedZoom - draggedWanted) < 0.01
                && qAbs(draggedPan - (20.0 - draggedHeld * draggedZoom)) < 1.5;
            QMetaObject::invokeMethod(nativeViewer, "setZoomAt", Q_ARG(QVariant, 1.0),
                                      Q_ARG(QVariant, centre.x()), Q_ARG(QVariant, centre.y()));
            {
                QEventLoop pause;
                QTimer::singleShot(QGuiApplication::styleHints()->mouseDoubleClickInterval() + 50, &pause, &QEventLoop::quit);
                pause.exec();
            }
            const auto tapAt = [&](QPoint where) {
                ViewerFinger(viewerWindow, viewerTouch).press(0, where, viewerWindow).commit();
                QCoreApplication::processEvents();
                ViewerFinger(viewerWindow, viewerTouch).release(0, where, viewerWindow).commit();
                QCoreApplication::processEvents();
            };
            const auto doubleTapAt = [&](QPoint where) {
                tapAt(where);
                tapAt(where);
                // Past the double-tap interval, so the next taps start afresh.
                {
                    QEventLoop pause;
                    QTimer::singleShot(QGuiApplication::styleHints()->mouseDoubleClickInterval() + 50, &pause, &QEventLoop::quit);
                    pause.exec();
                }
            };
            doubleTapAt(at(0));
            const qreal afterFirstDoubleTap = nativeViewer->property("zoomFactor").toReal();
            doubleTapAt(at(30));
            const qreal afterSecondDoubleTap = nativeViewer->property("zoomFactor").toReal();
            doubleTapAt(at(30));
            const qreal afterThirdDoubleTap = nativeViewer->property("zoomFactor").toReal();
            tapAt(at(0));
            {
                    QEventLoop pause;
                    QTimer::singleShot(QGuiApplication::styleHints()->mouseDoubleClickInterval() + 50, &pause, &QEventLoop::quit);
                    pause.exec();
                }
            const bool tapOpenedNoMenu = !imageActionMenu->property("visible").toBool();
            touchZoomReady = menuClosedBeforeTouch && spreadMiss < 0.01 && closeMiss < 0.01 && draggedFollowed
                && qAbs(pinchedZoom - 3.0) < 0.01 && heldUnderFingers && sprangBack && pinchOpenedNoMenu
                && qAbs(afterFirstDoubleTap - 2.5) < 0.01
                && qFuzzyCompare(afterSecondDoubleTap, 1.0)
                && qAbs(afterThirdDoubleTap - 2.5) < 0.01 && tapOpenedNoMenu;
            if (!touchZoomReady)
                qWarning() << "Image viewer touch zoom failed: menu closed first" << menuClosedBeforeTouch
                           << "pinched" << pinchedZoom << "missed the fingers by" << spreadMiss << closeMiss
                           << "after a drag" << draggedZoom << "wanted" << draggedWanted << "pan" << draggedPan
                           << "pan" << pinchedPan << "expected" << expectedPan << "back inside" << backInside
                           << "sprang back" << sprangBack << "menu after pinch"
                           << !pinchOpenedNoMenu << "double taps" << afterFirstDoubleTap << afterSecondDoubleTap
                           << afterThirdDoubleTap << "menu after tap" << !tapOpenedNoMenu;
            QMetaObject::invokeMethod(imageActionMenu, "close");
            QMetaObject::invokeMethod(nativeViewer, "setZoomAt", Q_ARG(QVariant, 1.0),
                                      Q_ARG(QVariant, centre.x()), Q_ARG(QVariant, centre.y()));
            QCoreApplication::processEvents();
        }
        // A preview the full file has not replaced says so, and says when the
        // full file could not be fetched, instead of passing for the photo.
        bool fullStateReady = false;
        const auto avatarPath = QDir(QDir::tempPath()).filePath(QStringLiteral("whatsappgo-avatar-test.jpg"));
        if (nativeViewer && nativeImage) {
            auto *fullState = qobject_cast<QQuickItem *>(nativeViewer->findChild<QObject *>(QStringLiteral("chatMediaViewerFullState")));
            auto *retry = qobject_cast<QQuickItem *>(nativeViewer->findChild<QObject *>(QStringLiteral("chatMediaViewerRetry")));
            QFile::remove(avatarPath);
            const bool avatarWritten = QFile::copy(receivedImagePath, avatarPath);
            const auto avatarJid = QStringLiteral("avatar-test@lid");
            const bool followed = QMetaObject::invokeMethod(nativeViewer, "followAvatar",
                Q_ARG(QVariant, avatarJid), Q_ARG(QVariant, true));
            QCoreApplication::processEvents();
            const bool loadingShown = followed && fullState && fullState->isVisible() && retry && !retry->isVisible();
            QMetaObject::invokeMethod(&backend, "chatAvatarFetched", Q_ARG(QString, avatarJid),
                Q_ARG(QString, QString()), Q_ARG(QString, QStringLiteral("not-authorized")));
            QCoreApplication::processEvents();
            const bool refusalShown = fullState && retry
                && nativeViewer->property("fullState").toString() == QStringLiteral("failed")
                && nativeViewer->property("fullError").toString() == QStringLiteral("not-authorized")
                && fullState->isVisible() && retry->isVisible();
            // The full picture arrives under the round file's version, so the
            // image cache cannot answer with the preview that name held before.
            const auto roundPath = QDir(QDir::tempPath()).filePath(QStringLiteral("whatsappgo-avatar-test-round-42.png"));
            QMetaObject::invokeMethod(&backend, "chatAvatarFetched", Q_ARG(QString, avatarJid),
                Q_ARG(QString, roundPath), Q_ARG(QString, QString()));
            // The picture decodes asynchronously; a slow CI runner takes
            // longer than any fixed pause.
            QElapsedTimer avatarDecode;
            avatarDecode.start();
            while (!(nativeImage->property("source").toUrl().query() == QStringLiteral("v=42")
                     && nativeImage->property("status").toInt() == 1)
                   && avatarDecode.elapsed() < 5000) {
                QCoreApplication::processEvents(QEventLoop::AllEvents, 20);
            }
            const auto avatarSource = nativeImage->property("source").toUrl();
            const bool fullAvatarShown = avatarWritten && fullState
                && nativeViewer->property("fullState").toString().isEmpty() && !fullState->isVisible()
                && avatarSource.toLocalFile() == avatarPath && avatarSource.query() == QStringLiteral("v=42")
                && nativeImage->property("status").toInt() == 1;
            // A chat photo whose download failed says so too.
            nativeViewer->setProperty("avatarJid", QString());
            nativeViewer->setProperty("messageId", QStringLiteral("photo-full-test"));
            nativeViewer->setProperty("fullState", QStringLiteral("loading"));
            QMetaObject::invokeMethod(&backend, "mediaFailed", Q_ARG(QString, QStringLiteral("photo-full-test")),
                Q_ARG(QString, QStringLiteral("media expired")));
            QCoreApplication::processEvents();
            const bool photoFailureShown = retry
                && nativeViewer->property("fullState").toString() == QStringLiteral("failed")
                && nativeViewer->property("fullError").toString() == QStringLiteral("media expired")
                && retry->isVisible();
            fullStateReady = loadingShown && refusalShown && fullAvatarShown && photoFailureShown;
            if (!fullStateReady)
                qWarning() << "Image viewer full-size state failed: loading" << loadingShown
                           << "refusal" << refusalShown << "avatar" << fullAvatarShown << avatarSource
                           << nativeImage->property("status").toInt() << "photo" << photoFailureShown;
        }
        const bool nativeViewerClosed = nativeClose && QMetaObject::invokeMethod(nativeClose, "click");
        QCoreApplication::processEvents();
        // Android's Back closes the viewer too. Unhandled, it sent the app to
        // the background with the viewer still open.
        bool backClosedViewer = false;
        if (viewerWindow && QMetaObject::invokeMethod(root, "openChatImage", Q_ARG(QVariant, imageMessage))) {
            QCoreApplication::processEvents();
            const bool reopened = nativeViewer->property("previewActive").toBool();
            qt_sendShortcutOverrideEvent(viewerWindow, 0, Qt::Key_Back, Qt::NoModifier);
            QCoreApplication::processEvents();
            backClosedViewer = reopened && !nativeViewer->property("previewActive").toBool();
            if (!backClosedViewer)
                qWarning() << "Back did not close the image viewer; it was open:" << reopened;
        }
        QFile::remove(receivedImagePath);
        QFile::remove(thumbnailPath);
        QFile::remove(savedImagePath);
        QFile::remove(avatarPath);
        if (!nativeViewerReady || !startedWithThumbnail || !completedDownload || !upgradedToFullImage
                || !imageActionsReady || !viewerCopyWorked || !viewerSaveWorked || !fullStateReady
                || !nativeZoomReady || !wheelLimitsReady || !dragPanReady || !touchZoomReady || !nativeViewerClosed || !backClosedViewer
                || nativeViewer->property("previewActive").toBool())
            return WHATSAPPGO_TEST_FAILURE();
        if (screenshotPath.isEmpty())
            return EXIT_SUCCESS;
    }
    if (chatFilterTest) {
        QQmlComponent component(&engine, QUrl(QStringLiteral("qrc:/qt/qml/org/whatsappgo/qml/ChatFilterBar.qml")));
        std::unique_ptr<QObject> bar(component.createWithInitialProperties({
            {QStringLiteral("width"), 436},
            {QStringLiteral("unreadCount"), 3},
        }));
        if (!bar)
            return WHATSAPPGO_TEST_FAILURE();
        QCoreApplication::processEvents();
        auto *all = bar->findChild<QObject *>(QStringLiteral("filterAllButton"));
        auto *unread = bar->findChild<QObject *>(QStringLiteral("filterUnreadButton"));
        auto *favorites = bar->findChild<QObject *>(QStringLiteral("filterFavoritesButton"));
        auto *groups = bar->findChild<QObject *>(QStringLiteral("filterGroupsButton"));
        auto *overflow = bar->findChild<QObject *>(QStringLiteral("filterAddButton"));
        if (!all || !unread || !favorites || !groups || !overflow)
            return WHATSAPPGO_TEST_FAILURE();
        const bool clicked = QMetaObject::invokeMethod(unread, "click");
        QCoreApplication::processEvents();
        const bool unreadSelected = bar->property("selectedFilter").toString() == QStringLiteral("unread");
        const auto accepts = [&bar](const QVariantMap &chat) {
            QVariant accepted;
            return QMetaObject::invokeMethod(bar.get(), "accepts",
                       Q_RETURN_ARG(QVariant, accepted), Q_ARG(QVariant, chat))
                && accepted.toBool();
        };
        const bool unreadAccepted = accepts({{QStringLiteral("unread_count"), 2}})
            && !accepts({{QStringLiteral("unread_count"), 0}});
        bar->setProperty("selectedFilter", QStringLiteral("favorites"));
        const bool favoriteAccepted = accepts({{QStringLiteral("favorite"), true}})
            && !accepts({{QStringLiteral("favorite"), false}});
        bar->setProperty("selectedFilter", QStringLiteral("groups"));
        const bool groupAccepted = accepts({{QStringLiteral("is_group"), true}})
            && !accepts({{QStringLiteral("is_group"), false}});
        // The chevron's menu holds what the narrow row folded away, not the
        // Unread and Favorites chips that are still on show.
        bool menuRepeatsChips = false;
        auto *filterMenu = bar->findChild<QObject *>(QStringLiteral("filterMenu"));
        for (auto *object : filterMenu ? filterMenu->findChildren<QObject *>() : QList<QObject *>{}) {
            const auto text = object->property("text").toString();
            if (text.startsWith(QStringLiteral("Unread")) || text.startsWith(QStringLiteral("Favorite")))
                menuRepeatsChips = true;
        }
        const bool menuHasGroups = bar->findChild<QObject *>(QStringLiteral("filterMenuGroups")) != nullptr;
        if (menuRepeatsChips || !menuHasGroups)
            qWarning("chat filter menu: repeats visible chips=%d, has Groups=%d", menuRepeatsChips, menuHasGroups);
        return !menuRepeatsChips && menuHasGroups
            && all->property("text").toString() == QStringLiteral("All")
                && unread->property("text").toString() == QStringLiteral("Unread")
                && favorites->property("text").toString() == QStringLiteral("Favorites")
                && groups->property("text").toString() == QStringLiteral("Groups")
                && qAbs(bar->property("implicitHeight").toReal() - 42.0) < 0.01
                && qAbs(all->property("implicitHeight").toReal() - 32.0) < 0.01
                && !groups->property("visible").toBool()
                && qAbs(overflow->property("width").toReal() - 32.0) < 0.01
                && qAbs(overflow->property("height").toReal() - 32.0) < 0.01
                && clicked && unreadSelected && unreadAccepted && favoriteAccepted && groupAccepted
            ? EXIT_SUCCESS
            : EXIT_FAILURE;
    }
    if (profileRemovalTest) {
        // Removing an account deletes files, so the behaviour is checked rather
        // than assumed. The test works in its own XDG directories, set by the
        // test definition, and cleans up after itself by construction: the
        // account it makes is the account it removes.
        // Deleting an account's files waits for its daemon to exit, so the
        // directory goes a moment after the account does. A single pass of the
        // event loop only ever caught the case where no daemon was running.
        const auto settleUntil = [](std::function<bool()> done) {
            QElapsedTimer waited;
            waited.start();
            while (!done() && waited.elapsed() < 8000)
                QCoreApplication::processEvents(QEventLoop::AllEvents, 50);
            return done();
        };
        const auto probe = QStringLiteral("removal-probe");
        backend.addProfile(probe);
        QCoreApplication::processEvents();
        if (!backend.profiles().contains(probe))
            return WHATSAPPGO_TEST_FAILURE();

        auto dataBase = qEnvironmentVariable("XDG_DATA_HOME");
        if (dataBase.isEmpty())
            dataBase = QDir::home().filePath(QStringLiteral(".local/share"));
        const QDir probeData(QDir(dataBase).filePath(QStringLiteral("whatsappgo/profiles/%1").arg(probe)));
        if (!probeData.mkpath(QStringLiteral(".")))
            return WHATSAPPGO_TEST_FAILURE();
        QFile marker(probeData.filePath(QStringLiteral("messages.db")));
        if (!marker.open(QIODevice::WriteOnly))
            return WHATSAPPGO_TEST_FAILURE();
        marker.write("probe");
        marker.close();

        // The first account holds the shared data directory, so it is never
        // removable however it is asked for.
        if (backend.profileRemovable(QStringLiteral("default")))
            return WHATSAPPGO_TEST_FAILURE();
        backend.removeProfile(QStringLiteral("default"));
        QCoreApplication::processEvents();
        if (!backend.profiles().contains(QStringLiteral("default")))
            return WHATSAPPGO_TEST_FAILURE();

        backend.removeProfile(probe);
        QCoreApplication::processEvents();
        if (backend.profiles().contains(probe))
            return WHATSAPPGO_TEST_FAILURE();
        if (!settleUntil([&probeData] { return !probeData.exists(); }))
            return WHATSAPPGO_TEST_FAILURE();

        // Removing the account that is open is the path the menu actually
        // takes: it has to leave the account before deleting what it is
        // standing on. The non-current case above never exercises that.
        const auto current = QStringLiteral("removal-probe-current");
        backend.addProfile(current);
        QCoreApplication::processEvents();
        backend.switchProfile(current);
        QCoreApplication::processEvents();
        if (backend.profile() != current)
            return WHATSAPPGO_TEST_FAILURE();
        const QDir currentData(QDir(dataBase).filePath(QStringLiteral("whatsappgo/profiles/%1").arg(current)));
        if (!currentData.mkpath(QStringLiteral(".")))
            return WHATSAPPGO_TEST_FAILURE();
        backend.removeProfile(current);
        QCoreApplication::processEvents();
        if (backend.profiles().contains(current))
            return WHATSAPPGO_TEST_FAILURE();
        if (!settleUntil([&currentData] { return !currentData.exists(); }))
            return WHATSAPPGO_TEST_FAILURE();
        if (backend.profile() == current)
            return WHATSAPPGO_TEST_FAILURE();

        // The account's monitor and daemon are torn down asynchronously, and a
        // monitor that outlives the account asks for its daemon back. Give the
        // event loop time to make that mistake before declaring the account
        // gone for good.
        QEventLoop settle;
        QTimer::singleShot(2500, &settle, &QEventLoop::quit);
        settle.exec();
        if (currentData.exists()) {
            qInfo().noquote() << QStringLiteral("FAIL: the removed account's data directory came back");
            return WHATSAPPGO_TEST_FAILURE();
        }
        if (backend.profiles().contains(current)) {
            qInfo().noquote() << QStringLiteral("FAIL: the removed account reappeared in the account list");
            return WHATSAPPGO_TEST_FAILURE();
        }
        return EXIT_SUCCESS;
    }
    if (chatRowMenuTest) {
        // The chat rows only exist while the sidebar has chats, so this drives a
        // delegate of its own rather than waiting on a daemon. It is parented into
        // the window because the row menu attaches to that window's overlay.
        auto *mainRoot = engine.rootObjects().isEmpty() ? nullptr : engine.rootObjects().constFirst();
        auto *mainWindow = qobject_cast<QQuickWindow *>(mainRoot);
        if (mainWindow == nullptr)
            return WHATSAPPGO_TEST_FAILURE();

        const QVariantMap personalChat{
            {QStringLiteral("jid"), QStringLiteral("15551234567@s.whatsapp.net")},
            {QStringLiteral("title"), QStringLiteral("Row Menu")},
            {QStringLiteral("last_message_preview"), QStringLiteral("Hello")},
            {QStringLiteral("unread_count"), 2},
            {QStringLiteral("pinned"), true},
        };
        QQmlComponent component(&engine, QUrl(QStringLiteral("qrc:/qt/qml/org/whatsappgo/qml/ChatListDelegate.qml")));
        std::unique_ptr<QObject> row(component.createWithInitialProperties({
            {QStringLiteral("modelData"), personalChat},
            {QStringLiteral("current"), false},
            {QStringLiteral("width"), 420},
        }));
        if (!row) {
            qInfo().noquote() << component.errorString();
            return WHATSAPPGO_TEST_FAILURE();
        }
        auto *rowItem = qobject_cast<QQuickItem *>(row.get());
        if (rowItem == nullptr)
            return WHATSAPPGO_TEST_FAILURE();
        rowItem->setParentItem(mainWindow->contentItem());
        // Away from the origin, where the offscreen platform leaves the pointer
        // and would otherwise report the row as permanently hovered.
        rowItem->setPosition(QPointF(600.0, 400.0));
        QCoreApplication::processEvents();

        auto *menuButton = row->findChild<QObject *>(QStringLiteral("chatRowMenuButton"));
        auto *rowMenu = row->findChild<QObject *>(QStringLiteral("chatContextMenu"));
        auto *blockItem = row->findChild<QObject *>(QStringLiteral("chatBlockItem"));
        auto *pinnedMark = row->findChild<QObject *>(QStringLiteral("pinnedMark"));
        auto *unreadBadge = row->findChild<QObject *>(QStringLiteral("unreadBadge"));
        if (menuButton == nullptr || rowMenu == nullptr || blockItem == nullptr
                || pinnedMark == nullptr || unreadBadge == nullptr)
            return WHATSAPPGO_TEST_FAILURE();

        bool passed = true;
        const auto require = [&passed](bool condition, const QString &description) {
            if (!condition) {
                passed = false;
                qInfo().noquote() << QStringLiteral("FAIL: ") + description;
            }
        };

        require(!menuButton->property("visible").toBool(),
                QStringLiteral("the row chevron shows on a row that is neither hovered nor open"));
        require(pinnedMark->property("visible").toBool() && unreadBadge->property("visible").toBool(),
                QStringLiteral("the pin and unread marks are missing from a resting row"));
        // The pin is drawn to fill its box, so the box is the size of the mark
        // on screen. WhatsApp Web's is 13 by 21 device pixels; this box, with
        // the glyph spanning 21 of its 24 units, is what matches it. It read as
        // a nail at 14.
        auto *pinnedItem = qobject_cast<QQuickItem *>(pinnedMark);
        require(pinnedItem != nullptr && pinnedItem->width() >= 19.0 && pinnedItem->height() >= 19.0,
                QStringLiteral("the pinned mark is %1 by %2, smaller than WhatsApp Web draws it")
                    .arg(pinnedItem ? pinnedItem->width() : -1).arg(pinnedItem ? pinnedItem->height() : -1));

        // Hover the row the way a pointer would, so the chevron appears, then
        // press it where it actually landed.
        auto *buttonItem = qobject_cast<QQuickItem *>(menuButton);
        if (buttonItem == nullptr)
            return WHATSAPPGO_TEST_FAILURE();
        const auto sendMouse = [mainWindow](QEvent::Type type, const QPointF &scenePosition,
                                            Qt::MouseButton button, Qt::MouseButtons buttons) {
            QMouseEvent event(type, scenePosition, mainWindow->mapToGlobal(scenePosition.toPoint()),
                              button, buttons, Qt::NoModifier);
            QCoreApplication::sendEvent(mainWindow, &event);
            QCoreApplication::processEvents();
        };
        sendMouse(QEvent::MouseMove, rowItem->mapToScene(QPointF(rowItem->width() / 2.0, rowItem->height() / 2.0)),
                  Qt::NoButton, Qt::NoButton);
        require(menuButton->property("visible").toBool(),
                QStringLiteral("hovering a chat row did not reveal its chevron"));

        const QPointF buttonCentre = buttonItem->mapToScene(
            QPointF(buttonItem->width() / 2.0, buttonItem->height() / 2.0));
        sendMouse(QEvent::MouseButtonPress, buttonCentre, Qt::LeftButton, Qt::LeftButton);
        sendMouse(QEvent::MouseButtonRelease, buttonCentre, Qt::LeftButton, Qt::NoButton);
        // A Popup reports `opened` only once its enter transition has run.
        QEventLoop menuLoop;
        QTimer::singleShot(200, &menuLoop, &QEventLoop::quit);
        menuLoop.exec();
        require(rowMenu->property("opened").toBool(),
                QStringLiteral("the row chevron did not open the chat menu"));
        require(menuButton->property("visible").toBool(),
                QStringLiteral("the row chevron disappeared while its own menu was open"));
        require(!pinnedMark->property("visible").toBool() && !unreadBadge->property("visible").toBool(),
                QStringLiteral("the pin and unread marks stayed visible behind the row chevron"));
        require(blockItem->property("visible").toBool(),
                QStringLiteral("a one-to-one chat is missing the Block item"));

        QVariantMap groupChat = personalChat;
        groupChat[QStringLiteral("jid")] = QStringLiteral("120363000000000000@g.us");
        row->setProperty("modelData", groupChat);
        QCoreApplication::processEvents();
        require(!blockItem->property("visible").toBool(),
                QStringLiteral("a group chat offers Block, which WhatsApp Web does not"));

        rowItem->setParentItem(nullptr);
        return passed ? EXIT_SUCCESS : EXIT_FAILURE;
    }
    if (updateSettingsTest) {
        if (engine.rootObjects().isEmpty())
            return WHATSAPPGO_TEST_FAILURE();
        auto *root = engine.rootObjects().constFirst();
        auto *pane = root->findChild<QObject *>(QStringLiteral("settingsPane"));
        if (pane == nullptr)
            return WHATSAPPGO_TEST_FAILURE();
        root->setProperty("activeSection", QStringLiteral("profile"));
        // Settings builds its pages when first shown, and this window is never shown.
        pane->setProperty("pagesWanted", true);
        pane->setProperty("openSection", QStringLiteral("privacy"));
        QCoreApplication::processEvents();
        // Repeater delegates belong to the visual tree, not the pane's QObject tree.
        const auto findChoice = [](auto &&self, QQuickItem *item, const QString &name) -> QQuickItem * {
            if (!item || item->objectName() == name)
                return item;
            for (auto *child : item->childItems()) {
                if (auto *found = self(self, child, name))
                    return found;
            }
            return nullptr;
        };
        auto *lastSeenChoice = findChoice(findChoice, qobject_cast<QQuickItem *>(pane), QStringLiteral("settingsPrivacy_last_seen"));
        auto *onlineChoice = findChoice(findChoice, qobject_cast<QQuickItem *>(pane), QStringLiteral("settingsPrivacy_online"));
        if (!lastSeenChoice || !onlineChoice
                || lastSeenChoice->property("text").toString() == QStringLiteral("Last seen and online")
                || !QQmlExpression(qmlContext(onlineChoice), onlineChoice,
                    QStringLiteral("choices.indexOf('match_last_seen') >= 0 && choices.indexOf('all') >= 0")).evaluate().toBool()) {
            qInfo() << "FAIL: online visibility has no independent privacy control";
            return WHATSAPPGO_TEST_FAILURE();
        }
        pane->setProperty("openSection", QStringLiteral("help"));
        QCoreApplication::processEvents();

        auto *version = root->findChild<QObject *>(QStringLiteral("settingsVersionLabel"));
        auto *state = root->findChild<QObject *>(QStringLiteral("settingsUpdateStatusLabel"));
        auto *button = qobject_cast<QQuickItem *>(root->findChild<QObject *>(QStringLiteral("settingsUpdateButton")));
        if (version == nullptr || state == nullptr || button == nullptr)
            return WHATSAPPGO_TEST_FAILURE();
        // The page names the build rather than leaving the reader guessing,
        // and the button is a pointer target rather than a line of text.
        if (!version->property("text").toString().contains(QStringLiteral("WhatsAppGo")))
            return WHATSAPPGO_TEST_FAILURE();
        if (state->property("text").toString().isEmpty())
            return WHATSAPPGO_TEST_FAILURE();
        if (button->height() < 36 || button->width() < 80)
            return WHATSAPPGO_TEST_FAILURE();

        // With no daemon there is nothing newer to install, so the button is
        // the one that goes and looks.
        auto *buttonLabel = root->findChild<QObject *>(QStringLiteral("settingsUpdateButton"));
        if (buttonLabel == nullptr)
            return WHATSAPPGO_TEST_FAILURE();
        if (!pane->property("updateButtonText").toString().contains(QStringLiteral("Check")))
            return WHATSAPPGO_TEST_FAILURE();
        // Pressing it must not need a daemon to survive.
        QMetaObject::invokeMethod(button, "clicked");
        QCoreApplication::processEvents();
        return EXIT_SUCCESS;
    }

    if (composerDraftTest) {
        if (engine.rootObjects().isEmpty())
            return WHATSAPPGO_TEST_FAILURE();
        auto *root = engine.rootObjects().constFirst();
        auto *composer = root->findChild<QObject *>(QStringLiteral("messageComposer"));
        if (composer == nullptr)
            return WHATSAPPGO_TEST_FAILURE();

        // The test adds and switches accounts, and settings survive between
        // runs: start from the account this run expects to be on.
        if (backend.profile() != QStringLiteral("default")) {
            backend.switchProfile(QStringLiteral("default"));
            QCoreApplication::processEvents();
        }

        // A draft, and the message it is answering, belong to the conversation
        // they were written in. Pressing Enter after switching used to send one
        // person's words - quoting one person's message - to somebody else.
        QMetaObject::invokeMethod(root, "restoreDraft", Q_ARG(QVariant, QStringLiteral("alice@lid")));
        composer->setProperty("text", QStringLiteral("for Alice"));
        root->setProperty("replyTargetId", QStringLiteral("alice-message"));
        root->setProperty("replyPreview", QStringLiteral("Alice said this"));
        QMetaObject::invokeMethod(root, "rememberDraft");
        QMetaObject::invokeMethod(root, "restoreDraft", Q_ARG(QVariant, QStringLiteral("bob@lid")));
        QCoreApplication::processEvents();
        if (!composer->property("text").toString().isEmpty()
                || !root->property("replyTargetId").toString().isEmpty())
            return WHATSAPPGO_TEST_FAILURE();

        composer->setProperty("text", QStringLiteral("for Bob"));
        QMetaObject::invokeMethod(root, "rememberDraft");
        QMetaObject::invokeMethod(root, "restoreDraft", Q_ARG(QVariant, QStringLiteral("alice@lid")));
        QCoreApplication::processEvents();
        if (composer->property("text").toString() != QStringLiteral("for Alice")
                || root->property("replyTargetId").toString() != QStringLiteral("alice-message")
                || root->property("replyPreview").toString() != QStringLiteral("Alice said this"))
            return WHATSAPPGO_TEST_FAILURE();

        // Explicit clearing (used after acknowledgement) removes the parked draft.
        QMetaObject::invokeMethod(root, "clearDraft");
        QMetaObject::invokeMethod(root, "restoreDraft", Q_ARG(QVariant, QStringLiteral("alice@lid")));
        QCoreApplication::processEvents();
        if (!composer->property("text").toString().isEmpty()
                || !root->property("replyTargetId").toString().isEmpty())
            return WHATSAPPGO_TEST_FAILURE();

        // Bob's draft is still Bob's.
        QMetaObject::invokeMethod(root, "restoreDraft", Q_ARG(QVariant, QStringLiteral("bob@lid")));
        QCoreApplication::processEvents();
        if (composer->property("text").toString() != QStringLiteral("for Bob"))
            return WHATSAPPGO_TEST_FAILURE();

        // The same person written to from a second account is a second
        // conversation. A draft written at work used to be waiting in the
        // personal account, quoting a message that account cannot even see.
        if (backend.profiles().contains(QStringLiteral("work")))
            backend.switchProfile(QStringLiteral("work"));
        else
            backend.addProfile(QStringLiteral("Work"));
        QCoreApplication::processEvents();
        if (backend.profile() != QStringLiteral("work"))
            return WHATSAPPGO_TEST_FAILURE();
        QMetaObject::invokeMethod(root, "restoreDraft", Q_ARG(QVariant, QStringLiteral("bob@lid")));
        QCoreApplication::processEvents();
        if (!composer->property("text").toString().isEmpty())
            return WHATSAPPGO_TEST_FAILURE();
        composer->setProperty("text", QStringLiteral("for Bob at work"));
        QMetaObject::invokeMethod(root, "rememberDraft");
        // Switching back is what parks the work draft, and it happens with the
        // new account already current: the draft has to be filed under the
        // account it was written in, not the one being opened.
        backend.switchProfile(QStringLiteral("default"));
        QCoreApplication::processEvents();
        QMetaObject::invokeMethod(root, "restoreDraft", Q_ARG(QVariant, QStringLiteral("bob@lid")));
        QCoreApplication::processEvents();
        if (composer->property("text").toString() != QStringLiteral("for Bob"))
            return WHATSAPPGO_TEST_FAILURE();
        backend.switchProfile(QStringLiteral("work"));
        QCoreApplication::processEvents();
        QMetaObject::invokeMethod(root, "restoreDraft", Q_ARG(QVariant, QStringLiteral("bob@lid")));
        QCoreApplication::processEvents();
        if (composer->property("text").toString() != QStringLiteral("for Bob at work"))
            return WHATSAPPGO_TEST_FAILURE();
        backend.switchProfile(QStringLiteral("default"));
        QCoreApplication::processEvents();

        // A picture, a file or a recording is sent from a dialog, and a dialog
        // keeps the keyboard focus it took. The next message then needed a
        // click in the box before a single letter could be typed.
        if (auto *composerItem = qobject_cast<QQuickItem *>(composer)) {
            // With no daemon the conversation is hidden, and a hidden box
            // cannot hold focus. Reveal it the way the scroll test does.
            for (auto *ancestor = composerItem->parentItem(); ancestor != nullptr;
                 ancestor = ancestor->parentItem())
                QQmlProperty(ancestor, QStringLiteral("visible")).write(true);
        }
        root->setProperty("activeSection", QStringLiteral("chats"));
        QCoreApplication::processEvents();
        QVariant tookFocus;
        // invokeMethod succeeds against a window with no such function, so the
        // answer is what says the box was asked for the cursor at all.
        if (!QMetaObject::invokeMethod(root, "focusComposer", Q_RETURN_ARG(QVariant, tookFocus))
                || !tookFocus.toBool() || !composer->property("activeFocus").toBool())
            return WHATSAPPGO_TEST_FAILURE();

        // And the send itself has to do it, which is what was missing: the
        // cursor is taken away here the way a dialog takes it, and sending has
        // to bring it back without being asked.
        if (auto *composerItem = qobject_cast<QQuickItem *>(composer))
            composerItem->setFocus(false);
        QCoreApplication::processEvents();
        if (composer->property("activeFocus").toBool())
            return WHATSAPPGO_TEST_FAILURE();
        QMetaObject::invokeMethod(root, "sendAttachment",
                                  Q_ARG(QVariant, QStringLiteral("file:///nonexistent/picture.png")),
                                  Q_ARG(QVariant, QString()), Q_ARG(QVariant, false));
        // The focus is returned once the dialog that chose the file has gone,
        // which is a turn of the event loop later.
        for (int pass = 0; pass < 10 && !composer->property("activeFocus").toBool(); ++pass)
            QCoreApplication::processEvents();
        if (!composer->property("activeFocus").toBool())
            return WHATSAPPGO_TEST_FAILURE();

        // Clicking a row in the list opens a conversation to write in, so the
        // box takes the cursor on its own. It used to need a second click in
        // the box before a letter could be typed.
        if (auto *composerItem = qobject_cast<QQuickItem *>(composer))
            composerItem->setFocus(false);
        QCoreApplication::processEvents();
        if (composer->property("activeFocus").toBool())
            return WHATSAPPGO_TEST_FAILURE();
        backend.openChat(QStringLiteral("alice@lid"), QStringLiteral("Alice"));
        // The cursor is handed over a turn of the event loop later, once the
        // bindings that reveal the box have run.
        for (int pass = 0; pass < 10 && !composer->property("activeFocus").toBool(); ++pass)
            QCoreApplication::processEvents();
        if (!composer->property("activeFocus").toBool())
            return WHATSAPPGO_TEST_FAILURE();

        // A metadata refresh emits selectedChatChanged even without moving to
        // another chat. It must not throw away an in-progress bulk selection.
        backend.openChat(QStringLiteral("bob@lid"), QStringLiteral("Bob"));
        // An offline send must leave the complete draft available for retry.
        QElapsedTimer waitForDraftAccount;
        waitForDraftAccount.start();
        while (!backend.loggedIn() && waitForDraftAccount.elapsed() < 2000)
            QCoreApplication::processEvents(QEventLoop::AllEvents, 20);
        if (!backend.loggedIn())
            return WHATSAPPGO_TEST_FAILURE();
        const auto awaitRejectedDraftSend = [&](int count) {
            QElapsedTimer clock;
            clock.start();
            while ((rejectedDraftSends < count || backend.busy()) && clock.elapsed() < 2000)
                QCoreApplication::processEvents(QEventLoop::AllEvents, 20);
            return rejectedDraftSends == count && !backend.busy();
        };
        composer->setProperty("text", QStringLiteral("retry this text"));
        root->setProperty("replyTargetId", QStringLiteral("retry-reply"));
        auto *sendControl = root->findChild<QObject *>(QStringLiteral("messageSendButton"));
        if (!sendControl || !QMetaObject::invokeMethod(sendControl, "clicked"))
            return WHATSAPPGO_TEST_FAILURE();
        if (!awaitRejectedDraftSend(1)
                || composer->property("text").toString() != QStringLiteral("retry this text")
                || root->property("replyTargetId").toString() != QStringLiteral("retry-reply"))
            return WHATSAPPGO_TEST_FAILURE(); // Failed send discarded text or quote.
        // The bottom banner leaves after 5 s. The mark above the box stays, so
        // a reader who looked away still sees why the words came back.
        root->setProperty("transientError", QString());
        auto *failedStrip = root->findChild<QObject *>(QStringLiteral("composerSendFailedStrip"));
        auto *failedLabel = root->findChild<QObject *>(QStringLiteral("composerSendFailedLabel"));
        auto *failedDismiss = root->findChild<QObject *>(QStringLiteral("composerSendFailedDismiss"));
        if (!failedStrip || !failedLabel || !failedDismiss || !failedStrip->property("visible").toBool()
                || !failedLabel->property("text").toString().contains(QStringLiteral("Fixture: WhatsApp is offline")))
            return WHATSAPPGO_TEST_FAILURE();
        backend.openChat(QStringLiteral("alice@lid"), QStringLiteral("Alice"));
        if (failedStrip->property("visible").toBool())
            return WHATSAPPGO_TEST_FAILURE(); // Another chat's box was marked.
        backend.openChat(QStringLiteral("bob@lid"), QStringLiteral("Bob"));
        if (!failedStrip->property("visible").toBool())
            return WHATSAPPGO_TEST_FAILURE();
        // Trying again takes the mark away; a second refusal brings it back.
        QMetaObject::invokeMethod(sendControl, "clicked");
        if (failedStrip->property("visible").toBool() || !awaitRejectedDraftSend(2)
                || !failedStrip->property("visible").toBool())
            return WHATSAPPGO_TEST_FAILURE();
        QMetaObject::invokeMethod(failedDismiss, "clicked");
        if (failedStrip->property("visible").toBool())
            return WHATSAPPGO_TEST_FAILURE();

        QImage retryImage(10, 10, QImage::Format_RGB32);
        retryImage.fill(Qt::red);
        QGuiApplication::clipboard()->setImage(retryImage);
        QMetaObject::invokeMethod(root, "prepareClipboardPaste");
        auto *retryPreview = root->findChild<QObject *>(QStringLiteral("mediaPreviewOverlay"));
        auto *retryCaption = root->findChild<QObject *>(QStringLiteral("mediaPreviewCaption"));
        auto *retrySend = root->findChild<QObject *>(QStringLiteral("mediaPreviewSendButton"));
        if (!retryPreview || !retryCaption || !retrySend)
            return WHATSAPPGO_TEST_FAILURE();
        const auto retryUrl = retryPreview->property("imageUrl").toUrl();
        retryCaption->setProperty("text", QStringLiteral("keep this caption"));
        if (!retryPreview->property("visible").toBool() || !retrySend->property("enabled").toBool())
            return WHATSAPPGO_TEST_FAILURE();
        QMetaObject::invokeMethod(retrySend, "clicked");
        if (!awaitRejectedDraftSend(3)
                || retryPreview->property("sending").toBool()
                || retryPreview->property("imageUrl").toUrl() != retryUrl
                || !QFile::exists(retryUrl.toLocalFile())
                || retryCaption->property("text").toString() != QStringLiteral("keep this caption")
                || root->property("replyTargetId").toString() != QStringLiteral("retry-reply"))
            return WHATSAPPGO_TEST_FAILURE(); // Failed send discarded image/caption/quote.
        QMetaObject::invokeMethod(retryPreview, "closePreview");

        // Drive the completion signal the RPC callback emits. The successful
        // revision is consumed, not new typing or a different account's draft.
        const auto finishText = [&](const QString &profile, const QString &chat, const QString &text, const QString &quote) {
            return QMetaObject::invokeMethod(&backend, "textSendFinished",
                Q_ARG(QString, profile), Q_ARG(QString, chat), Q_ARG(QString, text),
                Q_ARG(QString, quote), Q_ARG(bool, true));
        };
        composer->setProperty("text", QStringLiteral("new typing"));
        if (!finishText(backend.profile(), QStringLiteral("bob@lid"), QStringLiteral("retry this text"), QStringLiteral("retry-reply"))
                || composer->property("text").toString() != QStringLiteral("new typing"))
            return WHATSAPPGO_TEST_FAILURE();
        if (!finishText(QStringLiteral("another-account"), QStringLiteral("bob@lid"), QStringLiteral("new typing"), QStringLiteral("retry-reply"))
                || composer->property("text").toString() != QStringLiteral("new typing"))
            return WHATSAPPGO_TEST_FAILURE();
        backend.openChat(QStringLiteral("alice@lid"), QStringLiteral("Alice"));
        composer->setProperty("text", QStringLiteral("Alice's new draft"));
        if (!finishText(backend.profile(), QStringLiteral("bob@lid"), QStringLiteral("new typing"), QStringLiteral("retry-reply"))
                || composer->property("text").toString() != QStringLiteral("Alice's new draft"))
            return WHATSAPPGO_TEST_FAILURE();
        backend.openChat(QStringLiteral("bob@lid"), QStringLiteral("Bob"));
        if (!composer->property("text").toString().isEmpty() || !root->property("replyTargetId").toString().isEmpty())
            return WHATSAPPGO_TEST_FAILURE(); // The acknowledged parked draft remained.

        QGuiApplication::clipboard()->setImage(retryImage);
        QMetaObject::invokeMethod(root, "prepareClipboardPaste");
        const auto ownedImage = retryPreview->property("imageUrl").toUrl();
        backend.openChat(QStringLiteral("alice@lid"), QStringLiteral("Alice"));
        if (retryPreview->property("visible").toBool() || !QFile::exists(ownedImage.toLocalFile()))
            return WHATSAPPGO_TEST_FAILURE(); // Preview leaked to another recipient or lost its bytes.
        backend.openChat(QStringLiteral("bob@lid"), QStringLiteral("Bob"));
        if (!retryPreview->property("visible").toBool())
            return WHATSAPPGO_TEST_FAILURE();
        retryPreview->setProperty("pendingUrl", ownedImage.toString());
        retryPreview->setProperty("sending", true);
        if (!QMetaObject::invokeMethod(&backend, "clipboardSendFinished",
                Q_ARG(QString, backend.profile()), Q_ARG(QString, QStringLiteral("bob@lid")),
                Q_ARG(QString, ownedImage.toString()), Q_ARG(QString, QString()), Q_ARG(bool, true)))
            return WHATSAPPGO_TEST_FAILURE();
        if (retryPreview->property("previewActive").toBool() || QFile::exists(ownedImage.toLocalFile()))
            return WHATSAPPGO_TEST_FAILURE(); // Acknowledged preview or temporary original not cleaned up.

        QMetaObject::invokeMethod(root, "beginMessageSelection");
        const QVariant pickedMessage = QVariantMap{{QStringLiteral("id"), QStringLiteral("picked")}};
        QMetaObject::invokeMethod(root, "toggleMessageSelection", Q_ARG(QVariant, pickedMessage));
        QMetaObject::invokeMethod(&backend, "selectedChatChanged");
        if (!root->property("messageSelectionActive").toBool())
            return WHATSAPPGO_TEST_FAILURE(); // Same-chat refresh canceled selection.
        QVariant picked;
        QMetaObject::invokeMethod(root, "isMessageSelected", Q_RETURN_ARG(QVariant, picked),
                                  Q_ARG(QVariant, QStringLiteral("picked")));
        if (!picked.toBool())
            return WHATSAPPGO_TEST_FAILURE(); // Same-chat refresh lost selected IDs.

        // No microphone is opened: seed the context a started recording owns.
        // Metadata refreshes keep it; navigation cancels it, including callbacks
        // from a stop that finishes after navigation.
        const QVariant recordingContext = QVariantMap{
            {QStringLiteral("chatJid"), QStringLiteral("bob@lid")},
            {QStringLiteral("profile"), backend.profile()},
            {QStringLiteral("replyTo"), QStringLiteral("bob-voice-reply")}};
        root->setProperty("voiceRecordingContext", recordingContext);
        QMetaObject::invokeMethod(&backend, "selectedChatChanged");
        if (root->property("voiceRecordingContext").isNull())
            return WHATSAPPGO_TEST_FAILURE(); // A metadata refresh canceled recording.

        // Messages picked in one conversation are not a selection in the next
        // one, and a jump asked for in the conversation being opened has to
        // survive the switch that opens it.
        QMetaObject::invokeMethod(root, "beginMessageSelection");
        root->setProperty("pendingMessageJumpChat", QStringLiteral("carol@lid"));
        root->setProperty("pendingMessageJumpId", QStringLiteral("carol-message"));
        backend.openChat(QStringLiteral("carol@lid"), QStringLiteral("Carol"));
        QCoreApplication::processEvents();
        if (root->property("messageSelectionActive").toBool())
            return WHATSAPPGO_TEST_FAILURE();
        if (!root->property("voiceRecordingContext").isNull())
            return WHATSAPPGO_TEST_FAILURE(); // A recording survived navigation.
        root->setProperty("replyTargetId", QStringLiteral("carol-reply"));
        QMetaObject::invokeMethod(root, "sendRecordedVoice", Q_ARG(QVariant, QStringLiteral("file:///fixture/voice.ogg")));
        if (root->property("replyTargetId").toString() != QStringLiteral("carol-reply"))
            return WHATSAPPGO_TEST_FAILURE(); // A late callback consumed another chat's reply.
        if (root->property("pendingMessageJumpId").toString() != QStringLiteral("carol-message"))
            return WHATSAPPGO_TEST_FAILURE();
        // Opening any other conversation does put the target down.
        backend.openChat(QStringLiteral("bob@lid"), QStringLiteral("Bob"));
        QCoreApplication::processEvents();
        if (!root->property("pendingMessageJumpId").toString().isEmpty())
            return WHATSAPPGO_TEST_FAILURE();

        // The media browser names an individual message, not just a chat.
        auto *library = root->findChild<QObject *>(QStringLiteral("mediaLibraryPane"));
        if (library) {
            QQmlExpression selections(qmlContext(library), library, QStringLiteral(
                "(function() { endSelection(); "
                "var a = {id: 'same-id', chat_jid: 'a@lid'}; "
                "var b = {id: 'same-id', chat_jid: 'b@lid'}; "
                "toggleSelection(a); if (!isSelected(a) || isSelected(b)) return false; "
                "toggleSelection(b); if (selectedItems.length !== 2) return false; "
                "toggleSelection(a); var ok = !isSelected(a) && isSelected(b); "
                "endSelection(); return ok; })()"));
            if (!selections.evaluate().toBool() || selections.hasError()) {
                qInfo() << "FAIL: media selections collide across chats";
                return WHATSAPPGO_TEST_FAILURE();
            }
        }
        if (!library || !QMetaObject::invokeMethod(library, "messageRequested",
                Q_ARG(QString, QStringLiteral("alice@lid")), Q_ARG(QString, QStringLiteral("old-photo"))))
            return WHATSAPPGO_TEST_FAILURE();
        if (root->property("pendingMessageJumpChat").toString() != QStringLiteral("alice@lid")
                || root->property("pendingMessageJumpId").toString() != QStringLiteral("old-photo"))
            return WHATSAPPGO_TEST_FAILURE(); // Library discarded the selected ID.

        // Contact and account-wide stars share a dialog, not a query scope.
        auto *starredDialog = root->findChild<QObject *>(QStringLiteral("starredMessagesDialog"));
        if (!starredDialog || !QMetaObject::invokeMethod(starredDialog, "openForChat",
                Q_ARG(QVariant, QStringLiteral("alice@lid"))))
            return WHATSAPPGO_TEST_FAILURE();
        if (starredDialog->property("chatJid").toString() != QStringLiteral("alice@lid"))
            return WHATSAPPGO_TEST_FAILURE();
        QMetaObject::invokeMethod(starredDialog, "close");
        QMetaObject::invokeMethod(starredDialog, "openForChat", Q_ARG(QVariant, QString()));
        if (!starredDialog->property("chatJid").toString().isEmpty())
            return WHATSAPPGO_TEST_FAILURE(); // The global list retained a contact filter.

        // Ctrl+Enter confirms what was written in a dialog, as it sends from
        // the message box, and Enter alone starts a new line there. What the
        // dialog posts goes to this run's stand-in daemon.
        auto *statusDialog = root->findChild<QObject *>(QStringLiteral("textStatusDialog"));
        auto *statusField = qobject_cast<QQuickItem *>(root->findChild<QObject *>(QStringLiteral("statusTextField")));
        auto *keysWindow = qobject_cast<QQuickWindow *>(root);
        if (!statusDialog || !statusField || !keysWindow)
            return WHATSAPPGO_TEST_FAILURE();
        // A dialog says it is open, or closed, once its transition is over.
        const auto settleUntil = [](std::function<bool()> done, int limit = 3000) {
            QElapsedTimer waited;
            waited.start();
            while (!done() && waited.elapsed() < limit)
                QCoreApplication::processEvents(QEventLoop::AllEvents, 50);
            return done();
        };
        // Every move of the focus from here on, so a red run says when the
        // message box took it.
        QStringList focusTrail;
        QElapsedTimer trailClock;
        trailClock.start();
        const auto describe = [](QQuickItem *item) {
            return item ? QString::fromLatin1(item->metaObject()->className()) + u' ' + item->objectName()
                        : QStringLiteral("nothing");
        };
        const auto mark = [&focusTrail, &trailClock](const QString &what) {
            focusTrail << QStringLiteral("%1ms %2").arg(trailClock.elapsed()).arg(what);
        };
        const auto trail = QObject::connect(keysWindow, &QQuickWindow::activeFocusItemChanged, keysWindow,
                                            [&mark, &describe, keysWindow] {
            mark(QStringLiteral("focus -> ") + describe(keysWindow->activeFocusItem()));
        });
        const auto stopTrail = qScopeGuard([trail] { QObject::disconnect(trail); });
        const auto failWithTrail = [&focusTrail](const char *why) {
            qInfo().noquote() << "FAIL:" << why;
            for (const QString &line : std::as_const(focusTrail))
                qInfo().noquote() << line;
        };
        // The starred list is gone before the status dialog opens: from Qt 6.9
        // a popup that finishes closing gives the focus back to what had it
        // before, here the message box, even while another dialog is open.
        mark(QStringLiteral("close starred"));
        QMetaObject::invokeMethod(starredDialog, "close");
        if (!settleUntil([starredDialog] { return !starredDialog->property("visible").toBool(); }))
            return WHATSAPPGO_TEST_FAILURE();
        mark(QStringLiteral("open status"));
        QMetaObject::invokeMethod(statusDialog, "open");
        if (!settleUntil([statusDialog] { return statusDialog->property("opened").toBool(); }))
            return WHATSAPPGO_TEST_FAILURE();
        statusField->setProperty("text", QStringLiteral("first line"));
        statusField->setProperty("cursorPosition", 10);
        statusField->forceActiveFocus();
        // A conversation opened behind the dialog, as a notification opens
        // one, leaves the cursor where the person is writing.
        mark(QStringLiteral("open Bob behind the dialog"));
        backend.openChat(QStringLiteral("bob@lid"), QStringLiteral("Bob"));
        settleUntil([] { return false; }, 200);
        if (keysWindow->activeFocusItem() != statusField) {
            failWithTrail("a conversation opened behind the dialog took the cursor out of it");
            return WHATSAPPGO_TEST_FAILURE();
        }
        mark(QStringLiteral("Return"));
        QKeyEvent plainReturn(QEvent::KeyPress, Qt::Key_Return, Qt::NoModifier);
        QCoreApplication::sendEvent(keysWindow, &plainReturn);
        settleUntil([] { return false; }, 400); // Long enough for a wrong close to show.
        if (!statusDialog->property("opened").toBool()
                || statusField->property("text").toString() != QStringLiteral("first line\n")) {
            failWithTrail("Enter in a dialog did not start a new line");
            return WHATSAPPGO_TEST_FAILURE();
        }
        mark(QStringLiteral("Ctrl+Return, focus on ") + describe(keysWindow->activeFocusItem()));
        QKeyEvent controlReturn(QEvent::KeyPress, Qt::Key_Return, Qt::ControlModifier);
        QCoreApplication::sendEvent(keysWindow, &controlReturn);
        if (!settleUntil([statusDialog] { return !statusDialog->property("visible").toBool(); })) {
            failWithTrail("Ctrl+Enter did not confirm the dialog");
            return WHATSAPPGO_TEST_FAILURE();
        }
        return EXIT_SUCCESS;
    }

    if (bugReportTest) {
        if (engine.rootObjects().isEmpty())
            return WHATSAPPGO_TEST_FAILURE();
        auto *root = engine.rootObjects().constFirst();
        // Reporting a problem lives in Settings > Help, as on WhatsApp Web;
        // the header no longer carries a button for it. Settings builds its
        // pages when first shown, and this window is never shown.
        auto *settings = root->findChild<QObject *>(QStringLiteral("settingsPane"));
        if (settings)
            settings->setProperty("pagesWanted", true);
        QCoreApplication::processEvents();
        auto *button = root->findChild<QObject *>(QStringLiteral("settingsRow_reportProblem"));
        if (!button || !settings || root->findChild<QObject *>(QStringLiteral("bugReportButton")))
            return WHATSAPPGO_TEST_FAILURE();
        const auto expectedUrl = QStringLiteral("https://github.com/shukiv/whatsappgo/issues");
        if (root->property("bugReportUrl").toString() != expectedUrl
                || root->findChild<QObject *>(QStringLiteral("bugReportDialog")))
            return WHATSAPPGO_TEST_FAILURE();

        // Intercept the external opener: no real browser or report submission.
        QQmlExpression failedBrowser(engine.rootContext(), root,
            QStringLiteral("openBugReportUrl = function(url) { transientNotice = url; return false }"));
        failedBrowser.evaluate();
        QMetaObject::invokeMethod(button, "click");
        QCoreApplication::processEvents();
        if (failedBrowser.hasError() || root->property("transientNotice").toString() != expectedUrl
                || !root->property("transientError").toString().contains(expectedUrl))
            return WHATSAPPGO_TEST_FAILURE();

        root->setProperty("transientError", QString());
        root->setProperty("transientNotice", QString());
        QQmlExpression openedBrowser(engine.rootContext(), root,
            QStringLiteral("openBugReportUrl = function(url) { transientNotice = url; return true }"));
        openedBrowser.evaluate();
        QMetaObject::invokeMethod(button, "click");
        if (openedBrowser.hasError() || root->property("transientNotice").toString() != expectedUrl
                || !root->property("transientError").toString().isEmpty())
            return WHATSAPPGO_TEST_FAILURE();
        root->setProperty("transientNotice", QString());
        QMetaObject::invokeMethod(settings, "bugReportRequested");
        if (root->property("transientNotice").toString() != expectedUrl)
            return WHATSAPPGO_TEST_FAILURE();
        return EXIT_SUCCESS;
    }
    if (archivedListTest) {
        auto *mainRoot = engine.rootObjects().isEmpty() ? nullptr : engine.rootObjects().constFirst();
        auto *mainWindow = qobject_cast<QQuickWindow *>(mainRoot);
        if (mainWindow == nullptr)
            return WHATSAPPGO_TEST_FAILURE();
        mainWindow->show();
        auto *chatList = mainRoot->findChild<QQuickItem *>(QStringLiteral("chatList"));
        if (chatList == nullptr)
            return WHATSAPPGO_TEST_FAILURE();
        const auto settle = [](int ms) {
            QElapsedTimer waited;
            waited.start();
            while (waited.elapsed() < ms)
                QCoreApplication::processEvents(QEventLoop::AllEvents, 10);
        };
        QElapsedTimer loading;
        loading.start();
        while ((chatList->property("count").toInt() < 60 || backend.archivedCount() != 2) && loading.elapsed() < 5000)
            settle(50);
        if (chatList->property("count").toInt() < 60 || backend.archivedCount() != 2)
            return WHATSAPPGO_TEST_FAILURE();
        const auto shownTitles = [&] {
            QMetaObject::invokeMethod(chatList, "forceLayout");
            settle(100);
            QStringList titles;
            for (int row = 0; row < chatList->property("count").toInt(); ++row) {
                QQuickItem *item = nullptr;
                QMetaObject::invokeMethod(chatList, "itemAtIndex", Q_RETURN_ARG(QQuickItem *, item), Q_ARG(int, row));
                titles << (item ? item->property("displayTitle").toString() : QString());
            }
            return titles;
        };
        bool passed = true;
        // A quick turn of a mouse wheel moves the list one fixed step per notch.
        // Qt's own handling built up speed from notches that close together and
        // threw the list far past them, still moving after the wheel stopped.
        {
            chatList->setProperty("contentY", 0);
            settle(100);
            const QPointF local = chatList->mapToScene(QPointF(chatList->width() / 2.0, chatList->height() / 2.0));
            const QPointF global = QPointF(mainWindow->mapToGlobal(local.toPoint()));
            for (int notch = 0; notch < 3; ++notch) {
                qt_handleWheelEvent(mainWindow, local, global, QPoint(), QPoint(0, -120),
                                    Qt::NoModifier, Qt::NoScrollPhase);
                settle(10);
            }
            settle(100);
            const qreal afterWheel = chatList->property("contentY").toReal();
            settle(400);
            const qreal later = chatList->property("contentY").toReal();
            if (qAbs(afterWheel - 180.0) > 1.0 || later != afterWheel) {
                qInfo().noquote() << QStringLiteral("FAIL: three wheel notches moved the chat list to %1, then %2, not 180")
                                         .arg(afterWheel).arg(later);
                passed = false;
            }
        }
        // A chat moving to the top while the reader is further down grows the
        // list upward, so originY goes negative. A scroll bar dragged to the
        // bottom has to stop on the last row: it used to leave out originY and
        // park past it, on an empty list.
        {
            chatList->setProperty("contentY", 1500);
            settle(100);
            QElapsedTimer moving;
            moving.start();
            while (chatList->property("originY").toReal() > -3 * 74.0 && moving.elapsed() < 5000) {
                QMetaObject::invokeMethod(&backend, "refreshChats");
                settle(150);
            }
            auto *bar = mainRoot->findChild<QQuickItem *>(QStringLiteral("chatListScrollBar"));
            const qreal originY = chatList->property("originY").toReal();
            const qreal end = originY + chatList->property("contentHeight").toReal() - chatList->height();
            if (bar == nullptr || originY > -3 * 74.0) {
                qInfo().noquote() << QStringLiteral("FAIL: chats moving to the top left originY at %1").arg(originY);
                passed = false;
            } else {
                bar->setProperty("pressed", true);
                bar->setProperty("position", 1.0 - bar->property("size").toReal());
                settle(50);
                const qreal dragged = chatList->property("contentY").toReal();
                bar->setProperty("pressed", false);
                if (dragged > end + 1.0) {
                    qInfo().noquote() << QStringLiteral("FAIL: the scroll bar dragged to the bottom left the list at %1, past its end at %2")
                                             .arg(dragged).arg(end);
                    passed = false;
                }
            }
        }
        // Rows scrolled out of sight go into a pool the archive takes its rows
        // from. Each round scrolls differently, so the pool holds other chats.
        for (int round = 0; round < 3; ++round) {
            chatList->setProperty("contentY", 3000);
            settle(100);
            chatList->setProperty("contentY", 500 * round);
            settle(100);
            mainRoot->setProperty("showArchived", true);
            const auto titles = shownTitles();
            if (titles != QStringList{QStringLiteral("Archived 1"), QStringLiteral("Archived 2")}) {
                qInfo().noquote() << QStringLiteral("FAIL: round %1, the archive showed %2").arg(round).arg(titles.join(QStringLiteral(", ")));
                passed = false;
            }
            mainRoot->setProperty("showArchived", false);
            settle(50);
        }
        return passed ? EXIT_SUCCESS : WHATSAPPGO_TEST_FAILURE();
    }
    if (videoDownloadTest) {
        auto *mainRoot = engine.rootObjects().isEmpty() ? nullptr : engine.rootObjects().constFirst();
        auto *mainWindow = qobject_cast<QQuickWindow *>(mainRoot);
        auto *messages = qobject_cast<MessageListModel *>(backend.messages());
        auto *playback = engine.singletonInstance<QObject *>(QStringLiteral("org.whatsappgo"), QStringLiteral("Playback"));
        if (mainWindow == nullptr || messages == nullptr || playback == nullptr)
            return WHATSAPPGO_TEST_FAILURE();
        mainWindow->show();
        QCoreApplication::processEvents();
        // No file on disk, so Download asks the stub service for it, which
        // never sends one: nothing is written to a Downloads folder.
        const auto chat = QStringLiteral("123@s.whatsapp.net");
        const auto id = QStringLiteral("video-download");
        messages->reset(QVariantList{QVariantMap{
            {QStringLiteral("id"), id},
            {QStringLiteral("chat_jid"), chat},
            {QStringLiteral("kind"), QStringLiteral("video")},
            {QStringLiteral("from_me"), false},
            {QStringLiteral("timestamp"), 1000},
            {QStringLiteral("status"), QStringLiteral("received")},
        }});
        // The viewer opens only for a video with a path. The player fails on
        // this one and closes the viewer, so no events run before the click.
        const bool started = QMetaObject::invokeMethod(
            playback, "start", Q_ARG(QVariant, QVariant(id)),
            Q_ARG(QVariant, QVariant(QDir(QDir::tempPath()).filePath(QStringLiteral("whatsappgo-no-such-video.mp4")))),
            Q_ARG(QVariant, QVariant(true)));
        auto *download = qobject_cast<QQuickItem *>(mainRoot->findChild<QObject *>(QStringLiteral("videoDownload")));
        bool passed = true;
        const auto require = [&passed](bool condition, const QString &description) {
            if (!condition) {
                passed = false;
                qInfo().noquote() << QStringLiteral("FAIL: ") + description;
            }
        };
        require(started && download != nullptr, QStringLiteral("the video viewer did not open"));
        if (download != nullptr) {
            require(download->isVisible() && download->isEnabled(), QStringLiteral("the video viewer offers no Download"));
            const bool clicked = QMetaObject::invokeMethod(download, "click");
            require(clicked && backend.documentDownloads().contains(chat + QLatin1Char('/') + id),
                    QStringLiteral("Download did not ask for the video"));
            require(!download->isEnabled(), QStringLiteral("Download can be pressed again while the video is being saved"));
        }
        QMetaObject::invokeMethod(playback, "stop");
        return passed ? EXIT_SUCCESS : WHATSAPPGO_TEST_FAILURE();
    }
    if (narrowLayoutTest) {
        auto *mainRoot = engine.rootObjects().isEmpty() ? nullptr : engine.rootObjects().constFirst();
        auto *mainWindow = qobject_cast<QQuickWindow *>(mainRoot);
        if (mainWindow == nullptr)
            return WHATSAPPGO_TEST_FAILURE();
        // A phone held upright: 360 by 720 is what most of them give a window.
        mainWindow->resize(360, 720);
        mainWindow->show();
        const auto settle = [](int milliseconds) {
            QElapsedTimer settling;
            settling.start();
            while (settling.elapsed() < milliseconds)
                QCoreApplication::processEvents(QEventLoop::AllEvents, 20);
        };
        QElapsedTimer waiting;
        waiting.start();
        while ((!backend.loggedIn() || backend.chats().size() < 2) && waiting.elapsed() < 3000)
            QCoreApplication::processEvents(QEventLoop::AllEvents, 50);
        if (!backend.loggedIn() || backend.chats().size() < 2)
            return WHATSAPPGO_TEST_FAILURE();
        settle(300);

        bool passed = true;
        const auto require = [&passed](bool condition, const QString &description) {
            if (!condition) {
                passed = false;
                qInfo().noquote() << QStringLiteral("FAIL: ") + description;
            }
        };
        // Someone the phone has not saved is titled by the number, as on Web,
        // and the chat is still found by their own name and by its digits.
        {
            QString unsavedTitle;
            for (const auto &entry : backend.chats()) {
                const auto chat = entry.toMap();
                if (chat.value(QStringLiteral("jid")).toString() == QStringLiteral("100000000000099@lid"))
                    unsavedTitle = chat.value(QStringLiteral("title")).toString();
            }
            require(unsavedTitle == QStringLiteral("+57 300 7654321"),
                    QStringLiteral("an unsaved contact's chat is titled \"%1\"").arg(unsavedTitle));
            for (const auto &query : {QStringLiteral("nightowl"), QStringLiteral("3007654321")}) {
                backend.searchChats(query);
                bool found = false;
                for (const auto &entry : backend.chatSearchHits())
                    found = found || entry.toMap().value(QStringLiteral("jid")).toString() == QStringLiteral("100000000000099@lid");
                require(found, QStringLiteral("searching \"%1\" does not find the unsaved contact").arg(query));
            }
            backend.searchChats(QString());
        }
        const auto item = [mainRoot](const char *name) {
            return qobject_cast<QQuickItem *>(mainRoot->findChild<QObject *>(QLatin1String(name)));
        };
        auto *rail = item("navigationRail");
        auto *sidebar = item("chatSidebar");
        auto *pane = item("conversationPane");
        auto *back = item("conversationBackButton");
        auto *chatList = item("chatList");
        auto *messageList = item("messageList");
        auto *composer = item("messageComposer");
        if (!rail || !sidebar || !pane || !back || !chatList || !messageList || !composer)
            return WHATSAPPGO_TEST_FAILURE();
        const auto alice = QStringLiteral("15550000001@s.whatsapp.net");
        const auto selectedJid = [&backend] { return backend.selectedChat().value(QStringLiteral("jid")).toString(); };
        const auto snap = [mainWindow, &screenshotPath](const QString &state) {
            if (screenshotPath.isEmpty())
                return;
            auto path = screenshotPath;
            if (path.endsWith(QStringLiteral(".png")))
                path.chop(4);
            mainWindow->grabWindow().save(path + QLatin1Char('-') + state + QStringLiteral(".png"));
        };

        // What a phone cannot show is drawn past the window's edge, or is a
        // text wider than the box laid out for it. An item that clips cuts its
        // own children off, so below one the walk measures against it.
        std::function<void(QQuickItem *, QRectF, QStringList &)> walk;
        walk = [&walk, mainWindow](QQuickItem *node, QRectF clipRect, QStringList &found) {
            if (!node->isVisible() || node->opacity() <= 0.0)
                return;
            const QRectF bounds = node->mapRectToScene(QRectF(0, 0, node->width(), node->height()));
            const QRectF shown = bounds.intersected(clipRect);
            const QString name = node->objectName().isEmpty()
                ? QString::fromLatin1(node->metaObject()->className()) : node->objectName();
            if (!shown.isEmpty() && (shown.left() < -1.0 || shown.right() > mainWindow->width() + 1.0))
                found << QStringLiteral("%1 spans %2 to %3").arg(name).arg(shown.left()).arg(shown.right());
            if (node->inherits("QQuickText") && !node->clip() && !node->property("text").toString().isEmpty()
                    && node->property("contentWidth").toReal() > node->width() + 1.0)
                found << QStringLiteral("%1 \"%2\" needs %3 of its %4")
                             .arg(name, node->property("text").toString().left(40))
                             .arg(node->property("contentWidth").toReal()).arg(node->width());
            const QRectF inner = node->clip() ? clipRect.intersected(bounds) : clipRect;
            for (auto *child : node->childItems())
                walk(child, inner, found);
        };
        const auto nothingCutOff = [&walk, mainWindow, &require](const QString &where) {
            QStringList found;
            walk(mainWindow->contentItem(), QRectF(-1e6, -1e6, 2e6, 2e6), found);
            for (const auto &line : std::as_const(found))
                qInfo().noquote() << QStringLiteral("  %1: %2").arg(where, line);
            require(found.isEmpty(), QStringLiteral("%1: %2 items are cut off %3 pixels wide")
                                         .arg(where).arg(found.size()).arg(mainWindow->width()));
        };

        // A finger has no right button and no hover; holding is how a menu
        // opens. QtGui's touch sequence goes through the platform layer the
        // way a real screen does, so the points land where they are put.
        struct Finger : QTest::QTouchEventSequence {
            Finger(QWindow *window, QPointingDevice *device) : QTest::QTouchEventSequence(window, device, false) {}
        };
        QPointingDevice *touchscreen = QTest::createTouchDevice();
        const auto pressAt = [mainWindow, touchscreen, &settle](QPoint at, int milliseconds) {
            Finger(mainWindow, touchscreen).press(0, at, mainWindow).commit();
            settle(milliseconds);
            Finger(mainWindow, touchscreen).release(0, at, mainWindow).commit();
            settle(300);
        };
        const auto press = [&pressAt](QQuickItem *target, int milliseconds) {
            pressAt(target->mapToScene(QPointF(target->width() / 2, target->height() / 2)).toPoint(), milliseconds);
        };
        const int held = qRound(QGuiApplication::styleHints()->mousePressAndHoldInterval() * 1.5);

        require(mainRoot->property("narrow").toBool(), QStringLiteral("a window 360 pixels wide is not narrow"));
        // The sections are tabs along the bottom, not a rail beside the list.
        auto *tabs = item("bottomTabBar");
        require(tabs && tabs->isVisible() && !rail->isVisible() && sidebar->isVisible() && !pane->isVisible(),
                QStringLiteral("the narrow window does not show the chat list on its own above the tabs"));
        if (tabs) {
            require(qAbs(sidebar->width() - mainWindow->width()) <= 1.0,
                    QStringLiteral("the chat list is %1 wide in a %2 window").arg(sidebar->width()).arg(mainWindow->width()));
            const auto tabsTop = tabs->mapToScene(QPointF(0, 0)).y();
            require(qAbs(tabsTop + tabs->height() - mainWindow->height()) <= 1.0
                        && sidebar->mapToScene(QPointF(0, sidebar->height())).y() <= tabsTop + 1.0,
                    QStringLiteral("the tabs are not along the bottom, below the chat list"));
        }
        nothingCutOff(QStringLiteral("chat list"));
        snap(QStringLiteral("list"));
        // The You tab's top page keeps the tabs; a page of Settings opened
        // from it covers them, as in the phone app.
        {
            auto *settings = item("settingsPane");
            QMetaObject::invokeMethod(mainRoot, "showSection", Q_ARG(QVariant, QStringLiteral("profile")));
            settle(200);
            const bool onTop = tabs && tabs->isVisible();
            if (settings)
                settings->setProperty("openSection", QStringLiteral("privacy"));
            settle(200);
            const bool onPage = tabs && tabs->isVisible();
            if (settings)
                settings->setProperty("openSection", QString());
            QMetaObject::invokeMethod(mainRoot, "showSection", Q_ARG(QVariant, QStringLiteral("chats")));
            settle(200);
            require(settings && onTop && !onPage && tabs->isVisible(),
                    QStringLiteral("the tabs under Settings: top page %1, a page of it %2").arg(onTop).arg(onPage));
        }

        // Holding a row opens its menu and leaves the chat closed; a tap opens it.
        QMetaObject::invokeMethod(chatList, "forceLayout");
        QQuickItem *row = nullptr;
        QMetaObject::invokeMethod(chatList, "itemAtIndex", Q_RETURN_ARG(QQuickItem *, row), Q_ARG(int, 0));
        auto *rowMenu = row ? row->findChild<QObject *>(QStringLiteral("chatContextMenu")) : nullptr;
        if (row == nullptr || rowMenu == nullptr)
            return WHATSAPPGO_TEST_FAILURE();
        press(row, held);
        require(rowMenu->property("visible").toBool(), QStringLiteral("holding a chat row did not open its menu"));
        require(selectedJid().isEmpty(), QStringLiteral("holding a chat row opened the chat as well"));
        snap(QStringLiteral("row-menu"));
        QMetaObject::invokeMethod(rowMenu, "close");
        settle(150);
        press(row, 40);
        require(!rowMenu->property("visible").toBool(), QStringLiteral("tapping a chat row opened its menu"));
        require(selectedJid() == alice, QStringLiteral("tapping a chat row did not open it"));
        settle(400);

        require(pane->isVisible() && !sidebar->isVisible() && !rail->isVisible() && !(tabs && tabs->isVisible()),
                QStringLiteral("an open chat does not have the narrow window to itself"));
        require(qAbs(pane->width() - mainWindow->width()) <= 1.0,
                QStringLiteral("the conversation is %1 wide in a %2 window").arg(pane->width()).arg(mainWindow->width()));
        require(back->isVisible(), QStringLiteral("the narrow conversation has no way back to the list"));
        nothingCutOff(QStringLiteral("conversation"));
        snap(QStringLiteral("chat"));

        // Contact information covers the whole window, and Escape closes it
        // before it leaves the conversation.
        auto *contactInfo = item("contactInfoDrawer");
        require(contactInfo && QMetaObject::invokeMethod(mainRoot, "openContactInfo"),
                QStringLiteral("contact information could not be opened"));
        settle(300);
        if (contactInfo) {
            require(contactInfo->isVisible() && qAbs(contactInfo->width() - mainWindow->width()) <= 1.0,
                    QStringLiteral("contact information is %1 wide in a %2 window").arg(contactInfo->width()).arg(mainWindow->width()));
            nothingCutOff(QStringLiteral("contact information"));
            // The person's About, read from their profile, under the photo.
            auto *about = item("contactInfoAboutText");
            require(about && about->isVisible() && about->property("text").toString() == QStringLiteral("Out walking the dog"),
                    QStringLiteral("contact information does not show the person's About"));
            // An About of spaces and direction marks is no About: Web shows no section.
            for (const auto &[raw, shown] : {std::pair{QStringLiteral(" \u200f\u200e "), QString()},
                                             std::pair{QStringLiteral(" Hola "), QStringLiteral("Hola")}}) {
                QVariant visible;
                require(QMetaObject::invokeMethod(contactInfo, "visibleText", Q_RETURN_ARG(QVariant, visible), Q_ARG(QVariant, raw))
                            && visible.toString() == shown,
                        QStringLiteral("contact information reads the About \"%1\" as \"%2\"").arg(raw, visible.toString()));
            }
            // The number under the name is written as WhatsApp writes it.
            auto *phone = item("contactInfoPhone");
            require(phone && phone->property("text").toString() == QStringLiteral("+1 555-000-0001"),
                    QStringLiteral("contact information writes the number \"%1\"").arg(phone ? phone->property("text").toString() : QString()));
            // Every row's label starts at the same place.
            auto *disappearing = item("drawerDisappearingLabel");
            auto *starred = item("drawerStarredLabel");
            require(disappearing && starred
                        && qAbs(disappearing->mapToScene(QPointF(0, 0)).x() - starred->mapToScene(QPointF(0, 0)).x()) <= 1.0,
                    QStringLiteral("the Disappearing messages label does not line up with the others"));
            // WhatsApp Web's measurements: row text 84 in from the panel's
            // edge, and the Call/Video/Search tiles 60 x 48 pills.
            if (starred) {
                const auto textAt = starred->mapToItem(contactInfo, QPointF(0, 0)).x();
                require(qAbs(textAt - 84) <= 1.0, QStringLiteral("contact info row text starts at %1, not 84").arg(textAt));
            }
            // Web's order: Starred, Mute, Disappearing; Favorites after the
            // encryption band; then Clear, Block and Delete, in Web's red.
            {
                QStringList order;
                qreal last = -1;
                bool inOrder = true;
                for (const char *row : {"drawerStarredRow", "drawerMuteRow", "drawerDisappearingRow", "drawerFavoriteRow",
                                        "drawerExportRow", "drawerClearRow", "drawerBlockRow", "drawerDeleteRow"}) {
                    auto *found = item(row);
                    const qreal y = found ? found->mapToItem(contactInfo, QPointF(0, 0)).y() : -1;
                    inOrder = inOrder && found && y > last;
                    last = y;
                    order << QStringLiteral("%1@%2").arg(QString::fromLatin1(row)).arg(y);
                }
                require(inOrder, QStringLiteral("contact info rows are not in Web's order: %1").arg(order.join(QLatin1Char(' '))));
                auto *blockLabel = item("drawerBlockLabel");
                require(blockLabel && blockLabel->property("text").toString() == QStringLiteral("Block Alice")
                            && blockLabel->property("color").value<QColor>() == QColor(QStringLiteral("#b80531")),
                        QStringLiteral("the Block row reads \"%1\" in %2, not \"Block Alice\" in #b80531")
                            .arg(blockLabel ? blockLabel->property("text").toString() : QString(),
                                 blockLabel ? blockLabel->property("color").value<QColor>().name() : QString()));
                auto *toggle = item("drawerMuteToggle");
                require(toggle && qFuzzyCompare(toggle->width(), 40.0) && qFuzzyCompare(toggle->height(), 24.0),
                        QStringLiteral("the mute toggle is not Web's 40 x 24"));
            }
            // Muting asks for how long, 8 hours first, as WhatsApp's apps do.
            // Cancel sends nothing, and unmuting is one tap with no dialog.
            {
                const auto waitUntil = [&settle](const std::function<bool()> &done) {
                    for (int tries = 0; tries < 30 && !done(); ++tries)
                        settle(50);
                    return done();
                };
                auto *muteRow = item("drawerMuteRow");
                auto *muteDialog = mainRoot->findChild<QObject *>(QStringLiteral("muteNotificationsDialog"));
                auto *eightHours = mainRoot->findChild<QObject *>(QStringLiteral("muteEightHours"));
                auto *week = mainRoot->findChild<QObject *>(QStringLiteral("muteWeek"));
                auto *menuMute = mainRoot->findChild<QObject *>(QStringLiteral("conversationMuteItem"));
                require(muteRow && muteDialog && eightHours && week && menuMute,
                        QStringLiteral("the mute row, the chat menu's mute or the mute dialog is missing"));
                if (muteRow && muteDialog && eightHours && week && menuMute) {
                    const auto dialogOpen = [muteDialog] { return muteDialog->property("visible").toBool(); };
                    require(QMetaObject::invokeMethod(muteRow, "clicked") && waitUntil(dialogOpen)
                                && eightHours->property("checked").toBool() && chatMuteRequests == 0,
                            QStringLiteral("the mute row did not ask for how long with 8 hours chosen (open %1, 8 hours %2, sent %3)")
                                .arg(dialogOpen()).arg(eightHours->property("checked").toBool()).arg(chatMuteRequests));
                    // The dialog fades out, so it is gone a moment after Cancel.
                    const auto dialogClosed = [&] { return !dialogOpen(); };
                    QMetaObject::invokeMethod(muteDialog, "reject");
                    require(waitUntil(dialogClosed) && chatMuteRequests == 0, QStringLiteral("Cancel in the mute dialog still muted the chat"));
                    require(QMetaObject::invokeMethod(menuMute, "clicked") && waitUntil(dialogOpen) && chatMuteRequests == 0,
                            QStringLiteral("the chat menu's Mute notifications did not ask for how long"));
                    week->setProperty("checked", true);
                    QMetaObject::invokeMethod(muteDialog, "accept");
                    require(waitUntil([&] { return chatMuteRequests == 1; }) && waitUntil(dialogClosed)
                                && lastChatMute.value(QStringLiteral("chat_jid")).toString() == alice
                                && lastChatMute.value(QStringLiteral("value")).toBool()
                                && lastChatMute.value(QStringLiteral("duration_seconds")).toInt() == 7 * 24 * 60 * 60,
                            QStringLiteral("1 week in the mute dialog sent %1 request(s), the last %2")
                                .arg(chatMuteRequests).arg(QString::fromUtf8(QJsonDocument(lastChatMute).toJson(QJsonDocument::Compact))));
                    require(waitUntil([&] { return contactInfo->property("isMuted").toBool(); }),
                            QStringLiteral("the mute switch did not turn on once the chat was muted"));
                    require(QMetaObject::invokeMethod(muteRow, "clicked")
                                && waitUntil([&] { return chatMuteRequests == 2; }) && !dialogOpen()
                                && !lastChatMute.value(QStringLiteral("value")).toBool(),
                            QStringLiteral("a tap on the mute switch of a muted chat did not unmute it at once (sent %1, dialog %2)")
                                .arg(chatMuteRequests).arg(dialogOpen()));
                    require(waitUntil([&] { return !contactInfo->property("isMuted").toBool(); }),
                            QStringLiteral("the mute switch stayed on after unmuting"));
                }
            }
            // A Repeater's tiles are not QObject children, so they are found
            // through the row that holds them.
            QQuickItem *tile = nullptr;
            if (auto *actionRow = item("contactInfoActionRow")) {
                for (auto *column : actionRow->childItems()) {
                    for (auto *child : column->childItems()) {
                        if (!tile && child->objectName() == QStringLiteral("contactInfoActionTile"))
                            tile = child;
                    }
                }
            }
            auto *tileBackground = tile ? qvariant_cast<QQuickItem *>(tile->property("background")) : nullptr;
            require(tile && qFuzzyCompare(tile->width(), 60.0) && qFuzzyCompare(tile->height(), 48.0)
                        && tileBackground && qFuzzyCompare(tileBackground->property("radius").toReal(), 24.0),
                    QStringLiteral("the contact info action tiles are not 60 x 48 pills: %1 %2x%3 radius %4")
                        .arg(tile != nullptr).arg(tile ? tile->width() : 0).arg(tile ? tile->height() : 0)
                        .arg(tileBackground ? tileBackground->property("radius").toReal() : -1));
            snap(QStringLiteral("contact-info"));
            QMetaObject::invokeMethod(mainRoot, "navigateBack");
            settle(200);
            require(!contactInfo->isVisible() && selectedJid() == alice,
                    QStringLiteral("Escape in contact information did not go back to the conversation"));
        }

        // Holding a message opens its menu, and the "Read more" under the
        // finger is not followed when it lifts.
        QMetaObject::invokeMethod(messageList, "forceLayout");
        QQuickItem *longMessage = nullptr;
        for (int index = 0; index < messageList->property("count").toInt() && longMessage == nullptr; ++index) {
            QQuickItem *candidate = nullptr;
            QMetaObject::invokeMethod(messageList, "itemAtIndex", Q_RETURN_ARG(QQuickItem *, candidate), Q_ARG(int, index));
            if (candidate && candidate->property("modelData").toMap().value(QStringLiteral("id")).toString() == QStringLiteral("narrow-long"))
                longMessage = candidate;
        }
        auto *readMore = longMessage ? qobject_cast<QQuickItem *>(longMessage->findChild<QObject *>(QStringLiteral("readMoreLink"))) : nullptr;
        require(readMore && readMore->isVisible(), QStringLiteral("the long message has no Read more to hold"));
        if (readMore && readMore->isVisible()) {
            // Held by hand rather than through press(), to see the bubble
            // while the finger is still down.
            const QPoint onReadMore = readMore->mapToScene(QPointF(readMore->width() / 2, readMore->height() / 2)).toPoint();
            Finger(mainWindow, touchscreen).press(0, onReadMore, mainWindow).commit();
            settle(held);
            snap(QStringLiteral("message-held"));
            Finger(mainWindow, touchscreen).release(0, onReadMore, mainWindow).commit();
            settle(300);
            auto *messageMenu = longMessage->findChild<QObject *>(QStringLiteral("messageContextMenu"));
            require(messageMenu && messageMenu->property("visible").toBool(),
                    QStringLiteral("holding a message did not open its menu"));
            require(!longMessage->property("bodyExpanded").toBool(),
                    QStringLiteral("holding Read more opened the message in full as well as its menu"));
            snap(QStringLiteral("message-menu"));
            if (messageMenu)
                QMetaObject::invokeMethod(messageMenu, "close");
            if (auto *reactions = longMessage->findChild<QObject *>(QStringLiteral("quickReactionPopup")))
                QMetaObject::invokeMethod(reactions, "close");
            settle(150);
            press(readMore, 40);
            require(longMessage->property("bodyExpanded").toBool(), QStringLiteral("tapping Read more did not open the message in full"));
            // A tap on the bubble's edge, where nothing inside takes it, is
            // not a right click.
            if (auto *bubble = qobject_cast<QQuickItem *>(longMessage->findChild<QObject *>(QStringLiteral("messageBubble"))))
                pressAt(bubble->mapToScene(QPointF(4, bubble->height() / 2)).toPoint(), 40);
            require(messageMenu && !messageMenu->property("visible").toBool(),
                    QStringLiteral("tapping a message opened its menu"));
            // Two fingers held on a message are a pinch, not a hold.
            if (auto *bubble = qobject_cast<QQuickItem *>(longMessage->findChild<QObject *>(QStringLiteral("messageBubble")))) {
                const QPoint first = bubble->mapToScene(QPointF(bubble->width() / 3, bubble->height() / 2)).toPoint();
                const QPoint second = bubble->mapToScene(QPointF(bubble->width() * 2 / 3, bubble->height() / 2)).toPoint();
                Finger(mainWindow, touchscreen).press(0, first, mainWindow).press(1, second, mainWindow).commit();
                settle(held);
                Finger(mainWindow, touchscreen).release(0, first, mainWindow).release(1, second, mainWindow).commit();
                settle(300);
            }
            require(messageMenu && !messageMenu->property("visible").toBool(),
                    QStringLiteral("holding a message with two fingers opened its menu"));
        }

        // The arrow and Escape both go back to the list, and the half-typed
        // message is still there when the chat is opened again.
        composer->setProperty("text", QStringLiteral("half a thought"));
        QMetaObject::invokeMethod(back, "click");
        settle(150);
        require(selectedJid().isEmpty() && sidebar->isVisible() && !pane->isVisible(),
                QStringLiteral("the back arrow did not return to the chat list"));
        backend.openChat(alice, QStringLiteral("Alice"));
        settle(300);
        require(composer->property("text").toString() == QStringLiteral("half a thought"),
                QStringLiteral("going back to the list lost the message being typed"));
        composer->setProperty("text", QString());
        QVariant wentBack;
        require(QMetaObject::invokeMethod(mainRoot, "navigateBack", Q_RETURN_ARG(QVariant, wentBack)),
                QStringLiteral("navigateBack could not be called"));
        settle(150);
        require(wentBack.toBool() && selectedJid().isEmpty() && sidebar->isVisible(),
                QStringLiteral("Escape did not return from the narrow conversation to the list"));
        // At the list there is nowhere left to go, which is when Android's
        // Back leaves the app instead of staying put.
        require(QMetaObject::invokeMethod(mainRoot, "navigateBack", Q_RETURN_ARG(QVariant, wentBack))
                    && !wentBack.toBool(),
                QStringLiteral("Back at the chat list said it went somewhere, so Android's Back would never leave the app"));

        // Every other section is one pane too, and nothing in it is cut off.
        for (const auto *section : {"calls", "status", "channels", "communities", "media", "profile"}) {
            QMetaObject::invokeMethod(mainRoot, "showSection", Q_ARG(QVariant, QString::fromLatin1(section)));
            settle(250);
            nothingCutOff(QString::fromLatin1(section));
            snap(QString::fromLatin1(section));
        }
        QMetaObject::invokeMethod(mainRoot, "showSection", Q_ARG(QVariant, QStringLiteral("chats")));
        settle(150);

        // A tap on a tab goes to its section; Updates holds status and channels.
        for (const auto &[tab, section] : {std::pair{"bottomTab-calls", "calls"}, std::pair{"bottomTab-status", "status"},
                                           std::pair{"updatesChannelsChip", "channels"}, std::pair{"bottomTab-profile", "profile"},
                                           std::pair{"bottomTab-chats", "chats"}}) {
            // A Repeater's tabs are children of the scene, not of the window
            // object, so the visible one is found by walking the items.
            std::function<QQuickItem *(QQuickItem *)> find = [&find, tab](QQuickItem *at) -> QQuickItem * {
                if (at->isVisible() && at->objectName() == QLatin1String(tab))
                    return at;
                for (auto *child : at->childItems()) {
                    if (auto *found = find(child))
                        return found;
                }
                return nullptr;
            };
            QQuickItem *target = find(mainWindow->contentItem());
            require(target != nullptr, QStringLiteral("%1 is not on screen").arg(QString::fromLatin1(tab)));
            if (target)
                press(target, 40);
            require(mainRoot->property("activeSection").toString() == QString::fromLatin1(section),
                    QStringLiteral("tapping %1 did not go to %2").arg(QString::fromLatin1(tab), QString::fromLatin1(section)));
            if (QLatin1String(section) == QLatin1String("profile")) {
                // A tab is where Back starts from, not a page to go back from.
                auto *settingsBack = mainRoot->findChild<QQuickItem *>(QStringLiteral("settingsBackButton"));
                auto *settingsTitle = mainRoot->findChild<QQuickItem *>(QStringLiteral("settingsTitle"));
                require(settingsBack && !settingsBack->isVisible(),
                        QStringLiteral("the You tab shows a back arrow"));
                require(settingsTitle && settingsTitle->property("text").toString() == QStringLiteral("You"),
                        QStringLiteral("the You tab is not titled You"));
            }
        }
        // The tabs are roots, as on a phone: Back from any of them goes to
        // Chats, not to the tab before, and Back at Chats then leaves the app.
        for (const auto *section : {"status", "channels", "profile"})
            QMetaObject::invokeMethod(mainRoot, "showSection", Q_ARG(QVariant, QString::fromLatin1(section)));
        settle(150);
        QVariant tabBack;
        require(QMetaObject::invokeMethod(mainRoot, "navigateBack", Q_RETURN_ARG(QVariant, tabBack))
                    && tabBack.toBool() && mainRoot->property("activeSection").toString() == QStringLiteral("chats"),
                QStringLiteral("Back from the You tab went to %1, not to Chats")
                    .arg(mainRoot->property("activeSection").toString()));
        require(QMetaObject::invokeMethod(mainRoot, "navigateBack", Q_RETURN_ARG(QVariant, tabBack))
                    && !tabBack.toBool(),
                QStringLiteral("Back at Chats after visiting tabs did not leave the app"));
        // New chat covers the list the way a conversation does, and the phone
        // app hides its tabs there too.
        mainRoot->setProperty("newChatOpen", true);
        settle(100);
        require(tabs && !tabs->isVisible(), QStringLiteral("the tab bar stays on screen in New chat"));
        mainRoot->setProperty("newChatOpen", false);
        settle(100);
        require(tabs && tabs->isVisible(), QStringLiteral("the tab bar did not come back after New chat"));
        // Android's Back that no popup took closes the window; with a dialog
        // open it closes the dialog instead of leaving the app.
        {
            auto *dialog = mainRoot->findChild<QObject *>(QStringLiteral("logoutDialog"));
            require(dialog && QMetaObject::invokeMethod(dialog, "open"), QStringLiteral("the unlink dialog did not open"));
            settle(200);
            require(dialog && dialog->property("visible").toBool(), QStringLiteral("the unlink dialog is not on screen"));
            require(closeTopModalPopup(mainWindow) , QStringLiteral("Back found no open dialog to close"));
            settle(300);
            require(dialog && !dialog->property("visible").toBool(), QStringLiteral("Back left the unlink dialog open"));
            require(!closeTopModalPopup(mainWindow), QStringLiteral("Back closed a dialog when none was open"));
        }
        // A held row's menu stays above the tab bar: with no room below the
        // row it opens upward. A short window leaves no room.
        {
            const auto fullSize = mainWindow->size();
            mainWindow->resize(fullSize.width(), 560);
            settle(300);
            QQuickItem *rowBackground = nullptr;
            std::function<void(QQuickItem *)> findRow = [&](QQuickItem *at) {
                if (rowBackground == nullptr && at->isVisible() && at->objectName() == QLatin1String("chatRowBackground"))
                    rowBackground = at;
                for (auto *child : at->childItems())
                    findRow(child);
            };
            findRow(mainWindow->contentItem());
            auto *heldRow = rowBackground ? rowBackground->parentItem() : nullptr;
            QObject *rowMenuPopup = heldRow ? heldRow->findChild<QObject *>(QStringLiteral("chatContextMenu")) : nullptr;
            require(heldRow && rowMenuPopup, QStringLiteral("no chat row to hold"));
            if (heldRow && rowMenuPopup) {
                QMetaObject::invokeMethod(heldRow, "openChatMenuAt", Q_ARG(QVariant, QVariant::fromValue<QObject *>(heldRow)),
                                          Q_ARG(QVariant, 20.0), Q_ARG(QVariant, heldRow->height() - 10.0));
                settle(300);
                const qreal menuBottom = rowMenuPopup->property("y").toReal() + rowMenuPopup->property("height").toReal();
                const qreal tabTop = tabs ? tabs->mapToScene(QPointF(0, 0)).y() : 560;
                require(rowMenuPopup->property("opened").toBool() && menuBottom <= tabTop + 0.5,
                        QStringLiteral("a held row's menu reaches %1 over the tab bar at %2").arg(menuBottom).arg(tabTop));
                QMetaObject::invokeMethod(rowMenuPopup, "close");
                settle(200);
            }
            mainWindow->resize(fullSize);
            settle(300);
        }

        // New chat lists the address book A to Z under its letters, after a
        // row for this account, with the search ready for typing.
        {
            mainRoot->setProperty("newChatOpen", true);
            QElapsedTimer loading;
            loading.start();
            while (backend.addressBook().size() < 3 && loading.elapsed() < 2000)
                QCoreApplication::processEvents(QEventLoop::AllEvents, 50);
            settle(300);
            auto *newChatSearch = item("newChatSearchField");
            auto *contactList = item("newChatContactList");
            require(newChatSearch && newChatSearch->hasActiveFocus()
                        && newChatSearch->property("placeholderText").toString() == QStringLiteral("Search name, number or username"),
                    QStringLiteral("New chat's search is not focused, or its placeholder is not Web's"));
            auto *listHeader = contactList ? contactList->property("headerItem").value<QQuickItem *>() : nullptr;
            auto *selfRow = listHeader ? qobject_cast<QQuickItem *>(listHeader->findChild<QObject *>(QStringLiteral("newChatSelfRow"))) : nullptr;
            require(selfRow && selfRow->isVisible() && selfRow->height() == 72
                        && selfRow->property("title").toString() == QStringLiteral("+1 555-000-0099 (You)"),
                    QStringLiteral("New chat has no 72 px row for this account titled by its number as WhatsApp writes it"));
            // It opens at the top, New group whole under the search box,
            // though the self row arrived after it opened.
            require(contactList && qAbs(contactList->property("contentY").toReal() - contactList->property("originY").toReal()) < 0.5,
                    QStringLiteral("New chat opens scrolled %1 px down")
                        .arg(contactList ? contactList->property("contentY").toReal() - contactList->property("originY").toReal() : -1));
            QStringList shown;
            if (contactList) {
                QMetaObject::invokeMethod(contactList, "forceLayout");
                for (int index = 0; index < contactList->property("count").toInt(); ++index) {
                    QQuickItem *row = nullptr;
                    QMetaObject::invokeMethod(contactList, "itemAtIndex", Q_RETURN_ARG(QQuickItem *, row), Q_ARG(int, index));
                    auto *letter = row ? qobject_cast<QQuickItem *>(row->findChild<QObject *>(QStringLiteral("newChatSectionLetter"))) : nullptr;
                    auto *person = row ? qobject_cast<QQuickItem *>(row->findChild<QObject *>(QStringLiteral("newChatContactRow"))) : nullptr;
                    if (letter && letter->isVisible())
                        shown << letter->property("text").toString();
                    auto *name = row ? row->findChild<QObject *>(QStringLiteral("newChatContactName")) : nullptr;
                    if (person && name)
                        shown << QStringLiteral("%1:%2").arg(name->property("text").toString()).arg(person->height());
                }
            }
            qInfo().noquote() << QStringLiteral("New chat shows %1").arg(shown.join(QLatin1Char(' ')));
            require(shown == QStringList{QStringLiteral("A"), QStringLiteral("Alice:72"), QStringLiteral("B"),
                                         QStringLiteral("Bob:72"), QStringLiteral("Bruno:72")},
                    QStringLiteral("New chat shows %1, not the address book under its letters").arg(shown.join(QLatin1Char(' '))));
            nothingCutOff(QStringLiteral("New chat"));
            snap(QStringLiteral("new-chat"));
            // The dial pad opens the number entry, ready for typing.
            auto *dialPad = item("newChatDialPadButton");
            auto *phoneEntry = listHeader ? qobject_cast<QQuickItem *>(listHeader->findChild<QObject *>(QStringLiteral("newChatPhoneField"))) : nullptr;
            require(dialPad && phoneEntry && QMetaObject::invokeMethod(dialPad, "clicked"),
                    QStringLiteral("New chat has no dial pad that opens a number entry"));
            settle(200);
            require(phoneEntry && phoneEntry->isVisible() && phoneEntry->hasActiveFocus(),
                    QStringLiteral("the dial pad did not open the number entry with the cursor in it"));
            mainRoot->setProperty("newChatOpen", false);
            settle(200);
        }

        // At 760 the panes sit side by side again, with the least room the
        // conversation ever gets; one pixel less is a phone again.
        backend.openChat(alice, QStringLiteral("Alice"));
        mainWindow->resize(760, 720);
        settle(300);
        require(!mainRoot->property("narrow").toBool() && sidebar->isVisible() && pane->isVisible(),
                QStringLiteral("a window 760 pixels wide does not show the list and the conversation"));
        nothingCutOff(QStringLiteral("760 wide"));
        snap(QStringLiteral("760"));
        mainWindow->resize(759, 720);
        settle(300);
        require(mainRoot->property("narrow").toBool() && !sidebar->isVisible() && pane->isVisible(),
                QStringLiteral("a window 759 pixels wide does not show the open chat on its own"));
        nothingCutOff(QStringLiteral("759 wide"));

        // A wide window keeps the list beside the conversation.
        mainWindow->resize(1000, 720);
        backend.openChat(alice, QStringLiteral("Alice"));
        settle(300);
        require(!mainRoot->property("narrow").toBool() && sidebar->isVisible() && pane->isVisible()
                    && rail->isVisible() && !back->isVisible(),
                QStringLiteral("a wide window does not show the list and the conversation side by side"));
        // On a phone a hold on a chat picks it, as in WhatsApp's app: the bar
        // counts the picks and offers Pin, Delete, Mute, Archive and a menu;
        // a tap adds a chat, and dropping the last one ends the picking.
        {
            const bool wasTouch = mainRoot->property("touchFirst").toBool();
            mainRoot->setProperty("touchFirst", true);
            backend.closeChat();
            settle(300);
            QMetaObject::invokeMethod(chatList, "forceLayout");
            const auto listRow = [&](int index) {
                QQuickItem *row = nullptr;
                QMetaObject::invokeMethod(chatList, "itemAtIndex", Q_RETURN_ARG(QQuickItem *, row), Q_ARG(int, index));
                return row;
            };
            std::function<QQuickItem *(QQuickItem *, const QString &)> findItem = [&](QQuickItem *at, const QString &name) -> QQuickItem * {
                if (!at)
                    return nullptr;
                if (at->objectName() == name)
                    return at;
                for (auto *child : at->childItems())
                    if (auto *found = findItem(child, name))
                        return found;
                return nullptr;
            };
            const auto bar = [&] {
                QStringList shown;
                for (const char *name : {"chatSelectionPinButton", "chatSelectionDeleteButton", "chatSelectionMuteButton",
                                         "chatSelectionReadButton", "chatSelectionArchiveButton", "chatSelectionMenuButton"}) {
                    auto *button = findItem(mainWindow->contentItem(), QLatin1String(name));
                    if (button && button->isVisible())
                        shown << QString::fromLatin1(name).mid(13).chopped(6);
                }
                auto *count = findItem(mainWindow->contentItem(), QStringLiteral("chatSelectionCountLabel"));
                return QStringLiteral("%1 %2 %3").arg(mainRoot->property("chatSelectionActive").toBool())
                    .arg(count ? count->property("text").toString() : QStringLiteral("-"), shown.join(QLatin1Char(',')));
            };
            auto *first = listRow(0);
            auto *firstMenu = first ? first->findChild<QObject *>(QStringLiteral("chatContextMenu")) : nullptr;
            if (first)
                press(first, held);
            const QString heldBar = bar() + (firstMenu && firstMenu->property("visible").toBool() ? QStringLiteral(" menu") : QString())
                + (selectedJid().isEmpty() ? QString() : QStringLiteral(" opened"));
            // One picked chat keeps the row menu's Clear chat and Block.
            auto *pickMenu = mainRoot->findChild<QObject *>(QStringLiteral("chatSelectionMenu"));
            const auto menuItems = [&] {
                // Items read as hidden while their menu is shut.
                if (pickMenu)
                    QMetaObject::invokeMethod(pickMenu, "open");
                settle(100);
                QStringList shown;
                for (const char *name : {"chatSelectionClearItem", "chatSelectionBlockItem"}) {
                    auto *entry = mainRoot->findChild<QObject *>(QLatin1String(name));
                    if (entry && entry->property("visible").toBool())
                        shown << QString::fromLatin1(name).mid(13).chopped(4);
                }
                if (pickMenu)
                    QMetaObject::invokeMethod(pickMenu, "close");
                settle(100);
                return shown.join(QLatin1Char(','));
            };
            const QString oneMenu = menuItems();
            auto *badge = first ? findItem(first, QStringLiteral("chatSelectedBadge")) : nullptr;
            const bool ticked = badge && badge->isVisible();
            if (auto *second = listRow(1))
                press(second, 40);
            const QString two = bar() + (selectedJid().isEmpty() ? QString() : QStringLiteral(" opened"));
            const QString twoMenu = menuItems();
            auto *deleteChats = mainRoot->findChild<QObject *>(QStringLiteral("deleteChatsDialog"));
            const QString deleteTitle = deleteChats ? deleteChats->property("title").toString() : QString();
            QMetaObject::invokeMethod(mainRoot, "muteSelectedChats");
            settle(200);
            auto *mute = mainRoot->findChild<QObject *>(QStringLiteral("muteNotificationsDialog"));
            const QString muteState = mute ? QStringLiteral("%1 %2 %3").arg(mute->property("visible").toBool())
                .arg(mute->property("bulkJids").toList().size()).arg(mute->property("confirmationMatches").toBool()) : QStringLiteral("-");
            if (mute)
                QMetaObject::invokeMethod(mute, "reject");
            settle(150);
            for (int index : {1, 0})
                if (auto *row = listRow(index))
                    QMetaObject::invokeMethod(row, "clicked");
            settle(150);
            const QString dropped = bar() + (selectedJid().isEmpty() ? QString() : QStringLiteral(" opened"));
            mainRoot->setProperty("touchFirst", wasTouch);
            settle(150);
            require(heldBar == QStringLiteral("1 1 Pin,Delete,Mute,Archive,Menu") && ticked
                        && oneMenu == QStringLiteral("Clear,Block") && twoMenu.isEmpty()
                        && two == QStringLiteral("1 2 Pin,Delete,Mute,Archive,Menu") && deleteTitle == QStringLiteral("Delete 2 chats?")
                        && muteState == QStringLiteral("1 2 1") && dropped.startsWith(QStringLiteral("0 ")),
                    QStringLiteral("picking chats on a phone: held \"%1\" ticked %2, two \"%3\", delete asks \"%4\", mute %5, all dropped \"%6\", "
                                   "menu extras for one \"%7\" and two \"%8\"")
                        .arg(heldBar).arg(ticked).arg(two, deleteTitle, muteState, dropped, oneMenu, twoMenu));
        }
        // On a phone, as in WhatsApp's app, the oldest message of a chat
        // whose whole history is here has the encryption notice under its
        // date; no other row has it, and the desktop shows none.
        {
            backend.openChat(alice, QStringLiteral("Alice"));
            settle(400);
            const auto notices = [&] {
                QMetaObject::invokeMethod(messageList, "forceLayout");
                QString shown;
                const int count = messageList->property("count").toInt();
                for (int index = 0; index < count; ++index) {
                    QQuickItem *row = nullptr;
                    QMetaObject::invokeMethod(messageList, "itemAtIndex", Q_RETURN_ARG(QQuickItem *, row), Q_ARG(int, index));
                    auto *notice = row ? row->findChild<QQuickItem *>(QStringLiteral("encryptionNotice")) : nullptr;
                    auto *lock = notice ? notice->findChild<QQuickItem *>(QStringLiteral("encryptionNoticeLock")) : nullptr;
                    // The lock sits where the centred first line starts.
                    const bool lockPlaced = lock && notice->property("firstLineWidth").toReal() > 0
                        && lock->x() >= 12 && lock->x() + lock->width() < notice->width() / 2;
                    shown += !row ? QLatin1Char('?') : notice && notice->isVisible() && notice->height() > 0
                        ? (lockPlaced ? QLatin1Char('1') : QLatin1Char('x')) : QLatin1Char('0');
                }
                return shown + QStringLiteral(" start ") + QString::number(backend.property("historyStartReached").toBool());
            };
            const bool wasTouch = mainRoot->property("touchFirst").toBool();
            mainRoot->setProperty("touchFirst", true);
            settle(200);
            const QString phone = notices();
            // Not while older messages are still to come.
            backend.openChat(QStringLiteral("15550000003@s.whatsapp.net"), QStringLiteral("Partial"));
            settle(400);
            const QString partial = notices();
            backend.openChat(alice, QStringLiteral("Alice"));
            settle(400);
            mainRoot->setProperty("touchFirst", false);
            settle(200);
            const QString desktop = notices();
            // Channels are not end-to-end encrypted.
            mainRoot->setProperty("touchFirst", true);
            backend.openChat(QStringLiteral("120000000000000001@newsletter"), QStringLiteral("News"));
            settle(400);
            if (auto *channelMessages = qobject_cast<MessageListModel *>(backend.messages()))
                channelMessages->upsert(QVariantMap{{QStringLiteral("id"), QStringLiteral("news-1")}, {QStringLiteral("kind"), QStringLiteral("text")},
                                                    {QStringLiteral("chat_jid"), QStringLiteral("120000000000000001@newsletter")},
                                                    {QStringLiteral("body"), QStringLiteral("Hello")}, {QStringLiteral("timestamp"), 1790000000000LL}});
            settle(200);
            const QString channel = notices();
            backend.openChat(alice, QStringLiteral("Alice"));
            settle(400);
            mainRoot->setProperty("touchFirst", wasTouch);
            settle(100);
            const int count = messageList->property("count").toInt();
            require(count > 1 && phone == QString(count - 1, QLatin1Char('0')) + QStringLiteral("1 start 1")
                        && desktop == QString(count, QLatin1Char('0')) + QStringLiteral(" start 1")
                        && partial == QStringLiteral("00 start 0") && channel == QStringLiteral("0 start 1"),
                    QStringLiteral("the encryption notice, newest row first: phone \"%1\", desktop \"%2\", older still to load \"%3\", channel \"%4\"")
                        .arg(phone, desktop, partial, channel));
        }
        // On a phone the chat's search lives in its header, as in WhatsApp's
        // app: the chat stays in view, the keyboard comes up, Enter goes to
        // the newest match and the arrows step through the others.
        {
            const bool wasTouch = mainRoot->property("touchFirst").toBool();
            mainRoot->setProperty("touchFirst", true);
            backend.openChat(alice, QStringLiteral("Alice"));
            settle(400);
            QMetaObject::invokeMethod(mainRoot, "openConversationSearch");
            settle(200);
            auto *searchBar = item("conversationSearchBar");
            auto *searchField = item("conversationSearchField");
            auto *contactHeader = item("contactHeaderButton");
            auto *panel = item("chatSearchPanel");
            const auto shown = [&](const char *name) {
                auto *found = item(name);
                return found && found->isVisible() ? QLatin1Char('1') : QLatin1Char('0');
            };
            const auto searchScreen = [&] {
                return QStringLiteral("%1%2%3%4 %5%6%7")
                    .arg(searchBar && searchBar->isVisible()).arg(contactHeader && contactHeader->isVisible())
                    .arg(panel && panel->isVisible()).arg(messageList->isVisible())
                    .arg(shown("conversationSearchDateButton")).arg(shown("conversationSearchOlderButton"))
                    .arg(shown("conversationSearchNewerButton"));
            };
            // Every match in the bubbles is marked, whatever its case, in
            // the app's colours: "id:text" for each marked run.
            const auto marks = [&] {
                QMetaObject::invokeMethod(messageList, "forceLayout");
                QStringList marked;
                const int count = messageList->property("count").toInt();
                for (int index = 0; index < count; ++index) {
                    QQuickItem *row = nullptr;
                    QMetaObject::invokeMethod(messageList, "itemAtIndex", Q_RETURN_ARG(QQuickItem *, row), Q_ARG(int, index));
                    auto *body = row ? row->findChild<QQuickItem *>(QStringLiteral("messageBody")) : nullptr;
                    auto *quick = body ? body->property("textDocument").value<QQuickTextDocument *>() : nullptr;
                    if (!quick)
                        continue;
                    for (auto block = quick->textDocument()->begin(); block.isValid(); block = block.next())
                        for (const auto &range : block.layout()->formats()) {
                            const auto colours = range.format.background().color().name() + range.format.foreground().color().name();
                            if (range.format.background().style() != Qt::NoBrush)
                                marked << row->property("modelData").toMap().value(QStringLiteral("id")).toString() + QLatin1Char(':')
                                        + block.text().mid(range.start, range.length)
                                        + (colours == QStringLiteral("#eaedee#0a1014") || colours == QStringLiteral("#ffff00#12181c")
                                               ? QString() : QLatin1Char(' ') + colours);
                        }
                }
                return marked.join(QLatin1Char(','));
            };
            // And the marks are painted: pixels of the mark's box inside the
            // bubble that holds the match, none once the search is closed.
            const auto markPixels = [&] {
                QMetaObject::invokeMethod(messageList, "forceLayout");
                settle(50);
                const QImage shot = mainWindow->grabWindow();
                const qreal scale = shot.width() / qreal(qMax(1, mainWindow->width()));
                int painted = 0;
                const int count = messageList->property("count").toInt();
                for (int index = 0; index < count; ++index) {
                    QQuickItem *row = nullptr;
                    QMetaObject::invokeMethod(messageList, "itemAtIndex", Q_RETURN_ARG(QQuickItem *, row), Q_ARG(int, index));
                    auto *body = row && row->property("modelData").toMap().value(QStringLiteral("id")).toString() == QStringLiteral("narrow-2")
                        ? row->findChild<QQuickItem *>(QStringLiteral("messageBody")) : nullptr;
                    if (!body)
                        continue;
                    const QRect area = QRectF(body->mapRectToScene(QRectF(0, 0, body->width(), body->height())).topLeft() * scale,
                                              QSizeF(body->width(), body->height()) * scale).toRect() & shot.rect();
                    for (int y = area.top(); y <= area.bottom(); ++y)
                        for (int x = area.left(); x <= area.right(); ++x) {
                            const auto name = QColor(shot.pixel(x, y)).name();
                            painted += name == QStringLiteral("#eaedee") || name == QStringLiteral("#ffff00");
                        }
                }
                return painted;
            };
            const QString opened = searchScreen() + (searchField && searchField->hasActiveFocus() ? QStringLiteral(" typing") : QString());
            if (searchField) {
                searchField->setProperty("text", QStringLiteral("Station"));
                QMetaObject::invokeMethod(searchField, "textEdited");
            }
            settle(300);
            const QString found = searchScreen();
            const QString marked = marks();
            const int paintedMarks = markPixels();
            auto *pill = item("conversationSearchPill");
            const QString bar = QStringLiteral("composer %1 pill %2").arg(shown("composerBar"))
                .arg(pill && pill->isVisible() && pill->property("radius").toReal() >= pill->height() / 2 - 0.5);
            const auto hitId = [&] { return searchBar ? searchBar->property("hitId").toString() : QString(); };
            if (searchField)
                QMetaObject::invokeMethod(searchField, "accepted");
            settle(100);
            const QString newest = hitId();
            if (auto *older = item("conversationSearchOlderButton"))
                QMetaObject::invokeMethod(older, "clicked");
            settle(100);
            const QString olderHit = hitId();
            QVariant wentBack;
            QMetaObject::invokeMethod(mainRoot, "navigateBack", Q_RETURN_ARG(QVariant, wentBack));
            settle(200);
            const QString closed = searchScreen() + QLatin1Char(' ') + backend.property("conversationQuery").toString();
            const QString unmarked = marks();
            const int paintedAfter = markPixels();
            const QChar composerBack = shown("composerBar");
            mainRoot->setProperty("touchFirst", wasTouch);
            settle(100);
            require(marked == QStringLiteral("narrow-2:station") && bar == QStringLiteral("composer 0 pill 1")
                        && unmarked.isEmpty() && composerBack == QLatin1Char('1') && paintedMarks > 20 && paintedAfter == 0,
                    QStringLiteral("the phone's chat search marks \"%1\" (%2, %5 px painted); after Back marks \"%3\" (%6 px), composer %4")
                        .arg(marked, bar, unmarked).arg(composerBack).arg(paintedMarks).arg(paintedAfter));
            require(opened == QStringLiteral("1001 100 typing") && found == QStringLiteral("1001 011")
                        && newest == QStringLiteral("narrow-long") && olderHit == QStringLiteral("narrow-1")
                        && closed.startsWith(QStringLiteral("0101 ")) && closed.endsWith(QLatin1Char(' ')),
                    QStringLiteral("the phone's chat search (bar, header, panel, chat; date, older, newer): opened \"%1\", found \"%2\", "
                                   "Enter went to %3, up to %4, Back left \"%5\"").arg(opened, found, newest, olderHit, closed));
        }
        // The disappearing timer, as in WhatsApp's app: shortest first, Off
        // last, the chat's own timer marked, and a tap applies it at once.
        {
            backend.openChat(alice, QStringLiteral("Alice"));
            settle(300);
            auto *dialog = mainRoot->findChild<QObject *>(QStringLiteral("disappearingMessagesDialog"));
            std::function<void(QQuickItem *, QList<QQuickItem *> &)> collect = [&collect](QQuickItem *from, QList<QQuickItem *> &found) {
                if (!from)
                    return;
                if (from->objectName().startsWith(QStringLiteral("disappearingOption_")))
                    found << from;
                const auto children = from->childItems();
                for (auto *child : children)
                    collect(child, found);
            };
            const auto options = [&] {
                QList<QQuickItem *> found;
                if (dialog)
                    collect(qvariant_cast<QQuickItem *>(dialog->property("contentItem")), found);
                std::sort(found.begin(), found.end(), [](QQuickItem *a, QQuickItem *b) {
                    return a->mapToScene(QPointF()).y() < b->mapToScene(QPointF()).y();
                });
                return found;
            };
            const auto shownOptions = [&] {
                QStringList shown;
                for (auto *option : options())
                    shown << option->property("text").toString() + (option->property("checked").toBool() ? QStringLiteral("*") : QString());
                return shown.join(QLatin1Char(','));
            };
            if (dialog)
                QMetaObject::invokeMethod(dialog, "open");
            settle(300);
            const QString opened = shownOptions();
            narrowDisappearing.clear();
            for (auto *option : options())
                if (option->property("text").toString() == QStringLiteral("7 days")) {
                    QMetaObject::invokeMethod(option, "toggle");
                    QMetaObject::invokeMethod(option, "clicked");
                }
            settle(300);
            const bool closed = dialog && !dialog->property("visible").toBool();
            const QString sent = narrowDisappearing.join(QLatin1Char(' '));
            if (dialog)
                QMetaObject::invokeMethod(dialog, "open");
            settle(300);
            const QString reopened = shownOptions();
            if (dialog)
                QMetaObject::invokeMethod(dialog, "close");
            settle(200);
            require(opened == QStringLiteral("24 hours,7 days,90 days,Off*") && closed
                        && sent == QStringLiteral("15550000001@s.whatsapp.net=604800")
                        && reopened == QStringLiteral("24 hours,7 days*,90 days,Off"),
                    QStringLiteral("the disappearing timer: opened \"%1\", a tap on 7 days sent \"%2\" and closed it %3, reopened \"%4\"")
                        .arg(opened, sent).arg(closed).arg(reopened));
            // A phone shows a page of its own: the people under the title,
            // a tap applies and the page stays, Back leaves it.
            const bool wasTouch = mainRoot->property("touchFirst").toBool();
            mainRoot->setProperty("touchFirst", true);
            settle(100);
            QMetaObject::invokeMethod(mainRoot, "openDisappearing");
            settle(300);
            auto *page = item("disappearingPage");
            std::function<QQuickItem *(QQuickItem *, const QString &)> pageItem = [&pageItem](QQuickItem *from, const QString &name) -> QQuickItem * {
                if (!from)
                    return nullptr;
                if (from->objectName() == name)
                    return from;
                const auto children = from->childItems();
                for (auto *child : children)
                    if (auto *hit = pageItem(child, name))
                        return hit;
                return nullptr;
            };
            const auto pageRows = [&] {
                QStringList shown;
                for (const int seconds : {86400, 604800, 7776000, 0}) {
                    auto *row = pageItem(page, QStringLiteral("disappearingRow_%1").arg(seconds));
                    shown << (row ? QString::number(seconds) + (row->property("chosen").toBool() ? QStringLiteral("*") : QString()) : QStringLiteral("-"));
                }
                return shown.join(QLatin1Char(','));
            };
            auto *people = pageItem(page, QStringLiteral("disappearingPeople"));
            const QString pageOpened = QStringLiteral("%1|%2|%3").arg(page && page->isVisible())
                .arg(people ? people->property("text").toString() : QStringLiteral("?"), pageRows());
            snap(QStringLiteral("disappearing"));
            narrowDisappearing.clear();
            if (auto *row = pageItem(page, QStringLiteral("disappearingRow_7776000")))
                press(row, 40);
            const QString pageTapped = QStringLiteral("%1|%2|%3").arg(page && page->isVisible())
                .arg(narrowDisappearing.join(QLatin1Char(' ')), pageRows());
            // "Try a default message timer" opens Settings' default timer,
            // as in the app: the four choices, a tap asks first, and one Back
            // returns to the chat's timer page.
            narrowDisappearing.clear();
            if (auto *promo = pageItem(page, QStringLiteral("disappearingDefaultTimerRow")))
                press(promo, 40);
            settle(300);
            auto *settings = item("settingsPane");
            auto *defaults = pageItem(settings, QStringLiteral("settingsDefaultTimer"));
            const auto defaultRows = [&] {
                QStringList shown;
                for (const int seconds : {86400, 604800, 7776000, 0}) {
                    auto *row = pageItem(defaults, QStringLiteral("settingsDefaultTimer_%1").arg(seconds));
                    shown << (row && row->isVisible() ? QString::number(seconds) + (row->property("chosen").toBool() ? QStringLiteral("*") : QString()) : QStringLiteral("-"));
                }
                return shown.join(QLatin1Char(','));
            };
            const QString defaultOpened = QStringLiteral("%1|%2|%3").arg(mainRoot->property("activeSection").toString())
                .arg(page && page->isVisible()).arg(defaultRows());
            snap(QStringLiteral("default-timer"));
            auto *confirm = mainRoot->findChild<QObject *>(QStringLiteral("defaultTimerConfirmation"));
            if (auto *row = pageItem(defaults, QStringLiteral("settingsDefaultTimer_604800")))
                press(row, 40);
            settle(300);
            const bool asked = confirm && confirm->property("visible").toBool();
            if (confirm)
                QMetaObject::invokeMethod(confirm, "accept");
            for (int waited = 0; waited < 20 && narrowDisappearing.isEmpty(); ++waited)
                settle(50);
            settle(200);
            const QString defaultApplied = QStringLiteral("%1|%2|%3").arg(asked)
                .arg(narrowDisappearing.join(QLatin1Char(' ')), defaultRows());
            QVariant wentBack;
            QMetaObject::invokeMethod(mainRoot, "navigateBack", Q_RETURN_ARG(QVariant, wentBack));
            settle(300);
            const QString defaultLeft = QStringLiteral("%1|%2|%3").arg(wentBack.toBool())
                .arg(mainRoot->property("activeSection").toString()).arg(page && page->isVisible());
            require(defaultOpened == QStringLiteral("profile|0|86400,604800,7776000,0")
                        && defaultApplied == QStringLiteral("1|default=604800|86400,604800*,7776000,0")
                        && defaultLeft == QStringLiteral("1|chats|1"),
                    QStringLiteral("the default timer from the chat's timer page: opened \"%1\", a tap on 7 days \"%2\", Back \"%3\"")
                        .arg(defaultOpened, defaultApplied, defaultLeft));
            QMetaObject::invokeMethod(mainRoot, "navigateBack", Q_RETURN_ARG(QVariant, wentBack));
            settle(200);
            const bool pageLeft = page && !page->isVisible() && wentBack.toBool();
            mainRoot->setProperty("touchFirst", wasTouch);
            settle(100);
            require(pageOpened == QStringLiteral("1|You, Alice|86400,604800*,7776000,0")
                        && pageTapped == QStringLiteral("1|15550000001@s.whatsapp.net=7776000|86400,604800,7776000*,0") && pageLeft,
                    QStringLiteral("the phone's timer page: opened \"%1\", after a tap on 90 days \"%2\", Back left it %3")
                        .arg(pageOpened, pageTapped).arg(pageLeft));
        }
        // A change of the chat's timer is a notice in the chat, as in the
        // app: a chip, not a bubble, naming who changed it, with the next
        // bubble starting a run of its own; a tap opens the chat's timer.
        {
            const bool wasTouch = mainRoot->property("touchFirst").toBool();
            mainRoot->setProperty("touchFirst", true);
            backend.openChat(QStringLiteral("15550000001@s.whatsapp.net"), QStringLiteral("Alice"));
            settle(600);
            // A wide window leaves Web's 20 px between the newest bubble and
            // the composer, so a tip on the composer's buttons does not cover it.
            qreal composerGap = -1;
            QString gapRow;
            if (auto *pill = item("composerPill")) {
                QMetaObject::invokeMethod(messageList, "forceLayout");
                settle(200);
                // The list runs bottom to top: the newest message is row 0.
                QQuickItem *last = nullptr;
                QMetaObject::invokeMethod(messageList, "itemAtIndex", Q_RETURN_ARG(QQuickItem *, last), Q_ARG(int, 0));
                auto *bubble = last ? last->findChild<QQuickItem *>(QStringLiteral("messageBubble")) : nullptr;
                if (bubble)
                    composerGap = pill->mapToScene(QPointF(0, 0)).y() - bubble->mapToScene(QPointF(0, bubble->height())).y();
                gapRow = last ? last->property("modelData").toMap().value(QStringLiteral("id")).toString() : QStringLiteral("none");
                gapRow += QStringLiteral(" of %1, bubble %2 high, list bottom %3, pill top %4")
                              .arg(messageList->property("count").toInt()).arg(bubble ? bubble->height() : -1)
                              .arg(messageList->mapToScene(QPointF(0, messageList->height())).y())
                              .arg(pill->mapToScene(QPointF(0, 0)).y());
            }
            // And with a mouse, where a row ends 4 px under its bubble.
            qreal desktopComposerGap = -1;
            if (auto *pill = item("composerPill")) {
                mainRoot->setProperty("touchFirst", false);
                settle(300);
                QMetaObject::invokeMethod(messageList, "returnToTail");
                settle(300);
                QQuickItem *last = nullptr;
                QMetaObject::invokeMethod(messageList, "itemAtIndex", Q_RETURN_ARG(QQuickItem *, last), Q_ARG(int, 0));
                if (auto *bubble = last ? last->findChild<QQuickItem *>(QStringLiteral("messageBubble")) : nullptr)
                    desktopComposerGap = pill->mapToScene(QPointF(0, 0)).y() - bubble->mapToScene(QPointF(0, bubble->height())).y();
                mainRoot->setProperty("touchFirst", true);
                settle(300);
                QMetaObject::invokeMethod(messageList, "returnToTail");
                settle(300);
            }
            require(!mainRoot->property("narrow").toBool() && qAbs(composerGap - 20) <= 1 && qAbs(desktopComposerGap - 20) <= 1,
                    QStringLiteral("the newest bubble ends %1 px above the composer on a touch screen, %2 with a mouse (%3)")
                        .arg(composerGap).arg(desktopComposerGap).arg(gapRow));
            std::function<QQuickItem *(QQuickItem *, const QString &)> pageItem = [&pageItem](QQuickItem *from, const QString &name) -> QQuickItem * {
                if (!from)
                    return nullptr;
                if (from->objectName() == name)
                    return from;
                const auto children = from->childItems();
                for (auto *child : children)
                    if (auto *hit = pageItem(child, name))
                        return hit;
                return nullptr;
            };
            const auto push = [&](const QJsonObject &message) {
                if (narrowStubSocket)
                    narrowStubSocket->write(QJsonDocument(QJsonObject{{QStringLiteral("event"), QStringLiteral("message.upsert")},
                                                                      {QStringLiteral("data"), message}}).toJson(QJsonDocument::Compact) + '\n');
                settle(300);
            };
            const qint64 now = QDateTime::currentMSecsSinceEpoch();
            const QString alice = QStringLiteral("15550000001@s.whatsapp.net");
            push(QJsonObject{{QStringLiteral("id"), QStringLiteral("timer-on")}, {QStringLiteral("chat_jid"), alice},
                             {QStringLiteral("sender_jid"), alice}, {QStringLiteral("kind"), QStringLiteral("timer")},
                             {QStringLiteral("timer_seconds"), 86400}, {QStringLiteral("timestamp"), now},
                             {QStringLiteral("status"), QStringLiteral("received")}});
            push(QJsonObject{{QStringLiteral("id"), QStringLiteral("after-timer")}, {QStringLiteral("chat_jid"), alice},
                             {QStringLiteral("sender_jid"), alice}, {QStringLiteral("kind"), QStringLiteral("text")},
                             {QStringLiteral("body"), QStringLiteral("Seen it")}, {QStringLiteral("timestamp"), now + 1},
                             {QStringLiteral("status"), QStringLiteral("received")}});
            push(QJsonObject{{QStringLiteral("id"), QStringLiteral("timer-off")}, {QStringLiteral("chat_jid"), alice},
                             {QStringLiteral("from_me"), true}, {QStringLiteral("kind"), QStringLiteral("timer")},
                             {QStringLiteral("timestamp"), now + 2}, {QStringLiteral("status"), QStringLiteral("sent")}});
            QHash<QString, QQuickItem *> rows;
            QMetaObject::invokeMethod(messageList, "forceLayout");
            settle(200);
            for (int index = 0; index < messageList->property("count").toInt(); ++index) {
                QQuickItem *row = nullptr;
                QMetaObject::invokeMethod(messageList, "itemAtIndex", Q_RETURN_ARG(QQuickItem *, row), Q_ARG(int, index));
                if (row)
                    rows.insert(row->property("modelData").toMap().value(QStringLiteral("id")).toString(), row);
            }
            const auto words = [&](const QString &id) {
                auto *row = rows.value(id);
                auto *chip = row ? pageItem(row, QStringLiteral("timerNotice")) : nullptr;
                auto *text = row ? pageItem(row, QStringLiteral("timerNoticeText")) : nullptr;
                auto *bubble = row ? pageItem(row, QStringLiteral("messageBubble")) : nullptr;
                if (!chip || !text || !chip->isVisible())
                    return QStringLiteral("no notice");
                QString plain = text->property("text").toString();
                plain.replace(QRegularExpression(QStringLiteral("<[^>]*>")), QString()).replace(QStringLiteral("&nbsp;"), QString());
                return plain.trimmed() + (bubble && bubble->isVisible() ? QStringLiteral(" +bubble") : QString());
            };
            snap(QStringLiteral("timer-notice"));
            // Rows that arrived while the chat was open keep the list's room
            // above the composer: the newest notice ends 24 px above it (Web
            // 21); it sat on the composer.
            qreal noticeGap = -1;
            if (auto *pill = item("composerPill"); pill && rows.contains(QStringLiteral("timer-off"))) {
                if (auto *chip = pageItem(rows.value(QStringLiteral("timer-off")), QStringLiteral("timerNotice")))
                    noticeGap = pill->mapToScene(QPointF(0, 0)).y() - chip->mapToScene(QPointF(0, chip->height())).y();
            }
            require(qAbs(noticeGap - 24) <= 1, QStringLiteral("the newest notice ends %1 px above the composer").arg(noticeGap));
            {
                // The rows were laid out for a phone; the desktop's come
                // from the same model.
                mainRoot->setProperty("touchFirst", false);
                settle(300);
                QMetaObject::invokeMethod(messageList, "forceLayout");
                settle(200);
                const auto edge = [&](const QString &id, const char *name, bool bottom) {
                    auto *row = rows.value(id);
                    auto *part = row ? pageItem(row, QLatin1String(name)) : nullptr;
                    return part ? part->mapToScene(QPointF(0, bottom ? part->height() : 0)).y() : -999.0;
                };
                auto *pill = item("composerPill");
                const QString desktopGaps = QStringLiteral("%1 %2 %3")
                    .arg(edge(QStringLiteral("after-timer"), "messageBubble", false) - edge(QStringLiteral("timer-on"), "timerNotice", true))
                    .arg(edge(QStringLiteral("timer-off"), "timerNotice", false) - edge(QStringLiteral("after-timer"), "messageBubble", true))
                    .arg((pill ? pill->mapToScene(QPointF(0, 0)).y() : 0) - edge(QStringLiteral("timer-off"), "timerNotice", true));
                mainRoot->setProperty("touchFirst", true);
                settle(300);
                // Web on the desktop: 12 px on both sides of a notice, 20
                // between the newest notice and the composer.
                require(desktopGaps == QStringLiteral("12 12 20"),
                        QStringLiteral("desktop gaps notice to bubble, bubble to notice, notice to composer: %1").arg(desktopGaps));
            }
            // Web's notice is at most 480 px wide, and the header's picture
            // carries the timer's clock while one is on.
            auto *onChip = rows.contains(QStringLiteral("timer-on")) ? pageItem(rows.value(QStringLiteral("timer-on")), QStringLiteral("timerNotice")) : nullptr;
            const qreal onChipWidth = onChip ? onChip->width() : -1;
            auto *badge = item("conversationTimerBadge");
            const auto setTimer = [&](int seconds) {
                QMetaObject::invokeMethod(&backend, "setChatDisappearing", Q_ARG(QString, alice), Q_ARG(int, seconds));
                for (int waited = 0; waited < 20 && aliceTimer != seconds; ++waited)
                    settle(50);
                settle(400);
                return badge && badge->isVisible();
            };
            const bool badgeOn = setTimer(86400);
            // Web's badge: a disc 60 % of the picture, centred a quarter in
            // from its lower right corner.
            bool badgeSized = false;
            QString badgeLook = QStringLiteral("none");
            if (auto *picture = badge ? badge->parentItem() : nullptr; picture && picture->width() > 0) {
                const qreal side = picture->width();
                const qreal centreX = badge->x() + badge->width() / 2;
                const qreal centreY = badge->y() + badge->height() / 2;
                badgeSized = qAbs(badge->width() / side - 0.6) < 0.03 && qAbs(centreX - side * 0.75) <= 1 && qAbs(centreY - side * 0.75) <= 1;
                badgeLook = QStringLiteral("%1 on %2, centre %3,%4").arg(badge->width()).arg(side).arg(centreX).arg(centreY);
            }
            snap(QStringLiteral("timer-badge"));
            const bool badgeOff = setTimer(0);
            // Web's Ctrl+Alt+Shift+R starts a voice message in the open chat.
            // The shortcut runs at once; read before the offscreen recorder,
            // which has no microphone, gives up.
            qt_sendShortcutOverrideEvent(mainWindow, 0, Qt::Key_R, Qt::ControlModifier | Qt::AltModifier | Qt::ShiftModifier);
            const bool voiceKey = !mainRoot->property("voiceRecordingContext").isNull();
            QMetaObject::invokeMethod(mainRoot, "cancelVoiceRecording");
            settle(200);
            // Web's > and < change the speed of the voice message playing,
            // but a text field keeps them as characters.
            QStringList rates;
            if (auto *playback = qmlEngine(mainRoot)->singletonInstance<QObject *>(QStringLiteral("org.whatsappgo"), QStringLiteral("Playback"))) {
                playback->setProperty("currentId", QStringLiteral("voice-speed-key"));
                const auto press = [&](int key, const QString &text) {
                    qt_sendShortcutOverrideEvent(mainWindow, 0, key, Qt::ShiftModifier, text);
                    QCoreApplication::processEvents();
                    rates << playback->property("voiceRate").toString();
                };
                if (auto *composerBox = item("messageComposer"))
                    composerBox->forceActiveFocus();
                press(Qt::Key_Greater, QStringLiteral(">"));
                if (auto *list = item("messageList"))
                    list->forceActiveFocus();
                press(Qt::Key_Greater, QStringLiteral(">"));
                press(Qt::Key_Greater, QStringLiteral(">"));
                press(Qt::Key_Greater, QStringLiteral(">"));
                press(Qt::Key_Less, QStringLiteral("<"));
                auto *faster = mainRoot->findChild<QObject *>(QStringLiteral("voiceFasterShortcut"));
                rates << QStringLiteral("(field %1, key on %2, active item %3)")
                             .arg(mainRoot->property("typingInField").toBool())
                             .arg(faster && faster->property("enabled").toBool())
                             .arg(mainWindow->activeFocusItem() ? QString::fromLatin1(mainWindow->activeFocusItem()->metaObject()->className()) : QStringLiteral("none"));
                playback->setProperty("currentId", QString());
                playback->setProperty("voiceRate", 1.0);
            }
            require(rates.join(QLatin1Char(' ')).startsWith(QStringLiteral("1 1.5 2 2 1.5 (field 0, key on 1")),
                    QStringLiteral("voice speed keys, in the composer first: %1").arg(rates.join(QLatin1Char(' '))));
            require(badgeSized, QStringLiteral("the header's timer badge is %1").arg(badgeLook));
            require(onChipWidth > 300 && onChipWidth <= 480 && badgeOn && !badgeOff && voiceKey,
                    QStringLiteral("the notice is %1 px wide; the header's timer badge with a timer %2, without %3; Ctrl+Alt+Shift+R started a voice message %4")
                        .arg(onChipWidth).arg(badgeOn).arg(badgeOff).arg(voiceKey));
            const QString on = words(QStringLiteral("timer-on"));
            const QString off = words(QStringLiteral("timer-off"));
            auto *after = rows.value(QStringLiteral("after-timer"));
            const bool afterOwnRun = after && !after->property("modelData").toMap().value(QStringLiteral("continues_run")).toBool();
            if (auto *chip = rows.contains(QStringLiteral("timer-on")) ? pageItem(rows.value(QStringLiteral("timer-on")), QStringLiteral("timerNotice")) : nullptr)
                press(chip, 40);
            settle(300);
            auto *timerPage = item("disappearingPage");
            const bool tapOpened = timerPage && timerPage->isVisible();
            QVariant leftPage;
            QMetaObject::invokeMethod(mainRoot, "navigateBack", Q_RETURN_ARG(QVariant, leftPage));
            settle(200);
            mainRoot->setProperty("touchFirst", wasTouch);
            settle(100);
            require(on == QStringLiteral("Alice turned on disappearing messages. New messages will disappear from this chat 24 hours after they're sent, except when kept. Change timer")
                        && off == QStringLiteral("You turned off disappearing messages. Change timer")
                        && afterOwnRun && tapOpened,
                    QStringLiteral("the timer notices read \"%1\" and \"%2\", the next bubble starts its own run %3, a tap opened the timer %4")
                        .arg(on, off).arg(afterOwnRun).arg(tapOpened));
        }
        // Reply privately: a group message's writer, in their own chat, with
        // the message quoted; the send names the group the quote is from.
        {
            const QString group = QStringLiteral("120363000000000001@g.us");
            const QString writer = QStringLiteral("100000000000001@lid");
            const bool wasTouch = mainRoot->property("touchFirst").toBool();
            mainRoot->setProperty("touchFirst", false);
            backend.openChat(group, QStringLiteral("Test group"));
            settle(600);
            const qint64 at = QDateTime::currentMSecsSinceEpoch();
            for (const auto &message : {
                     QJsonObject{{QStringLiteral("id"), QStringLiteral("group-plan")}, {QStringLiteral("chat_jid"), group},
                                 // Stored before the daemon dropped the device part.
                                 {QStringLiteral("sender_jid"), QStringLiteral("100000000000001:3@lid")}, {QStringLiteral("sender_name"), QStringLiteral("Zoe Adams")},
                                 {QStringLiteral("kind"), QStringLiteral("text")}, {QStringLiteral("body"), QStringLiteral("Group plan")},
                                 {QStringLiteral("timestamp"), at}, {QStringLiteral("status"), QStringLiteral("received")}},
                     QJsonObject{{QStringLiteral("id"), QStringLiteral("own-plan")}, {QStringLiteral("chat_jid"), group},
                                 {QStringLiteral("from_me"), true}, {QStringLiteral("kind"), QStringLiteral("text")},
                                 {QStringLiteral("body"), QStringLiteral("Mine")}, {QStringLiteral("timestamp"), at + 1},
                                 {QStringLiteral("status"), QStringLiteral("sent")}}}) {
                if (narrowStubSocket)
                    narrowStubSocket->write(QJsonDocument(QJsonObject{{QStringLiteral("event"), QStringLiteral("message.upsert")},
                                                                      {QStringLiteral("data"), message}}).toJson(QJsonDocument::Compact) + '\n');
                settle(300);
            }
            QMetaObject::invokeMethod(messageList, "forceLayout");
            settle(100);
            QHash<QString, QQuickItem *> groupRows;
            for (int index = 0; index < messageList->property("count").toInt(); ++index) {
                QQuickItem *row = nullptr;
                QMetaObject::invokeMethod(messageList, "itemAtIndex", Q_RETURN_ARG(QQuickItem *, row), Q_ARG(int, index));
                if (row)
                    groupRows.insert(row->property("modelData").toMap().value(QStringLiteral("id")).toString(), row);
            }
            auto *theirs = groupRows.value(QStringLiteral("group-plan"));
            auto *mine = groupRows.value(QStringLiteral("own-plan"));
            const bool offered = theirs && theirs->property("privateReplyOffered").toBool()
                && mine && !mine->property("privateReplyOffered").toBool();
            QVariant ran;
            if (theirs)
                QMetaObject::invokeMethod(theirs, "triggerKeyboardAction", Q_RETURN_ARG(QVariant, ran), Q_ARG(QVariant, QStringLiteral("replyPrivately")));
            settle(400);
            const QString opened = backend.property("selectedChat").toMap().value(QStringLiteral("jid")).toString();
            const QString strip = QStringLiteral("%1|%2|%3").arg(mainRoot->property("replyTargetId").toString(),
                                                                mainRoot->property("replyChatJid").toString(),
                                                                mainRoot->property("replyPreview").toString());
            if (auto *box = item("messageComposer"))
                box->setProperty("text", QStringLiteral("Privately yes"));
            if (auto *send = item("messageSendButton"))
                QMetaObject::invokeMethod(send, "clicked");
            settle(400);
            const QString sent = QStringLiteral("%1|%2|%3").arg(lastTextSend.value(QStringLiteral("chat_jid")).toString(),
                                                               lastTextSend.value(QStringLiteral("reply_to")).toString(),
                                                               lastTextSend.value(QStringLiteral("reply_chat_jid")).toString());
            mainRoot->setProperty("touchFirst", wasTouch);
            require(offered && ran.toBool() && opened == writer && strip == QStringLiteral("group-plan|") + group + QStringLiteral("|Group plan")
                        && sent == writer + QStringLiteral("|group-plan|") + group,
                    QStringLiteral("reply privately: offered %1, ran %2, opened %3, strip %4, sent %5")
                        .arg(offered).arg(ran.toBool()).arg(opened, strip, sent));
        }
        // A poll is drawn in its bubble, as in WhatsApp's app: the question,
        // how many may be chosen, each option with its count and a bar
        // against the top one, and a tap votes at once. A vote someone else
        // sends arrives as the daemon's poll.updated event.
        {
            backend.openChat(QStringLiteral("15550000005@s.whatsapp.net"), QStringLiteral("Polls"));
            settle(600);
            std::function<QQuickItem *(QQuickItem *, const QString &)> find = [&find](QQuickItem *from, const QString &name) -> QQuickItem * {
                if (!from)
                    return nullptr;
                if (from->objectName() == name)
                    return from;
                const auto children = from->childItems();
                for (auto *child : children)
                    if (auto *hit = find(child, name))
                        return hit;
                return nullptr;
            };
            const auto pollRow = [&](const QString &id) -> QQuickItem * {
                QMetaObject::invokeMethod(messageList, "forceLayout");
                const int count = messageList->property("count").toInt();
                for (int index = 0; index < count; ++index) {
                    QQuickItem *row = nullptr;
                    QMetaObject::invokeMethod(messageList, "itemAtIndex", Q_RETURN_ARG(QQuickItem *, row), Q_ARG(int, index));
                    if (row && row->property("modelData").toMap().value(QStringLiteral("id")).toString() == id)
                        return row;
                }
                return nullptr;
            };
            // "question|hint|option:count[*]:bar%", * for this account's pick.
            const auto describe = [&](const QString &id) {
                auto *row = pollRow(id);
                if (!row)
                    return QStringLiteral("no row");
                const auto text = [&](const QString &name) {
                    auto *found = find(row, name);
                    return found ? found->property("text").toString() : QStringLiteral("?");
                };
                QString shown = text(QStringLiteral("pollQuestion")) + QLatin1Char('|') + text(QStringLiteral("pollHint"));
                for (const auto &name : {QStringLiteral("Pizza"), QStringLiteral("Sushi"), QStringLiteral("Yes"), QStringLiteral("No")}) {
                    auto *option = find(row, QStringLiteral("pollOption-") + name);
                    if (!option)
                        continue;
                    auto *count = find(option, QStringLiteral("pollOptionCount"));
                    auto *bar = find(option, QStringLiteral("pollOptionBar"));
                    const qreal track = bar && bar->parentItem() ? bar->parentItem()->width() : 0;
                    shown += QLatin1Char('|') + name + QLatin1Char(':') + (count ? count->property("text").toString() : QStringLiteral("?"))
                        + (option->property("picked").toBool() ? QStringLiteral("*") : QString()) + QLatin1Char(':')
                        + QString::number(track > 0 ? qRound(bar->width() * 100 / track) : -1);
                }
                return shown;
            };
            const auto tap = [&](const QString &id, const QString &name) {
                auto *option = find(pollRow(id), name);
                if (!option)
                    return false;
                press(option, 40);
                return true;
            };
            const QString firstRead = describe(QStringLiteral("poll-1"));
            // Someone else votes for Pizza; the daemon says so, and only
            // that poll reads its totals again.
            lunchOthers = 2;
            const auto announce = [&](const QString &id) {
                if (narrowStubSocket)
                    narrowStubSocket->write(QJsonDocument(QJsonObject{
                        {QStringLiteral("event"), QStringLiteral("poll.updated")},
                        {QStringLiteral("data"), QJsonObject{{QStringLiteral("chat_jid"), QStringLiteral("15550000005@s.whatsapp.net")},
                                                             {QStringLiteral("message_id"), id}}}}).toJson(QJsonDocument::Compact) + '\n');
                settle(300);
            };
            announce(QStringLiteral("poll-9"));
            const QString otherPoll = describe(QStringLiteral("poll-1"));
            announce(QStringLiteral("poll-1"));
            const QString lunch = describe(QStringLiteral("poll-1"));
            const QString coming = describe(QStringLiteral("poll-2"));
            // A long answer wraps above its bar.
            const auto longName = QStringList(12, QStringLiteral("Perhaps")).join(QLatin1Char(' '));
            auto *longOption = find(pollRow(QStringLiteral("poll-2")), QStringLiteral("pollOption-") + longName);
            auto *longLabel = longOption ? find(longOption, QStringLiteral("pollOptionName")) : nullptr;
            auto *longBar = longOption ? find(longOption, QStringLiteral("pollOptionBar")) : nullptr;
            const bool longClear = longLabel && longBar && longLabel->height() > 40
                && longLabel->mapToItem(longOption, QPointF(0, longLabel->height())).y() <= longBar->mapToItem(longOption, QPointF()).y();
            // A hold on an answer picks the message and a pull to the right
            // starts a reply, as on any message; neither votes.
            const bool wasTouch = mainRoot->property("touchFirst").toBool();
            mainRoot->setProperty("touchFirst", true);
            settle(100);
            bool holdPicked = false;
            if (auto *pizza = find(pollRow(QStringLiteral("poll-1")), QStringLiteral("pollOption-Pizza"))) {
                press(pizza, held);
                holdPicked = mainRoot->property("messageSelectionActive").toBool();
                QMetaObject::invokeMethod(mainRoot, "endMessageSelection");
                settle(200);
            }
            const QString afterHold = describe(QStringLiteral("poll-1"));
            QString replyTo;
            if (auto *pizza = find(pollRow(QStringLiteral("poll-1")), QStringLiteral("pollOption-Pizza"))) {
                const QPoint from = pizza->mapToScene(QPointF(pizza->width() / 4, pizza->height() / 2)).toPoint();
                Finger(mainWindow, touchscreen).press(0, from, mainWindow).commit();
                for (int step = 1; step <= 10; ++step) {
                    Finger(mainWindow, touchscreen).move(0, from + QPoint(12 * step, 0), mainWindow).commit();
                    settle(16);
                }
                Finger(mainWindow, touchscreen).release(0, from + QPoint(120, 0), mainWindow).commit();
                settle(300);
                replyTo = mainRoot->property("replyTargetId").toString();
                mainRoot->setProperty("replyTargetId", QString());
            }
            const QString afterPull = describe(QStringLiteral("poll-1"));
            mainRoot->setProperty("touchFirst", wasTouch);
            settle(100);
            // A tap is a vote, then a fresh read: waited for, not timed.
            const auto awaitPoll = [&](const QString &id, const QString &expected) {
                QString shown = describe(id);
                for (int waited = 0; waited < 30 && shown != expected; ++waited) {
                    settle(100);
                    shown = describe(id);
                }
                return shown;
            };
            const bool tappedPizza = tap(QStringLiteral("poll-1"), QStringLiteral("pollOption-Pizza"));
            const bool tappedNo = tap(QStringLiteral("poll-2"), QStringLiteral("pollOption-No"));
            const QString lunchVoted = awaitPoll(QStringLiteral("poll-1"), QStringLiteral("Lunch?|Select one or more.|Pizza:3*:100|Sushi:2*:67"));
            const QString comingVoted = awaitPoll(QStringLiteral("poll-2"), QStringLiteral("Coming?|Select one.|Yes:0:0|No:1*:100"));
            snap(QStringLiteral("polls"));
            auto *votesDialog = mainRoot->findChild<QObject *>(QStringLiteral("interactiveMessageDialog"));
            tap(QStringLiteral("poll-1"), QStringLiteral("pollViewVotes"));
            const bool votesOpened = votesDialog && votesDialog->property("opened").toBool();
            if (votesDialog)
                QMetaObject::invokeMethod(votesDialog, "close");
            settle(200);
            require(longClear && holdPicked && afterHold == lunch && replyTo == QStringLiteral("poll-1") && afterPull == lunch,
                    QStringLiteral("a poll's long answer clears its bar %1; a hold picked the message %2 and left \"%3\"; "
                                   "a pull replied to \"%4\" and left \"%5\"").arg(longClear).arg(holdPicked).arg(afterHold, replyTo, afterPull));
            require(firstRead == QStringLiteral("Lunch?|Select one or more.|Pizza:1:50|Sushi:2*:100") && otherPoll == firstRead
                        && lunch == QStringLiteral("Lunch?|Select one or more.|Pizza:2:100|Sushi:2*:100")
                        && coming == QStringLiteral("Coming?|Select one.|Yes:1*:100|No:0:0")
                        && tappedPizza && tappedNo
                        && lunchVoted == QStringLiteral("Lunch?|Select one or more.|Pizza:3*:100|Sushi:2*:67")
                        && comingVoted == QStringLiteral("Coming?|Select one.|Yes:0:0|No:1*:100") && votesOpened,
                    QStringLiteral("the polls in their bubbles: first \"%6\", after another poll's event \"%7\", after its own \"%1\" and \"%2\"; "
                                   "after a tap on Pizza and on No \"%3\" and \"%4\"; View votes opened %5")
                        .arg(lunch, coming, lunchVoted, comingVoted).arg(votesOpened).arg(firstRead, otherPoll));
        }
        // Asking the phone for older messages waits for an answer, but not
        // forever: with nothing older the phone sends none, and the chat's
        // start (and its notice) must still come.
        {
            backend.setRemoteHistoryWait(1500);
            backend.openChat(QStringLiteral("15550000004@s.whatsapp.net"), QStringLiteral("Fresh"));
            settle(400);
            // The view may have asked already; then this does nothing.
            backend.loadOlderMessages();
            // Set at once; the start stays shown while the phone is asked.
            const bool waiting = backend.canLoadOlderMessages();
            const bool startShown = backend.property("historyStartReached").toBool();
            QElapsedTimer waited;
            waited.start();
            while (backend.canLoadOlderMessages() && waited.elapsed() < 3000)
                QCoreApplication::processEvents(QEventLoop::AllEvents, 20);
            const bool after = backend.canLoadOlderMessages();
            backend.setRemoteHistoryWait(20000);
            require(waiting && startShown && !after,
                    QStringLiteral("asking the phone for older messages: waiting %1 (start shown %2), after the wait %3")
                        .arg(waiting).arg(startShown).arg(after));
        }
        // On the desktop, as on WhatsApp Web, a quote of someone not saved
        // names them by the number, with "~" and their own name after it in
        // grey.
        {
            const QString owl = QStringLiteral("100000000000099@lid");
            backend.openChat(owl, QStringLiteral("+57 300 7654321"));
            backend.refreshChats();
            settle(400);
            auto *messages = qobject_cast<MessageListModel *>(backend.messages());
            if (messages)
                messages->upsert(QVariantMap{
                    {QStringLiteral("id"), QStringLiteral("owl-quote")}, {QStringLiteral("kind"), QStringLiteral("text")},
                    {QStringLiteral("chat_jid"), owl}, {QStringLiteral("body"), QStringLiteral("Yes")}, {QStringLiteral("from_me"), true},
                    {QStringLiteral("reply_to"), QStringLiteral("owl-1")}, {QStringLiteral("reply_sender"), QStringLiteral("NIGHTOWL")},
                    {QStringLiteral("reply_preview"), QStringLiteral("Buenos d\u00edas")},
                    {QStringLiteral("timestamp"), QDateTime::currentMSecsSinceEpoch()}, {QStringLiteral("status"), QStringLiteral("read")}});
            settle(200);
            QMetaObject::invokeMethod(messageList, "forceLayout");
            QString quote = QStringLiteral("no quote");
            for (int index = 0; index < messageList->property("count").toInt(); ++index) {
                QQuickItem *row = nullptr;
                QMetaObject::invokeMethod(messageList, "itemAtIndex", Q_RETURN_ARG(QQuickItem *, row), Q_ARG(int, index));
                auto *sender = row ? row->findChild<QQuickItem *>(QStringLiteral("replyQuoteSender")) : nullptr;
                auto *aside = row ? row->findChild<QQuickItem *>(QStringLiteral("replyQuoteNumber")) : nullptr;
                if (sender && aside)
                    quote = QStringLiteral("%1|%2").arg(sender->property("text").toString(),
                                                        aside->isVisible() ? aside->property("text").toString() : QString());
            }
            if (messages)
                messages->remove(QStringLiteral("owl-quote"));
            require(!mainRoot->property("touchFirst").toBool() && quote == QStringLiteral("+57 300 7654321|~\u00a0NIGHTOWL"),
                    QStringLiteral("a desktop quote of someone not saved reads \"%1\"").arg(quote));
        }
        return passed ? EXIT_SUCCESS : WHATSAPPGO_TEST_FAILURE();
    }
    if (searchResultsTest) {
        auto *mainRoot = engine.rootObjects().isEmpty() ? nullptr : engine.rootObjects().constFirst();
        auto *mainWindow = qobject_cast<QQuickWindow *>(mainRoot);
        if (mainWindow == nullptr)
            return WHATSAPPGO_TEST_FAILURE();
        // `visible` on an item is parent-aware, so the sidebar reports nothing
        // at all until the window it lives in is up.
        mainWindow->show();
        QCoreApplication::processEvents();
        // The stub daemon answers status.get over a socket, and the chat
        // interface stays hidden until that answer arrives.
        QElapsedTimer waitingForAccount;
        waitingForAccount.start();
        while (!backend.loggedIn() && waitingForAccount.elapsed() < 2000)
            QCoreApplication::processEvents(QEventLoop::AllEvents, 50);
        if (!backend.loggedIn())
            return WHATSAPPGO_TEST_FAILURE();

        bool passed = true;
        const auto require = [&passed](bool condition, const QString &description) {
            if (!condition) {
                passed = false;
                qInfo().noquote() << QStringLiteral("FAIL: ") + description;
            }
        };

        auto *archivedRow = mainRoot->findChild<QObject *>(QStringLiteral("archivedRow"));
        auto *chatList = mainRoot->findChild<QObject *>(QStringLiteral("chatList"));
        auto *pane = mainRoot->findChild<QObject *>(QStringLiteral("searchResultsPane"));
        if (archivedRow == nullptr || chatList == nullptr || pane == nullptr)
            return WHATSAPPGO_TEST_FAILURE();

        require(!pane->property("visible").toBool(),
                QStringLiteral("the results pane is on screen before anything is typed"));

        // The window is what the search field drives; going through the client
        // is what a keystroke does, and is where the query has to survive.
        backend.searchChats(QStringLiteral("hola"));
        QCoreApplication::processEvents();
        require(pane->property("visible").toBool(),
                QStringLiteral("typing a query did not raise the results pane"));
        require(!chatList->property("visible").toBool(),
                QStringLiteral("the chat list stayed behind the results"));
        require(!archivedRow->property("visible").toBool(),
                QStringLiteral("the archived row stayed on screen during a search"));

        // Every event in the app refreshes the chat list; none of them may drop
        // the query, which is the whole of the bug this covers.
        backend.refreshChats();
        QCoreApplication::processEvents();
        require(backend.chatQuery() == QStringLiteral("hola"),
                QStringLiteral("a chat-list refresh cleared the live search query"));
        require(pane->property("visible").toBool(),
                QStringLiteral("a chat-list refresh closed the results pane"));

        backend.searchChats(QString());
        QCoreApplication::processEvents();
        require(!pane->property("visible").toBool(),
                QStringLiteral("clearing the query left the results pane up"));
        require(chatList->property("visible").toBool(),
                QStringLiteral("clearing the query did not bring the chat list back"));

        // A tip looks as on WhatsApp Web, whatever the platform's style:
        // white words on a dark box with round corners, centred 3 px above
        // its control when there is room (the chat list has it).
        if (auto *menuButton = qobject_cast<QQuickItem *>(chatList)) {
            QQmlExpression show(qmlContext(menuButton), menuButton, QStringLiteral("ToolTip.show('Menu'); ToolTip.toolTip"));
            auto *tip = qvariant_cast<QObject *>(show.evaluate());
            // Qt 6.12 gives the shared tip the platform's wake-up delay.
            QElapsedTimer tipWait;
            tipWait.start();
            while (tip && !tip->property("opened").toBool() && tipWait.elapsed() < 3000)
                QCoreApplication::processEvents(QEventLoop::AllEvents, 20);
            auto *box = tip ? qvariant_cast<QQuickItem *>(tip->property("background")) : nullptr;
            auto *words = tip ? qvariant_cast<QQuickItem *>(tip->property("contentItem")) : nullptr;
            const qreal tipX = tip ? tip->property("x").toReal() : 0;
            const qreal tipY = tip ? tip->property("y").toReal() : 0;
            const qreal tipWidth = tip ? tip->property("width").toReal() : 0;
            const qreal tipHeight = tip ? tip->property("height").toReal() : 0;
            const QString look = !tip || show.hasError() ? QStringLiteral("no tip ") + show.error().toString()
                : QStringLiteral("%1 r%2 %3 %4px pad %5/%6 above %7 centred %8 open %9 h%10")
                      .arg(box ? box->property("color").value<QColor>().name() : QStringLiteral("?"))
                      .arg(box ? box->property("radius").toReal() : -1)
                      .arg(words ? words->property("color").value<QColor>().name() : QStringLiteral("?"))
                      .arg(words ? words->property("font").value<QFont>().pixelSize() : -1)
                      .arg(tip->property("leftPadding").toReal()).arg(tip->property("rightPadding").toReal())
                      .arg(qRound(-tipY - tipHeight))
                      .arg(qAbs(tipX + tipWidth / 2 - menuButton->width() / 2) < 1 || tipX + tipWidth > menuButton->width())
                      .arg(tip->property("opened").toBool())
                      .arg(qRound(tipHeight));
            // The words are drawn inside the box: white pixels where they
            // stand, on the box's dark colour.
            int whiteInBox = -1;
            if (words && box && mainWindow) {
                const QImage shot = mainWindow->grabWindow();
                const qreal ratio = shot.width() / qMax<qreal>(1, mainWindow->width());
                // Inside the round corners, where only the words can be light.
                const QRectF area = box->mapRectToScene(QRectF(4, 4, box->width() - 8, box->height() - 8));
                whiteInBox = 0;
                for (int x = qFloor(area.left() * ratio); x < qCeil(area.right() * ratio); ++x)
                    for (int y = qFloor(area.top() * ratio); y < qCeil(area.bottom() * ratio); ++y)
                        if (shot.rect().contains(x, y) && QColor(shot.pixel(x, y)).lightness() > 200)
                            ++whiteInBox;
            }
            QQmlExpression hide(qmlContext(menuButton), menuButton, QStringLiteral("ToolTip.hide()"));
            hide.evaluate();
            QCoreApplication::processEvents();
            require(look == QStringLiteral("#242626 r4 #ffffff 13px pad 8/8 above 3 centred 1 open 1 h24")
                        && words && box && words->parentItem() == box->parentItem() && whiteInBox > 20,
                    QStringLiteral("a tip looks \"%1\", its words in the box %2, white pixels in the box %3")
                        .arg(look).arg(words && box && words->parentItem() == box->parentItem()).arg(whiteInBox));
            // On a phone a touch leaves no pointer to move away; the tip goes
            // by itself, as Android's do.
            mainRoot->setProperty("touchFirst", true);
            show.evaluate();
            QElapsedTimer touchWait;
            touchWait.start();
            while (tip && !tip->property("opened").toBool() && touchWait.elapsed() < 3000)
                QCoreApplication::processEvents(QEventLoop::AllEvents, 20);
            const bool touchOpened = tip && tip->property("opened").toBool();
            touchWait.restart();
            while (tip && tip->property("visible").toBool() && touchWait.elapsed() < 4000)
                QCoreApplication::processEvents(QEventLoop::AllEvents, 20);
            const qint64 touchShown = touchWait.elapsed();
            mainRoot->setProperty("touchFirst", false);
            hide.evaluate();
            QCoreApplication::processEvents();
            require(touchOpened && touchShown > 1000 && touchShown < 3000,
                    QStringLiteral("a tip on a phone: opened %1, went after %2 ms").arg(touchOpened).arg(touchShown));
        } else {
            require(false, QStringLiteral("the chat list is not an item"));
        }

        // Settings' top page as on WhatsApp Web: the account's name as the
        // title and no way back, a search pill, a big picture without the
        // number, and rows with Web's icons and no arrows.
        {
            QMetaObject::invokeMethod(mainRoot, "showSection", Q_ARG(QVariant, QStringLiteral("profile")));
            QCoreApplication::processEvents();
            // Repeater rows are not QObject children: walk the items.
            std::function<QQuickItem *(QQuickItem *, const QString &)> walk = [&walk](QQuickItem *from, const QString &name) -> QQuickItem * {
                if (!from)
                    return nullptr;
                if (from->objectName() == name && from->isVisible())
                    return from;
                const auto children = from->childItems();
                for (auto *child : children)
                    if (auto *hit = walk(child, name))
                        return hit;
                return nullptr;
            };
            const auto shownItem = [&](const char *name) { return walk(mainWindow->contentItem(), QLatin1String(name)); };
            auto *title = shownItem("settingsTitle");
            auto *picture = shownItem("settingsProfilePicture");
            auto *field = shownItem("settingsSearch");
            QStringList rows;
            for (const char *key : {"account", "privacy", "shortcuts", "help"}) {
                auto *row = shownItem(QByteArray("settingsRow_").append(key).constData());
                rows << (row ? QStringLiteral("%1:%2%3").arg(QLatin1String(key),
                                                            QFileInfo(row->property("iconSource").toUrl().path()).baseName(),
                                                            row->property("showChevron").toBool() ? QStringLiteral(">") : QString())
                             : QLatin1String(key) + QStringLiteral(":-"));
            }
            // Web's default picture: a filled head and shoulders, across the
            // rail's circle and small in the middle of Settings' big one.
            const auto filledPerson = [&](QQuickItem *avatar) {
                auto *person = avatar ? walk(avatar, QStringLiteral("avatarPerson")) : nullptr;
                return person && person->property("source").toUrl().path().endsWith(QStringLiteral("/person-default.svg"))
                    ? QStringLiteral(" filled %1").arg(qRound(person->width())) : QString();
            };
            const QString page = QStringLiteral("%1|back %2|%3|picture %4|%5")
                .arg(title ? title->property("text").toString() : QStringLiteral("?"))
                .arg(shownItem("settingsBackButton") ? 1 : 0)
                .arg(field ? field->property("placeholderText").toString() : QStringLiteral("?"))
                .arg(picture ? QString::number(qRound(picture->width())) + (picture->property("personIcon").toBool() ? QStringLiteral(" default") : QString())
                             + filledPerson(picture) : QStringLiteral("0"))
                .arg(rows.join(QLatin1Char(',')));
            // With no photo the rail, like Settings, shows the default picture.
            auto *railPhoto = shownItem("navigationProfilePhoto");
            const bool railDefault = railPhoto && railPhoto->isVisible() && railPhoto->property("personIcon").toBool();
            // Beside Settings, Web's start page: a 352 px card, and round
            // buttons for what can be started; New chat opens the chat list's.
            auto *startPage = shownItem("settingsStartPage");
            // The row lays the page out on a later frame; CI's slower machines
            // measured it before it had a width.
            QElapsedTimer startWait;
            startWait.start();
            while (startPage && startPage->width() <= 0 && startWait.elapsed() < 3000)
                QCoreApplication::processEvents(QEventLoop::AllEvents, 20);
            auto *startCard = startPage ? walk(startPage, QStringLiteral("startCard")) : nullptr;
            auto *startNewChat = startPage ? walk(startPage, QStringLiteral("startAction_newChat")) : nullptr;
            const QString start = QStringLiteral("%1 %2 %3 %4")
                .arg(startCard ? qRound(startCard->width()) : 0)
                .arg(startCard ? startCard->property("color").value<QColor>().name() : QStringLiteral("-"))
                .arg(startNewChat ? 1 : 0)
                .arg(startPage && walk(startPage, QStringLiteral("startAction_newGroup")) ? 1 : 0);
            if (startNewChat)
                QMetaObject::invokeMethod(startNewChat, "clicked");
            QCoreApplication::processEvents();
            const bool startOpenedNewChat = mainRoot->property("newChatOpen").toBool()
                && mainRoot->property("activeSection").toString() == QStringLiteral("chats");
            mainRoot->setProperty("newChatOpen", false);
            require(start == QStringLiteral("352 #ffffff 1 1") && startOpenedNewChat,
                    QStringLiteral("beside Settings the start page reads \"%1\", New chat opened it %2").arg(start).arg(startOpenedNewChat));
            QMetaObject::invokeMethod(mainRoot, "showSection", Q_ARG(QVariant, QStringLiteral("chats")));
            QCoreApplication::processEvents();
            require(page == QStringLiteral("Dana Test|back 0|Search|picture 120 default filled 53|account:key,privacy:lock,shortcuts:keyboard,help:circle-help")
                        && railDefault && filledPerson(railPhoto) == QStringLiteral(" filled %1").arg(qRound(railPhoto->width())),
                    QStringLiteral("Settings' top page reads \"%1\", the rail's default picture shown %2").arg(page).arg(railDefault));
        }

        // WhatsApp Web's own keys work beside the desktop program's: someone
        // coming from Web in a browser on Linux finds no dead key.
        {
            QStringList dead;
            const auto press = [&](int key, Qt::KeyboardModifiers modifiers) {
                qt_sendShortcutOverrideEvent(mainWindow, 0, key, modifiers);
                QCoreApplication::processEvents();
            };
            const auto toChats = [&] {
                mainRoot->setProperty("newChatOpen", false);
                QMetaObject::invokeMethod(mainRoot, "showSection", Q_ARG(QVariant, QStringLiteral("chats")));
                QCoreApplication::processEvents();
            };
            for (const auto &[name, key, modifiers] : std::initializer_list<std::tuple<const char *, int, Qt::KeyboardModifiers>>{
                     {"Ctrl+,", Qt::Key_Comma, Qt::ControlModifier},
                     {"Ctrl+Alt+,", Qt::Key_Comma, Qt::ControlModifier | Qt::AltModifier}}) {
                toChats();
                press(key, modifiers);
                if (mainRoot->property("activeSection").toString() != QStringLiteral("profile"))
                    dead << QLatin1String(name);
            }
            for (const auto &[name, key, modifiers] : std::initializer_list<std::tuple<const char *, int, Qt::KeyboardModifiers>>{
                     {"Ctrl+N", Qt::Key_N, Qt::ControlModifier},
                     {"Ctrl+Alt+N", Qt::Key_N, Qt::ControlModifier | Qt::AltModifier}}) {
                toChats();
                press(key, modifiers);
                if (!mainRoot->property("newChatOpen").toBool())
                    dead << QLatin1String(name);
            }
            toChats();
            require(dead.isEmpty(), QStringLiteral("these keys did nothing: %1").arg(dead.join(QStringLiteral(", "))));
            // The list of keys looks as on Web: each key its own keycap, a
            // large regular title, and one green OK.
            const auto wait = [](int milliseconds) {
                QElapsedTimer waited;
                waited.start();
                while (waited.elapsed() < milliseconds)
                    QCoreApplication::processEvents(QEventLoop::AllEvents, 20);
            };
            std::function<QQuickItem *(QQuickItem *, const QString &)> walk = [&walk](QQuickItem *from, const QString &name) -> QQuickItem * {
                if (!from || !from->isVisible())
                    return nullptr;
                if (from->objectName() == name)
                    return from;
                for (auto *child : from->childItems())
                    if (auto *hit = walk(child, name))
                        return hit;
                return nullptr;
            };
            auto *dialog = mainRoot->findChild<QObject *>(QStringLiteral("keyboardShortcutsDialog"));
            if (dialog)
                QMetaObject::invokeMethod(dialog, "open");
            wait(300);
            auto *dialogItem = dialog ? qvariant_cast<QQuickItem *>(dialog->property("contentItem")) : nullptr;
            auto *dialogTitle = dialogItem ? walk(dialogItem, QStringLiteral("dialogTitle")) : nullptr;
            auto *ok = dialogItem ? walk(dialogItem, QStringLiteral("dialogAcceptButton")) : nullptr;
            auto *cancel = dialogItem ? walk(dialogItem, QStringLiteral("dialogCancelButton")) : nullptr;
            QStringList firstKeys;
            if (auto *keys = dialogItem ? walk(dialogItem, QStringLiteral("shortcutKeys")) : nullptr) {
                for (auto *cap : keys->childItems())
                    if (cap->objectName() == QStringLiteral("shortcutKeycap"))
                        firstKeys << cap->property("modelData").toString();
            }
            // Every combination: keycaps by name, "|" where " / " parts two.
            QStringList allKeys;
            const std::function<void(QQuickItem *)> gather = [&](QQuickItem *from) {
                if (!from)
                    return;
                if (from->objectName() == QStringLiteral("shortcutKeys")) {
                    QStringList caps;
                    for (auto *cap : from->childItems())
                        if (cap->objectName() == QStringLiteral("shortcutKeycap"))
                            caps << cap->property("modelData").toString();
                        else if (cap->objectName() == QStringLiteral("shortcutSeparator"))
                            caps << QStringLiteral("|");
                    allKeys << caps.join(QLatin1Char(' '));
                    return;
                }
                for (auto *child : from->childItems())
                    gather(child);
            };
            gather(dialogItem);
            require(allKeys.contains(QStringLiteral("Ctrl Alt /")) && allKeys.contains(QStringLiteral("Ctrl Alt Shift ] | [")),
                    QStringLiteral("the shortcut keycaps read \"%1\"").arg(allKeys.join(QStringLiteral(", "))));
            // The list is longer than the dialog: its bar shows at rest.
            auto *shortcutBar = dialogItem ? walk(dialogItem, QStringLiteral("shortcutHelpScrollBar")) : nullptr;
            auto *shortcutThumb = shortcutBar ? qvariant_cast<QQuickItem *>(shortcutBar->property("contentItem")) : nullptr;
            // Beside the keys, with room to spare, not over the right
            // column's last ones: styles differ in the padding they give it.
            auto *shortcutGrid = dialogItem ? walk(dialogItem, QStringLiteral("shortcutHelpGrid")) : nullptr;
            const bool besideKeys = shortcutBar && shortcutGrid
                && shortcutGrid->mapToScene(QPointF(shortcutGrid->width(), 0)).x() + 6 <= shortcutBar->mapToScene(QPointF(0, 0)).x();
            require(shortcutBar && shortcutThumb && shortcutBar->property("size").toReal() < 1.0
                        && shortcutThumb->isVisible() && shortcutThumb->opacity() > 0.3 && besideKeys,
                    QStringLiteral("the shortcut list's bar: %1 size %2, thumb %3 opacity %4, beside the keys %5")
                        .arg(shortcutBar ? QStringLiteral("found") : QStringLiteral("none"))
                        .arg(shortcutBar ? shortcutBar->property("size").toReal() : -1)
                        .arg(shortcutThumb && shortcutThumb->isVisible() ? QStringLiteral("shown") : QStringLiteral("hidden"))
                        .arg(shortcutThumb ? shortcutThumb->opacity() : -1).arg(besideKeys));
            auto *okLabel = ok ? qvariant_cast<QObject *>(ok->property("contentItem")) : nullptr;
            const QString okText = okLabel ? okLabel->property("text").toString() : QStringLiteral("no OK");
            const QString look = QStringLiteral("%1 %2|%3|%4|%5")
                .arg(dialogTitle ? dialogTitle->property("font").value<QFont>().pixelSize() : -1)
                .arg(dialogTitle ? dialogTitle->property("font").value<QFont>().weight() : -1)
                .arg(okText)
                .arg(cancel && cancel->isVisible() ? QStringLiteral("cancel") : QStringLiteral("no cancel"))
                .arg(firstKeys.join(QLatin1Char(' ')));
            if (dialog)
                QMetaObject::invokeMethod(dialog, "close");
            wait(200);
            require(look == QStringLiteral("22 400|OK|no cancel|Ctrl F"),
                    QStringLiteral("the keyboard shortcuts read \"%1\"").arg(look));
            // Settings > Chats has one Theme row: it opens the three choices,
            // and only OK applies one.
            auto *themeObject = qvariant_cast<QObject *>(QQmlExpression(qmlContext(mainRoot), mainRoot, QStringLiteral("Theme")).evaluate());
            auto *settings = mainRoot->findChild<QQuickItem *>(QStringLiteral("settingsPane"));
            QString themeFlow = QStringLiteral("no theme");
            if (themeObject && settings) {
                const QString before = themeObject->property("preferredMode").toString();
                themeObject->setProperty("preferredMode", QStringLiteral("light"));
                QMetaObject::invokeMethod(mainRoot, "showSection", Q_ARG(QVariant, QStringLiteral("profile")));
                settings->setProperty("openSection", QStringLiteral("chats"));
                wait(300);
                auto *row = walk(settings, QStringLiteral("settingsRow_theme"));
                auto *themeDialog = settings->findChild<QObject *>(QStringLiteral("themeDialog"));
                const auto pick = [&](const char *mode) {
                    auto *body = themeDialog ? qvariant_cast<QQuickItem *>(themeDialog->property("contentItem")) : nullptr;
                    if (auto *choice = body ? walk(body, QLatin1String("themeChoice_") + QLatin1String(mode)) : nullptr)
                        QMetaObject::invokeMethod(choice, "clicked");
                    wait(100);
                };
                const QString shown = row ? row->property("trailingText").toString() : QStringLiteral("?");
                if (row)
                    QMetaObject::invokeMethod(row, "clicked");
                wait(300);
                // Web's order, top to bottom, and its green Cancel.
                QString order;
                if (auto *body = themeDialog ? qvariant_cast<QQuickItem *>(themeDialog->property("contentItem")) : nullptr) {
                    QMap<qreal, QString> byY;
                    for (const char *mode : {"light", "dark", "system"})
                        if (auto *choice = walk(body, QLatin1String("themeChoice_") + QLatin1String(mode)))
                            byY.insert(choice->mapToScene(QPointF(0, 0)).y(), QLatin1String(mode));
                    order = QStringList(byY.values()).join(QLatin1Char(' '));
                    auto *cancel = walk(body, QStringLiteral("dialogCancelButton"));
                    if (!cancel)
                        cancel = walk(qvariant_cast<QQuickItem *>(themeDialog->property("footer")), QStringLiteral("dialogCancelButton"));
                    auto *words = cancel ? qvariant_cast<QObject *>(cancel->property("contentItem")) : nullptr;
                    order += QStringLiteral(" cancel ") + (words ? words->property("color").value<QColor>().name() : QStringLiteral("none"));
                }
                pick("dark");
                const QString beforeOk = themeObject->property("preferredMode").toString();
                if (themeDialog)
                    QMetaObject::invokeMethod(themeDialog, "accept");
                wait(300);
                const QString afterOk = themeObject->property("preferredMode").toString();
                const QString shownDark = row ? row->property("trailingText").toString() : QStringLiteral("?");
                if (row)
                    QMetaObject::invokeMethod(row, "clicked");
                wait(300);
                pick("system");
                if (themeDialog)
                    QMetaObject::invokeMethod(themeDialog, "reject");
                wait(300);
                themeFlow = QStringLiteral("%1|%2|%3 %4|%5|%6").arg(shown, beforeOk, afterOk, shownDark,
                                                                themeObject->property("preferredMode").toString(), order);
                themeObject->setProperty("preferredMode", before);
                settings->setProperty("openSection", QString());
                QMetaObject::invokeMethod(mainRoot, "showSection", Q_ARG(QVariant, QStringLiteral("chats")));
                wait(200);
            }
            require(themeFlow == QStringLiteral("Light|light|dark Dark|dark|light dark system cancel #1daa61"),
                    QStringLiteral("Settings > Chats > Theme: \"%1\"").arg(themeFlow));
        }

        // Grouping is checked on a pane of its own, where the hits can be set
        // without a daemon to answer the three requests.
        const QVariantList chatHits{QVariantMap{
            {QStringLiteral("jid"), QStringLiteral("15551234567@s.whatsapp.net")},
            {QStringLiteral("title"), QStringLiteral("Hola Neighbour")},
            {QStringLiteral("last_message_preview"), QStringLiteral("see you")},
        }};
        const QVariantList contactHits{QVariantMap{
            {QStringLiteral("jid"), QStringLiteral("15559876543@s.whatsapp.net")},
            {QStringLiteral("name"), QStringLiteral("Hila Halamit")},
        }};
        const QVariantList messageHits{QVariantMap{
            {QStringLiteral("id"), QStringLiteral("m1")},
            {QStringLiteral("chat_jid"), QStringLiteral("15551234567@s.whatsapp.net")},
            {QStringLiteral("chat_title"), QStringLiteral("Karen Gomez")},
            {QStringLiteral("body"), QStringLiteral("<b>Hola</b> shuki & co")},
            {QStringLiteral("timestamp"), QDateTime::currentMSecsSinceEpoch()},
        }};

        QQmlComponent component(&engine, QUrl(QStringLiteral("qrc:/qt/qml/org/whatsappgo/qml/SearchResultsPane.qml")));
        std::unique_ptr<QObject> standalone(component.createWithInitialProperties({
            {QStringLiteral("query"), QStringLiteral("hola")},
            {QStringLiteral("width"), 380},
            {QStringLiteral("height"), 600},
        }));
        if (!standalone) {
            qInfo().noquote() << component.errorString();
            return WHATSAPPGO_TEST_FAILURE();
        }
        auto *standaloneItem = qobject_cast<QQuickItem *>(standalone.get());
        if (standaloneItem == nullptr)
            return WHATSAPPGO_TEST_FAILURE();
        standaloneItem->setParentItem(mainWindow->contentItem());
        QCoreApplication::processEvents();

        auto *empty = standalone->findChild<QObject *>(QStringLiteral("searchResultsEmpty"));
        if (empty == nullptr)
            return WHATSAPPGO_TEST_FAILURE();
        require(empty->property("visible").toBool(),
                QStringLiteral("a query with no hits does not say so"));

        standalone->setProperty("chatHits", chatHits);
        standalone->setProperty("contactHits", contactHits);
        standalone->setProperty("messageHits", messageHits);
        QCoreApplication::processEvents();

        require(!empty->property("visible").toBool(),
                QStringLiteral("the empty notice stayed up beside real results"));
        // Three hits plus the header each group earns.
        require(standalone->property("rows").toList().size() == 6,
                QStringLiteral("the three result groups did not each get a heading"));

        // A body is drawn as rich text, so tags a sender wrote must arrive as
        // characters rather than as markup this app renders for them. The
        // offscreen platform never lays the list out, so the helper the rows
        // call is exercised directly rather than through a delegate.
        QQmlExpression markup(qmlContext(standalone.get()), standalone.get(),
                              QStringLiteral("SearchHighlight.markup('<b>Hola</b> shuki & co', 'hola', '#25D366')"));
        const auto bodyText = markup.evaluate().toString();
        require(!markup.hasError(), QStringLiteral("the highlight helper could not be called"));
        require(bodyText.contains(QStringLiteral("&lt;b&gt;")) && bodyText.contains(QStringLiteral("&lt;/b&gt;"))
                    && bodyText.contains(QStringLiteral("&amp; co")),
                QStringLiteral("a message body was rendered as markup instead of text"));
        require(bodyText.contains(QStringLiteral("<font color=\"#25D366\"><b>Hola</b></font>")),
                QStringLiteral("the matched run in a message body was not tinted"));
        QQmlExpression boxed(qmlContext(standalone.get()), standalone.get(),
                             QStringLiteral("SearchHighlight.boxMarkup('<img src=x> hola & co', 'hola', '#F7F8FA', '#0A1014')"));
        const auto boxedText = boxed.evaluate().toString();
        require(!boxed.hasError() && boxedText == QStringLiteral("&lt;img src=x&gt; <span style=\"background-color:#F7F8FA;color:#0A1014\">hola</span> &amp; co"),
                QStringLiteral("a boxed match read \"%1\"").arg(boxedText));
        // A number typed without its spaces marks the digits of a title
        // written with them, and never a run with words between its digits.
        const auto highlighted = [&](const QString &call) {
            QQmlExpression expression(qmlContext(standalone.get()), standalone.get(), call);
            const auto text = expression.evaluate().toString();
            require(!expression.hasError(), QStringLiteral("the highlight helper failed on %1").arg(call));
            return text;
        };
        const auto numberText = highlighted(QStringLiteral("SearchHighlight.markup('+57 300 1234567', '3001234', '#25D366')"));
        require(numberText == QStringLiteral("+57 <font color=\"#25D366\"><b>300 1234</b></font>567"),
                QStringLiteral("a number typed without spaces read \"%1\"").arg(numberText));
        const auto wordsText = highlighted(QStringLiteral("SearchHighlight.markup('Room 12 and 34', '1234', '#25D366')"));
        const auto shortText = highlighted(QStringLiteral("SearchHighlight.markup('version 1.2', '12', '#25D366')"));
        require(shortText == QStringLiteral("version 1.2"), QStringLiteral("two digits were marked across a dot: \"%1\"").arg(shortText));
        require(wordsText == QStringLiteral("Room 12 and 34"),
                QStringLiteral("digits with words between them were marked: \"%1\"").arg(wordsText));

        standalone->setProperty("contactHits", QVariantList{});
        QCoreApplication::processEvents();
        require(standalone->property("rows").toList().size() == 4,
                QStringLiteral("an empty group left its heading behind"));

        standaloneItem->setParentItem(nullptr);

        // WhatsApp's Android app marks the matched words in bold in the
        // text's own colour; the Web tints them green.
        {
            auto *theme = engine.singletonInstance<QObject *>(QStringLiteral("org.whatsappgo"), QStringLiteral("Theme"));
            const bool wasAndroid = theme->property("androidPalette").toBool();
            theme->setProperty("androidPalette", true);
            const bool phone = theme->property("searchMatch").value<QColor>() == theme->property("text").value<QColor>();
            theme->setProperty("androidPalette", false);
            const bool web = theme->property("searchMatch").value<QColor>() == theme->property("primary").value<QColor>();
            theme->setProperty("androidPalette", wasAndroid);
            require(phone && web, QStringLiteral("the matched words: text colour on a phone %1, green on the Web %2").arg(phone).arg(web));
        }

        // On a phone a search takes the whole screen, as in WhatsApp's app:
        // no title, filters or tab bar, and a Back arrow in the field. A hit
        // puts the keyboard away and keeps the search, so Back from the chat
        // comes back to the hits; Back there ends the search.
        {
            const auto settle = [](int milliseconds) {
                QElapsedTimer pumping;
                pumping.start();
                while (pumping.elapsed() < milliseconds)
                    QCoreApplication::processEvents(QEventLoop::AllEvents, 10);
            };
            mainRoot->setProperty("touchFirst", true);
            mainWindow->resize(400, 800);
            settle(300);
            auto *field = mainRoot->findChild<QQuickItem *>(QStringLiteral("chatSearchField"));
            QStringList missing;
            for (const char *name : {"chatListHeader", "chatFilterBar", "bottomTabBar", "chatSearchBackButton"})
                if (!mainRoot->findChild<QQuickItem *>(QLatin1String(name)))
                    missing << QLatin1String(name);
            if (!field || !missing.isEmpty()) {
                qInfo().noquote() << "FAIL: phone search parts missing:" << missing.join(QLatin1Char(' ')) << "field" << bool(field);
                return WHATSAPPGO_TEST_FAILURE();
            }
            const auto screen = [&] {
                QString shown;
                for (const char *name : {"chatListHeader", "chatFilterBar", "bottomTabBar", "chatSearchBackButton"})
                    shown += mainRoot->findChild<QQuickItem *>(QLatin1String(name))->isVisible() ? QLatin1Char('1') : QLatin1Char('0');
                return shown + QLatin1Char(' ') + field->property("text").toString()
                    + (field->hasActiveFocus() ? QStringLiteral(" typing") : QString());
            };
            const QString list = screen();
            field->forceActiveFocus();
            field->setProperty("text", QStringLiteral("hola"));
            settle(300);
            const QString typing = screen();
            QMetaObject::invokeMethod(pane, "messageChosen", Q_ARG(QString, QStringLiteral("573001234567@s.whatsapp.net")),
                                      Q_ARG(QString, QStringLiteral("Karen Gomez")), Q_ARG(QString, QStringLiteral("m1")));
            settle(300);
            const bool inChat = mainRoot->property("narrowConversation").toBool();
            const QString chosen = QStringLiteral("%1 %2").arg(field->property("text").toString(), backend.chatQuery())
                + (field->hasActiveFocus() ? QStringLiteral(" typing") : QString());
            QVariant wentBack;
            QMetaObject::invokeMethod(mainRoot, "navigateBack", Q_RETURN_ARG(QVariant, wentBack));
            settle(300);
            const QString back = screen();
            QMetaObject::invokeMethod(mainRoot, "navigateBack", Q_RETURN_ARG(QVariant, wentBack));
            settle(300);
            const QString done = screen() + QLatin1Char(' ') + backend.chatQuery();
            // A chat hit, unlike a message hit, ends the search, as in
            // WhatsApp's app: Back from the chat is the plain list.
            field->forceActiveFocus();
            field->setProperty("text", QStringLiteral("hola"));
            settle(300);
            QMetaObject::invokeMethod(pane, "chatChosen", Q_ARG(QString, QStringLiteral("573001234567@s.whatsapp.net")),
                                      Q_ARG(QString, QStringLiteral("Karen Gomez")));
            settle(300);
            const bool chatHitOpened = mainRoot->property("narrowConversation").toBool();
            QMetaObject::invokeMethod(mainRoot, "navigateBack", Q_RETURN_ARG(QVariant, wentBack));
            settle(300);
            const QString afterChatHit = screen() + QLatin1Char(' ') + backend.chatQuery();
            require(chatHitOpened && afterChatHit == QStringLiteral("1110  "),
                    QStringLiteral("a phone's chat hit opened the chat %1 and Back left \"%2\"").arg(chatHitOpened).arg(afterChatHit));
            // A chat opened from the list, not from a search, comes back to
            // the list.
            backend.openChat(QStringLiteral("573001234567@s.whatsapp.net"), QStringLiteral("Karen Gomez"));
            settle(200);
            QMetaObject::invokeMethod(mainRoot, "navigateBack", Q_RETURN_ARG(QVariant, wentBack));
            settle(300);
            const QString plain = screen();
            require(list == QStringLiteral("1110 ") && typing == QStringLiteral("0001 hola typing") && inChat
                        && chosen == QStringLiteral("hola hola") && back == QStringLiteral("0001 hola")
                        && done == QStringLiteral("1110  ") && plain == QStringLiteral("1110 "),
                    QStringLiteral("a phone's search: list \"%1\", typing \"%2\", hit opened the chat %3 leaving \"%4\", "
                                   "Back \"%5\", Back again \"%6\", Back from a chat opened from the list \"%7\"")
                        .arg(list, typing).arg(inChat).arg(chosen, back, done, plain));

            // Starred is a page of its own on a phone, as in WhatsApp's app:
            // a row per message saying who wrote it to whom. A tap opens the
            // chat at the message, and Back from there comes back to the page.
            auto *starred = mainRoot->findChild<QQuickItem *>(QStringLiteral("starredPage"));
            auto *starredList = mainRoot->findChild<QQuickItem *>(QStringLiteral("starredList"));
            if (!starred || !starredList) {
                qInfo() << "FAIL: no Starred page" << bool(starred) << bool(starredList);
                return WHATSAPPGO_TEST_FAILURE();
            }
            const auto starredScreen = [&] {
                // What the page lists, each row as its heading reads.
                QStringList shown;
                for (const auto &item : starred->isVisible() ? starred->property("shown").toList() : QVariantList()) {
                    QVariant heading;
                    QMetaObject::invokeMethod(starred, "heading", Q_RETURN_ARG(QVariant, heading), Q_ARG(QVariant, item));
                    shown << heading.toString();
                }
                return QStringLiteral("%1 %2 [%3]").arg(starred->isVisible() ? QStringLiteral("page") : QStringLiteral("none"),
                                                        backend.selectedChat().value(QStringLiteral("jid")).toString().section(u'@', 0, 0),
                                                        shown.join(QStringLiteral(", ")));
            };
            QVariant opened;
            if (!QMetaObject::invokeMethod(mainRoot, "openStarred", Q_RETURN_ARG(QVariant, opened), Q_ARG(QVariant, QString()))) {
                qInfo() << "FAIL: openStarred is missing";
                return WHATSAPPGO_TEST_FAILURE();
            }
            settle(400);
            QMetaObject::invokeMethod(starredList, "forceLayout");
            const QString starredFirst = starredScreen();
            // A row is the ListView's, not a child object the page can find.
            const auto tapFirstRow = [&] {
                QQuickItem *row = nullptr;
                QMetaObject::invokeMethod(starredList, "itemAtIndex", Q_RETURN_ARG(QQuickItem *, row), Q_ARG(int, 0));
                if (row)
                    QMetaObject::invokeMethod(row, "clicked");
                return row != nullptr;
            };
            // Names and group titles are other people's text: never markup.
            QQuickItem *headingRow = nullptr;
            QMetaObject::invokeMethod(starredList, "itemAtIndex", Q_RETURN_ARG(QQuickItem *, headingRow), Q_ARG(int, 1));
            bool plainHeading = headingRow != nullptr;
            for (const char *name : {"starredHeadingFrom", "starredHeadingTo"}) {
                auto *label = headingRow ? headingRow->findChild<QQuickItem *>(QLatin1String(name)) : nullptr;
                plainHeading = plainHeading && label && label->property("textFormat").toInt() == Qt::PlainText;
            }
            // A Hebrew name stays where it is in a left-to-right line, "name
            // ▸ You", and the small picture's letter is that saved name's.
            QString hebrewRow = QStringLiteral("no row");
            QQuickItem *hebrew = nullptr;
            QMetaObject::invokeMethod(starredList, "itemAtIndex", Q_RETURN_ARG(QQuickItem *, hebrew), Q_ARG(int, 2));
            if (hebrew) {
                auto *from = hebrew->findChild<QQuickItem *>(QStringLiteral("starredHeadingFrom"));
                auto *to = hebrew->findChild<QQuickItem *>(QStringLiteral("starredHeadingTo"));
                auto *picture = hebrew->findChild<QQuickItem *>(QStringLiteral("starredWriterAvatar"));
                if (from && to && picture)
                    hebrewRow = QStringLiteral("%1|%2|%3 picture %4")
                        .arg(from->property("text").toString(), to->property("text").toString())
                        .arg(from->x() == 0 && from->width() <= from->implicitWidth() && to->x() > from->x() + from->width())
                        .arg(picture->property("title").toString());
            }
            const bool firstRowShown = tapFirstRow();
            settle(300);
            const QString starredTapped = starredScreen() + QLatin1Char(' ') + mainRoot->property("pendingMessageJumpId").toString();
            QMetaObject::invokeMethod(mainRoot, "navigateBack", Q_RETURN_ARG(QVariant, wentBack));
            settle(300);
            const QString starredBack = starredScreen();
            auto *starredTheme = engine.singletonInstance<QObject *>(QStringLiteral("org.whatsappgo"), QStringLiteral("Theme"));
            const QVariant starredMode = starredTheme->property("preferredMode");
            const bool starredPalette = starredTheme->property("androidPalette").toBool();
            starredTheme->setProperty("preferredMode", QStringLiteral("dark"));
            starredTheme->setProperty("androidPalette", true);
            starred->setProperty("searchActive", true);
            settle(100);
            const auto shownButtons = [&] {
                QString shown;
                for (const char *name : {"starredSearchButton", "starredClearButton", "starredMenuButton"}) {
                    auto *button = starred->findChild<QQuickItem *>(QLatin1String(name));
                    shown += button && button->isVisible() ? QLatin1Char('1') : QLatin1Char('0');
                }
                return shown;
            };
            const QString emptySearchButtons = shownButtons();
            starred->setProperty("query", QStringLiteral("dinner"));
            settle(200);
            const QString starredSearch = starredScreen();
            const QString searchButtons = shownButtons();
            QMetaObject::invokeMethod(starredList, "forceLayout");
            QQuickItem *matchRow = nullptr;
            QMetaObject::invokeMethod(starredList, "itemAtIndex", Q_RETURN_ARG(QQuickItem *, matchRow), Q_ARG(int, 0));
            auto *matchBody = matchRow ? matchRow->findChild<QQuickItem *>(QStringLiteral("starredBody")) : nullptr;
            // Rich text has no line limit of its own: a long body is cut.
            const bool boxedClipped = matchBody && matchBody->height() > 0 && matchBody->height() < matchBody->implicitHeight()
                && matchBody->height() <= 3 * 24;
            const bool boxedMatch = boxedClipped && matchBody->property("textFormat").toInt() == Qt::RichText
                && matchBody->property("text").toString().contains(
                    QStringLiteral("<span style=\"background-color:#f7f8fa;color:#0a1014\">Dinner</span>"));
            starredTheme->setProperty("preferredMode", starredMode);
            starredTheme->setProperty("androidPalette", starredPalette);
            settle(100);
            QMetaObject::invokeMethod(mainRoot, "navigateBack", Q_RETURN_ARG(QVariant, wentBack));
            settle(200);
            const QString starredSearchBack = starredScreen() + QStringLiteral(" search ") + QString::number(starred->property("searchActive").toBool());
            QMetaObject::invokeMethod(mainRoot, "navigateBack", Q_RETURN_ARG(QVariant, wentBack));
            settle(300);
            const QString starredLeft = starredScreen();
            const auto starredRow = [&](int index) {
                QQuickItem *row = nullptr;
                QMetaObject::invokeMethod(starredList, "itemAtIndex", Q_RETURN_ARG(QQuickItem *, row), Q_ARG(int, index));
                return row;
            };
            // Repeater buttons are visual children only, not QObject ones.
            std::function<QQuickItem *(QQuickItem *, const QString &)> findItem = [&](QQuickItem *item, const QString &name) -> QQuickItem * {
                if (!item)
                    return nullptr;
                if (item->objectName() == name)
                    return item;
                for (auto *child : item->childItems())
                    if (auto *found = findItem(child, name))
                        return found;
                return nullptr;
            };
            const auto pickBar = [&] {
                QStringList actions;
                for (const char *name : {"starredUnstarSelected", "starredDeleteSelected", "starredCopySelected",
                                         "starredForwardSelected", "starredPinSelected"}) {
                    auto *button = findItem(starred, QLatin1String(name));
                    if (button && button->isVisible())
                        actions << QString::fromLatin1(name).mid(7).chopped(8);
                }
                auto *title = starred->findChild<QQuickItem *>(QStringLiteral("starredTitle"));
                return (title ? title->property("text").toString() : QStringLiteral("-")) + QLatin1Char(' ') + actions.join(QLatin1Char(','));
            };
            const auto press = [&](const char *name) {
                if (auto *button = findItem(starred, QLatin1String(name)))
                    QMetaObject::invokeMethod(button, "clicked");
                settle(200);
            };
            // One chat's page sits over that chat: Back from a message it
            // opened returns to the page, and the chat stays open under it.
            backend.openChat(QStringLiteral("573001234567@s.whatsapp.net"), QStringLiteral("Karen Gomez"));
            settle(200);
            QMetaObject::invokeMethod(mainRoot, "openStarred", Q_RETURN_ARG(QVariant, opened),
                                      Q_ARG(QVariant, QStringLiteral("573001234567@s.whatsapp.net")));
            settle(400);
            QMetaObject::invokeMethod(starredList, "forceLayout");
            // On that chat's own page, a message of it can also be deleted or
            // pinned, through the chat's own dialogs.
            const auto pickFirstFor = [&](const char *action, const char *dialogName) {
                if (auto *row = starredRow(0))
                    QMetaObject::invokeMethod(row, "pressAndHold");
                settle(100);
                const QString shown = pickBar();
                press(action);
                auto *dialog = mainRoot->findChild<QObject *>(QLatin1String(dialogName));
                const bool open = dialog && dialog->property("visible").toBool();
                if (dialog)
                    QMetaObject::invokeMethod(dialog, "close");
                settle(150);
                return shown + (open ? QStringLiteral(" asked") : QStringLiteral(" not asked"));
            };
            const QString ownDelete = pickFirstFor("starredDeleteSelected", "deleteMessageDialog");
            const QString ownPin = pickFirstFor("starredPinSelected", "pinMessageDialog");
            require(ownDelete == QStringLiteral("1 Unstar,Delete,Copy,Forward,Pin asked")
                        && ownPin == QStringLiteral("1 Unstar,Delete,Copy,Forward,Pin asked"),
                    QStringLiteral("picking on one chat's Starred page: Delete \"%1\", Pin \"%2\"").arg(ownDelete, ownPin));
            tapFirstRow();
            settle(300);
            QMetaObject::invokeMethod(mainRoot, "navigateBack", Q_RETURN_ARG(QVariant, wentBack));
            settle(300);
            const QString chatStarredBack = starredScreen().section(u' ', 0, 1);
            QMetaObject::invokeMethod(mainRoot, "navigateBack", Q_RETURN_ARG(QVariant, wentBack));
            settle(300);
            const QString chatStarredLeft = starredScreen().section(u' ', 0, 1);
            QMetaObject::invokeMethod(mainRoot, "navigateBack", Q_RETURN_ARG(QVariant, wentBack));
            settle(200);
            // Unstar all asks first, and then unstars every loaded message.
            // From the main menu, with no chat open behind the page.
            backend.closeChat();
            settle(100);
            QMetaObject::invokeMethod(mainRoot, "openStarred", Q_RETURN_ARG(QVariant, opened), Q_ARG(QVariant, QString()));
            settle(400);
            // A hold picks a message, as in WhatsApp's app: the header counts
            // them and offers their actions, a tap adds one instead of opening
            // it, and Back drops the picks before it leaves the page.
            QMetaObject::invokeMethod(starredList, "forceLayout");
            if (auto *row = starredRow(0))
                QMetaObject::invokeMethod(row, "pressAndHold");
            settle(100);
            const QString pickedOne = pickBar();
            if (auto *row = starredRow(1))
                QMetaObject::invokeMethod(row, "clicked");
            settle(100);
            const QString pickedTwo = pickBar() + QLatin1Char(' ') + starredScreen().section(u' ', 0, 0);
            QMetaObject::invokeMethod(mainRoot, "navigateBack", Q_RETURN_ARG(QVariant, wentBack));
            settle(100);
            const QString pickBack = pickBar() + QLatin1Char(' ') + starredScreen().section(u' ', 0, 0);
            const int unstarsBeforePick = starredUnstars;
            if (auto *row = starredRow(1))
                QMetaObject::invokeMethod(row, "pressAndHold");
            settle(100);
            press("starredUnstarSelected");
            const int pickUnstars = starredUnstars - unstarsBeforePick;
            if (auto *row = starredRow(0))
                QMetaObject::invokeMethod(row, "pressAndHold");
            settle(100);
            press("starredForwardSelected");
            auto *forward = mainRoot->findChild<QObject *>(QStringLiteral("forwardMessageDialog"));
            // Send must work with no chat open: the pairs name their own chat.
            const QString forwarded = forward && forward->property("visible").toBool()
                ? QStringLiteral("%1 %2").arg(forward->property("messagePairs").toList().size())
                      .arg(forward->property("confirmationMatches").toBool())
                : QStringLiteral("closed");
            if (forward)
                QMetaObject::invokeMethod(forward, "close");
            settle(200);
            require(pickedOne == QStringLiteral("1 Unstar,Copy,Forward") && pickedTwo == QStringLiteral("2 Unstar,Forward page")
                        && pickBack == QStringLiteral("Starred  page") && pickUnstars == 1 && forwarded == QStringLiteral("1 1"),
                    QStringLiteral("picking starred messages: one \"%1\", two \"%2\", Back \"%3\", Unstar sent %4, Forward %5")
                        .arg(pickedOne, pickedTwo, pickBack).arg(pickUnstars).arg(forwarded));
            const int unstarBase = starredUnstars;
            auto *unstarAll = mainRoot->findChild<QObject *>(QStringLiteral("unstarAllDialog"));
            QMetaObject::invokeMethod(starred, "unstarAllRequested");
            settle(300);
            const int unstarsBeforeYes = starredUnstars;
            const bool asked = unstarAll && unstarAll->property("visible").toBool();
            // On a phone both actions are plain green words, as in the app.
            QString dialogLook = QStringLiteral("no dialog");
            if (unstarAll) {
                starredTheme->setProperty("androidPalette", true);
                settle(50);
                const QColor green = starredTheme->property("primary").value<QColor>();
                const auto part = [&](const char *button, const char *item) {
                    auto *control = unstarAll->findChild<QQuickItem *>(QLatin1String(button));
                    auto *drawn = control ? control->property(item).value<QQuickItem *>() : nullptr;
                    return drawn ? drawn->property("color").value<QColor>() : QColor();
                };
                dialogLook = QStringLiteral("%1 %2 %3").arg(part("dialogCancelButton", "contentItem") == green)
                    .arg(part("dialogAcceptButton", "contentItem") == green).arg(part("dialogAcceptButton", "background").alpha() == 0);
                starredTheme->setProperty("androidPalette", starredPalette);
                settle(50);
            }
            if (unstarAll)
                QMetaObject::invokeMethod(unstarAll, "accept");
            settle(400);
            const int unstars = starredUnstars;
            mainRoot->setProperty("starredOpen", false);
            settle(100);
            const QString allStarred = QStringLiteral("[You \u25B8 Karen Gomez, Ana Maria \u25B8 Family, \u05D3\u05E0\u05D4 \u25B8 You]");
            require(starredFirst == QStringLiteral("page  ") + allStarred
                        && plainHeading && firstRowShown && starredTapped == QStringLiteral("none 573001234567 [] s1")
                        && hebrewRow == QStringLiteral("\u05D3\u05E0\u05D4|You|1 picture \u05D3\u05E0\u05D4")
                        && starredBack == QStringLiteral("page  ") + allStarred
                        && starredSearch == QStringLiteral("page  [Ana Maria \u25B8 Family]")
                        && emptySearchButtons == QStringLiteral("001") && searchButtons == QStringLiteral("011") && boxedMatch
                        && starredSearchBack == QStringLiteral("page  ") + allStarred + QStringLiteral(" search 0")
                        && starredLeft == QStringLiteral("none  []")
                        && chatStarredBack == QStringLiteral("page 573001234567")
                        && chatStarredLeft == QStringLiteral("none 573001234567")
                        && asked && unstarsBeforeYes == unstarBase && unstars == unstarBase + 3 && dialogLook == QStringLiteral("1 1 1"),
                    QStringLiteral("the phone's Starred page: opened \"%1\", a tap \"%2\", Back \"%3\", search \"%4\", "
                                   "Back from the search \"%5\", Back again \"%6\"; one chat's page: Back \"%7\", Back again \"%8\"; "
                                   "Unstar all asked %9, unstarred %10 before yes and %11 after; headings plain %12; "
                                   "the Hebrew row \"%13\"; search buttons empty %14, typed %15, match boxed %16")
                        .arg(starredFirst, starredTapped, starredBack, starredSearch, starredSearchBack, starredLeft, chatStarredBack, chatStarredLeft)
                        .arg(asked).arg(unstarsBeforeYes).arg(unstars).arg(plainHeading)
                        .arg(hebrewRow, emptySearchButtons, searchButtons).arg(boxedMatch) + QStringLiteral("; phone dialog ") + dialogLook);
            mainRoot->setProperty("touchFirst", false);
        }
        // Fast typing into the chat search loses nothing, even while the
        // daemon answers each keystroke with results.
        {
            auto *field = mainRoot->findChild<QQuickItem *>(QStringLiteral("chatSearchField"));
            auto *typingWindow = qobject_cast<QQuickWindow *>(mainRoot);
            if (!field || !typingWindow) {
                qInfo() << "FAIL: no chat search field to type into";
                return WHATSAPPGO_TEST_FAILURE();
            }
            field->setProperty("text", QString());
            field->forceActiveFocus();
            QCoreApplication::processEvents();
            const QString typed = QStringLiteral("hola mundo12");
            for (const QChar letter : typed) {
                const int key = letter.isDigit() ? Qt::Key_0 + letter.digitValue()
                    : letter == u' ' ? Qt::Key_Space : Qt::Key_A + (letter.toUpper().unicode() - u'A');
                QKeyEvent press(QEvent::KeyPress, key, Qt::NoModifier, QString(letter));
                QKeyEvent release(QEvent::KeyRelease, key, Qt::NoModifier, QString(letter));
                QCoreApplication::sendEvent(typingWindow, &press);
                QCoreApplication::sendEvent(typingWindow, &release);
                QElapsedTimer gap;
                gap.start();
                while (gap.elapsed() < 15)
                    QCoreApplication::processEvents(QEventLoop::AllEvents, 5);
            }
            QElapsedTimer quiet;
            quiet.start();
            while (quiet.elapsed() < 600)
                QCoreApplication::processEvents(QEventLoop::AllEvents, 10);
            const QString got = field->property("text").toString();
            require(got == typed && field->hasActiveFocus(),
                    QStringLiteral("typing \"%1\" fast into the chat search left \"%2\" (focus kept %3)")
                        .arg(typed, got).arg(field->hasActiveFocus()));
        }
        return passed ? EXIT_SUCCESS : EXIT_FAILURE;
    }
    if (backendLifecycleTest) {
        auto verifyOwnership = [&backend] {
            auto *daemon = backend.findChild<QProcess *>();
            if (!backend.daemonConnected() || daemon == nullptr)
                return;
            // The daemon has to be told to end with this process. Without the
            // flag a client that is killed leaves it running for as long as
            // the machine is up, holding the account open with no window left
            // to close it from.
            if (!daemon->arguments().contains(QStringLiteral("--exit-with-parent"))) {
                qWarning().noquote() << QStringLiteral("the daemon was started as %1")
                                            .arg(daemon->arguments().join(QLatin1Char(' ')));
                QCoreApplication::exit(EXIT_FAILURE);
                return;
            }
            QCoreApplication::exit(EXIT_SUCCESS);
        };
        QObject::connect(&backend, &RpcClient::daemonConnectedChanged, &app, verifyOwnership);
        QTimer::singleShot(0, &app, verifyOwnership);
        QTimer::singleShot(6000, &app, [] { QCoreApplication::exit(EXIT_FAILURE); });
        return app.exec();
    }
    if (clipboardImageTest) {
        QImage source(3, 2, QImage::Format_ARGB32_Premultiplied);
        source.fill(QColor(QStringLiteral("#25D366")));
        QGuiApplication::clipboard()->setImage(source);
        if (!backend.clipboardHasImage())
            return WHATSAPPGO_TEST_FAILURE();
        const auto localUrl = backend.prepareClipboardImage();
        const auto path = QUrl(localUrl).toLocalFile();
        if (path.isEmpty() || QImage(path).size() != source.size())
            return WHATSAPPGO_TEST_FAILURE();
        QGuiApplication::clipboard()->clear();
        backend.copyImage(QString(), path);
        const auto pasted = QGuiApplication::clipboard()->image().size();
        backend.discardClipboardImage(localUrl);
        if (pasted != source.size()) {
            qWarning().noquote() << QStringLiteral("copying %1 put a %2x%3 image on the clipboard, expected %4x%5")
                                        .arg(path).arg(pasted.width()).arg(pasted.height())
                                        .arg(source.width()).arg(source.height());
            return WHATSAPPGO_TEST_FAILURE();
        }
        if (QFileInfo::exists(path)) {
            qWarning().noquote() << QStringLiteral("the prepared image outlived the paste: %1").arg(path);
            return WHATSAPPGO_TEST_FAILURE();
        }

        // A client that is killed between preparing an image and sending it
        // leaves the file behind, and every Windows paste did until the
        // separator above was fixed. The next start clears them.
        QTemporaryDir leftovers;
        if (!leftovers.isValid())
            return WHATSAPPGO_TEST_FAILURE();
        const auto stale = QDir(leftovers.path()).filePath(QStringLiteral("paste-old.png"));
        const auto fresh = QDir(leftovers.path()).filePath(QStringLiteral("paste-new.png"));
        const auto keep = QDir(leftovers.path()).filePath(QStringLiteral("notes.txt"));
        for (const auto &file : {stale, fresh, keep}) {
            QFile written(file);
            if (!written.open(QIODevice::WriteOnly))
                return WHATSAPPGO_TEST_FAILURE();
            written.write("x");
        }
        RpcClient::sweepClipboardDirectory(leftovers.path(), 0);
        if (QFileInfo::exists(stale) || QFileInfo::exists(fresh))
            return WHATSAPPGO_TEST_FAILURE();
        // Only this application's own pasted images, and only when they are
        // old enough to belong to a session that is over.
        if (!QFileInfo::exists(keep))
            return WHATSAPPGO_TEST_FAILURE();
        QFile rewritten(stale);
        if (!rewritten.open(QIODevice::WriteOnly))
            return WHATSAPPGO_TEST_FAILURE();
        rewritten.write("x");
        rewritten.close();
        RpcClient::sweepClipboardDirectory(leftovers.path(), 24 * 60 * 60);
        if (!QFileInfo::exists(stale))
            return WHATSAPPGO_TEST_FAILURE();
        return EXIT_SUCCESS;
    }
    if (fileDropTest) {
        if (engine.rootObjects().isEmpty())
            return WHATSAPPGO_TEST_FAILURE();
        auto *root = engine.rootObjects().constFirst();
        auto *dropArea = root->findChild<QObject *>(QStringLiteral("fileDropArea"));
        auto *dialog = root->findChild<QObject *>(QStringLiteral("dropSendDialog"));
        if (dropArea == nullptr || dialog == nullptr)
            return WHATSAPPGO_TEST_FAILURE();
        // Dropping onto no conversation has nowhere to send, so the area stays
        // inert until a chat is open.
        if (dropArea->property("enabled").toBool())
            return WHATSAPPGO_TEST_FAILURE();
        dialog->setProperty("files", QVariantList{QStringLiteral("file:///tmp/one.png")});
        QMetaObject::invokeMethod(dialog, "open");
        QCoreApplication::processEvents();
        auto *caption = root->findChild<QObject *>(QStringLiteral("dropCaptionField"));
        if (caption == nullptr || !caption->property("visible").toBool())
            return WHATSAPPGO_TEST_FAILURE();
        // A caption belongs to one file. With several, WhatsApp asks per item
        // and this dialog does not, so it must not offer a single shared one.
        dialog->setProperty("files", QVariantList{QStringLiteral("file:///tmp/one.png"),
                                                  QStringLiteral("file:///tmp/two.png")});
        QCoreApplication::processEvents();
        if (caption->property("visible").toBool())
            return WHATSAPPGO_TEST_FAILURE();
        // With --screenshot the same run captures the dialog, so its appearance
        // can be reviewed without driving the live window.
        if (!screenshotPath.isEmpty()) {
            dialog->setProperty("files", QVariantList{QStringLiteral("file:///tmp/quarterly-report.pdf")});
            QMetaObject::invokeMethod(dialog, "open");
            auto *window = qobject_cast<QQuickWindow *>(root);
            if (window == nullptr)
                return WHATSAPPGO_TEST_FAILURE();
            int result = EXIT_FAILURE;
            QTimer::singleShot(1200, &app, [window, screenshotPath, &result] {
                result = window->grabWindow().save(screenshotPath) ? EXIT_SUCCESS : EXIT_FAILURE;
                QCoreApplication::exit(result);
            });
            app.exec();
            return result;
        }
        return EXIT_SUCCESS;
    }
    if (menuPlacementTest) {
        if (engine.rootObjects().isEmpty())
            return WHATSAPPGO_TEST_FAILURE();
        auto *root = engine.rootObjects().constFirst();
        // The window has to be on screen and laid out before anything can be
        // said about where a menu lands: an unpolished window reports its
        // controls at negative coordinates that settle later.
        if (auto *window = qobject_cast<QQuickWindow *>(root)) {
            window->show();
            QEventLoop settle;
            QTimer::singleShot(700, &settle, &QEventLoop::quit);
            settle.exec();
        }
        bool passed = true;
        const auto require = [&passed](bool condition, const QString &description) {
            if (!condition) {
                passed = false;
                qInfo().noquote() << QStringLiteral("FAIL: ") + description;
            }
        };
        struct Placement {
            const char *button;
            const char *menu;
        };
        // A menu belongs to the control that opened it: WhatsApp Web hangs one
        // under its button, lined up with the button's right edge.
        const QList<Placement> placements{
            {"sidebarMenuButton", "sidebarMenu"},
            {"accountSwitcherButton", "accountSwitcherMenu"},
            {"conversationMenuButton", "conversationMenu"},
        };
        for (const auto &placement : placements) {
            // The same control appears on more than one page - the account
            // switcher is on the pairing page too - so the button that is on
            // screen is the one to measure, and its menu is the one inside it.
            QQuickItem *button = nullptr;
            for (auto *candidate : root->findChildren<QQuickItem *>(QString::fromLatin1(placement.button))) {
                if (candidate->isVisible() && candidate->width() > 0) {
                    button = candidate;
                    break;
                }
            }
            auto *menu = button != nullptr
                ? button->findChild<QObject *>(QString::fromLatin1(placement.menu))
                : nullptr;
            if (button == nullptr) {
                // The conversation header only exists once a chat is open, so
                // its menu is measured when the page it lives on is shown.
                qInfo().noquote() << QStringLiteral("skipped: %1 is not on screen")
                                         .arg(QString::fromLatin1(placement.button));
                continue;
            }
            if (menu == nullptr) {
                qInfo().noquote() << QStringLiteral("FAIL: %1 has no menu named %2")
                                         .arg(QString::fromLatin1(placement.button))
                                         .arg(QString::fromLatin1(placement.menu));
                passed = false;
                continue;
            }
            QMetaObject::invokeMethod(menu, "open");
            QEventLoop opening;
            QTimer::singleShot(250, &opening, &QEventLoop::quit);
            opening.exec();
            auto *surface = qobject_cast<QQuickItem *>(menu->property("parent").value<QObject *>());
            if (surface == nullptr) {
                qInfo().noquote() << QStringLiteral("FAIL: %1 has no surface to open in")
                                         .arg(QString::fromLatin1(placement.menu));
                passed = false;
                continue;
            }
            const auto anchor = button->mapToItem(surface, QPointF(0, 0));
            const auto menuX = menu->property("x").toReal();
            const auto menuY = menu->property("y").toReal();
            const auto menuWidth = menu->property("width").toReal();
            const auto wantedRight = anchor.x() + button->width();
            const auto wantedTop = anchor.y() + button->height();
            qInfo().noquote() << QStringLiteral("%1: button at (%2,%3) %4x%5, menu at (%6,%7) width %8")
                                     .arg(QString::fromLatin1(placement.menu))
                                     .arg(anchor.x()).arg(anchor.y()).arg(button->width()).arg(button->height())
                                     .arg(menuX).arg(menuY).arg(menuWidth);
            require(qAbs(menuX + menuWidth - wantedRight) <= 1.0,
                    QStringLiteral("%1 ends %2 px from its button's right edge")
                        .arg(QString::fromLatin1(placement.menu)).arg(menuX + menuWidth - wantedRight));
            require(menuY >= wantedTop - 1.0 && menuY <= wantedTop + 8.0,
                    QStringLiteral("%1 opens %2 px below its button")
                        .arg(QString::fromLatin1(placement.menu)).arg(menuY - wantedTop));
            // Opened, the Chats menu shows no focus ring, as on Web; the arrow
            // keys then show one, starting at the first item.
            if (qstrcmp(placement.menu, "sidebarMenu") == 0) {
                auto *window = button->window();
                const auto ringOn = [menu](const char *name) {
                    auto *item = menu->findChild<QQuickItem *>(QString::fromLatin1(name));
                    return item != nullptr && item->property("visualFocus").toBool();
                };
                const auto press = [window](Qt::Key key) {
                    QKeyEvent down(QEvent::KeyPress, key, Qt::NoModifier);
                    QCoreApplication::sendEvent(window, &down);
                    QKeyEvent up(QEvent::KeyRelease, key, Qt::NoModifier);
                    QCoreApplication::sendEvent(window, &up);
                    QCoreApplication::processEvents();
                };
                require(!ringOn("newGroupMenuItem"), QStringLiteral("the Chats menu opens with a focus ring"));
                press(Qt::Key_Down);
                require(ringOn("newGroupMenuItem"), QStringLiteral("the first Down does not show New group"));
                press(Qt::Key_Down);
                require(ringOn("starredMessagesMenuItem"), QStringLiteral("the second Down does not reach Starred messages"));
                press(Qt::Key_Up);
                require(ringOn("newGroupMenuItem"), QStringLiteral("Up does not go back to New group"));
            }
            QMetaObject::invokeMethod(menu, "close");
            QCoreApplication::processEvents();
        }
        return passed ? EXIT_SUCCESS : EXIT_FAILURE;
    }
    if (smokeTest && screenshotPath.isEmpty()) {
        if (engine.rootObjects().isEmpty())
            return WHATSAPPGO_TEST_FAILURE();
        // A selected rail destination must have a visible circular state in
        // both themes. The previous light colors differed by a single RGB
        // step, so the control technically had a background but looked bare.
        auto *root = engine.rootObjects().constFirst();
        auto *navigationRail = root->findChild<QObject *>(QStringLiteral("navigationRail"));
        auto *selectedNavigation = root->findChild<QObject *>(QStringLiteral("navigationChatsBackground"));
        auto *chatBackgroundPattern = root->findChild<QObject *>(QStringLiteral("chatBackgroundPattern"));
        // Starred messages live in the main menu, as they do in WhatsApp Web,
        // and the destination they open has to exist alongside the entry.
        auto *starredMenuItem = root->findChild<QObject *>(QStringLiteral("starredMessagesMenuItem"));
        auto *starredDialog = root->findChild<QObject *>(QStringLiteral("starredMessagesDialog"));
        // WhatsApp Web puts an overflow menu at the right of the conversation
        // header. Only the entries with real behaviour are offered, so the
        // menu never shows a control that does nothing when clicked.
        auto *conversationMenuButton = root->findChild<QObject *>(QStringLiteral("conversationMenuButton"));
        auto *conversationMenu = root->findChild<QObject *>(QStringLiteral("conversationMenu"));
        // The app menu gained the PWA's own first entries; both need the
        // destination they open to exist alongside them.
        const QStringList appMenuItems{
            QStringLiteral("newGroupMenuItem"),
            QStringLiteral("newGroupDialog"),
            QStringLiteral("newGroupNameField"),
            QStringLiteral("newGroupCreateAction"),
            QStringLiteral("markAllReadMenuItem"),
            QStringLiteral("newChatPane"),
            QStringLiteral("fileDropArea"),
            QStringLiteral("fileDropOverlay"),
            QStringLiteral("dropSendDialog"),
            QStringLiteral("dropSendAction"),
            QStringLiteral("newListDialog"),
            QStringLiteral("newListNameField"),
            QStringLiteral("newListCreateAction"),
            QStringLiteral("filterAddButton"),
            QStringLiteral("selectChatsMenuItem"),
            QStringLiteral("chatSelectionBar"),
            QStringLiteral("chatSelectionCancelButton"),
            QStringLiteral("chatSelectionArchiveButton"),
            QStringLiteral("messageSelectionBar"),
            QStringLiteral("messageSelectionCountLabel"),
            QStringLiteral("messageSelectionStarButton"),
            QStringLiteral("messageSelectionDeleteButton"),
            QStringLiteral("conversationSelectItem"),
            QStringLiteral("conversationBlockItem"),
            QStringLiteral("conversationDeleteItem"),
            QStringLiteral("conversationDeleteDialog"),
            QStringLiteral("pairingAccountSwitcher"),
            QStringLiteral("pairingBackButton"),
            QStringLiteral("navigationUpdateDot"),
            QStringLiteral("navigationProfilePhoto"),
            QStringLiteral("logoutMenuItem"),
            QStringLiteral("settingsRow_reportProblem"),
            QStringLiteral("settingsRow_gifSearch"),
            QStringLiteral("settingsRow_addAccount"),
            QStringLiteral("settingsRow_reconnect"),
            QStringLiteral("navigationMediaButton"),
            QStringLiteral("mediaLibraryPane"),
            QStringLiteral("mediaLibraryList"),
        };
        // Nothing has been switched away from in a fresh window, so the linking
        // screen's back arrow must stay hidden rather than offering a profile
        // that was never open.
        auto *pairingBack = root->findChild<QObject *>(QStringLiteral("pairingBackButton"));
        if (pairingBack != nullptr && pairingBack->property("visible").toBool())
            return WHATSAPPGO_TEST_FAILURE();
        // The row menu's entries live in a delegate, so they only exist once
        // the list has chats; the smoke run has none and cannot assert them.
        // Settings and contact information build their pages when first shown;
        // every destination is asked for here, so have them built.
        if (auto *settings = root->findChild<QObject *>(QStringLiteral("settingsPane")))
            settings->setProperty("pagesWanted", true);
        if (auto *contactInfo = root->findChild<QObject *>(QStringLiteral("contactInfoDrawer")))
            contactInfo->setProperty("pageWanted", true);
        QCoreApplication::processEvents();
        for (const auto &name : appMenuItems) {
            if (root->findChild<QObject *>(name) == nullptr) {
                qInfo().noquote() << QStringLiteral("FAIL: no %1").arg(name);
                return WHATSAPPGO_TEST_FAILURE();
            }
        }
        // WhatsApp Web's rail, header and Chats menu carry none of WhatsAppGo's
        // own controls; those moved to Settings > WhatsAppGo and Help.
        const QStringList movedToSettings{
            QStringLiteral("navigationUpdateButton"), QStringLiteral("navigationThemeButton"),
            QStringLiteral("appSettingsButton"), QStringLiteral("bugReportButton"),
            QStringLiteral("appSettingsMenuItem"), QStringLiteral("bugReportMenuItem"),
            QStringLiteral("saveAccountFileMenuItem"), QStringLiteral("appearanceMenu"),
            QStringLiteral("joinGroupMenuItem"),
        };
        for (const auto &name : movedToSettings) {
            if (root->findChild<QObject *>(name) != nullptr) {
                qInfo().noquote() << QStringLiteral("FAIL: %1 is still on the main screen").arg(name);
                return WHATSAPPGO_TEST_FAILURE();
            }
        }
        // One account has nothing to switch to, so Web shows no switcher.
        for (auto *switcher : root->findChildren<QQuickItem *>(QStringLiteral("accountSwitcherButton"))) {
            if (backend.profiles().size() <= 1 && switcher->isVisible()) {
                qInfo().noquote() << QStringLiteral("FAIL: the account switcher shows with one account");
                return WHATSAPPGO_TEST_FAILURE();
            }
        }
        const QStringList conversationMenuItems{
            QStringLiteral("conversationContactInfoItem"),
            QStringLiteral("conversationSearchItem"),
            QStringLiteral("conversationMuteItem"),
            QStringLiteral("conversationCloseItem"),
        };
        for (const auto &name : conversationMenuItems) {
            if (root->findChild<QObject *>(name) == nullptr)
                return WHATSAPPGO_TEST_FAILURE();
        }
        // WhatsApp Web's chat menu: the chat's own entries, then below a
        // divider the ones that end or empty it, none of them red.
        if (auto *menu = root->findChild<QObject *>(QStringLiteral("conversationMenu"))) {
            const QStringList webOrder{
                QStringLiteral("conversationContactInfoItem"), QStringLiteral("conversationSearchItem"),
                QStringLiteral("conversationSelectItem"), QStringLiteral("conversationScheduleItem"),
                QStringLiteral("conversationMuteItem"), QStringLiteral("conversationUnfollowItem"),
                QStringLiteral("conversationDisappearingItem"), QStringLiteral("conversationFavoriteItem"),
                QStringLiteral("conversationAddToListItem"), QStringLiteral("conversationExportItem"),
                QStringLiteral("conversationCloseItem"), QStringLiteral("conversationBlockItem"),
                QStringLiteral("conversationClearItem"), QStringLiteral("conversationDeleteItem"),
            };
            QStringList shown;
            for (auto *item : menu->findChildren<QQuickItem *>()) {
                const auto name = item->objectName();
                if (name.startsWith(QStringLiteral("conversation")) && name.endsWith(QStringLiteral("Item")))
                    shown << name;
            }
            if (shown != webOrder) {
                qInfo().noquote() << QStringLiteral("FAIL: chat menu order %1").arg(shown.join(QLatin1Char(',')));
                return WHATSAPPGO_TEST_FAILURE();
            }
            // The divider is a line across the menu, not a zero-sized item:
            // the menu's Column ignores Layout sizes.
            auto *divider = menu->findChild<QQuickItem *>(QStringLiteral("conversationMenuDivider"));
            if (!divider || divider->height() != 9 || divider->childItems().isEmpty()
                || divider->childItems().constFirst()->height() != 1
                || divider->childItems().constFirst()->width() != divider->width() - 16
                || divider->width() < 100) {
                qInfo().noquote() << QStringLiteral("FAIL: the chat menu's divider is not a 1 px line across it");
                return WHATSAPPGO_TEST_FAILURE();
            }
            for (const auto &name : {QStringLiteral("conversationBlockItem"), QStringLiteral("conversationClearItem"),
                                     QStringLiteral("conversationDeleteItem")}) {
                if (menu->findChild<QObject *>(name)->property("destructive").toBool()) {
                    qInfo().noquote() << QStringLiteral("FAIL: %1 is red; Web's is not").arg(name);
                    return WHATSAPPGO_TEST_FAILURE();
                }
            }
        } else {
            return WHATSAPPGO_TEST_FAILURE();
        }
        // The PWA rail runs on a 44 px pitch: a 10 px inset, 40 px actions and
        // 4 px gaps. Pinning the three values keeps the rhythm from drifting
        // back to the 46 px pitch that pushed every action out of alignment.
        auto *navigationRailColumn = root->findChild<QObject *>(QStringLiteral("navigationRailColumn"));
        if (!navigationRail || !selectedNavigation || !chatBackgroundPattern
            || !starredMenuItem || !starredDialog
            || !conversationMenuButton || !conversationMenu || !navigationRailColumn)
            return WHATSAPPGO_TEST_FAILURE();
        if (navigationRailColumn->property("anchors").value<QObject *>()->property("topMargin").toReal() != 10
            || navigationRailColumn->property("anchors").value<QObject *>()->property("bottomMargin").toReal() != 10
            || navigationRailColumn->property("spacing").toReal() != 4)
            return WHATSAPPGO_TEST_FAILURE();
        const auto railColor = navigationRail->property("color").value<QColor>();
        const auto selectedColor = selectedNavigation->property("color").value<QColor>();
        const auto patternOpacity = chatBackgroundPattern->property("opacity").toReal();
        const auto requestedTheme = parser.value(themeOption);
        const bool patternToneMatches = requestedTheme == QStringLiteral("light")
            ? qAbs(patternOpacity - 0.12) < 0.001
            : requestedTheme != QStringLiteral("dark") || qAbs(patternOpacity - 0.10) < 0.001;
        return qAbs(railColor.lightness() - selectedColor.lightness()) >= 10
                && patternToneMatches
            ? EXIT_SUCCESS : EXIT_FAILURE;
    }
    if (!screenshotPath.isEmpty()) {
        QTimer::singleShot(1000, &app, [&engine, &backend, openDialogName, screenshotSearchQuery, screenshotRemoveAccount] {
            // A screenshot of a dialog needs the dialog on screen; opening it by
            // name keeps that out of the shipping UI.
            if (engine.rootObjects().isEmpty())
                return;
            // The same reasoning covers the sidebar results, which otherwise
            // need a keystroke nobody can send to a screenshot run.
            if (!screenshotSearchQuery.isEmpty()) {
                auto *field = engine.rootObjects().constFirst()->findChild<QObject *>(QStringLiteral("chatSearchField"));
                if (field != nullptr)
                    field->setProperty("text", screenshotSearchQuery);
                backend.searchChats(screenshotSearchQuery);
            }
            if (openDialogName.isEmpty())
                return;
            auto *dialog = engine.rootObjects().constFirst()->findChild<QObject *>(openDialogName);
            if (dialog != nullptr)
                QMetaObject::invokeMethod(dialog, "open");
        });
        // The in-conversation panel needs a chat open and the daemon's answer,
        // neither of which a screenshot run can click its way to.
        if (!screenshotConversationSearch.isEmpty()) {
            QTimer::singleShot(3500, &app, [&engine, screenshotConversationSearch] {
                if (engine.rootObjects().isEmpty())
                    return;
                auto *root = engine.rootObjects().constFirst();
                QMetaObject::invokeMethod(root, "openConversationSearch");
                auto *panel = root->findChild<QObject *>(QStringLiteral("chatSearchPanel"));
                if (panel != nullptr)
                    QMetaObject::invokeMethod(panel, "queryEdited", Q_ARG(QString, screenshotConversationSearch));
            });
        }

        // A conversation is what most of the interface is, and a screenshot run
        // has nothing to click with. Opening one by JID is how a rendering can
        // be measured against WhatsApp Web without driving the desktop.
        if (!screenshotChat.isEmpty()) {
            QTimer::singleShot(1500, &app, [&backend, screenshotChat] {
                // A click hands over the name the list shows; without it the
                // header falls back to "Group" or the number.
                QString title;
                for (const auto &entry : backend.chats()) {
                    const auto chat = entry.toMap();
                    if (chat.value(QStringLiteral("jid")).toString() == screenshotChat)
                        title = chat.value(QStringLiteral("title")).toString();
                }
                backend.openChat(screenshotChat, title);
            });
        }

        // The removal dialog is the only way an account is deleted, so the path
        // under test is the dialog's own, not the client call alone. It waits
        // for the account's own daemon to be up, which is the state the
        // teardown has to survive.
        if (!screenshotRemoveAccount.isEmpty()) {
            QTimer::singleShot(4000, &app, [&engine, screenshotRemoveAccount] {
                if (engine.rootObjects().isEmpty())
                    return;
                auto *dialog = engine.rootObjects().constFirst()->findChild<QObject *>(QStringLiteral("removeAccountDialog"));
                if (dialog == nullptr)
                    return;
                dialog->setProperty("profile", screenshotRemoveAccount);
                QMetaObject::invokeMethod(dialog, "open");
                QMetaObject::invokeMethod(dialog, "accept");
            });
        }

        // A search has three round trips to make before there is anything to
        // photograph, which the dialog case does not.
        const int grabDelay = !screenshotRemoveAccount.isEmpty() ? 8000
            : !screenshotConversationSearch.isEmpty() ? 7000
            : !screenshotChat.isEmpty() ? 6000
            : (screenshotSearchQuery.isEmpty() ? 1800 : 5000);
        QTimer::singleShot(grabDelay, &app, [&engine, screenshotPath] {
            if (engine.rootObjects().isEmpty()) {
                QCoreApplication::exit(EXIT_FAILURE);
                return;
            }
            auto *window = qobject_cast<QQuickWindow *>(engine.rootObjects().constFirst());
            if (window == nullptr || !window->grabWindow().save(screenshotPath)) {
                QCoreApplication::exit(EXIT_FAILURE);
                return;
            }
            QCoreApplication::exit(EXIT_SUCCESS);
        });
    }
    QObject::connect(&instanceServer, &QLocalServer::newConnection, &app, [&] {
        while (auto *socket = instanceServer.nextPendingConnection()) {
            auto activate = [socket, &backend, activateWindow] {
                const auto chat = QString::fromUtf8(socket->readLine()).trimmed();
                if (!chat.isEmpty())
                    backend.openChat(chat, chat);
                // The background service sends a chat when one of its
                // notifications is clicked; a second start sends none.
                activateWindow(chat.isEmpty() ? "WhatsAppGo was started again"
                                              : "a notification was clicked (or WhatsAppGo was started again with --chat)");
                socket->disconnectFromServer();
            };
            QObject::connect(socket, &QLocalSocket::readyRead, socket, activate);
            if (socket->bytesAvailable() > 0)
                activate();
        }
    });
    return app.exec();
}
