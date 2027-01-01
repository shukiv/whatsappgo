#pragma once

#include <QColor>
#include <QObject>
#include <QPointer>
#include <QQuickItem>
#include <QtQml/qqmlregistration.h>

class QSyntaxHighlighter;

// Marks every match of a chat search inside a message's text, as WhatsApp's
// app does while its search bar is open. It paints over the text the editor
// already shows, so bold, links and mentions keep their own formats.
class SearchMarks : public QObject
{
    Q_OBJECT
    QML_ELEMENT
    Q_PROPERTY(QQuickItem *editor READ editor WRITE setEditor NOTIFY changed)
    Q_PROPERTY(QString query READ query WRITE setQuery NOTIFY changed)
    Q_PROPERTY(QColor background READ background WRITE setBackground NOTIFY changed)
    Q_PROPERTY(QColor foreground READ foreground WRITE setForeground NOTIFY changed)

public:
    explicit SearchMarks(QObject *parent = nullptr);
    ~SearchMarks() override;
    QQuickItem *editor() const { return m_editor; }
    void setEditor(QQuickItem *editor);
    QString query() const { return m_query; }
    void setQuery(const QString &query);
    QColor background() const { return m_background; }
    void setBackground(const QColor &color);
    QColor foreground() const { return m_foreground; }
    void setForeground(const QColor &color);

signals:
    void changed();

private:
    void apply();
    QPointer<QQuickItem> m_editor;
    QString m_query;
    QColor m_background;
    QColor m_foreground;
    QSyntaxHighlighter *m_highlighter = nullptr;
};
