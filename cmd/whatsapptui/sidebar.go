package main

import (
	"fmt"
	"hash/fnv"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/shukiv/whatsappgo/internal/model"
)

// minListRows is how much of the list the search box and the account leave
// at the least: below that, they give their rows back.
const minListRows = 6

// A square is four columns by two rows, which is square on screen since a
// cell is twice as tall as it is wide. Half blocks above and below its middle
// row centre it on that row, which holds the initials, so it takes three.
const (
	squareWidth = 4
	squareRows  = 3
)

// square is the mark of a conversation or of the account: its initials in its
// colour, on that colour laid thinly over the ground. A plain terminal has no
// half blocks and may have few colours, so there it is a solid square of the
// colour with the initials in its middle.
func square(letters string, colour lipgloss.AdaptiveColor, ground lipgloss.CompleteAdaptiveColor) []string {
	letters = ansi.Truncate(letters, squareWidth-2, "")
	left := (squareWidth - ansi.StringWidth(letters)) / 2
	right := squareWidth - ansi.StringWidth(letters) - left
	if plain {
		solid := lipgloss.NewStyle().Background(colour).Foreground(colourSquareText)
		blank := solid.Render(strings.Repeat(" ", squareWidth))
		return []string{blank,
			solid.Render(strings.Repeat(" ", left)) + solid.Bold(true).Render(letters) + solid.Render(strings.Repeat(" ", right)),
			blank}
	}
	under := tintOver(colour, ground)
	face := lipgloss.NewStyle().Background(under).Foreground(colour)
	edge := lipgloss.NewStyle().Background(ground).Foreground(under)
	return []string{
		edge.Render(strings.Repeat("▄", squareWidth)),
		face.Render(strings.Repeat(" ", left)) + face.Bold(true).Render(letters) + face.Render(strings.Repeat(" ", right)),
		edge.Render(strings.Repeat("▀", squareWidth)),
	}
}

// tintOver is a square's ground: its colour laid thinly over the row's.
func tintOver(colour lipgloss.AdaptiveColor, ground lipgloss.CompleteAdaptiveColor) lipgloss.CompleteAdaptiveColor {
	return tint(colour, ground, 0.16)
}

// sidebar is the list as the window has it: the search box and the tabs
// above the conversations, and the account at the foot.
func (a *app) sidebar(width, height int) string {
	top, foot := a.listFrame(width, height)
	rows := make([]string, 0, height)
	if top > 0 {
		rows = append(rows, a.searchBox(width)...)
		rows = append(rows, a.tabs(), lipgloss.NewStyle().Foreground(colourLine).Render(strings.Repeat("─", width)))
	}
	list := strings.Split(a.chatList(width, height-top-foot), "\n")
	for len(list) < height-top-foot {
		list = append(list, "")
	}
	rows = append(rows, list...)
	if foot > 0 {
		rows = append(rows, a.account(width)...)
	}
	return strings.Join(rows, "\n")
}

// listFrame is how many rows of the list the search box with the tabs takes
// above it, and the account below it. Either gives its rows back when the
// list would be left with too few, the account first.
func (a *app) listFrame(width, height int) (top, foot int) {
	top = searchRows() + 2
	if height-top < minListRows {
		return 0, 0
	}
	if width >= squareWidth+12 && height-top-accountRows >= minListRows {
		foot = accountRows
	}
	return top, foot
}

// The account takes a line and a square's rows.
const accountRows = 1 + squareRows

// searchRows is how tall the search box is: a row of words, with a half row
// of its ground above and below where the terminal draws half blocks.
func searchRows() int {
	if plain {
		return 1
	}
	return 3
}

// searchBox is the box conversations are found with. It shows what is being
// typed into it, what was found last, or what it is for.
func (a *app) searchBox(width int) []string {
	box := lipgloss.NewStyle().Background(colourSearch)
	inner := max(8, width-2)
	lead, tail := " / ", picture(" ⌕ ", "   ")
	room := max(2, inner-ansi.StringWidth(lead)-ansi.StringWidth(tail))
	var words string
	switch {
	case a.finding:
		words = inputRows(a.find.Value(), a.find.Position(), room, 1, "Search chats", true, box)[0]
	case a.query != "":
		shown := fitLine(a.query, room)
		words = box.Render(shown) + spread(box, room-ansi.StringWidth(shown))
	default:
		shown := fitLine("Search chats", room)
		words = box.Foreground(colourMuted).Render(shown) + spread(box, room-ansi.StringWidth(shown))
	}
	row := " " + box.Foreground(colourKey).Bold(true).Render(lead) + words + box.Foreground(colourMuted).Render(tail)
	if plain {
		return []string{row}
	}
	edge := lipgloss.NewStyle().Foreground(colourSearch)
	return []string{
		" " + edge.Render(strings.Repeat("▄", inner)),
		row,
		" " + edge.Render(strings.Repeat("▀", inner)),
	}
}

