package main

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// The terminal client's own look: deep navy panels, a mint green for what is
// ours and what is chosen, and blue for the keys. A light terminal gets the
// same look in light colours. Every pair of words and ground here reads at
// 4.5:1 or better.
var (
	// The grounds, from the conversation out to the bars at the top and the
	// foot of the window.
	colourBack  = lipgloss.AdaptiveColor{Light: "#F5F7FA", Dark: "#0B111B"}
	colourList  = lipgloss.AdaptiveColor{Light: "#EDF1F6", Dark: "#0E1622"}
	colourHead  = lipgloss.AdaptiveColor{Light: "#E1E8F0", Dark: "#121D2C"}
	colourPanel = lipgloss.AdaptiveColor{Light: "#E8EEF4", Dark: "#101925"}
	colourFoot  = lipgloss.AdaptiveColor{Light: "#E1E8F0", Dark: "#131E2D"}
	colourLine  = lipgloss.AdaptiveColor{Light: "#C5CFDB", Dark: "#263547"}

	colourText   = lipgloss.AdaptiveColor{Light: "#142030", Dark: "#E1EAF4"}
	colourMuted  = lipgloss.AdaptiveColor{Light: "#566779", Dark: "#899BAE"}
	colourBrand  = lipgloss.AdaptiveColor{Light: "#006A4E", Dark: "#61EDB5"}
	colourKey    = lipgloss.AdaptiveColor{Light: "#0A5FA3", Dark: "#73CBFF"}
	colourDanger = lipgloss.AdaptiveColor{Light: "#C62828", Dark: "#FF9292"}
	colourWait   = lipgloss.AdaptiveColor{Light: "#8A5A00", Dark: "#E8C547"}

	styleTitle    = lipgloss.NewStyle().Bold(true).Foreground(colourBrand)
	styleMuted    = lipgloss.NewStyle().Foreground(colourMuted)
	styleDanger   = lipgloss.NewStyle().Foreground(colourDanger)
	styleSelected = lipgloss.NewStyle().Background(colourRowKeys).Bold(true)
	// The line drawn across a conversation where the messages nobody has
	// read yet begin.
	styleUnread = lipgloss.NewStyle().Foreground(colourBrand)
	// A message is a bubble with a bar down one side: the account's own on
	// the right in green, everybody else's on the left in slate.
	paintOwn = bubblePaint{
		fill:  lipgloss.AdaptiveColor{Light: "#D4F3E5", Dark: "#104338"},
		words: colourText,
		muted: lipgloss.AdaptiveColor{Light: "#3D6B5E", Dark: "#95C9BD"},
		bar:   lipgloss.AdaptiveColor{Light: "#2E947A", Dark: "#2E947A"},
	}
	paintTheirs = bubblePaint{
		fill:  lipgloss.AdaptiveColor{Light: "#FFFFFF", Dark: "#182432"},
		words: colourText,
		muted: lipgloss.AdaptiveColor{Light: "#566779", Dark: "#91A6B6"},
		bar:   lipgloss.AdaptiveColor{Light: "#B4C1CF", Dark: "#34485B"},
	}
	// The answered message quoted at the top of a bubble, and the pill the
	// reactions sit on.
	colourQuote      = lipgloss.AdaptiveColor{Light: "#DFF3EA", Dark: "#0C342E"}
	colourQuoteWords = lipgloss.AdaptiveColor{Light: "#3B5A50", Dark: "#AACCC2"}
	colourReaction   = lipgloss.AdaptiveColor{Light: "#E1E8F0", Dark: "#253648"}
	// The account's own square, in the green.
	colourDisc = colourBrand
	// A conversation's square is in one of these, the same one every time
	// for the same conversation.
	discColours = []lipgloss.AdaptiveColor{
		{Light: "#7B3FD1", Dark: "#C7A2FF"}, {Light: "#2E7D32", Dark: "#8CDB8B"},
		{Light: "#0A6CB0", Dark: "#75CAFF"}, {Light: "#B5530F", Dark: "#FFAE75"},
		{Light: "#8A6A00", Dark: "#EACD72"}, {Light: "#B0306F", Dark: "#EF91CC"},
		{Light: "#00796B", Dark: "#6ED6C1"}, {Light: "#2F5FC4", Dark: "#8BB8FF"},
		{Light: "#00708A", Dark: "#8BD5F1"}, {Light: "#B3261E", Dark: "#F28B82"}}
	// Each writer's name in a group is in one of these, the same one every
	// time for the same person, so who said what can be followed at a glance.
	// The desktop client has the same list in Theme.qml and picks the same
	// way. Every one reads at 4.5:1 or better on both bubbles.
	senderColours = []lipgloss.AdaptiveColor{
		{Light: "#B5266B", Dark: "#F07AB0"}, {Light: "#0866B0", Dark: "#53A6F0"},
		{Light: "#A84F00", Dark: "#F0A04B"}, {Light: "#6A3FB5", Dark: "#B49AF5"},
		{Light: "#007457", Dark: "#3DD6A3"}, {Light: "#B3261E", Dark: "#F28B82"},
		{Light: "#00718A", Dark: "#4DD0E1"}, {Light: "#8A5A00", Dark: "#E8C547"},
		{Light: "#5B6B00", Dark: "#B5D33D"}, {Light: "#9C2FA8", Dark: "#E18AEF"}}
	// The open conversation's row, with the green bar beside it, and the row
	// the keys are on.
	colourRowOpen = lipgloss.AdaptiveColor{Light: "#CFE5EE", Dark: "#17394A"}
	colourRowKeys = lipgloss.AdaptiveColor{Light: "#DCE4EC", Dark: "#172536"}
	// The search box above the list, and the message box with its frame.
	colourSearch  = lipgloss.AdaptiveColor{Light: "#FFFFFF", Dark: "#182535"}
	colourBar     = lipgloss.AdaptiveColor{Light: "#FFFFFF", Dark: "#172536"}
	colourBarLine = lipgloss.AdaptiveColor{Light: "#B4C1CF", Dark: "#34475C"}
	colourAnswer  = lipgloss.AdaptiveColor{Light: "#DDF1EA", Dark: "#152F35"}
	// How many messages are waiting, on a green pill; a grey one when the
	// conversation is muted. Read ticks are the keys' blue.
	colourBadgeText = lipgloss.AdaptiveColor{Light: "#FFFFFF", Dark: "#092319"}
	colourRead      = colourKey
)

