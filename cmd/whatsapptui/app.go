package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/shukiv/whatsappgo/internal/model"
	"github.com/shukiv/whatsappgo/internal/rpc"
)

// pane names the half of the window the keyboard is in. The desktop client
// has a list beside a conversation; so does this.
type pane int

const (
	paneChats pane = iota
	paneConversation
)

type status struct {
	LoggedIn bool   `json:"logged_in"`
	State    string `json:"state"`
	UserName string `json:"user_name"`
	// Which account this is, which is how a reaction left from here is told
	// apart from everybody else's.
	UserJID string `json:"user_jid"`
}

// Messages the interface reacts to. Every one of them is something that
// happened elsewhere - the daemon answered, the daemon announced, the terminal
// resized - because the interface itself never blocks.
type (
	statusMsg       status
	statusFailedMsg struct{ err error }
	chatsMsg        []model.Chat
	eventMsg        rpc.Event
	failureMsg      struct{ err error }
)

type app struct {
	ctx     context.Context
	daemon  socket
	profile string

	width, height int
	focus         pane
	status        status
	// What the daemon listed, and the part of it the chosen tab lets
	// through, which is what is drawn and what the keys move through.
	loaded   []model.Chat
	chats    []model.Chat
	tab      int
	selected int
	chatTop  int
	failure  string

	// The search box above the list: whether it has the keys, and what was
	// last looked for in it.
	finding bool
	find    textinput.Model
	query   string

	// What each row of the conversation pane showed when it was last drawn,
	// and which message each row of the conversation belongs to, so that a
	// click goes where a key would have.
	hits       []hit
	lineOwners []int
	// Where the reply tag and the reply's × were last drawn: the tag's line of
	// the conversation, its columns and the message it answers, and the × row
	// of the message box.
	tagLine, tagFrom, tagTo, tagFor int
	answerRow                       int
	// The message the mouse is over, which carries the reply tag. It goes
	// with a key or the wheel, since those move what is under the mouse.
	hover string

	// The open conversation, and the page of it that has been read. The
	// generation counts how many times a conversation has been opened, so an
	// answer about one the reader has left can be recognised and dropped.
	open       model.Chat
	generation int
	// What the line under the open conversation's name says: who is in a
	// group, or when the other person was last there.
	members      string
	online       bool
	lastSeen     int64
	messages     []model.Message
	hasMore      bool
	nextBefore   int64
	nextBeforeID string
	unreadFrom   string
	unreadCount  int

	// What the list is showing, when it is not simply the conversations:
	// a search, or the archive.
	listing string

	// Which message the keys act on, and the first row of the conversation
	// that is on screen. The window follows the keyboard: whichever message
	// it is on stays visible.
	cursor int
	top    int

	// The message box, and what the message in it is for. Typing is reported
	// to the other person, which is why the window remembers what it last
	// said about it.
	input       textinput.Model
	picker      *emojiPicker
	recentEmoji []string
	// The folder the last file was chosen from, where the next choosing
	// starts.
	lastFolder string
	composing  bool
	// onlyAdmins is a group where only admins send and this account is not
	// one of them: it has no message box, as WhatsApp refuses what is sent.
	onlyAdmins  bool
	replyTo     string
	editing     string
	typing      bool
	typingToken int

	// The page named in what is being written, and what the daemon said
	// about it, so the message carries the preview the window would send.
	previewFor string
	preview    model.LinkPreview

	// The prompts laid over the conversation, when there are any: one of
	// several, or something to type.
	chooser *chooser
	prompt  *asking

	// The two numbers the desktop client keeps above its list.
	unreadEverywhere int
	archivedChats    int

	// Whether the daemon failed to say how the account is, which turns the
	// account's disc at the top of the list red.
	statusFailed bool
	// Whether the daemon has said how the account is at all, and how far
	// linking a phone has got while it has none.
	statusKnown bool
	link        linkState

	// The voice note playing, if one is.
	playing playback

	// A message being gone back to, and how many pages have been read
	// looking for it.
	seeking      string
	seekingPages int

	loadingOlder   bool
	waitingHistory bool
	askedHistory   map[string]bool

	events <-chan rpc.Event
}