// The tabs the list is narrowed by, in order.
const (
	tabAll = iota
	tabUnread
	tabGroups
)

var tabNames = []string{"All", "Unread", "Groups"}

// tabLabels are the tabs as drawn, the chosen one in green and the count of
// waiting messages beside Unread.
func (a *app) tabLabels() []string {
	labels := make([]string, len(tabNames))
	for at, name := range tabNames {
		style := styleMuted
		if at == a.tab {
			style = styleTitle
		}
		labels[at] = style.Render(name)
		if at == tabUnread && a.unreadEverywhere > 0 {
			labels[at] += " " + styleUnread.Render(strconv.Itoa(a.unreadEverywhere))
		}
	}
	return labels
}

// tabGap is the room between two tabs.
const tabGap = 3

func (a *app) tabs() string {
	return " " + strings.Join(a.tabLabels(), strings.Repeat(" ", tabGap))
}

// tabAt is the tab drawn at a column of the tabs' row, or -1.
func (a *app) tabAt(column int) int {
	from := 1
	for at, label := range a.tabLabels() {
		to := from + ansi.StringWidth(label)
		if column >= from && column < to {
			return at
		}
		from = to + tabGap
	}
	return -1
}

// narrowed is the conversations the chosen tab lets through.
func (a *app) narrowed(chats []model.Chat) []model.Chat {
	if a.tab == tabAll {
		return chats
	}
	kept := make([]model.Chat, 0, len(chats))
	for _, chat := range chats {
		switch {
		case a.tab == tabUnread && chat.UnreadCount > 0,
			a.tab == tabGroups && (chat.IsGroup || strings.HasSuffix(chat.JID, "@g.us")):
			kept = append(kept, chat)
		}
	}
	return kept
}

// showChats puts conversations the daemon gave in the list, through the tab.
// The keys stay on the conversation they were on where it is still listed.
func (a *app) showChats(chats []model.Chat) {
	on := ""
	if chat, ok := a.selectedChat(); ok {
		on = chat.JID
	}
	a.loaded = chats
	a.chats = a.narrowed(chats)
	a.selected = min(a.selected, max(0, len(a.chats)-1))
	for at, chat := range a.chats {
		if chat.JID == on {
			a.selected = at
		}
	}
}

// chooseTab narrows the list to a tab, starting it from the top.
func (a *app) chooseTab(tab int) {
	a.tab = tab
	a.selected, a.chatTop = 0, 0
	a.showChats(a.loaded)
}

// account is the account's square at the foot of the list, with its name and
// how its connection is beside it. The square turns red when the connection
// is down; the dot beside the words is green when connected, yellow on the
// way, red when down.
func (a *app) account(width int) []string {
	colour, dot, said := colourDisc, colourBrand, styleMuted
	switch {
	case a.connectionDown():
		colour, dot, said = colourDanger, colourDanger, styleDanger
	case a.status.State != "connected":
		dot = colourWait
	}
	panel := lipgloss.NewStyle().Background(colourPanel)
	face := square(initials(a.accountName()), lipgloss.AdaptiveColor{Light: colour.Light.TrueColor, Dark: colour.Dark.TrueColor}, colourPanel)
	room := width - 1 - squareWidth - 2 - 1
	help := "[?]"
	name := fitLine(a.accountName(), room-gapBefore(help))
	where := a.connectionWords()
	if where == "" {
		where = "connecting…"
	}
	words := fitLine(capitalised(where), room-2)
	rows := []string{
		lipgloss.NewStyle().Foreground(colourLine).Render(strings.Repeat("─", width)),
		" " + face[0],
		" " + face[1] + "  " + panel.Bold(true).Render(name) +
			spread(panel, room-ansi.StringWidth(name)-ansi.StringWidth(help)) + panel.Foreground(colourMuted).Render(help),
		" " + face[2] + "  " + panel.Foreground(dot).Render(picture("●", "*")) + " " + panel.Inherit(said).Render(words),
	}
	for at := 1; at < len(rows); at++ {
		rows[at] = painted(rows[at], width, colourPanel, colourText)
	}
	return rows
}

// firstWord is the first word of a name that came from the account, or
// nothing when the name, once cleaned, has no word in it.
func firstWord(name string) string {
	if words := strings.Fields(safeLine(name)); len(words) > 0 {
		return words[0]
	}
	return ""
}

