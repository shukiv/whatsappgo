#include "messagemodel.h"

#include <QDateTime>
#include <QImageReader>

namespace {
QString messageId(const QVariantMap &message)
{
    return message.value(QStringLiteral("id")).toString();
}

QVariantMap withPreviewDimensions(QVariantMap message)
{
    if (message.value(QStringLiteral("preview_width")).toInt() > 0
        && message.value(QStringLiteral("preview_height")).toInt() > 0)
        return message;

    const auto kind = message.value(QStringLiteral("kind")).toString();
    QString previewPath;
    if (kind == QStringLiteral("image") || kind == QStringLiteral("sticker"))
        previewPath = message.value(QStringLiteral("media_path")).toString();
    if (previewPath.isEmpty()
        && (kind == QStringLiteral("image") || kind == QStringLiteral("video")
            || kind == QStringLiteral("sticker")))
        previewPath = message.value(QStringLiteral("media_thumbnail")).toString();
    if (previewPath.isEmpty())
        return message;

    QImageReader reader(previewPath);
    const auto size = reader.size();
    if (size.isValid() && !size.isEmpty()) {
        message.insert(QStringLiteral("preview_width"), size.width());
        message.insert(QStringLiteral("preview_height"), size.height());
    }
    return message;
}
}

QVariantMap nextAudioAfter(const QVariantList &messages, const QString &messageId)
{
    if (messageId.isEmpty())
        return {};
    int index = -1;
    for (int row = 0; row < messages.size(); ++row) {
        if (messages.at(row).toMap().value(QStringLiteral("id")).toString() == messageId) {
            index = row;
            break;
        }
    }
    if (index < 0)
        return {};
    for (int row = index + 1; row < messages.size(); ++row) {
        const auto candidate = messages.at(row).toMap();
        const auto kind = candidate.value(QStringLiteral("kind")).toString();
        if (candidate.value(QStringLiteral("revoked")).toBool() || kind == QStringLiteral("system")
                || kind == QStringLiteral("timer"))
            continue;
        if (kind == QStringLiteral("audio"))
            return candidate;
        return {};
    }
    return {};
}

ChatListModel::ChatListModel(QObject *parent)
    : QAbstractListModel(parent)
{
}

int ChatListModel::rowCount(const QModelIndex &parent) const
{
    return parent.isValid() ? 0 : count();
}

QVariant ChatListModel::data(const QModelIndex &index, int role) const
{
    if (!index.isValid() || index.row() < 0 || index.row() >= count() || role != ChatRole)
        return QVariant();
    return m_chats.at(index.row());
}

QHash<int, QByteArray> ChatListModel::roleNames() const
{
    return {{ChatRole, QByteArrayLiteral("modelData")}};
}

void ChatListModel::sync(const QVariantList &chats)
{
    const int previousCount = count();
    const auto jidFor = [](const QVariant &entry) {
        return entry.toMap().value(QStringLiteral("jid")).toString();
    };

    for (int targetRow = 0; targetRow < chats.size(); ++targetRow) {
        const auto target = chats.at(targetRow).toMap();
        const auto targetJid = target.value(QStringLiteral("jid")).toString();
        int existingRow = -1;
        for (int candidate = targetRow; candidate < m_chats.size(); ++candidate) {
            if (!targetJid.isEmpty() && jidFor(m_chats.at(candidate)) == targetJid) {
                existingRow = candidate;
                break;
            }
        }

        if (existingRow < 0) {
            beginInsertRows(QModelIndex(), targetRow, targetRow);
            m_chats.insert(targetRow, target);
            endInsertRows();
        } else if (existingRow != targetRow) {
            beginMoveRows(QModelIndex(), existingRow, existingRow, QModelIndex(), targetRow);
            m_chats.move(existingRow, targetRow);
            endMoveRows();
        }

        if (m_chats.at(targetRow).toMap() != target) {
            m_chats[targetRow] = target;
            const auto changed = index(targetRow, 0);
            emit dataChanged(changed, changed, {ChatRole});
        }
    }

    if (m_chats.size() > chats.size()) {
        const int firstRemoved = static_cast<int>(chats.size());
        const int lastRemoved = count() - 1;
        beginRemoveRows(QModelIndex(), firstRemoved, lastRemoved);
        while (m_chats.size() > chats.size())
            m_chats.removeLast();
        endRemoveRows();
    }
    if (count() != previousCount)
        emit countChanged();
}

void ChatListModel::clear()
{
    if (m_chats.isEmpty())
        return;
    beginRemoveRows(QModelIndex(), 0, count() - 1);
    m_chats.clear();
    endRemoveRows();
    emit countChanged();
}

QVariantMap ChatListModel::at(int row) const
{
    if (row < 0 || row >= count())
        return {};
    return m_chats.at(row).toMap();
}