func newApp(ctx context.Context, d socket, profile string) *app {
	if d == nil {
		d = noDaemon{}
	}
	return &app{ctx: ctx, daemon: d, profile: profile, width: 80, height: 24,
		askedHistory: map[string]bool{}, input: newComposer(), find: newFinder()}
}

func (a *app) Init() tea.Cmd {
	return tea.Batch(a.loadStatus(), a.loadChats(), a.counts(), a.nextEvent())
}

func (a *app) loadStatus() tea.Cmd {
	return func() tea.Msg {
		var s status
		if err := a.daemon.call(a.ctx, "status.get", nil, &s); err != nil {
			return statusFailedMsg{err}
		}
		return statusMsg(s)
	}
}

func (a *app) loadChats() tea.Cmd {
	return func() tea.Msg {
		var chats []model.Chat
		if err := a.daemon.call(a.ctx, "chats.list", map[string]any{"limit": 200}, &chats); err != nil {
			return failureMsg{err}
		}
		return chatsMsg(chats)
	}
}

// quiet makes a call whose answer the window has no use for. A read receipt
// that the daemon turned down is not something to put in front of the reader.
func (a *app) quiet(method string, params map[string]any) tea.Cmd {
	return func() tea.Msg {
		_ = a.daemon.call(a.ctx, method, params, nil)
		return nil
	}
}

// nextEvent waits for one announcement and asks for the next, which is how a
// channel is read inside this kind of program without blocking the interface.
func (a *app) nextEvent() tea.Cmd {
	if a.events == nil {
		a.events = a.daemon.follow(a.ctx)
	}
	return func() tea.Msg {
		evt, ok := <-a.events
		if !ok {
			return nil
		}
		return eventMsg(evt)
	}
}

