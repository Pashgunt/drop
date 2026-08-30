// Package tui — Bubble Tea UI on top of app.DI.
//
// Five panes: Peers, Pending, Receiving, Sending, History. A scrollable
// Log below and a status/input bar at the bottom. A file picker opens on
// `s`; free-form commands via `:`. Quit confirmation on `q` if there are
// active transfers.
package tui

import (
	"context"
	"fmt"
	"ldrop/app"
	"ldrop/config"
	"ldrop/dto"
	"ldrop/utils"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/filepicker"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

const (
	panePeers = iota
	paneOffers
	paneRecvs
	paneSends
	paneHistory
	paneCount
)

var paneNames = [...]string{"Peers", "Pending", "Receiving", "Sending", "History"}

type tickMsg time.Time
type logMsg string

// LogChan receives log lines pushed by main/slog handler.
var LogChan = make(chan string, 256)

type Model struct {
	di  *app.DI
	cfg *config.Config
	ctx context.Context

	width, height int
	focus         int
	cursors       [paneCount]int

	peers   []app.Peer
	pending []*app.Offer
	recvs   []*app.ActiveTransfer
	sends   []*app.ActiveSend
	history []app.HistoryEntry

	logs         []string
	logScroll    int // 0 = tail; positive = scrolled up N lines

	input     textinput.Model
	inputMode string // "" | "send" | "cmd"
	picker    filepicker.Model
	pickerOn  bool

	message      string
	confirmQuit  bool
	quitting     bool
}

func New(di *app.DI, cfg *config.Config, ctx context.Context) Model {
	ti := textinput.New()
	ti.Prompt = ""
	ti.CharLimit = 512

	fp := filepicker.New()
	fp.CurrentDirectory, _ = homeOrCwd()
	fp.ShowHidden = true
	fp.FileAllowed = true
	fp.DirAllowed = false // Enter в каталоге = зайти; для папки используй S
	fp.AllowedTypes = nil
	fp.SetHeight(15)

	return Model{
		di:      di,
		cfg:     cfg,
		ctx:     ctx,
		input:   ti,
		picker:  fp,
		focus:   paneOffers,
		width:   80,
		height:  24,
		logs:    make([]string, 0, 256),
	}
}

func (m Model) Init() tea.Cmd {
	return tea.Batch(tick(), listenLogs(), m.picker.Init())
}

func tick() tea.Cmd {
	return tea.Tick(200*time.Millisecond, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func listenLogs() tea.Cmd {
	return func() tea.Msg {
		s := <-LogChan
		return logMsg(s)
	}
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.picker.SetHeight(maxInt(6, msg.Height-6))
		return m, nil

	case tickMsg:
		m.refresh()
		return m, tick()

	case logMsg:
		s := strings.TrimRight(string(msg), "\r\n")
		if s != "" {
			m.logs = append(m.logs, s)
			if len(m.logs) > 500 {
				m.logs = m.logs[len(m.logs)-500:]
			}
		}
		return m, listenLogs()

	case tea.KeyMsg:
		switch {
		case m.pickerOn:
			return m.updatePicker(msg)
		case m.confirmQuit:
			return m.updateConfirmQuit(msg)
		case m.inputMode != "":
			return m.updateInput(msg)
		default:
			return m.updateNormal(msg)
		}
	}
	// Не-Key/Tick/Log сообщения (readDirMsg от filepicker и т.п.)
	// нужно прокинуть в picker, иначе он не получит список файлов.
	var cmd tea.Cmd
	m.picker, cmd = m.picker.Update(msg)
	return m, cmd
}

func (m *Model) refresh() {
	if m.di.Peers != nil {
		m.peers = m.di.Peers.List()
	}
	m.pending = m.di.Offers.List()
	m.recvs = m.di.Offers.ActiveList()
	m.sends = m.di.Sender.List()
	if m.di.History != nil {
		m.history = m.di.History.List()
	}
	m.clampCursors()
}

func (m *Model) clampCursors() {
	sizes := [paneCount]int{
		len(m.peers), len(m.pending), len(m.recvs), len(m.sends), len(m.history),
	}
	for i, sz := range sizes {
		if m.cursors[i] >= sz {
			m.cursors[i] = maxInt(0, sz-1)
		}
	}
}

func (m Model) updateNormal(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q", "ctrl+c":
		if len(m.sends)+len(m.recvs) > 0 {
			m.confirmQuit = true
			return m, nil
		}
		m.quitting = true
		return m, tea.Quit
	case "tab":
		m.focus = (m.focus + 1) % paneCount
	case "shift+tab":
		m.focus = (m.focus - 1 + paneCount) % paneCount
	case "up", "k":
		m.cursors[m.focus] = maxInt(0, m.cursors[m.focus]-1)
	case "down", "j":
		m.cursors[m.focus]++
		m.clampCursors()
	case "pgup":
		m.logScroll += 10
	case "pgdown":
		m.logScroll = maxInt(0, m.logScroll-10)
	case "home":
		m.logScroll = len(m.logs)
	case "end":
		m.logScroll = 0
	case "a":
		m.acceptFocused()
	case "r":
		m.rejectFocused()
	case "A":
		for _, o := range m.pending {
			if o.Decide(true) {
				m.message = fmt.Sprintf("accepted %s", o.ID)
			}
		}
	case "R":
		for _, o := range m.pending {
			if o.Decide(false) {
				m.message = fmt.Sprintf("rejected %s", o.ID)
			}
		}
	case "c":
		m.cancelFocused()
	case "f":
		m.forgetFocused()
	case "s":
		m.pickerOn = true
		return m, m.picker.Init()
	case "S":
		m.startInput("send", "path(s): ")
	case ":":
		m.startInput("cmd", ": ")
	case "?":
		m.message = "s=pick file  S=type path  a/r=accept/reject  A/R=all  c=cancel  f=forget  Tab=pane  ↑↓ move  PgUp/PgDn log  :=cmd  q=quit"
	}
	return m, nil
}

func (m Model) updatePicker(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.pickerOn = false
		return m, nil
	case ".":
		// Отправить текущую директорию (папку) как есть.
		m.pickerOn = false
		m.doSend(fmt.Sprintf("%q", m.picker.CurrentDirectory))
		return m, nil
	case "g":
		// Прыжок в произвольный путь: открываем textinput поверх picker.
		m.inputMode = "goto"
		m.input.Prompt = "goto: "
		m.input.SetValue(m.picker.CurrentDirectory)
		m.input.CursorEnd()
		m.input.Focus()
		return m, nil
	}
	var cmd tea.Cmd
	m.picker, cmd = m.picker.Update(msg)
	if didSelect, path := m.picker.DidSelectFile(msg); didSelect {
		m.pickerOn = false
		m.doSend(fmt.Sprintf("%q", path))
		return m, nil
	}
	return m, cmd
}

