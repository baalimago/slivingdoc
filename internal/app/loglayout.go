package app

import (
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/baalimago/slivingdoc/internal/notebook"
	"github.com/baalimago/slivingdoc/internal/tui"
)

const (
	logIndent              = "  "
	logColumnSep           = "  "
	logRowMargin           = 1
	logMessageMinWidth     = 20
	logMessageWidthPercent = 30
)

// logColumn is one fixed metadata column before the flexible message.
type logColumn struct {
	head string
	cell func(notebook.LogEntry) logCell
}

// logCell is one metadata cell: its plain text for measuring and the paint
// applied after padding. A nil paint leaves the text as it is.
type logCell struct {
	text  string
	paint func(tui.Style, string) string
}

func dimCell(text string) logCell {
	return logCell{text: text, paint: func(p tui.Style, t string) string { return p.Dim(t) }}
}

var (
	logAuthorColumn = &logColumn{head: "AUTHOR", cell: func(e notebook.LogEntry) logCell {
		return dimCell(e.Author)
	}}
	logCreatedColumn = &logColumn{head: "CREATED", cell: func(e notebook.LogEntry) logCell {
		return dimCell(formatLogTime(e.Created, false))
	}}
	logCreatedShortColumn = &logColumn{head: "CREATED", cell: func(e notebook.LogEntry) logCell {
		return dimCell(formatLogTime(e.Created, true))
	}}
	logFilesColumn = &logColumn{head: "FILES", cell: func(e notebook.LogEntry) logCell {
		if e.Changed == nil {
			return dimCell("-")
		}
		return dimCell(strconv.Itoa(e.Changed.Files))
	}}
	logLinesColumn = &logColumn{head: "LINES", cell: logLinesCell}
)

func logLinesCell(e notebook.LogEntry) logCell {
	if e.Changed == nil {
		return dimCell("-")
	}
	return logCell{
		text:  logLinesText(e.Changed.Insertions, e.Changed.Deletions),
		paint: logLinesPaint,
	}
}

func logLinesPaint(p tui.Style, text string) string {
	parts := strings.Fields(text)
	for i, part := range parts {
		switch {
		case strings.HasPrefix(part, "+"):
			parts[i] = p.Good(part)
		case strings.HasPrefix(part, "-"):
			parts[i] = p.Bad(part)
		default:
			parts[i] = p.Dim(part)
		}
	}
	return strings.Join(parts, " ")
}

func logLinesText(insertions, deletions int) string {
	var parts []string
	if insertions > 0 {
		parts = append(parts, "+"+strconv.Itoa(insertions))
	}
	if deletions > 0 {
		parts = append(parts, "-"+strconv.Itoa(deletions))
	}
	if len(parts) == 0 {
		return "0"
	}
	return strings.Join(parts, " ")
}

// logColumnSets go from the widest metadata to none, keeping the message
// wide enough to read at each width.
var logColumnSets = [][]*logColumn{
	{logAuthorColumn, logCreatedColumn, logFilesColumn, logLinesColumn},
	{logAuthorColumn, logCreatedColumn, logFilesColumn},
	{logAuthorColumn, logCreatedColumn},
	{logAuthorColumn, logCreatedShortColumn},
	{logCreatedShortColumn},
	{},
}

// logLayout is the columns, their widths and the message width of one log
// render. A negative messageWidth means the width is unknown and the message
// is not cut.
type logLayout struct {
	columns      []*logColumn
	widths       []int
	messageWidth int
}

func newLogLayout(entries []notebook.LogEntry, width int) logLayout {
	measured := map[*logColumn]int{}
	widthOf := func(c *logColumn) int {
		if w, ok := measured[c]; ok {
			return w
		}
		w := utf8.RuneCountInString(c.head)
		for _, e := range entries {
			w = max(w, utf8.RuneCountInString(c.cell(e).text))
		}
		measured[c] = w
		return w
	}
	widestMessage := 0
	for _, e := range entries {
		widestMessage = max(widestMessage, utf8.RuneCountInString(logMessagePreview(e.Message)))
	}
	known := width > 0
	share := 0
	if known {
		share = min(widestMessage, max(logMessageMinWidth, width*logMessageWidthPercent/100))
	}
	var layout logLayout
	for _, set := range logColumnSets {
		widths := make([]int, len(set))
		prefix := 0
		for i, c := range set {
			widths[i] = widthOf(c)
			prefix += widths[i] + len(logColumnSep)
		}
		layout = logLayout{columns: set, widths: widths}
		if known {
			layout.messageWidth = max(0, width-len(logIndent)-logRowMargin-prefix)
		} else {
			layout.messageWidth = -1
		}
		if !known || layout.messageWidth >= share {
			return layout
		}
	}
	return layout
}

func (l logLayout) header(p tui.Style) string {
	var b strings.Builder
	b.WriteString(logIndent)
	for i, c := range l.columns {
		b.WriteString(p.Dim(c.head))
		b.WriteString(strings.Repeat(" ", l.widths[i]-utf8.RuneCountInString(c.head)+len(logColumnSep)))
	}
	b.WriteString(p.Dim("MESSAGE"))
	b.WriteByte('\n')
	return b.String()
}

func (l logLayout) row(p tui.Style, e notebook.LogEntry) string {
	var b strings.Builder
	b.WriteString(logIndent)
	for i, c := range l.columns {
		cell := c.cell(e)
		text := cell.text
		if cell.paint != nil {
			b.WriteString(cell.paint(p, text))
		} else {
			b.WriteString(text)
		}
		b.WriteString(strings.Repeat(" ", l.widths[i]-utf8.RuneCountInString(text)+len(logColumnSep)))
	}
	msg := logMessagePreview(e.Message)
	if l.messageWidth >= 0 {
		msg = cut(msg, l.messageWidth)
	}
	b.WriteString(msg)
	b.WriteByte('\n')
	return b.String()
}

func formatLogTime(t time.Time, short bool) string {
	if t.IsZero() {
		return "-"
	}
	if short {
		return t.UTC().Format("06-01-02 15:04") + "Z"
	}
	return t.UTC().Format("2006-01-02 15:04:05") + "Z"
}

// logMessagePreview is the first line of a publication message, with
// control characters painted out and a marker when more lines follow.
func logMessagePreview(message string) string {
	first, _, multi := strings.Cut(strings.TrimSpace(message), "\n")
	first = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, first)
	if multi {
		first += " …"
	}
	return first
}