func (a *app) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		a.width, a.height = msg.Width, msg.Height
	case statusMsg:
		wasLinking := a.linking()
		a.status = status(msg)
		a.statusKnown, a.statusFailed = true, false
		// A profile with no phone shows the QR code straight away, as the
		// window does; once linked, the conversations it now has are read.
		if a.linking() && !a.link.asked {
			a.link.asked = true
			return a, a.startLinking()
		}
		if wasLinking && a.status.LoggedIn {
			a.link = linkState{}
			return a, tea.Batch(a.loadChats(), a.counts())
		}
	case linkStartedMsg:
		if msg.err != nil {
			a.link.asked = false
			a.link.note = "WhatsApp gave no QR code: " + safeLine(msg.err.Error()) + ". Press c to try again."
		}
	case phoneCodeMsg:
		if msg.err != nil {
			a.link.note = "No code for that number: " + safeLine(msg.err.Error())
		} else {
			a.link.phone, a.link.note = msg.code, ""
		}
	case statusFailedMsg:
		a.statusFailed = true
		a.failure = safeLine(msg.err.Error())
	case chatsMsg:
		// A search or the archive being shown is asked again rather than
		// replaced by the whole list.
		switch {
		case a.query != "":
			return a, a.findChats(a.query)
		case a.listing == archiveListing:
			return a, a.archived()
		}
		a.showChats([]model.Chat(msg))
	case failureMsg:
		a.failure = safeLine(msg.err.Error())
	case pageMsg:
		return a, a.page(msg)
	case sendingMsg:
		return a, a.sending(msg)
	case oneMessageMsg:
		if msg.generation == a.generation && msg.chat == a.open.JID && msg.message.ID != "" {
			a.upsert(msg.message)
		}
	case openedMsg:
		if msg.generation == a.generation && msg.chat == a.open.JID && msg.message.ID != "" {
			a.upsert(msg.message)
			return a, a.handOverMedia(msg.message, msg.play)
		}
	case playingMsg:
		// One voice note plays at a time.
		a.stopPlaying()
		a.playing = playback{id: msg.id, command: msg.command}
		return a, listen(msg.command)
	case playedOutMsg:
		if a.playing.command == msg.command {
			a.playing = playback{}
		}
	case handedOverMsg:
		a.failure = "Opened " + safeLine(msg.what) + " in another program."
	case contactsMsg:
		return a, a.showContacts(msg)
	case stickersMsg:
		return a, a.showStickers(msg)
	case previewMsg:
		// Only while that page is still named in what is being written.
		if a.previewFor == msg.address && strings.Contains(a.input.Value(), msg.address) {
			a.preview = msg.preview
		}
	case countsMsg:
		a.unreadEverywhere, a.archivedChats = msg.unread, msg.archived
	case infoMsg:
		return a, a.showInfo(model.ChatInfo(msg))
	case sharedMsg:
		return a, a.showShared(msg)
	case labelsMsg:
		return a, a.showLabels(msg)
	case foundChatsMsg:
		// An answer to something typed before the last letter is not what
		// the box now says.
		if msg.query != archiveListing && msg.query != a.query {
			return a, nil
		}
		fresh := msg.query != a.listing
		a.showChats(msg.chats)
		if fresh {
			a.selected, a.chatTop = 0, 0
		}
		a.listing = msg.query
	case presenceMsg:
		if msg.chat == a.open.JID {
			a.lastSeen = max(a.lastSeen, msg.lastSeen)
		}
	case onDateMsg:
		if msg.chat != a.open.JID || msg.messageID == "" {
			a.failure = "Nothing was said on that day in this conversation."
			return a, nil
		}
		a.focus = paneConversation
		a.composing = false
		a.input.Blur()
		return a, a.seek(msg.messageID)
	case exportedMsg:
		a.failure = "Written to " + msg.path
	case replaceFileMsg:
		return a, a.exportPrompt(msg.chat, true)
	case closeOpenMsg:
		a.open, a.messages = model.Chat{}, nil
		a.cursor, a.top = 0, 0
		a.focus = paneChats
		a.composing = false
		a.input.Blur()
	case revisionsMsg:
		return a, a.showRevisions([]model.MessageRevision(msg))
	case starredMsg:
		return a, a.showStarred([]model.Message(msg))
	case typingMsg:
		// Only the last keystroke's wait reports anything. The same pause is
		// when a page named in the message is looked up, for the same reason:
		// not on every letter struck.
		if int(msg) == a.typingToken {
			return a, tea.Batch(a.reportTyping(a.composing && strings.TrimSpace(a.input.Value()) != ""),
				a.linkPreview(a.input.Value()))
		}
	case eventMsg:
		// Whatever the announcement asks for, listening goes on: a client
		// that stops after one goes quiet for the rest of the session.
		return a, tea.Batch(a.announcement(rpc.Event(msg)), a.nextEvent())
	case tea.KeyMsg:
		a.hover = ""
		return a, a.key(msg)
	case tea.MouseMsg:
		// The linking screen has nothing to click; its keys are on the footer.
		if a.linking() {
			return a, nil
		}
		return a, a.mouse(msg)
	}
	return a, nil
}

// page takes a page of messages that arrived, if it is still about the
// conversation that asked for it.
func (a *app) page(msg pageMsg) tea.Cmd {
	if msg.generation != a.generation || msg.chat != a.open.JID {
		return nil
	}
	switch msg.mode {
	case pageOpen, pageReset:
		a.messages = msg.page.Messages
		a.unreadFrom, a.unreadCount = msg.page.FirstUnreadID, msg.page.UnreadCount
		// A conversation opens at its newest message, as it does in the
		// desktop client.
		a.cursor, a.top = max(0, len(a.messages)-1), 0
	case pageOlder:
		a.loadingOlder, a.waitingHistory = false, false
		// Older messages go in above, so the message the keyboard was on is
		// now further down the conversation. It must not be left pointing at
		// a different one.
		a.cursor += a.prepend(msg.page.Messages)
	}
	a.hasMore = msg.page.HasMore
	a.nextBefore, a.nextBeforeID = msg.page.NextBefore, msg.page.NextBeforeID
	if msg.mode == pageOpen {
		return a.acknowledgeOpen()
	}
	if a.seeking != "" {
		return a.seek(a.seeking)
	}
	if !a.hasMore {
		// The daemon has served everything it holds. Whether the account has
		// more is a question only the account can answer.
		return a.requestHistory()
	}
	return nil
}

