package ui

import (
	"fmt"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/tvkhanh/pgtui/internal/db"
)

const (
	fieldHost = iota
	fieldPort
	fieldUser
	fieldPassword
	fieldDBName
	fieldSSLMode
	fieldCount
)

type ConnectModel struct {
	fields  []textinput.Model
	focused int
	err     string
	width   int
	height  int
}

func NewConnectModel() ConnectModel {
	fields := make([]textinput.Model, fieldCount)

	for i := range fields {
		t := textinput.New()
		t.CharLimit = 128
		fields[i] = t
	}

	fields[fieldHost].Placeholder = "localhost"
	fields[fieldHost].Prompt = ""
	fields[fieldHost].SetValue("localhost")

	fields[fieldPort].Placeholder = "5432"
	fields[fieldPort].Prompt = ""
	fields[fieldPort].SetValue("5432")

	fields[fieldUser].Placeholder = "postgres"
	fields[fieldUser].Prompt = ""

	fields[fieldPassword].Placeholder = "••••••••"
	fields[fieldPassword].Prompt = ""
	fields[fieldPassword].EchoMode = textinput.EchoPassword

	fields[fieldDBName].Placeholder = "mydb"
	fields[fieldDBName].Prompt = ""

	fields[fieldSSLMode].Placeholder = "prefer"
	fields[fieldSSLMode].Prompt = ""
	fields[fieldSSLMode].SetValue("prefer")

	fields[fieldHost].Focus()

	return ConnectModel{
		fields:  fields,
		focused: fieldHost,
	}
}

func (m ConnectModel) Init() tea.Cmd {
	return textinput.Blink
}

func (m ConnectModel) Update(msg tea.Msg) (ConnectModel, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height

	case tea.KeyMsg:
		m.err = ""
		switch msg.String() {
		case "tab", "down":
			m.focused = (m.focused + 1) % fieldCount
			return m, m.updateFocus()
		case "shift+tab", "up":
			m.focused = (m.focused - 1 + fieldCount) % fieldCount
			return m, m.updateFocus()
		case "enter":
			dsn := m.buildDSN()
			if dsn == "" {
				m.err = "Please fill in user and database name"
				return m, nil
			}
			return m, func() tea.Msg {
				return ConnectRequestMsg{DSN: dsn}
			}
		}
	}

	// Update the focused field
	var cmd tea.Cmd
	m.fields[m.focused], cmd = m.fields[m.focused].Update(msg)
	return m, cmd
}

func (m ConnectModel) View() string {
	labels := []string{"Host", "Port", "User", "Password", "Database", "SSL Mode"}

	logo := LogoStyle.Render(`
  ██████╗  ██████╗ ████████╗██╗   ██╗██╗
  ██╔══██╗██╔════╝ ╚══██╔══╝██║   ██║██║
  ██████╔╝██║  ███╗   ██║   ██║   ██║██║
  ██╔═══╝ ██║   ██║   ██║   ██║   ██║██║
  ██║     ╚██████╔╝   ██║   ╚██████╔╝██║
  ╚═╝      ╚═════╝    ╚═╝    ╚═════╝ ╚═╝`)

	subtitle := lipgloss.NewStyle().
		Foreground(mutedColor).
		PaddingLeft(3).
		Render("PostgreSQL Terminal Query Tool")

	form := "\n"
	for i := 0; i < fieldCount; i++ {
		label := LabelStyle.Render(labels[i])
		field := m.fields[i].View()
		if i == m.focused {
			field = FocusedFieldStyle.Render("▸ ") + field
		} else {
			field = BlurredFieldStyle.Render("  ") + field
		}
		form += fmt.Sprintf("  %s %s\n\n", label, field)
	}

	errMsg := ""
	if m.err != "" {
		errMsg = "\n" + lipgloss.NewStyle().
			Foreground(errorColor).
			PaddingLeft(3).
			Render("✗ "+m.err)
	}

	help := HelpStyle.Render("tab/shift+tab: navigate • enter: connect • ctrl+c: quit")

	content := lipgloss.JoinVertical(lipgloss.Left,
		logo,
		subtitle,
		form,
		errMsg,
		help,
	)

	// Center in terminal
	return lipgloss.Place(m.width, m.height,
		lipgloss.Center, lipgloss.Center,
		content,
	)
}

func (m *ConnectModel) updateFocus() tea.Cmd {
	var cmds []tea.Cmd
	for i := range m.fields {
		if i == m.focused {
			cmds = append(cmds, m.fields[i].Focus())
		} else {
			m.fields[i].Blur()
		}
	}
	return tea.Batch(cmds...)
}

func (m ConnectModel) buildDSN() string {
	user := m.fields[fieldUser].Value()
	dbname := m.fields[fieldDBName].Value()
	if user == "" || dbname == "" {
		return ""
	}
	return db.BuildDSN(
		m.fields[fieldHost].Value(),
		m.fields[fieldPort].Value(),
		user,
		m.fields[fieldPassword].Value(),
		dbname,
		m.fields[fieldSSLMode].Value(),
	)
}

func (m *ConnectModel) SetError(err string) {
	m.err = err
}

// ConnectRequestMsg is sent when the user submits the connection form.
type ConnectRequestMsg struct {
	DSN string
}
