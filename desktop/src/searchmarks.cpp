#include "searchmarks.h"

#include <QQuickTextDocument>
#include <QSyntaxHighlighter>
#include <QTextCharFormat>
#include <QTextDocument>

namespace {

class MarkHighlighter : public QSyntaxHighlighter
{
public:
    explicit MarkHighlighter(QObject *parent) : QSyntaxHighlighter(parent) {}
    QString query;
    QTextCharFormat mark;

protected:
    void highlightBlock(const QString &text) override
    {
        if (query.isEmpty())
            return;
        for (qsizetype at = text.indexOf(query, 0, Qt::CaseInsensitive); at >= 0;
             at = text.indexOf(query, at + query.size(), Qt::CaseInsensitive))
            setFormat(int(at), int(query.size()), mark);
    }
};

} // namespace

SearchMarks::SearchMarks(QObject *parent) : QObject(parent), m_highlighter(new MarkHighlighter(this)) {}

SearchMarks::~SearchMarks() = default;

void SearchMarks::setEditor(QQuickItem *editor)
{
    if (m_editor == editor)
        return;
    m_editor = editor;
    apply();
    emit changed();
}

void SearchMarks::setQuery(const QString &query)
{
    const auto trimmed = query.trimmed();
    if (m_query == trimmed)
        return;
    m_query = trimmed;
    apply();
    emit changed();
}

void SearchMarks::setBackground(const QColor &color)
{
    if (m_background == color)
        return;
    m_background = color;
    apply();
    emit changed();
}

void SearchMarks::setForeground(const QColor &color)
{
    if (m_foreground == color)
        return;
    m_foreground = color;
    apply();
    emit changed();
}

void SearchMarks::apply()
{
    auto *highlighter = static_cast<MarkHighlighter *>(m_highlighter);
    auto *quick = m_editor ? m_editor->property("textDocument").value<QQuickTextDocument *>() : nullptr;
    QTextDocument *document = quick && !m_query.isEmpty() ? quick->textDocument() : nullptr;
    highlighter->query = m_query;
    highlighter->mark = QTextCharFormat();
    if (m_background.isValid())
        highlighter->mark.setBackground(m_background);
    if (m_foreground.isValid())
        highlighter->mark.setForeground(m_foreground);
    // Without a query the highlighter lets go of the document, which clears
    // its marks; most bubbles never hold one.
    if (highlighter->document() != document)
        highlighter->setDocument(document);
    else if (document)
        highlighter->rehighlight();
}
