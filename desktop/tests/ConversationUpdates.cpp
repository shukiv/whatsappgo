#include "rpcclient.h"

#include "TestSupport.h"
#include <QCoreApplication>
#include <QDir>
#include <QColor>
#include <QElapsedTimer>
#include <QImage>
#include <QEventLoop>
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QLocalServer>
#include <QLocalSocket>
#include <QPointer>
#include <QTemporaryDir>
#include <QTimer>
#include <QUrl>

#include <functional>

namespace {

bool waitFor(const std::function<bool()> &done, int timeoutMs = 3000)
{
    QElapsedTimer clock;
    clock.start();
    while (!done() && clock.elapsed() < timeoutMs)
        QCoreApplication::processEvents(QEventLoop::WaitForMoreEvents, 20);
    return done();
}

void settle(int ms = 120)
{
    QElapsedTimer clock;
    clock.start();
    while (clock.elapsed() < ms)
        QCoreApplication::processEvents(QEventLoop::AllEvents, 20);
}

QJsonObject message(const QString &id, const QString &chat, qint64 timestamp, bool fromMe = false)
{
    return QJsonObject{
        {QStringLiteral("id"), id},
        {QStringLiteral("chat_jid"), chat},
        {QStringLiteral("sender_jid"), fromMe ? QStringLiteral("me@lid") : chat},
        {QStringLiteral("timestamp"), timestamp},
        {QStringLiteral("kind"), QStringLiteral("text")},
        {QStringLiteral("body"), QStringLiteral("body ") + id},
        {QStringLiteral("from_me"), fromMe},
        {QStringLiteral("status"), QStringLiteral("received")},
    };
}

}

// What a conversation does with answers that arrive late, with a daemon that
// goes away mid-request, and with the small changes - a reaction, a star, a new
// message - that must not cost the reader their place.
int testPrivacySettings();