// announcement is what the daemon says happened, which is the same stream the
// desktop client follows, so both windows answer to the same moment.
func (a *app) announcement(evt rpc.Event) tea.Cmd {
	if strings.HasPrefix(evt.Event, "pairing.") {
		a.linkAnnouncement(evt)
	}
	switch evt.Event {
	case "message.upsert":
		var message model.Message
		if !eventData(evt, &message) || message.ChatJID != a.open.JID || a.open.JID == "" {
			return a.loadChats()
		}
		wasNewest := a.cursor == len(a.messages)-1
		a.upsert(message)
		// Somebody reading the newest message follows the conversation as it
		// arrives; somebody who had scrolled back stays where they were.
		if wasNewest {
			a.cursor = len(a.messages) - 1
		}
		return tea.Batch(a.acknowledgeIncoming(message), a.loadChats())
	case "message.receipt":
		var receipt struct {
			ChatJID   string   `json:"chat_jid"`
			IDs       []string `json:"message_ids"`
			Status    string   `json:"status"`
			Timestamp int64    `json:"timestamp"`
		}
		if eventData(evt, &receipt) && receipt.ChatJID == a.open.JID && a.open.JID != "" {
			a.applyReceipt(receipt.IDs, receipt.Status, receipt.Timestamp)
		}
		return a.loadChats()
	case "message.revoked", "message.reaction", "message.edited", "message.pinned":
		var about struct {
			ChatJID   string `json:"chat_jid"`
			MessageID string `json:"message_id"`
		}
		if eventData(evt, &about) && about.ChatJID == a.open.JID && a.open.JID != "" {
			return a.refreshOne(about.MessageID)
		}
	case "message.starred":
		var about struct {
			ChatJID   string `json:"chat_jid"`
			MessageID string `json:"message_id"`
			Starred   bool   `json:"starred"`
		}
		// A star set on the phone reaches the window only as this, so the open
		// conversation has to answer to it and not only to its own keys.
		if eventData(evt, &about) && about.ChatJID == a.open.JID && a.open.JID != "" {
			a.applyStar(about.MessageID, about.Starred)
		}
	case "chat.updated", "chat.deleted", "chat.cleared", "directory.synced", "labels.updated":
		return a.loadChats()
	case "group.updated":
		// Its admins may have changed who can send in it.
		var about struct {
			JID string `json:"jid"`
		}
		if eventData(evt, &about) && about.JID == a.open.JID && a.open.JID != "" {
			return a.askSending(a.open.JID, a.generation)
		}
	case "history.synced":
		var synced struct {
			ChatJIDs []string `json:"chat_jids"`
		}
		asks := []tea.Cmd{a.loadChats()}
		if eventData(evt, &synced) && a.open.JID != "" {
			for _, jid := range synced.ChatJIDs {
				if jid == a.open.JID {
					asks = append(asks, a.refreshOpen())
					break
				}
			}
		}
		if a.waitingHistory && a.open.JID != "" && !a.loadingOlder {
			// The page this was asked for is now the daemon's to serve.
			a.waitingHistory, a.loadingOlder = false, true
			asks = append(asks, a.loadPage(a.open.JID, a.generation, a.nextBefore, a.nextBeforeID, pageSize, pageOlder))
		}
		return tea.Batch(asks...)
	case "connection.changed", "pairing.success", "profile.changed":
		return a.loadStatus()
	case "contact.presence":
		var seen struct {
			JID         string `json:"jid"`
			Unavailable bool   `json:"unavailable"`
			LastSeen    int64  `json:"last_seen"`
		}
		if eventData(evt, &seen) && seen.JID == a.open.JID && a.open.JID != "" {
			a.online = !seen.Unavailable
			a.lastSeen = max(a.lastSeen, seen.LastSeen)
		}
	case "daemon.error":
		var about struct {
			Message string `json:"message"`
		}
		if eventData(evt, &about) && about.Message != "" {
			a.failure = safeLine(about.Message)
		}
	}
	return nil
}