func (m Model) updateConfirmQuit(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch strings.ToLower(msg.String()) {
	case "y":
		m.quitting = true
		return m, tea.Quit
	case "n", "esc":
		m.confirmQuit = false
	}
	return m, nil
}

func (m *Model) startInput(kind, prompt string) {
	m.inputMode = kind
	m.input.Prompt = prompt
	m.input.SetValue("")
	m.input.Focus()
}

func (m Model) updateInput(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.inputMode = ""
		m.input.Blur()
		return m, nil
	case "enter":
		val := strings.TrimSpace(m.input.Value())
		kind := m.inputMode
		m.inputMode = ""
		m.input.Blur()
		if val == "" {
			return m, nil
		}
		switch kind {
		case "send":
			m.doSend(val)
		case "cmd":
			m.doCommand(val)
		case "goto":
			// Expand ~, jump picker into val (must be a directory).
			p := expandHome(val)
			if info, err := osStat(p); err == nil && info.IsDir() {
				m.picker.CurrentDirectory = p
				return m, m.picker.Init()
			}
			m.message = "goto: not a directory: " + p
		}
		return m, nil
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

func (m *Model) doSend(raw string) {
	paths, err := parsePaths(raw)
	if err != nil {
		m.message = "send: " + err.Error()
		return
	}
	session, err := dto.NewShareSession(paths)
	if err != nil {
		m.message = "send: " + err.Error()
		return
	}
	id, err := m.di.Sender.Send(m.ctx, session)
	if err != nil {
		m.message = "send: " + err.Error()
		return
	}
	m.message = fmt.Sprintf("share [%s] started (%d items)", id, len(session.Items))
}

func (m *Model) doCommand(raw string) {
	fields := strings.Fields(raw)
	if len(fields) == 0 {
		return
	}
	switch fields[0] {
	case "send":
		if len(fields) < 2 {
			m.message = "send: need path"
			return
		}
		m.doSend(strings.TrimSpace(strings.TrimPrefix(raw, "send")))
	case "cancel":
		if len(fields) < 2 {
			m.message = "cancel: need id"
			return
		}
		if id, ok := m.di.Offers.CancelActive(fields[1]); ok {
			m.message = fmt.Sprintf("cancelled recv [%s]", id)
			return
		}
		if id, ok := m.di.Sender.Cancel(fields[1]); ok {
			m.message = fmt.Sprintf("cancelled send [%s]", id)
			return
		}
		m.message = "cancel: not found"
	case "accept", "reject":
		if len(fields) < 2 {
			m.message = fields[0] + ": need id"
			return
		}
		if o, ok := m.di.Offers.Find(fields[1]); ok {
			o.Decide(fields[0] == "accept")
			m.message = fmt.Sprintf("%s [%s]", fields[0], o.ID)
			return
		}
		m.message = fields[0] + ": not found"
	case "forget":
		if len(fields) < 2 {
			m.message = "forget: need device name"
			return
		}
		if m.di.KnownHosts != nil {
			_ = m.di.KnownHosts.Set(fields[1], "")
			m.message = "forgot " + fields[1]
		}
	default:
		m.message = "unknown: " + fields[0]
	}
}

func (m *Model) acceptFocused() {
	if m.focus != paneOffers || len(m.pending) == 0 {
		return
	}
	o := m.pending[m.cursors[paneOffers]]
	if o.Decide(true) {
		m.message = fmt.Sprintf("accepted [%s]", o.ID)
	}
}

func (m *Model) rejectFocused() {
	if m.focus != paneOffers || len(m.pending) == 0 {
		return
	}
	o := m.pending[m.cursors[paneOffers]]
	if o.Decide(false) {
		m.message = fmt.Sprintf("rejected [%s]", o.ID)
	}
}

func (m *Model) cancelFocused() {
	switch m.focus {
	case paneRecvs:
		if len(m.recvs) == 0 {
			return
		}
		a := m.recvs[m.cursors[paneRecvs]]
		if id, ok := m.di.Offers.CancelActive(a.ID); ok {
			m.message = fmt.Sprintf("cancelled recv [%s]", id)
		}
	case paneSends:
		if len(m.sends) == 0 {
			return
		}
		a := m.sends[m.cursors[paneSends]]
		if id, ok := m.di.Sender.Cancel(a.ID); ok {
			m.message = fmt.Sprintf("cancelled send [%s]", id)
		}
	}
}

func (m *Model) forgetFocused() {
	if m.di.KnownHosts == nil {
		return
	}
	switch m.focus {
	case paneOffers:
		if len(m.pending) == 0 {
			return
		}
		o := m.pending[m.cursors[paneOffers]]
		_ = m.di.KnownHosts.Set(o.From, "")
		m.message = "forgot " + o.From
	case panePeers:
		if len(m.peers) == 0 {
			return
		}
		p := m.peers[m.cursors[panePeers]]
		_ = m.di.KnownHosts.Set(p.DeviceName, "")
		m.message = "forgot " + p.DeviceName
	}
}

// ---------- Rendering ----------

var (
	titleStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("14"))
	dimStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("240"))
	activeBar  = lipgloss.NewStyle().Foreground(lipgloss.Color("10"))
	pendingBar = lipgloss.NewStyle().Foreground(lipgloss.Color("11"))
	borderSty  = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).Padding(0, 1)
	focusSty   = borderSty.BorderForeground(lipgloss.Color("12"))
	msgStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("13"))
	warnStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("9")).Bold(true)
	okStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("10"))
	meStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("14")).Bold(true)
)

