#include "videoposters.h"

#include "videopreview.h"

#include <QBuffer>
#include <QCryptographicHash>
#include <QDateTime>
#include <QDir>
#include <QFile>
#include <QFileInfo>
#include <QImageReader>
#include <QSaveFile>
#include <QStandardPaths>

VideoPosters::VideoPosters(QObject *parent)
    : QObject(parent)
    , m_dir(QDir(QStandardPaths::writableLocation(QStandardPaths::CacheLocation)).filePath(QStringLiteral("video-posters")))
{
}

QVariantMap VideoPosters::poster(const QString &mediaPath)
{
    if (mediaPath.isEmpty() || m_failed.contains(mediaPath))
        return {};
    if (const auto found = m_posters.constFind(mediaPath); found != m_posters.cend())
        return *found;
    // Not downloaded yet; it is asked for again once it is.
    const QFileInfo video(mediaPath);
    if (!video.isFile())
        return {};
    if (remember(mediaPath, cachePath(video)))
        return m_posters.value(mediaPath);
    if (!m_queue.contains(mediaPath))
        m_queue.append(mediaPath);
    next();
    return {};
}

QByteArray VideoPosters::posterJpeg(const QImage &frame)
{
    if (frame.isNull())
        return {};
    const QImage still = qMax(frame.width(), frame.height()) > posterSide
        ? frame.scaled(posterSide, posterSide, Qt::KeepAspectRatio, Qt::SmoothTransformation)
        : frame;
    QByteArray bytes;
    QBuffer buffer(&bytes);
    if (!buffer.open(QIODevice::WriteOnly)
            || !still.convertToFormat(QImage::Format_RGB888).save(&buffer, "JPEG", 85))
        return {};
    return bytes;
}

// A file that changes is a different video, so its size and time are part of
// the name.
QString VideoPosters::cachePath(const QFileInfo &video) const
{
    const auto key = video.absoluteFilePath() + QLatin1Char('|') + QString::number(video.size())
        + QLatin1Char('|') + QString::number(video.lastModified().toMSecsSinceEpoch());
    return QDir(m_dir).filePath(QString::fromLatin1(
        QCryptographicHash::hash(key.toUtf8(), QCryptographicHash::Sha256).toHex().left(40)) + QStringLiteral(".jpg"));
}

bool VideoPosters::remember(const QString &mediaPath, const QString &path)
{
    const auto size = QImageReader(path).size();
    if (!size.isValid() || size.isEmpty())
        return false;
    m_posters.insert(mediaPath, {{QStringLiteral("path"), path},
                                 {QStringLiteral("width"), size.width()},
                                 {QStringLiteral("height"), size.height()}});
    return true;
}

void VideoPosters::next()
{
    if (m_busy || m_queue.isEmpty())
        return;
    m_busy = true;
    const auto mediaPath = m_queue.takeFirst();
    VideoPreview::inspect(mediaPath, this, [this, mediaPath](const VideoPreview::Result &result) {
        m_busy = false;
        const auto path = cachePath(QFileInfo(mediaPath));
        const auto jpeg = posterJpeg(result.frame);
        // The posters are pictures from the account's own videos, so only
        // this user may read them, as with the media they come from.
        QSaveFile file(path);
        const bool saved = !jpeg.isEmpty() && QDir().mkpath(m_dir)
            && QFile::setPermissions(m_dir, QFileDevice::ReadOwner | QFileDevice::WriteOwner | QFileDevice::ExeOwner)
            && file.open(QIODevice::WriteOnly)
            && file.setPermissions(QFileDevice::ReadOwner | QFileDevice::WriteOwner)
            && file.write(jpeg) == jpeg.size() && file.commit();
        if (saved && remember(mediaPath, path))
            emit ready(mediaPath);
        else
            m_failed.insert(mediaPath);
        next();
    });
}