func (a *app) key(msg tea.KeyMsg) tea.Cmd {
	// Control-C always quits. While the message box has the keyboard, every
	// other key is part of a message - including q.
	if msg.Type == tea.KeyCtrlC {
		return tea.Quit
	}
	// A prompt has the keyboard while it is up, so that j and k move through
	// it rather than through what is behind it.
	if a.prompt != nil {
		return a.promptKey(msg)
	}
	if a.linking() {
		return a.linkKey(msg)
	}
	if a.chooser != nil {
		return a.chooserKey(msg)
	}
	if a.picker != nil {
		return a.pickerKey(msg)
	}
	if a.finding {
		return a.findKey(msg)
	}
	if a.composing {
		return a.composerKey(msg)
	}
	switch msg.String() {
	case "q":
		return tea.Quit
	case "?":
		return a.help()
	case "m":
		return a.chatMenu()
	case "/":
		return a.startFinding()
	case "tab":
		if a.focus == paneChats {
			a.focus = paneConversation
			// A narrow window held the receipts back while it showed the list.
			if a.narrow() {
				return a.acknowledgeOpen()
			}
		} else {
			a.focus = paneChats
		}
		return nil
	}
	if a.focus == paneChats {
		return a.chatsKey(msg)
	}
	return a.conversationKey(msg)
}

func (a *app) chatsKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "down", "j":
		if a.selected < len(a.chats)-1 {
			a.selected++
		}
	case "up", "k":
		if a.selected > 0 {
			a.selected--
		}
	case "enter", "l", "right":
		if chat, ok := a.selectedChat(); ok {
			// Opening a conversation leaves the keyboard in the message box,
			// which is where the desktop client leaves it: clicking a
			// conversation in the sidebar is usually the start of answering
			// it.
			return tea.Batch(a.openChat(chat), a.enterComposer())
		}
	case "r":
		return tea.Batch(a.loadStatus(), a.loadChats(), a.counts())
	case "1", "2", "3":
		a.chooseTab(int(msg.String()[0] - '1'))
	case "esc":
		// Back from a search or the archive to the whole list.
		if a.listing != "" || a.query != "" {
			return a.stopFinding()
		}
	case "A":
		return a.archived()
	case "M":
		return a.markAllReadPrompt()
	}
	return nil
}

func (a *app) conversationKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "h", "left", "esc":
		a.focus = paneChats
	case "up", "k":
		// Moving off the top of what is loaded is what asks for more.
		if a.cursor > 0 {
			a.cursor--
			return nil
		}
		return a.loadOlder()
	case "down", "j":
		if a.cursor < len(a.messages)-1 {
			a.cursor++
		}
	case "g", "home":
		a.cursor = 0
		return a.loadOlder()
	case "G", "end":
		a.cursor = max(0, len(a.messages)-1)
	case "i", "enter":
		return a.enterComposer()
	case "r":
		return a.replyToSelected()
	case "e":
		return a.editSelected()
	case "o":
		return a.openSelected()
	case "a":
		return a.attachMenu()
	case ":":
		return a.openEmoji()
	case "x":
		return a.reactPrompt()
	case "s":
		return a.toggleStar()
	case "p":
		return a.pinPrompt()
	case "f":
		return a.forwardPrompt()
	case "d":
		return a.deletePrompt()
	case "v":
		return a.revisions()
	case "S":
		return a.starred()
	case "ctrl+r":
		return a.refreshOpen()
	}
	return nil
}