// capitalised is words with their first letter made a capital, as the bars
// write them.
func capitalised(words string) string {
	for at, r := range words {
		return words[:at] + string(unicode.ToUpper(r)) + words[at+len(string(r)):]
	}
	return words
}

// chatRowHeight is how many rows of the list one conversation takes: as many
// as its square, with the name and the time beside its middle and the last
// message under them.
const chatRowHeight = squareRows

// minRowWords is the least room a row keeps for its words. A list narrower
// than that and a square leaves its rows without squares.
const minRowWords = 8

// chatsShown is how many conversations a list this many rows tall has room
// for. It is one at the least, and the list is cut to the rows it has.
func chatsShown(height int) int {
	return max(1, height/chatRowHeight)
}

// chatRow is one conversation: a green bar down its side when it is the open
// one, its square, then its name with the time of the last message, and under
// them that message with how many are waiting at its end. The open
// conversation is tinted the whole height of its row, and the one the keys are
// on in a lighter shade.
func (a *app) chatRow(chat model.Chat, index, width int, now time.Time) []string {
	ground := colourList
	open := chat.JID == a.open.JID && a.open.JID != ""
	switch {
	case open:
		ground = colourRowOpen
	case index == a.selected && a.focus == paneChats:
		ground = colourRowKeys
	}
	base := lipgloss.NewStyle().Background(ground)
	bar := spread(base, 1)
	keys := index == a.selected && a.focus == paneChats
	switch {
	case keys:
		// The row the keys are on is marked, not only tinted, so that it
		// shows without colour; on the open row too.
		bar = base.Foreground(colourKey).Bold(true).Render(picture("›", ">"))
	case open:
		bar = base.Foreground(colourBrand).Render("▌")
	}
	title := safeLine(chat.Title)
	if title == "" {
		title = safeLine(shortJID(chat.JID))
	}
	room := width - 3
	var face []string
	if room >= squareWidth+2+minRowWords {
		face = square(initials(title), discColour(chat.JID), ground)
		room -= squareWidth + 2
	}

	// The time gives way to the name when there is not room for both.
	when, whenStyle := rowTime(chat.LastMessageAt, now), base.Foreground(colourMuted)
	if chat.UnreadCount > 0 {
		whenStyle = base.Foreground(colourBrand)
	}
	if ansi.StringWidth(when)+1+minRowWords > room {
		when = ""
	}
	name := fitLine(title, room-gapBefore(when))
	top := base.Bold(true).Render(name) + spread(base, room-ansi.StringWidth(name)-ansi.StringWidth(when)) + whenStyle.Render(when)

	// How many are waiting must not be the part that falls off the end, so
	// the message gives up the room for it.
	badge := ""
	if chat.UnreadCount > 0 {
		pill := lipgloss.NewStyle().Background(colourBrand).Foreground(colourBadgeText).Bold(true)
		if chat.MutedUntil > now.UnixMilli() {
			pill = pill.Background(colourMuted)
		}
		badge = pill.Render(fmt.Sprintf(" %d ", chat.UnreadCount))
	}
	ticks := chatTicks(chat, base)
	said := fitLine(chatPreview(chat), room-ansi.StringWidth(ticks)-gapBefore(badge))
	under := ticks + base.Foreground(colourMuted).Render(said) +
		spread(base, room-ansi.StringWidth(ticks)-ansi.StringWidth(said)-ansi.StringWidth(badge)) + badge

	lines := []string{spread(base, room), top, under}
	for at := range lines {
		left := bar + spread(base, 1)
		if keys && at != 1 {
			left = spread(base, 2) // one mark, beside the name
		}
		if face != nil {
			left += face[at] + spread(base, 2)
		}
		lines[at] = left + lines[at] + spread(base, 1)
	}
	return lines
}

// gapBefore is the room something at the end of a row takes, with the space
// that keeps it off the words before it.
func gapBefore(end string) int {
	if end == "" {
		return 0
	}
	return ansi.StringWidth(end) + 1
}

// spread is that many spaces on the row's own background.
func spread(base lipgloss.Style, cells int) string {
	if cells <= 0 {
		return ""
	}
	return base.Render(strings.Repeat(" ", cells))
}

// discColour is a conversation's own colour, picked by its address so it is
// the same one each time the list is drawn.
func discColour(jid string) lipgloss.AdaptiveColor {
	sum := fnv.New32a()
	sum.Write([]byte(jid))
	return discColours[sum.Sum32()%uint32(len(discColours))]
}

// senderColour is the colour of a writer's name in a group, picked by their
// address the same way as Theme.senderColor in the desktop client.
func senderColour(jid string) lipgloss.AdaptiveColor {
	sum := fnv.New32a()
	sum.Write([]byte(jid))
	return senderColours[sum.Sum32()%uint32(len(senderColours))]
}

