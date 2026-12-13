#pragma once

#include <QIcon>
#include <QWindow>

namespace TrayBehavior {

// Whether the tray's Open/Hide item should offer Hide: a minimized window is
// not on screen, so the tray offers to open it.
bool isOnScreen(QWindow::Visibility visibility);
bool shouldKeepRunning(bool trayAvailable);
// The tray icon with the unread count in a red badge at its top right, drawn
// into every size a tray may ask for; `base` itself when nothing is unread.
QIcon badgedIcon(const QIcon &base, int count);

} // namespace TrayBehavior