// bubblePaint is the colours of one kind of bubble: its fill, its words, the
// clock and marks, and the bar down its side. Who wrote it has their own
// colour (senderColours).
type bubblePaint struct {
	fill, words, muted, bar lipgloss.TerminalColor
}

// tint is a colour laid thinly over a ground, the way a square's ground is
// its letters' colour at a fraction of its strength.
func tint(colour, ground lipgloss.AdaptiveColor, amount float64) lipgloss.AdaptiveColor {
	return lipgloss.AdaptiveColor{
		Light: mixed(colour.Light, ground.Light, amount),
		Dark:  mixed(colour.Dark, ground.Dark, amount),
	}
}

func mixed(colour, ground string, amount float64) string {
	parse := func(hex string) [3]float64 {
		var rgb [3]float64
		for at := range rgb {
			value, _ := strconv.ParseUint(strings.TrimPrefix(hex, "#")[at*2:at*2+2], 16, 8)
			rgb[at] = float64(value)
		}
		return rgb
	}
	over, under := parse(colour), parse(ground)
	var out [3]int
	for at := range out {
		out[at] = int(over[at]*amount + under[at]*(1-amount) + 0.5)
	}
	return fmt.Sprintf("#%02X%02X%02X", out[0], out[1], out[2])
}

// painted lays a ground and its words' colour under a whole row: under the
// words, under every span that sets a colour of its own and then drops it,
// and out to the row's width. A row wider than that is cut first.
func painted(row string, width int, ground, words lipgloss.TerminalColor) string {
	row = ansi.Truncate(row, width, "…")
	on := sequenceOf(lipgloss.NewStyle().Background(ground).Foreground(words))
	pad := strings.Repeat(" ", max(0, width-ansi.StringWidth(row)))
	if on == "" {
		return row + pad
	}
	// Lipgloss ends a span with the long reset, x/ansi with the short one.
	row = strings.NewReplacer("\x1b[0m", "\x1b[0m"+on, ansi.ResetStyle, ansi.ResetStyle+on).Replace(row)
	return on + row + pad + ansi.ResetStyle
}

// sequenceOf is what a style writes to the terminal before its words, which
// is nothing on a terminal without colours.
func sequenceOf(style lipgloss.Style) string {
	shown := style.Render("x")
	if at := strings.Index(shown, "x"); at > 0 {
		return shown[:at]
	}
	return ""
}

// region is a block of rows cut and filled to exactly this many rows of this
// width on one ground, which is how every part of the window is drawn.
func region(block string, width, height int, ground lipgloss.TerminalColor) []string {
	rows := strings.Split(block, "\n")
	if len(rows) > height {
		rows = rows[:height]
	}
	for len(rows) < height {
		rows = append(rows, "")
	}
	for at, row := range rows {
		rows[at] = painted(row, width, ground, colourText)
	}
	return rows
}
