#include "traybehavior.h"

#include <QFontMetricsF>
#include <QImage>
#include <QPainter>
#include <QPixmap>

namespace TrayBehavior {

bool shouldHideWindow(QWindow::Visibility visibility, bool trayAvailable)
{
    return trayAvailable && visibility == QWindow::Minimized;
}

bool shouldKeepRunning(bool trayAvailable)
{
    return trayAvailable;
}

QIcon badgedIcon(const QIcon &base, int count)
{
    if (count <= 0)
        return base;
    const QString text = count > 99 ? QStringLiteral("99+") : QString::number(count);
    QIcon icon;
    for (const int size : {16, 22, 24, 32, 48, 64}) {
        QImage image(size, size, QImage::Format_ARGB32_Premultiplied);
        image.fill(Qt::transparent);
        QPainter painter(&image);
        painter.setRenderHint(QPainter::Antialiasing);
        painter.setRenderHint(QPainter::SmoothPixmapTransform);
        painter.drawPixmap(QRect(0, 0, size, size), base.pixmap(QSize(size, size), 1.0));
        // Big enough to read at the 16 px a top bar draws it; "99+" shrinks
        // its text rather than grow past the icon.
        const qreal height = size * 0.6;
        const qreal padding = height * (text.size() > 2 ? 0.1 : 0.3);
        QFont font;
        font.setBold(true);
        font.setPixelSize(qRound(height * 0.8));
        while (font.pixelSize() > 5 && QFontMetricsF(font).horizontalAdvance(text) > size - 2 * padding)
            font.setPixelSize(font.pixelSize() - 1);
        const qreal width = qMax(height, QFontMetricsF(font).horizontalAdvance(text) + 2 * padding);
        const QRectF badge(size - width, 0, width, height);
        painter.setPen(Qt::NoPen);
        painter.setBrush(QColor(0xe5, 0x39, 0x35));
        painter.drawRoundedRect(badge, height / 2, height / 2);
        painter.setPen(Qt::white);
        painter.setFont(font);
        painter.drawText(badge, Qt::AlignCenter, text);
        painter.end();
        icon.addPixmap(QPixmap::fromImage(image));
    }
    return icon;
}

} // namespace TrayBehavior
