#include "traybehavior.h"

#include <QGuiApplication>
#include <QPixmap>
#include <cstdlib>

namespace {

bool isBadgeRed(QRgb pixel)
{
    return qRed(pixel) > 200 && qGreen(pixel) < 100 && qAlpha(pixel) == 255;
}

// The badge's text is white, so its width is every pixel the base lacks.
int badgePixelsInRow(const QIcon &icon, int size, int row, QRgb base)
{
    const auto image = icon.pixmap(QSize(size, size), 1.0).toImage();
    int badge = 0;
    for (int x = 0; x < image.width(); ++x)
        badge += image.pixel(x, row) != base ? 1 : 0;
    return badge;
}

} // namespace

int main(int argc, char **argv)
{
    QGuiApplication app(argc, argv);
    // The tray offers Open for a minimized window, so a click brings it back
    // instead of hiding it.
    const bool minimizedIsNotOnScreen = !TrayBehavior::isOnScreen(QWindow::Minimized)
        && !TrayBehavior::isOnScreen(QWindow::Hidden);
    const bool shownWindowIsOnScreen = TrayBehavior::isOnScreen(QWindow::Windowed)
        && TrayBehavior::isOnScreen(QWindow::Maximized) && TrayBehavior::isOnScreen(QWindow::FullScreen);
    const bool lifecycleMatchesAvailability =
        TrayBehavior::shouldKeepRunning(true) && !TrayBehavior::shouldKeepRunning(false);

    QPixmap green(64, 64);
    green.fill(QColor(0x00, 0x6c, 0x4c));
    const QIcon base(green);
    const bool nothingUnreadIsPlain = TrayBehavior::badgedIcon(base, 0).cacheKey() == base.cacheKey();
    const QIcon three = TrayBehavior::badgedIcon(base, 3);
    const QIcon many = TrayBehavior::badgedIcon(base, 150);
    bool badgeAtEverySize = true;
    for (const int size : {16, 22, 64}) {
        const auto image = three.pixmap(QSize(size, size), 1.0).toImage();
        badgeAtEverySize = badgeAtEverySize && image.size() == QSize(size, size)
            && isBadgeRed(image.pixel(size - 2, size * 3 / 10))
            && image.pixel(1, size - 2) == QColor(0x00, 0x6c, 0x4c).rgba();
    }
    const int row = 22 * 3 / 10;
    const QRgb greenRgb = QColor(0x00, 0x6c, 0x4c).rgba();
    const bool longerCountWidensBadge =
        badgePixelsInRow(many, 22, row, greenRgb) > badgePixelsInRow(three, 22, row, greenRgb);

    return minimizedIsNotOnScreen && shownWindowIsOnScreen && lifecycleMatchesAvailability
            && nothingUnreadIsPlain && badgeAtEverySize && longerCountWidensBadge
        ? EXIT_SUCCESS
        : EXIT_FAILURE;
}