// selectedChat is the conversation the keyboard is on, if there is one.
func (a *app) selectedChat() (model.Chat, bool) {
	if a.selected < 0 || a.selected >= len(a.chats) {
		return model.Chat{}, false
	}
	return a.chats[a.selected], true
}

// narrowWidth is the width below which the window shows one pane at a time.
// A phone's terminal is 40 to 60 columns, too narrow for the list beside a
// conversation.
const narrowWidth = 80

func (a *app) narrow() bool { return a.width < narrowWidth }

// chatShown is whether a narrow window shows the conversation pane rather than
// the list. Questions, menus and the emoji picker are drawn in that pane, so
// they show it whichever pane has the keys.
func (a *app) chatShown() bool {
	return a.focus == paneConversation || a.prompt != nil || a.chooser != nil || a.picker != nil
}

// layout is how the window is divided: the list, its border, the conversation
// beside it, and how many rows they have between the title and the key help.
// A narrow window gives the whole width to the pane it shows. With the list
// hidden the conversation starts at column 0, so listWidth is -1 and the mouse
// still finds the pane at listWidth+1.
func (a *app) layout() (listWidth, paneWidth, paneHeight int) {
	paneHeight = max(1, a.height-2)
	if a.narrow() {
		if a.chatShown() {
			return -1, a.width, paneHeight
		}
		return a.width, 0, paneHeight
	}
	listWidth = a.width / 3
	if listWidth < 24 {
		listWidth = 24
	}
	if listWidth > a.width-20 {
		listWidth = max(12, a.width-20)
	}
	paneWidth = max(12, a.width-listWidth-1)
	return listWidth, paneWidth, paneHeight
}

func (a *app) View() string {
	listWidth, paneWidth, paneHeight := a.layout()
	rows := make([]string, 0, a.height)
	rows = append(rows, anchored(region(a.header(a.width), a.width, 1, colourHead)[0]))
	if a.linking() {
		for _, row := range region(a.linkingLines(a.width, paneHeight), a.width, paneHeight, colourBack) {
			rows = append(rows, anchored(row))
		}
	} else if a.narrow() {
		var shown []string
		if a.chatShown() {
			shown = region(a.conversation(paneWidth, paneHeight), paneWidth, paneHeight, colourBack)
		} else {
			shown = region(a.sidebar(listWidth, paneHeight), listWidth, paneHeight, colourList)
		}
		for _, row := range shown {
			rows = append(rows, anchored(row))
		}
	} else {
		list := region(a.sidebar(listWidth, paneHeight), listWidth, paneHeight, colourList)
		pane := region(a.conversation(paneWidth, paneHeight), paneWidth, paneHeight, colourBack)
		border := painted(lipgloss.NewStyle().Foreground(colourLine).Render("│"), 1, colourBack, colourLine)
		for at := range list {
			rows = append(rows, anchored(list[at])+border+anchored(pane[at]))
		}
	}
	return strings.Join(append(rows, anchored(region(a.footer(a.width), a.width, 1, colourFoot)[0])), "\n")
}

// header is the bar across the top: the name of the program and how the
// connection is on the left, how many messages are waiting and whose account
// this is on the right.
func (a *app) header(width int) string {
	dot, said := colourBrand, styleMuted
	switch {
	case a.connectionDown():
		dot, said = colourDanger, styleDanger
	case a.status.State != "connected":
		dot = colourWait
	}
	where := a.connectionWords()
	if where == "" {
		where = "connecting…"
	}
	divider := lipgloss.NewStyle().Foreground(colourLine).Render("│")
	left := " " + styleTitle.Render(picture("▰ ", "")+"WhatsAppGo") + "  " + divider + "  " +
		lipgloss.NewStyle().Foreground(dot).Render(picture("●", "*")) + " " + said.Render(capitalised(where))
	if a.listing != "" {
		left += styleMuted.Render("  ·  " + safeLine(a.listing))
	}
	var right []string
	if a.unreadEverywhere > 0 {
		right = append(right, styleMuted.Render(fmt.Sprintf("%d unread", a.unreadEverywhere)))
	}
	if a.archivedChats > 0 {
		right = append(right, styleMuted.Render(fmt.Sprintf("%d archived", a.archivedChats)))
	}
	who := visual(safeLine(a.status.UserName))
	if who == "" {
		who = a.profile
	}
	right = append(right, lipgloss.NewStyle().Bold(true).Render(who))
	end := strings.Join(right, "  "+divider+"  ") + " "
	gap := width - ansi.StringWidth(left) - ansi.StringWidth(end)
	if gap < 2 {
		return left
	}
	return left + strings.Repeat(" ", gap) + end
}