func (m Model) View() string {
	if m.quitting {
		return ""
	}
	if m.width < 40 {
		return "terminal too narrow"
	}
	if m.pickerOn {
		hints := "↑↓ move  →/Enter open dir or select file  ←/Backspace up  . send this folder  g goto path  Esc cancel"
		body := m.picker.View()
		if m.inputMode == "goto" {
			body = m.input.View() + "\n" + body
		}
		return borderSty.Width(m.width - 2).Render(
			titleStyle.Render("Pick a file to send  ")+dimStyle.Render(m.picker.CurrentDirectory)+"\n"+
				dimStyle.Render(hints)+"\n"+
				body)
	}

	statusHeight := 2
	logHeight := 6
	if m.height < 20 {
		logHeight = 3
	}
	panesHeight := m.height - statusHeight - logHeight - 2
	if panesHeight < 6 {
		panesHeight = 6
	}
	perPane := panesHeight / paneCount

	panes := []string{
		m.renderPeers(perPane),
		m.renderOffers(perPane),
		m.renderRecvs(perPane),
		m.renderSends(perPane),
		m.renderHistory(perPane),
	}

	return strings.Join(panes, "\n") + "\n" + m.renderLog(logHeight) + "\n" + m.renderStatus()
}

func (m Model) paneStyle(idx int) lipgloss.Style {
	s := borderSty
	if idx == m.focus {
		s = focusSty
	}
	return s.Width(m.width - 2)
}

