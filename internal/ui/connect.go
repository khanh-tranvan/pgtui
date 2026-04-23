package ui

import (
	"fmt"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/tvkhanh/pgtui/internal/config"
	"github.com/tvkhanh/pgtui/internal/db"
)

const (
	fieldName = iota
	fieldHost
	fieldPort
	fieldUser
	fieldPassword
	fieldDBName
	fieldSSLMode
	fieldCount
)

type ConnectModel struct {
	fields       []textinput.Model
	focused      int
	err          string
	info         string
	width        int
	height       int
	cfg          *config.Config
	savedNames   []string
	selectedSave int
	showPicker   bool
	fromMain     bool // true when opened via Ctrl+N from main view
}

func NewConnectModel(cfg *config.Config, fromMain bool) ConnectModel {
	fields := make([]textinput.Model, fieldCount)

	for i := range fields {
		t := textinput.New()
		t.CharLimit = 128
		fields[i] = t
	}

	fields[fieldName].Placeholder = "my-server (profile name)"
	fields[fieldName].Prompt = ""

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

	fields[fieldName].Focus()

	m := ConnectModel{
		fields:       fields,
		focused:      fieldName,
		cfg:          cfg,
		selectedSave: -1,
		fromMain:     fromMain,
	}

	// Load last used connection
	if cfg != nil && cfg.LastUsed != "" {
		if conn := cfg.FindByName(cfg.LastUsed); conn != nil {
			m.loadConnection(conn)
		}
	}

	m.refreshSavedNames()
	return m
}

func (m *ConnectModel) loadConnection(conn *config.Connection) {
	m.fields[fieldName].SetValue(conn.Name)
	m.fields[fieldHost].SetValue(conn.Host)
	m.fields[fieldPort].SetValue(conn.Port)
	m.fields[fieldUser].SetValue(conn.User)
	m.fields[fieldPassword].SetValue(conn.Password)
	m.fields[fieldDBName].SetValue(conn.DBName)
	m.fields[fieldSSLMode].SetValue(conn.SSLMode)
}

func (m *ConnectModel) refreshSavedNames() {
	if m.cfg != nil {
		m.savedNames = m.cfg.Names()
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
		m.info = ""

		// Picker mode
		if m.showPicker {
			switch msg.String() {
			case "up":
				if m.selectedSave > 0 {
					m.selectedSave--
				}
			case "down":
				if m.selectedSave < len(m.savedNames)-1 {
					m.selectedSave++
				}
			case "enter":
				if m.selectedSave >= 0 && m.selectedSave < len(m.savedNames) {
					name := m.savedNames[m.selectedSave]
					if conn := m.cfg.FindByName(name); conn != nil {
						m.loadConnection(conn)
					}
				}
				m.showPicker = false
			case "esc":
				m.showPicker = false
			case "delete", "backspace":
				if m.selectedSave >= 0 && m.selectedSave < len(m.savedNames) {
					name := m.savedNames[m.selectedSave]
					m.cfg.Delete(name)
					_ = m.cfg.Save()
					m.refreshSavedNames()
					if m.selectedSave >= len(m.savedNames) {
						m.selectedSave = len(m.savedNames) - 1
					}
					if len(m.savedNames) == 0 {
						m.showPicker = false
					}
					m.info = fmt.Sprintf("Deleted '%s'", name)
				}
			}
			return m, nil
		}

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
			// Auto-save on connect
			m.saveCurrentConnection()
			name := m.ProfileName()
			return m, func() tea.Msg {
				return ConnectRequestMsg{DSN: dsn, Name: name}
			}
		case "ctrl+s":
			m.saveCurrentConnection()
			m.info = "Connection saved!"
			return m, nil
		case "ctrl+l":
			if len(m.savedNames) > 0 {
				m.showPicker = true
				m.selectedSave = 0
			} else {
				m.info = "No saved connections"
			}
			return m, nil
		case "esc":
			if m.fromMain {
				return m, func() tea.Msg { return ConnectCancelMsg{} }
			}
		}
	}

	// Update the focused field
	var cmd tea.Cmd
	m.fields[m.focused], cmd = m.fields[m.focused].Update(msg)
	return m, cmd
}