MessageListModel::MessageListModel(QObject *parent)
    : QAbstractListModel(parent)
{
}

int MessageListModel::rowCount(const QModelIndex &parent) const
{
    return parent.isValid() ? 0 : count();
}

QVariant MessageListModel::data(const QModelIndex &index, int role) const
{
    if (!index.isValid() || index.row() < 0 || index.row() >= count() || role != MessageRole)
        return QVariant();
    auto message = m_messages.at(count() - 1 - index.row()).toMap();
    if (!m_firstUnreadId.isEmpty() && messageId(message) == m_firstUnreadId)
        message.insert(QStringLiteral("unread_separator_count"), m_unreadCount);
    return message;
}

QHash<int, QByteArray> MessageListModel::roleNames() const
{
    // The single role is named so that delegates keep receiving the message as
    // "modelData", exactly as they did with the previous list property.
    return {{MessageRole, QByteArrayLiteral("modelData")}};
}

void MessageListModel::rebuildIndex()
{
    m_rowById.clear();
    m_rowById.reserve(count());
    for (int row = 0; row < count(); ++row)
        m_rowById.insert(messageId(m_messages.at(row).toMap()), row);
}

namespace {
// dayOf is the local calendar day a message belongs to. The separator names a
// day in the reader's own timezone, which is where "today" is decided.
QDate dayOf(const QVariantMap &message)
{
    const auto timestamp = message.value(QStringLiteral("timestamp")).toLongLong();
    if (timestamp <= 0)
        return {};
    return QDateTime::fromMSecsSinceEpoch(timestamp).date();
}

// runKey is who a row speaks for: this account, or in a chat the person who
// wrote it. A notice speaks for nobody, so it ends a run.
QString runKey(const QVariantMap &message)
{
    const auto kind = message.value(QStringLiteral("kind")).toString();
    if (kind == QStringLiteral("system") || kind == QStringLiteral("timer"))
        return {};
    if (message.value(QStringLiteral("from_me")).toBool())
        return QStringLiteral("me");
    return QStringLiteral("them:") + message.value(QStringLiteral("sender_jid")).toString();
}
}

void MessageListModel::refreshDayStarts(int first, int end)
{
    if (end < 0)
        end = count();
    QDate previous;
    for (int row = first - 1; row >= 0 && !previous.isValid(); --row)
        previous = dayOf(m_messages.at(row).toMap());
    QString previousWriter = first > 0 && first <= count() ? runKey(m_messages.at(first - 1).toMap()) : QString();
    // On the desktop Web leaves 12 px under a timer notice; the row after one
    // keeps that room itself.
    bool previousNotice = first > 0 && first <= count()
        && m_messages.at(first - 1).toMap().value(QStringLiteral("kind")).toString() == QStringLiteral("timer");
    for (int row = first; row < count(); ++row) {
        auto message = m_messages.at(row).toMap();
        const auto day = dayOf(message);
        const bool starts = day.isValid() && day != previous;
        if (day.isValid())
            previous = day;
        // WhatsApp draws the tail only on the first bubble of a run from one
        // writer; a new day starts a new run.
        const auto writer = runKey(message);
        const bool continues = !starts && !writer.isEmpty() && writer == previousWriter;
        previousWriter = writer;
        const bool followsNotice = !starts && previousNotice;
        previousNotice = message.value(QStringLiteral("kind")).toString() == QStringLiteral("timer");
        if (message.value(QStringLiteral("starts_day")).toBool() != starts
                || message.value(QStringLiteral("continues_run")).toBool() != continues
                || message.value(QStringLiteral("follows_notice")).toBool() != followsNotice) {
            message.insert(QStringLiteral("starts_day"), starts);
            message.insert(QStringLiteral("continues_run"), continues);
            message.insert(QStringLiteral("follows_notice"), followsNotice);
            m_messages[row] = message;
            const auto changed = index(count() - 1 - row, 0);
            emit dataChanged(changed, changed, {MessageRole});
        }
        // Include the next valid timestamp after the changed interval: its
        // separator depends on the last date in that interval.
        if (row >= end && day.isValid())
            break;
    }
}

void MessageListModel::reset(const QVariantList &messages)
{
    beginResetModel();
    m_messages.clear();
    m_messages.reserve(messages.size());
    for (const auto &message : messages)
        m_messages.append(withPreviewDimensions(message.toMap()));
    rebuildIndex();
    refreshDayStarts();
    endResetModel();
    emit countChanged();
}