func (m Model) renderPeers(h int) string {
	var b strings.Builder
	b.WriteString(titleStyle.Render("Peers") + dimStyle.Render(fmt.Sprintf(" (%d)", len(m.peers))) + "\n")
	if len(m.peers) == 0 {
		b.WriteString(dimStyle.Render("no peers seen yet"))
	}
	me := ""
	if m.di.Peers != nil {
		me = m.di.Peers.Me()
	}
	rows := maxInt(1, h-3)
	for i, p := range m.peers {
		if i >= rows {
			break
		}
		cursor := "  "
		if i == m.cursors[panePeers] && m.focus == panePeers {
			cursor = "> "
		}
		tag := ""
		if p.DeviceName == me {
			tag = meStyle.Render(" (me)")
		}
		trust := ""
		if m.di.KnownHosts != nil && m.di.KnownHosts.Get(p.DeviceName) != "" {
			trust = dimStyle.Render(" [trusted]")
		}
		line := fmt.Sprintf("%s%s%s%s  %s", cursor, p.DeviceName, tag, trust, dimStyle.Render(p.Host))
		b.WriteString(line + "\n")
	}
	return m.paneStyle(panePeers).Render(b.String())
}

func (m Model) renderOffers(h int) string {
	var b strings.Builder
	b.WriteString(titleStyle.Render("Pending") + dimStyle.Render(fmt.Sprintf(" (%d)", len(m.pending))) + "\n")
	if len(m.pending) == 0 {
		b.WriteString(dimStyle.Render("none"))
	}
	rows := maxInt(1, h-3)
	for i, o := range m.pending {
		if i >= rows {
			break
		}
		cursor := "  "
		if i == m.cursors[paneOffers] && m.focus == paneOffers {
			cursor = "> "
		}
		line := fmt.Sprintf("%s[%s] %s%s: %s (%d items)",
			cursor, o.ID, o.From, trustBadge(o), o.Session.Name, len(o.Session.Items))
		b.WriteString(pendingBar.Render(line) + "\n")
	}
	return m.paneStyle(paneOffers).Render(b.String())
}