func (m ConnectModel) View() string {
	labels := []string{"Profile", "Host", "Port", "User", "Password", "Database", "SSL Mode"}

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
		if i == m.focused && !m.showPicker {
			field = FocusedFieldStyle.Render("▸ ") + field
		} else {
			field = BlurredFieldStyle.Render("  ") + field
		}
		form += fmt.Sprintf("  %s %s\n\n", label, field)
	}

	// Saved connections picker
	picker := ""
	if m.showPicker && len(m.savedNames) > 0 {
		pickerStyle := lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(secondaryColor).
			Padding(0, 1).
			Width(40)

		items := ""
		for i, name := range m.savedNames {
			if i == m.selectedSave {
				items += FocusedFieldStyle.Render("▸ "+name) + "\n"
			} else {
				items += BlurredFieldStyle.Render("  "+name) + "\n"
			}
		}
		picker = "\n" + pickerStyle.Render(
			lipgloss.NewStyle().Foreground(secondaryColor).Bold(true).Render("Saved Connections")+"\n"+
				items+
				HelpStyle.Render("↑↓: select • enter: load • del: delete • esc: close"),
		)
	}

	errMsg := ""
	if m.err != "" {
		errMsg = "\n" + lipgloss.NewStyle().
			Foreground(errorColor).
			PaddingLeft(3).
			Render("✗ "+m.err)
	}

	infoMsg := ""
	if m.info != "" {
		infoMsg = "\n" + lipgloss.NewStyle().
			Foreground(successColor).
			PaddingLeft(3).
			Render("✓ "+m.info)
	}

	help := HelpStyle.Render("tab: navigate • enter: connect • ctrl+s: save • ctrl+l: load saved" +
		func() string {
			if m.fromMain {
				return " • esc: back"
			}
			return " • ctrl+c: quit"
		}())

	content := lipgloss.JoinVertical(lipgloss.Left,
		logo,
		subtitle,
		form,
		picker,
		errMsg,
		infoMsg,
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

func (m *ConnectModel) saveCurrentConnection() {
	if m.cfg == nil {
		return
	}
	name := m.fields[fieldName].Value()
	if name == "" {
		// Auto-generate a name from user@host/db
		name = fmt.Sprintf("%s@%s/%s",
			m.fields[fieldUser].Value(),
			m.fields[fieldHost].Value(),
			m.fields[fieldDBName].Value())
		m.fields[fieldName].SetValue(name)
	}
	conn := config.Connection{
		Name:     name,
		Host:     m.fields[fieldHost].Value(),
		Port:     m.fields[fieldPort].Value(),
		User:     m.fields[fieldUser].Value(),
		Password: m.fields[fieldPassword].Value(),
		DBName:   m.fields[fieldDBName].Value(),
		SSLMode:  m.fields[fieldSSLMode].Value(),
	}
	m.cfg.Upsert(conn)
	m.cfg.LastUsed = name
	_ = m.cfg.Save()
	m.refreshSavedNames()
}

func (m *ConnectModel) SetError(err string) {
	m.err = err
}

// ProfileName returns the current profile name (auto-generated if blank).
func (m ConnectModel) ProfileName() string {
	name := m.fields[fieldName].Value()
	if name == "" {
		return fmt.Sprintf("%s@%s/%s",
			m.fields[fieldUser].Value(),
			m.fields[fieldHost].Value(),
			m.fields[fieldDBName].Value())
	}
	return name
}

// NewConnectModelForEdit creates a connect form pre-filled with an existing connection's properties.
func NewConnectModelForEdit(cfg *config.Config, connName string) ConnectModel {
	m := NewConnectModel(cfg, true)
	if cfg != nil {
		if conn := cfg.FindByName(connName); conn != nil {
			m.loadConnection(conn)
		}
	}
	return m
}

// ConnectRequestMsg is sent when the user submits the connection form.
type ConnectRequestMsg struct {
	DSN  string
	Name string
}

// ConnectCancelMsg is sent when the user cancels the connection form.
type ConnectCancelMsg struct{}
