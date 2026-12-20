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
//
// A terminal with only 256 colours, or 16, gets colours picked by hand for
// it: the nearest of those to a deep navy is a bright blue, and to a pale
// grey a magenta.
var (
	// The grounds, from the conversation out to the bars at the top and the
	// foot of the window.
	colourBack  = shade("#F5F7FA", "#0B111B", "255", "233", "15", "0")
	colourList  = shade("#EDF1F6", "#0E1622", "255", "233", "15", "0")
	colourHead  = shade("#E1E8F0", "#121D2C", "254", "234", "7", "0")
	colourPanel = shade("#E8EEF4", "#101925", "254", "234", "15", "0")
	colourFoot  = shade("#E1E8F0", "#131E2D", "254", "234", "7", "0")
	colourLine  = shade("#C5CFDB", "#263547", "250", "237", "7", "8")

	colourText   = shade("#142030", "#E1EAF4", "235", "255", "0", "15")
	colourMuted  = shade("#566779", "#899BAE", "243", "247", "8", "7")
	colourBrand  = shade("#006A4E", "#61EDB5", "29", "85", "2", "10")
	colourKey    = shade("#0A5FA3", "#73CBFF", "25", "117", "4", "12")
	colourDanger = shade("#C62828", "#FF9292", "160", "210", "1", "9")
	colourWait   = shade("#8A5A00", "#E8C547", "94", "221", "3", "11")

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
		// With 16 colours, a dark terminal's green is too bright for words on
		// it, so there our bubbles go without a fill: their side tells them.
		fill:  shade("#D4F3E5", "#104338", "194", "23", "10", "0"),
		words: colourText,
		muted: shade("#3D6B5E", "#95C9BD", "29", "152", "0", "7"),
		bar:   shade("#2E947A", "#2E947A", "36", "36", "2", "2"),
	}
	paintTheirs = bubblePaint{
		fill:  shade("#FFFFFF", "#182432", "255", "235", "15", "8"),
		words: colourText,
		muted: shade("#566779", "#91A6B6", "243", "247", "8", "7"),
		bar:   shade("#B4C1CF", "#34485B", "250", "239", "7", "7"),
	}
	// The answered message quoted at the top of a bubble, and the pill the
	// reactions sit on.
	colourQuote      = shade("#DFF3EA", "#0C342E", "194", "22", "15", "0")
	colourQuoteWords = shade("#3B5A50", "#AACCC2", "239", "151", "0", "7")
	colourReaction   = shade("#E1E8F0", "#253648", "254", "237", "7", "8")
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
	// the keys are on, which has a mark of its own too.
	colourRowOpen = shade("#D9ECF2", "#153444", "195", "23", "14", "4")
	colourRowKeys = shade("#DCE4EC", "#1E3247", "253", "236", "7", "8")
	// The search box above the list, and the message box with its frame.
	colourSearch  = shade("#FFFFFF", "#182535", "231", "235", "15", "8")
	colourBar     = shade("#FFFFFF", "#172536", "231", "235", "15", "0")
	colourBarLine = shade("#B4C1CF", "#34475C", "250", "239", "7", "8")
	colourAnswer  = shade("#DDF1EA", "#152F35", "194", "23", "15", "0")
	// The "↩ Reply" tag on the bubble the keys are on.
	colourReplyTag = shade("#DCE4EC", "#25394B", "253", "237", "7", "8")
	// How many messages are waiting, on a green pill; a grey one when the
	// conversation is muted. Read ticks are the keys' blue.
	colourBadgeText = shade("#FFFFFF", "#092319", "231", "22", "15", "0")
	// The initials on a plain terminal's solid square.
	colourSquareText = shade("#FFFFFF", "#0B111B", "231", "233", "0", "0")
	colourRead       = colourKey
)

// shade is one colour of the look, in a light terminal and a dark, with the
// 256-colour and 16-colour numbers to use where a terminal has only those.
func shade(light, dark, light256, dark256, light16, dark16 string) lipgloss.CompleteAdaptiveColor {
	return lipgloss.CompleteAdaptiveColor{
		Light: lipgloss.CompleteColor{TrueColor: light, ANSI256: light256, ANSI: light16},
		Dark:  lipgloss.CompleteColor{TrueColor: dark, ANSI256: dark256, ANSI: dark16},
	}
}

// bubblePaint is the colours of one kind of bubble: its fill, its words, the
// clock and marks, and the bar down its side. Who wrote it has their own
// colour (senderColours).
type bubblePaint struct {
	fill, words, muted, bar lipgloss.TerminalColor
}

// tint is a colour laid thinly over a ground, the way a square's ground is
// its letters' colour at a fraction of its strength. With fewer colours than
// that takes, it is the ground itself.
func tint(colour lipgloss.AdaptiveColor, ground lipgloss.CompleteAdaptiveColor, amount float64) lipgloss.CompleteAdaptiveColor {
	ground.Light.TrueColor = mixed(colour.Light, ground.Light.TrueColor, amount)
	ground.Dark.TrueColor = mixed(colour.Dark, ground.Dark.TrueColor, amount)
	// A hex is rounded to the nearest of 256 colours, close enough for a tint.
	ground.Light.ANSI256, ground.Dark.ANSI256 = ground.Light.TrueColor, ground.Dark.TrueColor
	return ground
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