int main(int argc, char **argv)
{
    QCoreApplication app(argc, argv);
    if (app.arguments().contains(QStringLiteral("--privacy-settings")))
        return testPrivacySettings();
    QTemporaryDir runtime(shortTempTemplate(QStringLiteral("wag-convo")));
    if (!runtime.isValid())
        return testFatal("could not create a temporary runtime directory");
    qputenv("XDG_RUNTIME_DIR", runtime.path().toUtf8());
    qputenv("XDG_CONFIG_HOME", QDir(runtime.path()).filePath(QStringLiteral("config")).toUtf8());
    qputenv("WHATSAPPGO_DISABLE_PROFILE_MONITORS", "1");
    const auto socketDir = QDir(runtime.path()).filePath(QStringLiteral("whatsappgo"));
    if (!QDir().mkpath(socketDir))
        return testFatal("could not create the socket directory", socketDir);

    QLocalServer server;
    const auto socketPath = RpcClient::socketPathForProfile(QStringLiteral("convo"));
    if (!server.listen(socketPath))
        return testFatal("could not listen on the socket", socketPath + QStringLiteral(": ") + server.errorString());

    const QString alice = QStringLiteral("alice@lid");
    const QString bob = QStringLiteral("bob@lid");
    // A conversation that starts empty: what it holds is what was written since.
    const QString carol = QStringLiteral("carol@lid");
    QJsonArray carolStored;
    QList<qint64> carolBefores;

    QPointer<QLocalSocket> connection;
    QByteArray input;
    // Requests the test answers by hand, so a transfer can still be running
    // while the reader moves on.
    QHash<QString, QJsonObject> held;
    int downloadRequests = 0;
    int readRequests = 0;
    QJsonArray readIds;
    int messageGetRequests = 0;
    int listRequests = 0;
    int historyRequests = 0;
    int biggestLimit = 0;
    QList<int> chatLimits;
    int presenceRequests = 0;
    int sendRequests = 0;
    QString heldSendId;
    QList<QJsonObject> mediaSends;
    QList<QJsonObject> starredRequests;

    const auto reply = [&](const QJsonValue &id, const QJsonValue &result) {
        if (!connection)
            return;
        connection->write(QJsonDocument(QJsonObject{
            {QStringLiteral("version"), 1},
            {QStringLiteral("id"), id},
            {QStringLiteral("result"), result},
        }).toJson(QJsonDocument::Compact) + '\n');
    };

    QObject::connect(&server, &QLocalServer::newConnection, &app, [&] {
        auto *socket = server.nextPendingConnection();
        connection = socket;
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
                const auto id = request.value(QStringLiteral("id"));

                if (method == QStringLiteral("message.download")) {
                    ++downloadRequests;
                    // Held: the answer is delivered by the test, after the
                    // reader has opened another conversation.
                    held.insert(id.toString(), params);
                    continue;
                }
                if (method == QStringLiteral("message.send")) {
                    ++sendRequests;
                    heldSendId = id.toString();
                    continue;
                }
                if (method == QStringLiteral("history.request")) {
                    // Refused the way the daemon refuses a page it is already
                    // fetching for somebody else.
                    ++historyRequests;
                    if (params.value(QStringLiteral("chat_jid")).toString() == carol) {
                        reply(id, QJsonObject{});
                        continue;
                    }
                    if (connection) {
                        connection->write(QJsonDocument(QJsonObject{
                            {QStringLiteral("version"), 1},
                            {QStringLiteral("id"), id},
                            {QStringLiteral("error"), QJsonObject{
                                {QStringLiteral("code"), QStringLiteral("invalid_request")},
                                {QStringLiteral("message"), QStringLiteral("a history page for this anchor was already requested")}}},
                        }).toJson(QJsonDocument::Compact) + '\n');
                    }
                    continue;
                }
                if (method == QStringLiteral("messages.list")
                        && params.value(QStringLiteral("chat_jid")).toString() == carol) {
                    ++listRequests;
                    const auto before = params.value(QStringLiteral("before")).toVariant().toLongLong();
                    carolBefores.append(before);
                    QJsonArray page;
                    for (const auto &stored : std::as_const(carolStored)) {
                        if (before <= 0 || stored.toObject().value(QStringLiteral("timestamp")).toVariant().toLongLong() < before)
                            page.append(stored);
                    }
                    const auto first = page.isEmpty() ? QJsonObject{} : page.first().toObject();
                    reply(id, QJsonObject{{QStringLiteral("messages"), page},
                                          {QStringLiteral("has_more"), false},
                                          {QStringLiteral("next_before"), first.value(QStringLiteral("timestamp")).toInteger(0)},
                                          {QStringLiteral("next_before_id"), first.value(QStringLiteral("id")).toString()}});
                    continue;
                }
                if (method == QStringLiteral("message.send_media"))
                    mediaSends.append(params);
                if (method == QStringLiteral("messages.starred")) {
                    starredRequests.append(request);
                    continue; // Deliver out of order to exercise scope races.
                }
                QJsonValue result = QJsonObject{};
                if (method == QStringLiteral("status.get")) {
                    result = QJsonObject{{QStringLiteral("state"), QStringLiteral("connected")},
                                         {QStringLiteral("connected"), true},
                                         {QStringLiteral("logged_in"), true}};
                } else if (method == QStringLiteral("chats.list")) {
                    const int offset = params.value(QStringLiteral("offset")).toInt();
                    // The daemon serves whatever is asked for up to 500, which
                    // is what lets a refresh return the pages already loaded.
                    int limit = params.value(QStringLiteral("limit")).toInt();
                    if (limit <= 0 || limit > 500)
                        limit = 100;
                    chatLimits.append(limit);
                    QJsonArray page;
                    // 650 conversations: three full pages of 200, then the
                    // remainder, which is more than one answer can carry.
                    for (int index = offset; index < qMin(offset + limit, 650); ++index) {
                        page.append(QJsonObject{{QStringLiteral("jid"), QStringLiteral("chat%1@lid").arg(index)},
                                                {QStringLiteral("title"), QStringLiteral("Chat %1").arg(index)},
                                                {QStringLiteral("last_message_at"), 5000 - index}});
                    }
                    result = page;
                } else if (method == QStringLiteral("messages.list")) {
                    ++listRequests;
                    const auto requested = params.value(QStringLiteral("limit")).toInt();
                    biggestLimit = qMax(biggestLimit, requested);
                    // The daemon never serves more than 200 in one page, and a
                    // request for more used to be answered with 50.
                    const int size = requested > 200 ? 50 : requested;
                    QJsonArray page;
                    const auto chat = params.value(QStringLiteral("chat_jid")).toString();
                    const auto before = params.value(QStringLiteral("before")).toVariant().toLongLong();
                    const qint64 newest = before > 0 ? before - 1 : 1099;
                    for (qint64 stamp = newest - size + 1; stamp <= newest; ++stamp) {
                        page.append(message(QStringLiteral("m%1").arg(stamp, 4, 10, QChar('0')), chat, stamp));
                    }
                    const qint64 oldest = newest - size + 1;
                    result = QJsonObject{{QStringLiteral("messages"), page},
                                         {QStringLiteral("has_more"), oldest > 100},
                                         {QStringLiteral("next_before"), oldest},
                                         {QStringLiteral("next_before_id"), QStringLiteral("m%1").arg(oldest, 4, 10, QChar('0'))}};
                } else if (method == QStringLiteral("message.get")) {
                    ++messageGetRequests;
                    auto updated = message(params.value(QStringLiteral("message_id")).toString(),
                                           params.value(QStringLiteral("chat_jid")).toString(), 1005);
                    updated.insert(QStringLiteral("reactions"), QJsonArray{QJsonObject{
                        {QStringLiteral("emoji"), QStringLiteral("👍")},
                        {QStringLiteral("sender_jid"), QStringLiteral("friend@lid")}}});
                    result = updated;
                } else if (method == QStringLiteral("contact.presence.subscribe")) {
                    ++presenceRequests;
                } else if (method == QStringLiteral("chat.read")) {
                    ++readRequests;
                    readIds = params.value(QStringLiteral("message_ids")).toArray();
                } else if (method == QStringLiteral("message.receipts")) {
                    // Answer only the message that was asked about.
                    result = params.value(QStringLiteral("message_id")).toString() == QStringLiteral("sent-1")
                            && params.value(QStringLiteral("chat_jid")).toString() == QStringLiteral("120363000000000000@g.us")
                        ? QJsonValue(QJsonArray{QJsonObject{{QStringLiteral("jid"), QStringLiteral("alice@lid")},
                                                            {QStringLiteral("delivered_at"), 2000},
                                                            {QStringLiteral("read_at"), 4000},
                                                            {QStringLiteral("played_at"), 0}}})
                        : QJsonValue(QJsonArray{});
                }
                reply(id, result);
            }
        });
    });

    RpcClient client(QStringLiteral("convo"));
    if (!waitFor([&] { return client.daemonConnected(); }))
        return testFatal("the client never connected to the stub daemon");

    // 1. A download that finishes after the reader has moved on belongs to the
    // conversation it was started in, not the one now on screen.
    client.openChat(alice, QStringLiteral("Alice"));
    if (!waitFor([&] { return client.messageList()->count() == 50; }))
        return testFatal("the first conversation never loaded");
    client.downloadMedia(QStringLiteral("m1050"));
    if (!waitFor([&] { return downloadRequests == 1 && !held.isEmpty(); }))
        return testFatal("no download was requested");
    const auto heldId = held.keys().constFirst();
    client.openChat(bob, QStringLiteral("Bob"));
    if (!waitFor([&] { return client.messageList()->count() == 50 && listRequests == 2; }))
        return testFatal("the second conversation never loaded");
    auto downloaded = message(QStringLiteral("m1050"), alice, 1050);
    downloaded.insert(QStringLiteral("kind"), QStringLiteral("image"));
    downloaded.insert(QStringLiteral("media_path"), QStringLiteral("/tmp/whatsappgo-test.jpg"));
    reply(heldId, downloaded);
    settle();
    for (int row = 0; row < client.messageList()->count(); ++row) {
        if (client.messageList()->at(row).value(QStringLiteral("chat_jid")).toString() != bob)
            return testFatal("a late download was inserted into the wrong conversation",
                             client.messageList()->at(row).value(QStringLiteral("chat_jid")).toString());
    }
    held.clear();

    // 1b. A picture the viewer waits for says when it cannot be fetched, is
    // not asked for again at once, and an answer without a file is a failure
    // too, not a picture on its way for ever.
    QStringList failedMedia;
    QObject::connect(&client, &RpcClient::mediaFailed, &app,
                     [&](const QString &failedId, const QString &) { failedMedia.append(failedId); });
    if (!client.ensureMedia(QStringLiteral("m1049")))
        return testFatal("a picture the viewer needs was not asked for");
    if (!waitFor([&] { return !held.isEmpty(); }))
        return testFatal("the picture was never asked of the daemon");
    connection->write(QJsonDocument(QJsonObject{
        {QStringLiteral("version"), 1},
        {QStringLiteral("id"), held.keys().constFirst()},
        {QStringLiteral("error"), QJsonObject{{QStringLiteral("message"), QStringLiteral("media expired")}}},
    }).toJson(QJsonDocument::Compact) + '\n');
    held.clear();
    if (!waitFor([&] { return failedMedia.count(QStringLiteral("m1049")) == 1; }))
        return testFatal("a failed picture download was not reported");
    if (client.ensureMedia(QStringLiteral("m1049")))
        return testFatal("a failed picture was asked for again at once");
    settle(2100);
    if (!client.ensureMedia(QStringLiteral("m1049")))
        return testFatal("a failed picture could not be asked for again after the backoff");
    if (!waitFor([&] { return !held.isEmpty(); }))
        return testFatal("the second attempt never reached the daemon");
    reply(held.keys().constFirst(), message(QStringLiteral("m1049"), bob, 1049));
    held.clear();
    if (!waitFor([&] { return failedMedia.count(QStringLiteral("m1049")) == 2; }))
        return testFatal("an answer without a file was not reported as a failure");

    // 2. A reaction updates one message and leaves every loaded page alone.
    const int before = client.messageList()->count();
    connection->write(QJsonDocument(QJsonObject{
        {QStringLiteral("version"), 1},
        {QStringLiteral("event"), QStringLiteral("message.reaction")},
        {QStringLiteral("data"), QJsonObject{{QStringLiteral("chat_jid"), bob},
                                             {QStringLiteral("message_id"), QStringLiteral("m1050")}}},
    }).toJson(QJsonDocument::Compact) + '\n');
    if (!waitFor([&] { return messageGetRequests == 1; }))
        return testFatal("a reaction did not ask for the message it changed");
    settle();
    if (client.messageList()->count() != before)
        return testFatal("a reaction threw away loaded history",
                         QStringLiteral("%1 -> %2").arg(before).arg(client.messageList()->count()));
    if (client.messageList()->byId(QStringLiteral("m1050")).value(QStringLiteral("reactions")).toList().isEmpty())
        return testFatal("the reaction never reached the message");

    // 3. A star lands on the message it was asked for.
    connection->write(QJsonDocument(QJsonObject{
        {QStringLiteral("version"), 1},
        {QStringLiteral("event"), QStringLiteral("message.starred")},
        {QStringLiteral("data"), QJsonObject{{QStringLiteral("chat_jid"), bob},
                                             {QStringLiteral("message_id"), QStringLiteral("m1050")},
                                             {QStringLiteral("starred"), true}}},
    }).toJson(QJsonDocument::Compact) + '\n');
    settle();
    if (!client.messageList()->byId(QStringLiteral("m1050")).value(QStringLiteral("starred")).toBool())
        return testFatal("the star did not reach the message it was meant for");
    if (client.messageList()->byId(QStringLiteral("m1090")).value(QStringLiteral("starred")).toBool())
        return testFatal("the star landed on another message as well");

    // "Delete for me", from here or the phone, takes just that message out.
    const int beforeDelete = client.messageList()->count();
    connection->write(QJsonDocument(QJsonObject{
        {QStringLiteral("version"), 1},
        {QStringLiteral("event"), QStringLiteral("message.deleted")},
        {QStringLiteral("data"), QJsonObject{{QStringLiteral("chat_jid"), bob},
                                             {QStringLiteral("message_id"), QStringLiteral("m1090")}}},
    }).toJson(QJsonDocument::Compact) + '\n');
    settle();
    if (!client.messageList()->byId(QStringLiteral("m1090")).isEmpty()
            || client.messageList()->count() != beforeDelete - 1
            || client.messageList()->byId(QStringLiteral("m1050")).isEmpty())
        return testFatal("a message deleted for me did not leave the open conversation alone",
                         QStringLiteral("%1 -> %2").arg(beforeDelete).arg(client.messageList()->count()));

    // A group member reading a message changes nothing on the bubble, but
    // Message info lists who read it and has to hear of every receipt, for
    // any conversation, so it can ask again.
    QString reportedChat;
    QStringList reportedIds;
    QObject::connect(&client, &RpcClient::messageReceiptReported, &client,
                     [&](const QString &chat, const QStringList &ids) { reportedChat = chat; reportedIds = ids; });
    connection->write(QJsonDocument(QJsonObject{
        {QStringLiteral("version"), 1},
        {QStringLiteral("event"), QStringLiteral("message.receipt")},
        {QStringLiteral("data"), QJsonObject{{QStringLiteral("chat_jid"), QStringLiteral("120363000000000000@g.us")},
                                             {QStringLiteral("message_ids"), QJsonArray{QStringLiteral("sent-1")}},
                                             {QStringLiteral("status"), QStringLiteral("read")},
                                             {QStringLiteral("timestamp"), 4000}}},
    }).toJson(QJsonDocument::Compact) + '\n');
    if (!waitFor([&] { return !reportedIds.isEmpty(); }))
        return testFatal("a group receipt never reached Message info");
    if (reportedChat != QStringLiteral("120363000000000000@g.us") || reportedIds != QStringList{QStringLiteral("sent-1")})
        return testFatal("Message info heard of the wrong receipt", reportedChat + QLatin1Char(' ') + reportedIds.join(QLatin1Char(',')));
    // It then asks who got how far, and the answer comes back under its token.
    QString loadedToken;
    QVariantList loadedReceipts;
    QObject::connect(&client, &RpcClient::messageReceiptsLoaded, &client,
                     [&](const QString &token, const QVariantList &receipts, const QString &) {
                         loadedToken = token;
                         loadedReceipts = receipts;
                     });
    client.loadMessageReceipts(QStringLiteral("120363000000000000@g.us"), QStringLiteral("sent-1"), QStringLiteral("receipts-7"));
    if (!waitFor([&] { return !loadedToken.isEmpty(); }))
        return testFatal("who read a group message was never answered");
    const auto firstReceipt = loadedReceipts.value(0).toMap();
    if (loadedToken != QStringLiteral("receipts-7") || loadedReceipts.size() != 1
        || firstReceipt.value(QStringLiteral("jid")).toString() != QStringLiteral("alice@lid")
        || firstReceipt.value(QStringLiteral("read_at")).toLongLong() != 4000)
        return testFatal("who read a group message came back wrong", loadedToken);

    // 4. A message that arrives while its conversation is open is acknowledged.
    readRequests = 0;
    readIds = {};
    connection->write(QJsonDocument(QJsonObject{
        {QStringLiteral("version"), 1},
        {QStringLiteral("event"), QStringLiteral("message.upsert")},
        {QStringLiteral("data"), message(QStringLiteral("live-1"), bob, 2000)},
    }).toJson(QJsonDocument::Compact) + '\n');
    if (!waitFor([&] { return readRequests > 0; }))
        return testFatal("a message the reader can see was never marked read");
    if (readIds.isEmpty() || readIds.constBegin()->toString() != QStringLiteral("live-1"))
        return testFatal("the wrong message was acknowledged");

    // A message of the reader's own needs no receipt.
    readRequests = 0;
    connection->write(QJsonDocument(QJsonObject{
        {QStringLiteral("version"), 1},
        {QStringLiteral("event"), QStringLiteral("message.upsert")},
        {QStringLiteral("data"), message(QStringLiteral("mine-1"), bob, 2001, true)},
    }).toJson(QJsonDocument::Compact) + '\n');
    settle();
    if (readRequests != 0)
        return testFatal("the reader's own message was acknowledged back to them");

    // 5. A refresh keeps the pages the reader had loaded rather than asking for
    // more than the daemon serves and being handed the smallest page instead.
    listRequests = 0;
    const int firstPage = client.messageList()->count();
    // Scroll back past one page's worth: a conversation with more than 200
    // messages loaded is what the refresh used to throw away.
    for (int page = 0; page < 5; ++page) {
        const int before = client.messageList()->count();
        client.loadOlderMessages();
        // Not always a full 50: m1049 is already on screen from 1b, and a
        // message shown once is not added a second time.
        if (!waitFor([&] { return client.messageList()->count() >= before + 49; }))
            return testFatal("an older page was never added",
                             QString::number(client.messageList()->count()));
    }
    if (client.messageList()->count() <= 200 || client.messageList()->count() <= firstPage)
        return testFatal("the conversation did not grow past one page",
                         QString::number(client.messageList()->count()));
    const int scrolledBack = client.messageList()->count();
    client.refreshOpenMessages();
    settle(300);
    if (!waitFor([&] { return client.messageList()->count() >= scrolledBack; }, 5000))
        return testFatal("refreshing the conversation lost the pages that were loaded",
                         QStringLiteral("%1 -> %2").arg(scrolledBack).arg(client.messageList()->count()));
    if (biggestLimit > 200)
        return testFatal("the daemon was asked for a page larger than it serves",
                         QString::number(biggestLimit));

    // 5b. Scrolling past the oldest message stored here asks the daemon for
    // more history. The daemon refuses a page it is already fetching, which is
    // two askers agreeing rather than anything going wrong, and it used to
    // reach the reader as a red warning laid across the conversation.
    QStringList shouted;
    QObject::connect(&client, &RpcClient::errorOccurred, &app,
                     [&shouted](const QString &text) { shouted.append(text); });
    historyRequests = 0;
    for (int attempt = 0; attempt < 60 && historyRequests == 0; ++attempt) {
        const int before = client.messageList()->count();
        client.loadOlderMessages();
        waitFor([&] { return historyRequests > 0 || client.messageList()->count() > before; }, 2000);
    }
    if (historyRequests == 0)
        return testFatal("the daemon was never asked for history beyond what is stored");
    settle(200);
    if (!shouted.isEmpty())
        return testFatal("a refused history page was shouted at the reader",
                         shouted.join(QStringLiteral(" | ")));
    QObject::disconnect(&client, &RpcClient::errorOccurred, &app, nullptr);

    // 5c. A conversation that opened empty and was then written in asks for
    // history older than what it shows. Its opening cursor was 0, so the page
    // that came back was the newest one and every message was drawn twice.
    client.openChat(carol, QStringLiteral("Carol"));
    if (!waitFor([&] { return carolBefores.size() == 1; }))
        return testFatal("the empty conversation never asked for its first page");
    settle();
    for (qint64 stamp : {3000, 3001}) {
        const auto sent = message(QStringLiteral("carol-%1").arg(stamp), carol, stamp, true);
        carolStored.append(sent);
        connection->write(QJsonDocument(QJsonObject{
            {QStringLiteral("version"), 1},
            {QStringLiteral("event"), QStringLiteral("message.upsert")},
            {QStringLiteral("data"), sent},
        }).toJson(QJsonDocument::Compact) + '\n');
    }
    if (!waitFor([&] { return client.messageList()->count() == 2; }))
        return testFatal("the sent messages never reached the empty conversation");
    historyRequests = 0;
    client.loadOlderMessages();
    if (!waitFor([&] { return historyRequests == 1; }))
        return testFatal("the empty conversation never asked the phone for history");
    settle();
    connection->write(QJsonDocument(QJsonObject{
        {QStringLiteral("version"), 1},
        {QStringLiteral("event"), QStringLiteral("history.synced")},
        {QStringLiteral("data"), QJsonObject{{QStringLiteral("chat_jids"), QJsonArray{carol}}}},
    }).toJson(QJsonDocument::Compact) + '\n');
    if (!waitFor([&] { return carolBefores.size() >= 3; }))
        return testFatal("synced history never asked for the older page");
    settle(200);
    if (carolBefores.last() != 3000)
        return testFatal("the older page was not asked for from the oldest message shown",
                         QString::number(carolBefores.last()));
    if (client.messageList()->count() != 2)
        return testFatal("synced history drew the conversation's messages twice",
                         QString::number(client.messageList()->count()));

    // 6. The sidebar asks for the conversations after its first page, and a
    // refresh keeps them: a message arriving used to scroll the reader back to
    // the first two hundred conversations, and later cut a sidebar scrolled
    // past five hundred back to five hundred, leaving the reader on nothing.
    for (int page = 0; page < 3; ++page) {
        const int listed = client.chats().size();
        client.loadMoreChats();
        if (!waitFor([&] { return client.chats().size() > listed; }))
            return testFatal("the sidebar never asked for the conversations after its first page",
                             QString::number(listed));
    }
    const int listedAfterPaging = client.chats().size();
    if (listedAfterPaging != 650)
        return testFatal("the sidebar did not page through every conversation",
                         QString::number(listedAfterPaging));
    chatLimits.clear();
    client.refreshChats();
    if (!waitFor([&] { return chatLimits.size() >= 2; }))
        return testFatal("the refresh never asked for the conversations after the first five hundred",
                         QString::number(chatLimits.size()));
    settle(300);
    if (client.chats().size() != listedAfterPaging)
        return testFatal("a refresh changed how many conversations the sidebar had loaded",
                         QStringLiteral("%1 -> %2").arg(listedAfterPaging).arg(client.chats().size()));
    for (const int limit : std::as_const(chatLimits)) {
        if (limit > 500)
            return testFatal("the refresh asked for more than one answer carries", QString::number(limit));
    }

    // 7. Coming back finds the conversation again by itself: anything that
    // arrived while the connection was down is missing until it does, and the
    // presence subscription went with the socket.
    listRequests = 0;
    presenceRequests = 0;
    connection->abort();
    if (!waitFor([&] { return !client.daemonConnected(); }))
        return testFatal("the client did not notice the connection dropping");
    if (!waitFor([&] { return client.daemonConnected(); }, 10000))
        return testFatal("the client never reconnected");
    if (!waitFor([&] { return listRequests > 0; }, 5000))
        return testFatal("reconnecting left the open conversation as it was");
    if (presenceRequests == 0)
        return testFatal("the presence subscription was not renewed after reconnecting");

    // Attachment intent survives the desktop RPC boundary. These are fixture
    // URLs; the stub never opens files or sends anything to WhatsApp.
    const auto photoUrl = QUrl::fromLocalFile(QDir(runtime.path()).filePath(QStringLiteral("photo.jpg"))).toString();
    client.sendFile(photoUrl, QStringLiteral("original"), QStringLiteral("quoted"), true);
    if (!waitFor([&] { return mediaSends.size() == 1 && !client.busy(); }))
        return testFatal("the document send never reached the stub");
    if (!mediaSends.last().value(QStringLiteral("document")).toBool()
            || mediaSends.last().value(QStringLiteral("reply_to")).toString() != QStringLiteral("quoted"))
        return testFatal("the desktop discarded document or reply intent");
    client.sendFile(photoUrl);
    if (!waitFor([&] { return mediaSends.size() == 2 && !client.busy(); }))
        return testFatal("the normal photo send never reached the stub");
    if (mediaSends.last().value(QStringLiteral("document")).toBool())
        return testFatal("a normal photo was forced to a document");

    // A recorder callback supplies its captured recipient even when the
    // selected chat has changed; a callback from another profile is refused.
    client.sendVoice(photoUrl, alice, client.profile(), QStringLiteral("voice-reply"));
    if (!waitFor([&] { return mediaSends.size() == 3 && !client.busy(); }))
        return testFatal("the voice callback never reached the stub");
    if (mediaSends.last().value(QStringLiteral("chat_jid")).toString() != alice
            || !mediaSends.last().value(QStringLiteral("voice")).toBool()
            || mediaSends.last().value(QStringLiteral("reply_to")).toString() != QStringLiteral("voice-reply"))
        return testFatal("voice completion used the current chat instead of its recorded recipient");
    client.sendVoice(photoUrl, alice, QStringLiteral("another-account"));
    settle();
    if (mediaSends.size() != 3 || client.busy())
        return testFatal("a voice callback crossed accounts");

    client.loadStarredMessages();
    client.loadStarredMessages(alice);
    if (!waitFor([&] { return starredRequests.size() == 2; }))
        return testFatal("the starred-message requests never arrived");
    if (!starredRequests[0].value(QStringLiteral("params")).toObject().value(QStringLiteral("chat_jid")).toString().isEmpty()
            || starredRequests[1].value(QStringLiteral("params")).toObject().value(QStringLiteral("chat_jid")).toString() != alice)
        return testFatal("global and contact stars used the same scope");
    reply(starredRequests[1].value(QStringLiteral("id")), QJsonObject{
        {QStringLiteral("items"), QJsonArray{message(QStringLiteral("alice-star"), alice, 1)}}});
    if (!waitFor([&] { return !client.starredMessagesLoading() && client.starredMessages().size() == 1; }))
        return testFatal("contact stars never loaded");
    reply(starredRequests[0].value(QStringLiteral("id")), QJsonObject{
        {QStringLiteral("items"), QJsonArray{message(QStringLiteral("bob-star"), bob, 2)}}});
    settle();
    if (client.starredMessages().first().toMap().value(QStringLiteral("chat_jid")).toString() != alice)
        return testFatal("a late global answer replaced the contact's stars");

    // Completion carries the original identity, not whichever chat is selected
    // when the daemon eventually acknowledges the send.
    QVariantMap completedSend;
    QObject::connect(&client, &RpcClient::textSendFinished, &client,
        [&](const QString &profile, const QString &chat, const QString &text, const QString &quote, bool success) {
            completedSend = {{"profile", profile}, {"chat", chat}, {"text", text}, {"quote", quote}, {"success", success}};
        });
    const auto sentChat = client.selectedChat().value(QStringLiteral("jid")).toString();
    client.sendMessage(QStringLiteral("late acknowledgement"), QStringLiteral("original-reply"));
    if (!waitFor([&] { return sendRequests == 1 && client.busy(); }))
        return testFatal("the held send never reached the daemon");
    client.openChat(sentChat == alice ? bob : alice, QStringLiteral("Other chat"));
    reply(heldSendId, QJsonObject{});
    if (!waitFor([&] { return completedSend.value("success").toBool(); })
            || completedSend.value("chat").toString() != sentChat
            || completedSend.value("profile").toString() != client.profile()
            || completedSend.value("text").toString() != QStringLiteral("late acknowledgement")
            || completedSend.value("quote").toString() != QStringLiteral("original-reply"))
        return testFatal("the send acknowledgement lost its original draft identity");

    // 8. A send whose daemon disappears mid-request leaves the composer usable.
    client.sendMessage(QStringLiteral("hello"), QString());
    if (!waitFor([&] { return sendRequests == 2 && client.busy(); }))
        return testFatal("the send never reached the daemon");
    server.close();
    if (connection)
        connection->disconnectFromServer();
    if (!waitFor([&] { return !client.daemonConnected(); }))
        return testFatal("the client did not notice the daemon leaving");
    settle();
    if (client.busy())
        return testFatal("sending stayed disabled after the daemon disconnected");

    // 9. A photo turned in the preview is sent turned. The preview only
    // rotated what was on screen, so the picture arrived the way the camera
    // wrote it and the turning was lost.
    QImage upright(8, 4, QImage::Format_ARGB32);
    upright.fill(Qt::white);
    upright.setPixelColor(0, 0, QColor(Qt::red));
    const auto uprightPath = QDir(runtime.path()).filePath(QStringLiteral("upright.png"));
    if (!upright.save(uprightPath, "PNG"))
        return testFatal("could not write the picture to turn", uprightPath);
    const auto uprightUrl = QUrl::fromLocalFile(uprightPath).toString();
    if (client.rotatedImage(uprightUrl, 0) != uprightUrl)
        return testFatal("a picture nobody turned was copied anyway");
    const auto turnedUrl = client.rotatedImage(uprightUrl, 90);
    if (turnedUrl == uprightUrl)
        return testFatal("a picture turned in the preview was sent as it was");
    const QImage turned(QUrl(turnedUrl).toLocalFile());
    if (turned.width() != upright.height() || turned.height() != upright.width())
        return testFatal("the turned picture kept its old shape",
                         QStringLiteral("%1x%2").arg(turned.width()).arg(turned.height()));
    if (turned.pixelColor(turned.width() - 1, 0) != QColor(Qt::red))
        return testFatal("the picture was copied without being turned");

    // A request made with no daemon answers its caller too.
    client.sendClipboardImage(turnedUrl, QStringLiteral("keep caption"), QStringLiteral("keep-reply"));
    settle();
    if (!QFile::exists(QUrl(turnedUrl).toLocalFile()))
        return testFatal("failed clipboard send destroyed the image needed for retry");
    client.sendMessage(QStringLiteral("hello again"), QString());
    settle();
    if (client.busy())
        return testFatal("a send refused before it left the window left the composer disabled");

    return EXIT_SUCCESS;
}