// chatList draws as many conversations as the window has rows for. A height
// sets only how tall the pane is at least, so a list longer than the window
// would push the title off the top of the screen. It moves only as far as it
// takes to show the conversation the keyboard is on.
func (a *app) chatList(width, height int) string {
	if len(a.chats) == 0 {
		return "\n " + styleMuted.Render(pick(a.query != "" || a.tab != tabAll, "Nothing here", "No conversations yet"))
	}
	fits := chatsShown(height)
	top := min(a.chatTop, max(0, len(a.chats)-fits))
	switch {
	case a.selected < top:
		top = max(0, a.selected)
	case a.selected >= top+fits:
		top = a.selected - fits + 1
	}
	a.chatTop = top
	end := min(len(a.chats), top+fits)
	now := time.Now()
	lines := make([]string, 0, (end-top)*chatRowHeight)
	for i := top; i < end; i++ {
		lines = append(lines, a.chatRow(a.chats[i], i, width, now)...)
	}
	// A window too short for even one whole conversation shows what it can.
	return strings.Join(lines[:min(len(lines), max(1, height))], "\n")
}

// conversation draws the open conversation, with the title above it and the
// message box below. The newest message sits at the bottom, as it does in the
// desktop client, and the window holds whichever message the keyboard is on.
func (a *app) conversation(width, height int) string {
	a.hits = nil
	// A question stands off the line between the panes, as the messages do.
	inset := func(block string) string { return "  " + strings.ReplaceAll(block, "\n", "\n  ") }
	if a.prompt != nil {
		return inset(a.promptLines(max(1, width-2)))
	}
	if a.chooser != nil {
		return inset(a.chooserLines(max(1, width-2), height))
	}
	if a.picker != nil {
		return a.pickerLines(width, height)
	}
	lines, from, to := a.conversationLines(width)
	head := a.conversationHead(width)
	box, bar := a.composerLines(width)
	room := max(1, height-len(head)-len(box))
	// Start at the bottom, then move only as far as it takes to show the
	// message the keyboard is on - all of its bubble, not only its last row.
	a.top = max(0, len(lines)-room)
	// The row above the bubble is shown with it, as its reply tag is drawn
	// there. It is held whether the tag is there or on the bubble under the
	// mouse, so the messages stay still while the tag follows the mouse.
	if from >= 1 {
		from--
	}
	if to >= 0 && from < a.top {
		a.top = from
	}
	end := min(len(lines), a.top+room)
	rows := append(head, lines[a.top:end]...)
	for at := range head {
		a.hits = append(a.hits, hit{message: -1, item: -1, head: at == headNameRow, back: a.narrow()})
	}
	for at := a.top; at < end; at++ {
		shown := nothing
		if at < len(a.lineOwners) {
			shown.message = a.lineOwners[at]
		}
		shown.tag = at == a.tagLine
		shown.line = true
		a.hits = append(a.hits, shown)
	}
	for len(rows) < height-len(box) {
		rows = append(rows, "")
		a.hits = append(a.hits, nothing)
	}
	for at := range box {
		if a.onlyAdmins {
			a.hits = append(a.hits, nothing)
			continue
		}
		a.hits = append(a.hits, hit{message: -1, item: -1, composer: true, bar: at == bar, drop: at == a.answerRow})
	}
	return strings.Join(append(rows, box...), "\n")
}