func (m Model) renderRecvs(h int) string {
	var b strings.Builder
	b.WriteString(titleStyle.Render("Receiving") + dimStyle.Render(fmt.Sprintf(" (%d)", len(m.recvs))) + "\n")
	if len(m.recvs) == 0 {
		b.WriteString(dimStyle.Render("none"))
	}
	rows := maxInt(1, h-3)
	for i, a := range m.recvs {
		if i >= rows {
			break
		}
		cursor := "  "
		if i == m.cursors[paneRecvs] && m.focus == paneRecvs {
			cursor = "> "
		}
		main := fmt.Sprintf("%s[%s] %s (%d items) %s",
			cursor, a.ID, a.Session.Name, len(a.Session.Items),
			formatProgress(a.Progress, m.width-30))
		b.WriteString(activeBar.Render(main) + "\n")
		if a.CurrentItem != "" && i == m.cursors[paneRecvs] {
			sub := fmt.Sprintf("    → %s (%d/%d)", a.CurrentItem, a.CurrentIndex, len(a.Session.Items))
			b.WriteString(dimStyle.Render(sub) + "\n")
		}
	}
	return m.paneStyle(paneRecvs).Render(b.String())
}

func (m Model) renderSends(h int) string {
	var b strings.Builder
	b.WriteString(titleStyle.Render("Sending") + dimStyle.Render(fmt.Sprintf(" (%d)", len(m.sends))) + "\n")
	if len(m.sends) == 0 {
		b.WriteString(dimStyle.Render("none"))
	}
	rows := maxInt(1, h-3)
	for i, a := range m.sends {
		if i >= rows {
			break
		}
		cursor := "  "
		if i == m.cursors[paneSends] && m.focus == paneSends {
			cursor = "> "
		}
		line := fmt.Sprintf("%s[%s] %s (%d items) %s",
			cursor, a.ID, a.Session.Name, len(a.Session.Items),
			formatProgress(a.Progress, m.width-30))
		b.WriteString(activeBar.Render(line) + "\n")
	}
	return m.paneStyle(paneSends).Render(b.String())
}

func (m Model) renderHistory(h int) string {
	var b strings.Builder
	b.WriteString(titleStyle.Render("History") + dimStyle.Render(fmt.Sprintf(" (%d)", len(m.history))) + "\n")
	if len(m.history) == 0 {
		b.WriteString(dimStyle.Render("empty"))
	}
	rows := maxInt(1, h-3)
	for i, e := range m.history {
		if i >= rows {
			break
		}
		cursor := "  "
		if i == m.cursors[paneHistory] && m.focus == paneHistory {
			cursor = "> "
		}
		when := e.EndedAt.Format("15:04:05")
		arrow := "←"
		if e.Direction == app.DirOut {
			arrow = "→"
		}
		status := e.Status
		switch e.Status {
		case "ok":
			status = okStyle.Render("ok")
		case "cancelled", "rejected":
			status = dimStyle.Render(e.Status)
		case "failed":
			status = warnStyle.Render("failed")
		}
		peer := e.Peer
		if peer == "" {
			peer = "-"
		}
		line := fmt.Sprintf("%s%s %s %s %s (%d items, %s) %s [%s]",
			cursor, dimStyle.Render(when), arrow, peer, e.Name,
			e.Items, utils.HumanBytes(e.Bytes), status, e.Path)
		b.WriteString(line + "\n")
	}
	return m.paneStyle(paneHistory).Render(b.String())
}

