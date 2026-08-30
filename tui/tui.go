// Package tui — Bubble Tea интерфейс поверх app.DI.
//
// Три панели: pending offers, active receives, active sends. Ниже — лог
// (события из stdout, если main перехватит), внизу — статус-бар с
// клавишами. Модальный ввод команд открывается по ':'.
package tui

import (
	"context"
	"fmt"
	"ldrop/app"
	"ldrop/config"
	"ldrop/dto"
	"ldrop/utils"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

const (
	paneOffers = iota
	paneRecvs
	paneSends
	paneCount
)

var paneNames = [...]string{"Pending", "Receiving", "Sending"}

type tickMsg time.Time
type logMsg string

// LogChan — глобальный канал, куда main публикует строки для лога.
var LogChan = make(chan string, 256)

type Model struct {
	di  *app.DI
	cfg *config.Config
	ctx context.Context

	width, height int
	focus         int
	cursors       [paneCount]int

	pending []*app.Offer
	recvs   []*app.ActiveTransfer
	sends   []*app.ActiveSend

	logs []string

	input     textinput.Model
	inputMode string // "" | "send" | "cmd"
	message   string // one-line notice, авто-сброс

	quitting bool
}

func New(di *app.DI, cfg *config.Config, ctx context.Context) Model {
	ti := textinput.New()
	ti.Prompt = ""
	ti.CharLimit = 512

	return Model{
		di:      di,
		cfg:     cfg,
		ctx:     ctx,
		input:   ti,
		focus:   paneOffers,
		width:   80,
		height:  24,
		logs:    make([]string, 0, 128),
		pending: []*app.Offer{},
		recvs:   []*app.ActiveTransfer{},
		sends:   []*app.ActiveSend{},
	}
}

func (m Model) Init() tea.Cmd {
	return tea.Batch(tick(), listenLogs())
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
		return m, nil

	case tickMsg:
		m.refresh()
		return m, tick()

	case logMsg:
		s := strings.TrimRight(string(msg), "\r\n")
		if s != "" {
			m.logs = append(m.logs, s)
			if len(m.logs) > 200 {
				m.logs = m.logs[len(m.logs)-200:]
			}
		}
		return m, listenLogs()

	case tea.KeyMsg:
		if m.inputMode != "" {
			return m.updateInput(msg)
		}
		return m.updateNormal(msg)
	}
	return m, nil
}

func (m *Model) refresh() {
	m.pending = m.di.Offers.List()
	m.recvs = m.di.Offers.ActiveList()
	m.sends = m.di.Sender.List()
	m.clampCursors()
}

func (m *Model) clampCursors() {
	sizes := [paneCount]int{len(m.pending), len(m.recvs), len(m.sends)}
	for i, sz := range sizes {
		if m.cursors[i] >= sz {
			m.cursors[i] = maxInt(0, sz-1)
		}
	}
}

func (m Model) updateNormal(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q", "ctrl+c":
		m.quitting = true
		return m, tea.Quit
	case "tab":
		m.focus = (m.focus + 1) % paneCount
	case "shift+tab":
		m.focus = (m.focus - 1 + paneCount) % paneCount
	case "up", "k":
		m.cursors[m.focus] = maxInt(0, m.cursors[m.focus]-1)
	case "down", "j":
		m.cursors[m.focus] = m.cursors[m.focus] + 1
		m.clampCursors()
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
	case "s":
		m.startInput("send", "path(s): ")
	case ":":
		m.startInput("cmd", ": ")
	case "?":
		m.message = "keys: s=send, a/r=accept/reject, c=cancel, Tab=switch, ↑↓ move, q=quit"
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

// ---------- Rendering ----------

var (
	titleStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("14"))
	dimStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("240"))
	activeBar  = lipgloss.NewStyle().Foreground(lipgloss.Color("10"))
	pendingBar = lipgloss.NewStyle().Foreground(lipgloss.Color("11"))
	borderSty  = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).Padding(0, 1)
	focusSty   = borderSty.BorderForeground(lipgloss.Color("12"))
	msgStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("13"))
	logStyle   = dimStyle
)

func (m Model) View() string {
	if m.quitting {
		return ""
	}
	if m.width < 40 {
		return "terminal too narrow"
	}

	statusHeight := 2 // input + status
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
		m.renderOffers(perPane),
		m.renderRecvs(perPane),
		m.renderSends(perPane),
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

func (m Model) renderOffers(h int) string {
	var b strings.Builder
	b.WriteString(titleStyle.Render("Pending offers") + dimStyle.Render(fmt.Sprintf(" (%d)", len(m.pending))) + "\n")
	if len(m.pending) == 0 {
		b.WriteString(dimStyle.Render("(нет)"))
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
		b.WriteString(dimStyle.Render("(нет)"))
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
		line := fmt.Sprintf("%s[%s] %s (%d items) %s", cursor, a.ID, a.Session.Name, len(a.Session.Items), formatProgress(a.Progress, m.width-30))
		b.WriteString(activeBar.Render(line) + "\n")
	}
	return m.paneStyle(paneRecvs).Render(b.String())
}

func (m Model) renderSends(h int) string {
	var b strings.Builder
	b.WriteString(titleStyle.Render("Sending") + dimStyle.Render(fmt.Sprintf(" (%d)", len(m.sends))) + "\n")
	if len(m.sends) == 0 {
		b.WriteString(dimStyle.Render("(нет)"))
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

func (m Model) renderLog(h int) string {
	tail := m.logs
	if len(tail) > h-2 {
		tail = tail[len(tail)-(h-2):]
	}
	var b strings.Builder
	b.WriteString(titleStyle.Render("Log") + "\n")
	for _, l := range tail {
		b.WriteString(logStyle.Render(l) + "\n")
	}
	return borderSty.Width(m.width - 2).Height(h).Render(b.String())
}

func (m Model) renderStatus() string {
	if m.inputMode != "" {
		return m.input.View()
	}
	keys := "s=send  a/r=accept/reject  c=cancel  Tab=pane  ↑↓ move  :=cmd  q=quit"
	if m.message != "" {
		return msgStyle.Render(m.message) + "  " + dimStyle.Render(keys)
	}
	return dimStyle.Render(keys)
}

// formatProgress рендерит текстовый бар + скорость + ETA.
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

// parsePaths — как в main.go: пробелы, кавычки, backslash-escape.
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

func trustBadge(o *app.Offer) string {
	short := o.Fingerprint
	if len(short) > 8 {
		short = short[:8]
	}
	switch o.TrustStatus {
	case "known":
		return " (known " + short + ")"
	case "changed":
		return " (!! CHANGED " + short + ")"
	default:
		if short != "" {
			return " (NEW " + short + ")"
		}
	}
	return ""
}