void MessageListModel::remove(const QString &messageId)
{
    const auto found = m_rowById.constFind(messageId);
    if (found == m_rowById.constEnd())
        return;
    const int row = found.value();
    if (row < 0 || row >= count())
        return;
    const int viewRow = count() - 1 - row;
    beginRemoveRows(QModelIndex(), viewRow, viewRow);
    m_messages.removeAt(row);
    rebuildIndex();
    endRemoveRows();
    emit countChanged();
    // The message after it may now start a day or a run, or no longer.
    refreshDayStarts(row, row + 1);
}

void MessageListModel::prepend(const QVariantList &olderPage)
{
    // A page asked for before a refresh can answer after it, holding messages
    // the refresh already put on screen. Adding them again drew the
    // conversation twice over.
    QVariantList older;
    for (const auto &message : olderPage) {
        if (!m_rowById.contains(messageId(message.toMap())))
            older.append(message);
    }
    if (older.isEmpty())
        return;
    const int firstViewRow = count();
    beginInsertRows(QModelIndex(), firstViewRow,
                    firstViewRow + static_cast<int>(older.size()) - 1);
    QVariantList combined;
    combined.reserve(older.size() + m_messages.size());
    for (const auto &message : older)
        combined.append(withPreviewDimensions(message.toMap()));
    combined.append(m_messages);
    m_messages = combined;
    rebuildIndex();
    endInsertRows();
    // The message that used to open the conversation may now be in the middle
    // of a day, so this runs after the insert rather than inside it.
    refreshDayStarts(0, static_cast<int>(older.size()));
    emit countChanged();
}

void MessageListModel::upsert(const QVariantMap &message)
{
    const auto prepared = withPreviewDimensions(message);
    const auto id = messageId(prepared);
    if (id.isEmpty())
        return;
    const auto existing = m_rowById.constFind(id);
    if (existing != m_rowById.constEnd()) {
        const int row = existing.value();
        if (row < 0 || row >= count())
            return;
        // The day mark is the model's own working, not part of the message the
        // daemon sends. Replacing the row with what arrived would drop it, and
        // the date pill above that message with it.
        const auto stored = m_messages.at(row).toMap();
        auto merged = prepared;
        for (const auto &key : {QStringLiteral("starts_day"), QStringLiteral("continues_run"), QStringLiteral("follows_notice")}) {
            if (stored.contains(key))
                merged.insert(key, stored.value(key));
        }
        if (stored == merged)
            return;
        m_messages[row] = merged;
        const auto changed = index(count() - 1 - row, 0);
        emit dataChanged(changed, changed, {MessageRole});
        // A replacement can carry a different time, which moves where one day
        // ends and the next begins.
        if (dayOf(stored) != dayOf(merged))
            refreshDayStarts(row, row + 1);
        return;
    }
    // A message the daemon sends is not always newer than everything loaded.
    // History sync backfills a conversation while it is open, and an old one
    // put at the end is drawn below today's messages, under a date separator
    // from months ago, with the view dragged down to meet it.
    const int row = insertionRowFor(prepared.value(QStringLiteral("timestamp")).toLongLong(), id);
    const bool newest = row == count();
    if (prepared.value(QStringLiteral("from_me")).toBool() && newest)
        setUnreadBoundary({}, 0);
    // The view runs newest first, so the last stored message is its first row.
    const int viewRow = count() - row;
    beginInsertRows(QModelIndex(), viewRow, viewRow);
    m_messages.insert(row, prepared);
    if (newest)
        m_rowById.insert(id, row);
    else
        rebuildIndex(); // Everything after the new row moved down one.
    endInsertRows();
    refreshDayStarts(row);
    emit countChanged();
    // Only a message that really is the newest brings the reader to the end of
    // the conversation. One that arrived late belongs where it happened.
    if (newest)
        emit appended();
}

// insertionRowFor reports where a message belongs in a list held oldest first,
// ordered the way the daemon orders a page of them: by the moment it was sent,
// and by its id where two share one.
int MessageListModel::insertionRowFor(qint64 timestamp, const QString &id) const
{
    int row = count();
    while (row > 0) {
        const auto earlier = m_messages.at(row - 1).toMap();
        const auto when = earlier.value(QStringLiteral("timestamp")).toLongLong();
        if (when < timestamp || (when == timestamp && messageId(earlier) <= id))
            break;
        --row;
    }
    return row;
}

void MessageListModel::setUnreadBoundary(const QString &id, int count)
{
    count = qMax(0, count);
    const auto boundary = count > 0 ? id : QString{};
    if (m_firstUnreadId == boundary && m_unreadCount == count)
        return;
    const auto previous = m_firstUnreadId;
    m_firstUnreadId = boundary;
    m_unreadCount = count;
    for (const auto &changedId : {previous, boundary}) {
        const int row = viewRowForId(changedId);
        if (row >= 0) {
            const auto changed = index(row, 0);
            emit dataChanged(changed, changed, {MessageRole});
        }
    }
}