// chatPreview is the last message as the desktop client's list says it: a
// voice note as its length, inside a group with who wrote it in front, and a
// conversation with nothing in it yet as such.
func chatPreview(chat model.Chat) string {
	text := safeLine(chat.LastMessagePreview)
	if text == "" {
		return "No messages yet"
	}
	if text == "Audio" && chat.LastMessageDuration > 0 {
		text = picture("🎤 ", "voice ") + runtimeOf(chat.LastMessageDuration)
	}
	if who := previewSender(chat); who != "" {
		text = who + ": " + text
	}
	return text
}

// previewSender is who wrote the last message: "You" for this account in any
// conversation, and inside a group the writer by their first name, a phone
// number when the address is one, and never the opaque number of a hidden
// address.
func previewSender(chat model.Chat) string {
	if chat.LastMessageFromMe {
		return "You"
	}
	if !chat.IsGroup && !strings.HasSuffix(chat.JID, "@g.us") {
		return ""
	}
	jid := safeLine(chat.LastMessageSenderJID)
	local := shortJID(jid)
	if name := firstWord(chat.LastMessageSenderName); name != "" && name != jid && name != local && name != "+"+local {
		return name
	}
	switch {
	case strings.HasSuffix(jid, "@s.whatsapp.net") && local != "":
		return "+" + local
	case local != "":
		return "Contact · " + local[max(0, len(local)-4):]
	}
	return "Group member"
}

// chatTicks are how far our own last message got, before it: one grey tick
// sent, two delivered, two blue read or played.
func chatTicks(chat model.Chat, base lipgloss.Style) string {
	if !chat.LastMessageFromMe || chat.LastMessageStatus == "" {
		return ""
	}
	switch chat.LastMessageStatus {
	case "read", "played":
		return base.Foreground(colourRead).Render("✓✓") + base.Render(" ")
	case "delivered":
		return base.Foreground(colourMuted).Render("✓✓") + base.Render(" ")
	}
	return base.Foreground(colourMuted).Render("✓") + base.Render(" ")
}

// rowTime is when a conversation last heard anything, kept short beside the
// name: the time today, "Yesterday", the day's short name within the week,
// and the day and month before that, with the year only when it is not this
// one.
func rowTime(milliseconds int64, now time.Time) string {
	if milliseconds <= 0 {
		return ""
	}
	when := time.UnixMilli(milliseconds).In(now.Location())
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	switch {
	case !when.Before(today):
		return when.Format("15:04")
	case !when.Before(today.AddDate(0, 0, -1)):
		return "Yesterday"
	case !when.Before(today.AddDate(0, 0, -6)):
		return when.Format("Mon")
	case when.Year() == now.Year():
		return when.Format("2 Jan")
	}
	return when.Format("2 Jan 2006")
}

func (a *app) accountName() string {
	if name := safeLine(a.status.UserName); name != "" {
		return name
	}
	return a.profile
}

// connectionDown is whether the account cannot reach WhatsApp from here: the
// daemon is not answering, or says it is not connected.
func (a *app) connectionDown() bool {
	switch a.status.State {
	case "", "connected", "connecting", "pairing":
		return a.statusFailed
	}
	return true
}

func (a *app) connectionWords() string {
	switch {
	case a.statusFailed:
		return "the daemon is not answering"
	case a.status.State == "connected" && (a.waitingHistory || a.loadingOlder):
		return "fetching older messages…"
	}
	switch a.status.State {
	case "connected":
		return "connected"
	case "connecting":
		return "connecting…"
	case "pairing":
		return "waiting for the phone"
	case "logged_out":
		return "not linked to a phone"
	case "":
		return ""
	}
	return "not connected"
}

// initials is up to two letters for a name: the first of each of its first
// two words, or the first two of a name of one word, in the order the
// terminal shows them.
func initials(name string) string {
	var picked []rune
	words := strings.Fields(name)
	for _, word := range words {
		for _, r := range word {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				picked = append(picked, unicode.ToUpper(r))
				break
			}
		}
		if len(picked) == 2 {
			break
		}
	}
	if len(picked) == 1 {
		picked = picked[:0]
		for _, r := range strings.Join(words, "") {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				picked = append(picked, unicode.ToUpper(r))
				if len(picked) == 2 {
					break
				}
			}
		}
	}
	if len(picked) == 0 {
		// A name with no letters or digits - "!!!?" - still shows its first
		// character, so that its square is never empty.
		if chars := []rune(unjoined(strings.Join(words, ""))); len(chars) > 0 {
			return string(chars[0])
		}
	}
	return visual(string(picked))
}