func (a *app) footer(width int) string {
	if a.failure != "" {
		// What went wrong is often quoted back from the daemon, and a daemon
		// answer can carry an account's own text inside it.
		return " " + styleDanger.Render(safeLine(a.failure))
	}
	return keyHints(width, a.hints())
}

// hints is the keys that work now, each a key and what it does.
func (a *app) hints() string {
	if a.prompt != nil {
		return "enter accept · esc back"
	}
	if a.linking() {
		return "p phone number · c QR code · q quit"
	}
	if a.chooser != nil {
		if a.chooser.footer != "" {
			return a.chooser.footer
		}
		return "enter choose · j/k move · 1-9 pick · esc back"
	}
	if a.picker != nil {
		return "enter put it in · arrows move · tab next group · type to search · ctrl+s stickers · esc back"
	}
	if a.finding {
		return "enter open · ↑/↓ move · esc clear · tab leave · ctrl+c quit"
	}
	if a.composing {
		if a.editing != "" || a.replyTo != "" {
			return "enter send · esc drop the reply · ctrl+o attach · ctrl+g emoji · tab list · ctrl+c quit"
		}
		return "enter send · esc stop typing · ctrl+o attach · ctrl+g emoji · tab list · ctrl+c quit"
	}
	if a.focus == paneConversation {
		open := "o open"
		if message, ok := a.selectedMessage(); ok && message.Kind == "audio" {
			open = pick(a.playing.id == message.ID && a.playing.command != nil, "o stop", "o play")
		}
		back := pick(a.narrow(), "esc list · ", "")
		if a.onlyAdmins {
			return back + open + " · x react · ? keys · q quit"
		}
		return back + "i write · " + open + " · a attach · r reply · x react · ? keys · q quit"
	}
	return "enter open · / search · 1-3 tabs · m menu · A archive · ? keys · q quit"
}

// keyHints draws hints the way the bar at the foot has them: each key in
// bold blue with what it does after it, the key that quits in red, spread
// across the bar when they fit and close together when they do not.
func keyHints(width int, hints string) string {
	parts := strings.Split(hints, " · ")
	drawn := make([]string, 0, len(parts))
	used := 0
	for _, part := range parts {
		key, does, _ := strings.Cut(part, " ")
		style := lipgloss.NewStyle().Bold(true).Foreground(colourKey)
		if does == "quit" {
			style = style.Foreground(colourDanger)
		}
		hint := style.Render(keyName(key)) + " " + styleMuted.Render(capitalised(does))
		drawn = append(drawn, hint)
		used += ansi.StringWidth(hint)
	}
	if len(drawn) < 2 {
		return " " + strings.Join(drawn, "")
	}
	gap := (width - 2 - used) / (len(drawn) - 1)
	if gap < 3 {
		return " " + strings.Join(drawn, "  ")
	}
	extra := (width - 2 - used) % (len(drawn) - 1)
	var line strings.Builder
	line.WriteString(" ")
	for at, hint := range drawn {
		line.WriteString(hint)
		if at < len(drawn)-1 {
			line.WriteString(strings.Repeat(" ", gap+pickInt(at < extra, 1, 0)))
		}
	}
	return line.String()
}

// keyName writes a key the way the bar shows it: Enter, Esc, Tab, Ctrl+O.
func keyName(key string) string {
	if len(key) <= 1 {
		return key
	}
	parts := strings.Split(key, "+")
	for at, part := range parts {
		if len(part) > 1 && part != "j/k" && part != "1-9" && part != "1-3" && part != "↑/↓" {
			parts[at] = capitalised(part)
		} else if len(part) == 1 && at > 0 {
			parts[at] = strings.ToUpper(part)
		}
	}
	return strings.Join(parts, "+")
}

func pickInt(when bool, yes, no int) int {
	if when {
		return yes
	}
	return no
}
