#pragma once

#include <QIcon>
#include <QWindow>

namespace TrayBehavior {

bool shouldHideWindow(QWindow::Visibility visibility, bool trayAvailable);
bool shouldKeepRunning(bool trayAvailable);
// The tray icon with the unread count in a red badge at its top right, drawn
// into every size a tray may ask for; `base` itself when nothing is unread.
QIcon badgedIcon(const QIcon &base, int count);

} // namespace TrayBehavior