void MessageListModel::noteUnreadMessage(const QVariantMap &message)
{
    const auto id = messageId(message);
    const auto kind = message.value(QStringLiteral("kind")).toString();
    const auto status = message.value(QStringLiteral("status")).toString();
    if (id.isEmpty() || m_rowById.contains(id)
        || message.value(QStringLiteral("from_me")).toBool()
        || message.value(QStringLiteral("revoked")).toBool()
        || kind.isEmpty() || kind == QStringLiteral("system") || kind == QStringLiteral("unknown")
        || kind == QStringLiteral("timer")
        || status == QStringLiteral("read") || status == QStringLiteral("played"))
        return;
    // Download/thumbnail events also use message.upsert. An old attachment
    // arriving outside the loaded page must not start a new unread batch.
    if (!isEmpty() && message.value(QStringLiteral("timestamp")).toLongLong()
        < m_messages.constLast().toMap().value(QStringLiteral("timestamp")).toLongLong())
        return;
    setUnreadBoundary(m_unreadCount == 0 ? id : m_firstUnreadId, m_unreadCount + 1);
}

namespace {
// How far along delivery a status is. Receipts can arrive out of order, and a
// later "delivered" must not undo an earlier "read".
int receiptRank(const QString &status)
{
    if (status == QStringLiteral("played"))
        return 4;
    if (status == QStringLiteral("read"))
        return 3;
    if (status == QStringLiteral("delivered"))
        return 2;
    if (status == QStringLiteral("sent"))
        return 1;
    return 0;
}
}

void MessageListModel::applyReceipt(const QStringList &messageIds, const QString &status, qint64 timestamp)
{
    const int rank = receiptRank(status);
    if (rank == 0)
        return;
    for (const auto &id : messageIds) {
        const auto found = m_rowById.constFind(id);
        if (found == m_rowById.constEnd())
            continue;
        const int row = found.value();
        if (row < 0 || row >= count())
            continue;
        auto message = m_messages.at(row).toMap();
		const auto original = message;
        const auto currentRank = receiptRank(message.value(QStringLiteral("status")).toString());
        if (currentRank < rank)
            message.insert(QStringLiteral("status"), status);
        if (timestamp > 0) {
            if (status == QStringLiteral("delivered")) {
                message.insert(QStringLiteral("delivered_at"), timestamp);
            } else if (status == QStringLiteral("read")) {
                if (message.value(QStringLiteral("delivered_at")).toLongLong() <= 0)
                    message.insert(QStringLiteral("delivered_at"), timestamp);
                message.insert(QStringLiteral("read_at"), timestamp);
            } else if (status == QStringLiteral("played")) {
                if (message.value(QStringLiteral("delivered_at")).toLongLong() <= 0)
                    message.insert(QStringLiteral("delivered_at"), timestamp);
                if (message.value(QStringLiteral("read_at")).toLongLong() <= 0)
                    message.insert(QStringLiteral("read_at"), timestamp);
                message.insert(QStringLiteral("played_at"), timestamp);
            }
        }
        if (message == original)
            continue;
        m_messages[row] = message;
        const auto changed = index(count() - 1 - row, 0);
        emit dataChanged(changed, changed, {MessageRole});
    }
}

void MessageListModel::clear()
{
    setUnreadBoundary({}, 0);
    if (m_messages.isEmpty())
        return;
    beginResetModel();
    m_messages.clear();
    m_rowById.clear();
    endResetModel();
    emit countChanged();
}

QVariantMap MessageListModel::at(int row) const
{
    if (row < 0 || row >= count())
        return {};
    return m_messages.at(row).toMap();
}

QVariantMap MessageListModel::oldest() const
{
    return m_messages.isEmpty() ? QVariantMap{} : m_messages.constFirst().toMap();
}

QVariantMap MessageListModel::lastOwnEditableMessage() const
{
    for (auto row = m_messages.crbegin(); row != m_messages.crend(); ++row) {
        const auto message = row->toMap();
        if (!message.value(QStringLiteral("from_me")).toBool())
            continue;
        if (message.value(QStringLiteral("revoked")).toBool())
            continue;
        if (message.value(QStringLiteral("kind")).toString() != QStringLiteral("text"))
            continue;
        return message;
    }
    return {};
}

QVariantMap MessageListModel::byId(const QString &id) const
{
    const auto found = m_rowById.constFind(id);
    if (found == m_rowById.constEnd() || found.value() < 0 || found.value() >= count())
        return {};
    return m_messages.at(found.value()).toMap();
}

int MessageListModel::viewRowForId(const QString &id) const
{
    const auto found = m_rowById.constFind(id);
    if (found == m_rowById.constEnd())
        return -1;
    return count() - 1 - found.value();
}
