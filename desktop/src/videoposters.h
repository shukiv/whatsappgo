#pragma once

#include <QByteArray>
#include <QHash>
#include <QImage>
#include <QObject>
#include <QSet>
#include <QString>
#include <QStringList>
#include <QVariantMap>
#include <QtQml/qqmlregistration.h>

class QFileInfo;

// Posters for stored videos: a frame of the file itself, kept on disk. The
// still a video message carries is at most 160 pixels on its longer side, so a
// bubble drawn from it is a blur, and a video this device sent used to keep
// none at all.
class VideoPosters : public QObject
{
    Q_OBJECT
    QML_ELEMENT
    QML_SINGLETON

public:
    static constexpr int posterSide = 640;

    explicit VideoPosters(QObject *parent = nullptr);

    // {path, width, height} for the video at mediaPath, or an empty map until
    // the poster has been made; ready() follows. One video is decoded at a time.
    Q_INVOKABLE QVariantMap poster(const QString &mediaPath);

    // The frame fitted to posterSide on its longer side, as JPEG.
    static QByteArray posterJpeg(const QImage &frame);

    // Where the poster for this video is kept.
    QString cachePath(const QFileInfo &video) const;

signals:
    void ready(const QString &mediaPath);

private:
    bool remember(const QString &mediaPath, const QString &path);
    void next();

    QString m_dir;
    QHash<QString, QVariantMap> m_posters;
    QSet<QString> m_failed;
    QStringList m_queue;
    bool m_busy = false;
};
