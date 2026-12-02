#include "rpcclient.h"

#include "TestSupport.h"
#include <QCoreApplication>
#include <QDir>
#include <QElapsedTimer>
#include <QHash>
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QLocalServer>
#include <QLocalSocket>
#include <QTemporaryDir>
#include <QTimer>

int main(int argc, char **argv)
{
    QCoreApplication app(argc, argv);
    QTemporaryDir runtime(shortTempTemplate(QStringLiteral("wag-chats")));
    if (!runtime.isValid())
        return testFatal("could not create a temporary runtime directory");
    qputenv("XDG_RUNTIME_DIR", runtime.path().toUtf8());
    qputenv("XDG_CONFIG_HOME", QDir(runtime.path()).filePath(QStringLiteral("config")).toUtf8());
    qputenv("WHATSAPPGO_DISABLE_PROFILE_MONITORS", "1");
    const auto socketDir = QDir(runtime.path()).filePath(QStringLiteral("whatsappgo"));
    if (!QDir().mkpath(socketDir))
        return testFatal("could not create the socket directory", socketDir);

    QLocalServer server;
    const auto socketPath = RpcClient::socketPathForProfile(QStringLiteral("chatlist"));
    if (!server.listen(socketPath))
        return testFatal("could not listen on the socket", socketPath + QStringLiteral(": ") + server.errorString());

    int chatListRequests = 0;
    int avatarRequests = 0;
    QByteArray input;
    QObject::connect(&server, &QLocalServer::newConnection, &app, [&] {
        auto *socket = server.nextPendingConnection();
        QObject::connect(socket, &QLocalSocket::readyRead, socket, [&, socket] {
            input += socket->readAll();
            while (true) {
                const auto newline = input.indexOf('\n');
                if (newline < 0)
                    break;
                const auto request = QJsonDocument::fromJson(input.left(newline)).object();
                input.remove(0, newline + 1);
                const auto method = request.value(QStringLiteral("method")).toString();
                const auto params = request.value(QStringLiteral("params")).toObject();
                // A picture that cannot be fetched, and a group that cannot be
                // created: the first is work the window started on its own,
                // the second is something the reader asked for.
                if (method == QStringLiteral("chat.avatar")
                        && params.value(QStringLiteral("chat_jid")).toString() == QStringLiteral("ghost@lid")) {
                    socket->write(QJsonDocument(QJsonObject{
                        {QStringLiteral("version"), 1},
                        {QStringLiteral("id"), request.value(QStringLiteral("id"))},
                        {QStringLiteral("error"), QJsonObject{
                            {QStringLiteral("message"), QStringLiteral("lookup pps.whatsapp.net: i/o timeout")}}},
                    }).toJson(QJsonDocument::Compact) + '\n');
                    continue;
                }
                if (method == QStringLiteral("group.create")) {
                    socket->write(QJsonDocument(QJsonObject{
                        {QStringLiteral("version"), 1},
                        {QStringLiteral("id"), request.value(QStringLiteral("id"))},
                        {QStringLiteral("error"), QJsonObject{
                            {QStringLiteral("message"), QStringLiteral("group could not be created")}}},
                    }).toJson(QJsonDocument::Compact) + '\n');
                    continue;
                }
                QJsonValue result = QJsonObject{};
                if (method == QStringLiteral("status.get")) {
                    result = QJsonObject{{QStringLiteral("state"), QStringLiteral("connected")},
                                         {QStringLiteral("connected"), true},
                                         {QStringLiteral("logged_in"), true}};
                } else if (method == QStringLiteral("chats.list")) {
                    if (!params.value(QStringLiteral("archived")).toBool()) {
                        ++chatListRequests;
                        result = QJsonArray{
                            QJsonObject{{QStringLiteral("jid"), QStringLiteral("alice@lid")},
                                        {QStringLiteral("title"), QStringLiteral("Alice")}},
                            QJsonObject{{QStringLiteral("jid"), QStringLiteral("bob@lid")},
                                        {QStringLiteral("title"), QStringLiteral("Bob")}},
                        };
                    } else {
                        result = QJsonArray{};
                    }
                } else if (method == QStringLiteral("chat.avatar")) {
                    ++avatarRequests;
                    const auto path = QStringLiteral("/tmp/alice-refreshed.png");
                    socket->write(QJsonDocument(QJsonObject{
                        {QStringLiteral("version"), 1},
                        {QStringLiteral("event"), QStringLiteral("chat.updated")},
                        {QStringLiteral("data"), QJsonObject{
                            {QStringLiteral("jid"), QStringLiteral("alice@lid")},
                            {QStringLiteral("avatar_path"), path},
                        }},
                    }).toJson(QJsonDocument::Compact) + '\n');
                    result = QJsonObject{{QStringLiteral("path"), path}};
                }
                socket->write(QJsonDocument(QJsonObject{
                    {QStringLiteral("version"), 1},
                    {QStringLiteral("id"), request.value(QStringLiteral("id"))},
                    {QStringLiteral("result"), result},
                }).toJson(QJsonDocument::Compact) + '\n');
            }
        });
    });

    RpcClient client(QStringLiteral("chatlist"), QString{});
    auto *model = qobject_cast<ChatListModel *>(client.chatListModel());
    if (model == nullptr)
        return testFatal("the client did not expose a chat list model");
    int resets = 0;
    QObject::connect(model, &QAbstractItemModel::modelReset, &app, [&resets] { ++resets; });

    QStringList reportedErrors;
    QObject::connect(&client, &RpcClient::errorOccurred, &app,
                     [&](const QString &message) { reportedErrors.append(message); });
    QHash<QString, QStringList> fetched;
    QObject::connect(&client, &RpcClient::chatAvatarFetched, &app,
                     [&](const QString &jid, const QString &path, const QString &error) {
                         fetched.insert(jid, {path, error});
                     });
    bool avatarRequested = false;
    bool avatarApplied = false;
    QTimer poll;
    poll.setInterval(10);
    QObject::connect(&poll, &QTimer::timeout, &app, [&] {
        if (!avatarRequested && model->count() == 2) {
            avatarRequested = true;
            client.refreshChatAvatar(QStringLiteral("alice@lid"));
            return;
        }
        if (avatarRequested && model->count() == 2
            && model->at(0).value(QStringLiteral("avatar_path")).toString()
                == QStringLiteral("/tmp/alice-refreshed.png")) {
            avatarApplied = true;
            QTimer::singleShot(100, &app, &QCoreApplication::quit);
            poll.stop();
        }
    });
    poll.start();
    QTimer::singleShot(3000, &app, &QCoreApplication::quit);
    app.exec();

    // A picture the window went and fetched by itself failed. That belongs in
    // the caller, not across the bottom of the conversation.
    // A slow CI runner answers later than any fixed pause, so each answer
    // is waited for, up to five seconds.
    const auto waitUntil = [&app](const auto &done) {
        QElapsedTimer waited;
        waited.start();
        while (!done() && waited.elapsed() < 5000)
            app.processEvents(QEventLoop::AllEvents, 20);
    };
    client.refreshChatAvatar(QStringLiteral("ghost@lid"));
    waitUntil([&] { return fetched.contains(QStringLiteral("ghost@lid")); });
    if (!reportedErrors.isEmpty())
        return testFatal("a background picture fetch interrupted the reader", reportedErrors.join(QStringLiteral("; ")));
    // The viewer is told how each fetch ended, the failures included.
    if (fetched.value(QStringLiteral("alice@lid")) != QStringList{QStringLiteral("/tmp/alice-refreshed.png"), QString()})
        return testFatal("a fetched picture was not reported", fetched.value(QStringLiteral("alice@lid")).join(QLatin1Char('|')));
    if (!fetched.contains(QStringLiteral("ghost@lid")) || fetched.value(QStringLiteral("ghost@lid")).value(1).isEmpty())
        return testFatal("a failed picture fetch was not reported with its reason");

    // A row scrolling back into view inside the cooldown asks nothing; the
    // reader opening the picture does.
    if (client.refreshChatAvatar(QStringLiteral("alice@lid")))
        return testFatal("a refresh inside the cooldown was sent");
    if (!client.refreshChatAvatar(QStringLiteral("alice@lid"), true))
        return testFatal("a picture the reader asked for was not fetched");
    fetched.remove(QStringLiteral("alice@lid"));
    waitUntil([&] { return fetched.contains(QStringLiteral("alice@lid")); });
    if (!fetched.contains(QStringLiteral("alice@lid")))
        return testFatal("the picture the reader asked for never reported back");

    // Something the reader asked for still says when it fails.
    client.createGroup(QStringLiteral("Test group"), {QStringLiteral("alice@lid")});
    QTimer::singleShot(300, &app, &QCoreApplication::quit);
    app.exec();
    if (reportedErrors.isEmpty())
        return testFatal("a failure the reader asked for was swallowed");

    return avatarApplied && avatarRequests == 2 && chatListRequests == 1 && resets == 0
        ? EXIT_SUCCESS : EXIT_FAILURE;
}