func (m Model) renderLog(h int) string {
	inner := h - 2 // borders
	if inner < 1 {
		inner = 1
	}
	end := len(m.logs) - m.logScroll
	if end < 0 {
		end = 0
	}
	start := end - inner
	if start < 0 {
		start = 0
	}
	tail := m.logs[start:end]

	var b strings.Builder
	title := "Log"
	if m.logScroll > 0 {
		title = fmt.Sprintf("Log (scrolled -%d, End to jump to tail)", m.logScroll)
	}
	b.WriteString(titleStyle.Render(title) + "\n")
	for _, l := range tail {
		b.WriteString(dimStyle.Render(l) + "\n")
	}
	return borderSty.Width(m.width - 2).Height(h).Render(b.String())
}

func (m Model) renderStatus() string {
	if m.confirmQuit {
		return warnStyle.Render(fmt.Sprintf("%d active transfers. Quit anyway? [y/N]",
			len(m.sends)+len(m.recvs)))
	}
	if m.inputMode != "" {
		return m.input.View()
	}
	own := ""
	if m.di.Fingerprint != "" {
		own = fmt.Sprintf("  id:%s", short8(m.di.Fingerprint))
	}
	keys := "s=pick S=type a/r=accept/reject c=cancel f=forget Tab=pane ↑↓ move :=cmd q=quit"
	if m.message != "" {
		return msgStyle.Render(m.message) + "  " + dimStyle.Render(keys+own)
	}
	return dimStyle.Render(keys + own)
}

// formatProgress renders a text bar + speed + ETA.
func formatProgress(p *utils.Progress, width int) string {
	if p == nil {
		return dimStyle.Render("waiting…")
	}
	s := p.Snapshot()
	speed := utils.HumanBytes(int64(s.Speed)) + "/s"
	if s.Total <= 0 {
		return fmt.Sprintf("%s  %s", utils.HumanBytes(s.Done), speed)
	}
	pct := float64(s.Done) / float64(s.Total)
	if pct > 1 {
		pct = 1
	}
	bw := width
	if bw < 10 {
		bw = 10
	}
	if bw > 30 {
		bw = 30
	}
	filled := int(float64(bw) * pct)
	bar := strings.Repeat("█", filled) + strings.Repeat("░", bw-filled)
	eta := ""
	if s.Speed > 0 && s.Done < s.Total {
		remaining := float64(s.Total-s.Done) / s.Speed
		eta = " ETA " + utils.HumanDuration(time.Duration(remaining*float64(time.Second)))
	}
	return fmt.Sprintf("%s %3d%%  %s/%s  %s%s",
		bar, int(pct*100),
		utils.HumanBytes(s.Done), utils.HumanBytes(s.Total),
		speed, eta)
}

func parsePaths(s string) ([]string, error) {
	var out []string
	var cur strings.Builder
	inQuote := false
	escaped := false
	for _, r := range s {
		if escaped {
			cur.WriteRune(r)
			escaped = false
			continue
		}
		switch {
		case r == '\\':
			escaped = true
		case r == '"':
			inQuote = !inQuote
		case !inQuote && (r == ' ' || r == '\t'):
			if cur.Len() > 0 {
				out = append(out, cur.String())
				cur.Reset()
			}
		default:
			cur.WriteRune(r)
		}
	}
	if inQuote {
		return nil, fmt.Errorf("unterminated quoted path")
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no paths")
	}
	return out, nil
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func short8(s string) string {
	if len(s) > 8 {
		return s[:8]
	}
	return s
}

func trustBadge(o *app.Offer) string {
	short := short8(o.Fingerprint)
	switch o.TrustStatus {
	case "known":
		return " " + okStyle.Render("(known "+short+")")
	case "changed":
		return " " + warnStyle.Render("(!! CHANGED "+short+")")
	default:
		if short != "" {
			return " " + dimStyle.Render("(NEW "+short+")")
		}
	}
	return ""
}

func homeOrCwd() (string, error) {
	if s, err := userHomeOS(); err == nil {
		return s, nil
	}
	return filepath.Abs(".")
}
