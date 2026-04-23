package ui

import (
	"context"
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/tvkhanh/pgtui/internal/config"
	"github.com/tvkhanh/pgtui/internal/db"
)

type view int

const (
	viewConnect view = iota
	viewMain
)

type appFocus int

const (
	appFocusSidebar appFocus = iota
	appFocusEditor
	appFocusResults
)

const sidebarWidth = 42

type AppModel struct {
	currentView view
	connect     ConnectModel
	sidebar     SidebarModel
	query       QueryModel
	connections map[string]*db.DB
	activeConn  string
	cfg         *config.Config
	focus       appFocus
	width       int
	height      int
	lastExecSQL string
}

func NewApp() AppModel {
	cfg, _ := config.Load()

	sidebar := NewSidebarModel()
	if cfg != nil {
		for _, conn := range cfg.Connections {
			sidebar.AddConnection(conn.Name, false)
		}
	}

	m := AppModel{
		cfg:         cfg,
		sidebar:     sidebar,
		query:       NewQueryModel(),
		connections: make(map[string]*db.DB),
	}

	if cfg == nil || len(cfg.Connections) == 0 {
		m.currentView = viewConnect
		m.connect = NewConnectModel(cfg, false)
	} else {
		m.currentView = viewMain
		m.focus = appFocusSidebar
		m.sidebar.SetFocused(true)
	}

	return m
}

func (m AppModel) Init() tea.Cmd {
	var cmds []tea.Cmd

	if m.currentView == viewConnect {
		cmds = append(cmds, m.connect.Init())
	} else {
		cmds = append(cmds, m.query.Init())
		// Auto-connect last used
		if m.cfg != nil && m.cfg.LastUsed != "" {
			if conn := m.cfg.FindByName(m.cfg.LastUsed); conn != nil {
				name := conn.Name
				dsn := db.BuildDSN(conn.Host, conn.Port, conn.User, conn.Password, conn.DBName, conn.SSLMode)
				cmds = append(cmds, func() tea.Msg {
					return autoConnectMsg{Name: name, DSN: dsn}
				})
			}
		}
	}

	return tea.Batch(cmds...)
}

func (m AppModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.updateSizes()

	// ── Global keys ──────────────────────────────────────
	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c":
			// Cancel running query or quit
			if m.currentView == viewMain && m.query.IsLoading() {
				if d := m.connections[m.activeConn]; d != nil {
					d.CancelQuery()
				}
				return m, nil
			}
			m.saveAllState()
			return m, tea.Quit

		case "ctrl+n":
			if m.currentView == viewMain {
				m.currentView = viewConnect
				m.connect = NewConnectModel(m.cfg, true)
				var cmd tea.Cmd
				m.connect, cmd = m.connect.Update(tea.WindowSizeMsg{Width: m.width, Height: m.height})
				return m, cmd
			}

		case "tab":
			if m.currentView == viewMain {
				m.cycleFocus()
				return m, m.applyFocus()
			}
		}

	// ── Connect form messages ────────────────────────────
	case ConnectRequestMsg:
		name := msg.Name
		dsn := msg.DSN
		return m, func() tea.Msg {
			conn, err := db.Connect(context.Background(), dsn)
			if err != nil {
				return connectResultMsg{name: name, err: err}
			}
			return connectResultMsg{name: name, db: conn}
		}

	case ConnectCancelMsg:
		m.currentView = viewMain
		return m, m.applyFocus()

	case connectResultMsg:
		if msg.err != nil {
			if m.currentView == viewConnect {
				m.connect.SetError(msg.err.Error())
			}
			m.sidebar.SetNodeError(msg.name, "", "")
			return m, nil
		}
		m.connections[msg.name] = msg.db
		m.activeConn = msg.name
		m.sidebar.AddConnection(msg.name, true)
		m.sidebar.SetConnected(msg.name, true)
		m.sidebar.SetActive(msg.name)

		// Load saved queries for this profile
		if saved := config.LoadQueries(msg.name); saved != "" {
			m.query.SetEditorContent(saved)
		}

		// Switch to main view
		m.currentView = viewMain
		m.focus = appFocusSidebar
		m.updateSizes()
		cmd := m.applyFocus()

		// Fetch search_path
		connName := msg.name
		dbConn := msg.db
		fetchPathCmd := func() tea.Msg {
			result, err := dbConn.Exec(context.Background(), "SHOW search_path")
			if err == nil && len(result.Rows) > 0 && len(result.Rows[0]) > 0 {
				return searchPathMsg{ConnName: connName, SearchPath: result.Rows[0][0].Display}
			}
			return searchPathMsg{ConnName: connName, SearchPath: "public"}
		}

		// Try loading from cache first
		if cached := config.LoadTreeCache(connName); cached != nil {
			m.sidebar.LoadFromCache(connName, cached)
			m.refreshCompletions()
			return m, tea.Batch(cmd, fetchPathCmd)
		}

		// No cache — load schemas from DB
		m.sidebar.SetLoading(connName, "", "")
		loadCmd := func() tea.Msg {
			schemas, err := dbConn.ListSchemas(context.Background())
			return SchemasLoadedMsg{ConnName: connName, Schemas: schemas, Err: err}
		}

		return m, tea.Batch(cmd, loadCmd, fetchPathCmd)

	// ── Auto-connect on startup ──────────────────────────
	case autoConnectMsg:
		name := msg.Name
		dsn := msg.DSN
		return m, func() tea.Msg {
			conn, err := db.Connect(context.Background(), dsn)
			if err != nil {
				return connectResultMsg{name: name, err: err}
			}
			return connectResultMsg{name: name, db: conn}
		}

	// ── Sidebar messages ─────────────────────────────────
	case SidebarConnectMsg:
		conn := m.cfg.FindByName(msg.Name)
		if conn == nil {
			return m, nil
		}
		name := conn.Name
		dsn := db.BuildDSN(conn.Host, conn.Port, conn.User, conn.Password, conn.DBName, conn.SSLMode)
		return m, func() tea.Msg {
			c, err := db.Connect(context.Background(), dsn)
			if err != nil {
				return connectResultMsg{name: name, err: err}
			}
			return connectResultMsg{name: name, db: c}
		}

	case SidebarDisconnectMsg:
		if d := m.connections[msg.Name]; d != nil {
			config.SaveQueries(msg.Name, m.query.EditorContent())
			d.Close(context.Background())
			delete(m.connections, msg.Name)
		}
		m.sidebar.SetConnected(msg.Name, false)
		if m.activeConn == msg.Name {
			m.activeConn = m.findAnyConnected()
			m.sidebar.SetActive(m.activeConn)
		}
		return m, nil

	case SidebarEditConnMsg:
		// Disconnect if currently connected
		if d := m.connections[msg.Name]; d != nil {
			config.SaveQueries(msg.Name, m.query.EditorContent())
			d.Close(context.Background())
			delete(m.connections, msg.Name)
			m.sidebar.SetConnected(msg.Name, false)
			if m.activeConn == msg.Name {
				m.activeConn = m.findAnyConnected()
				m.sidebar.SetActive(m.activeConn)
			}
		}
		// Open connect form pre-filled with this connection's properties
		m.currentView = viewConnect
		m.connect = NewConnectModelForEdit(m.cfg, msg.Name)
		var cmd tea.Cmd
		m.connect, cmd = m.connect.Update(tea.WindowSizeMsg{Width: m.width, Height: m.height})
		return m, cmd

	case SidebarSetActiveMsg:
		if d, ok := m.connections[msg.Name]; ok {
			// Save current queries before switching
			if m.activeConn != "" {
				config.SaveQueries(m.activeConn, m.query.EditorContent())
			}
			m.activeConn = msg.Name
			m.sidebar.SetActive(msg.Name)
			// Load queries for the new active connection
			if saved := config.LoadQueries(msg.Name); saved != "" {
				m.query.SetEditorContent(saved)
			} else {
				m.query.SetEditorContent("")
			}
			m.refreshCompletions()
			// Refresh search_path for new active connection
			connName := msg.Name
			return m, func() tea.Msg {
				result, err := d.Exec(context.Background(), "SHOW search_path")
				if err == nil && len(result.Rows) > 0 && len(result.Rows[0]) > 0 {
					return searchPathMsg{ConnName: connName, SearchPath: result.Rows[0][0].Display}
				}
				return searchPathMsg{ConnName: connName, SearchPath: "public"}
			}
		}
		return m, nil

	case SidebarLoadSchemasMsg:
		d := m.connections[msg.ConnName]
		if d == nil {
			return m, nil
		}
		connName := msg.ConnName
		return m, func() tea.Msg {
			schemas, err := d.ListSchemas(context.Background())
			return SchemasLoadedMsg{ConnName: connName, Schemas: schemas, Err: err}
		}

	case SidebarLoadTablesMsg:
		d := m.connections[msg.ConnName]
		if d == nil {
			return m, nil
		}
		cn, s := msg.ConnName, msg.Schema
		return m, func() tea.Msg {
			tables, err := d.ListTables(context.Background(), s)
			return TablesLoadedMsg{ConnName: cn, Schema: s, Tables: tables, Err: err}
		}

	case SidebarLoadColumnsMsg:
		d := m.connections[msg.ConnName]
		if d == nil {
			return m, nil
		}
		cn, s, t := msg.ConnName, msg.Schema, msg.Table
		return m, func() tea.Msg {
			columns, err := d.ListColumns(context.Background(), s, t)
			return ColumnsLoadedMsg{ConnName: cn, Schema: s, Table: t, Columns: columns, Err: err}
		}

	// ── Sidebar data responses ───────────────────────────
	case SchemasLoadedMsg:
		if msg.Err != nil {
			m.sidebar.SetNodeError(msg.ConnName, "", "")
		} else {
			m.sidebar.SetSchemas(msg.ConnName, msg.Schemas)
			m.sidebar.ClampCursor()
			m.saveTreeCache(msg.ConnName)
		}
		m.refreshCompletions()
		return m, nil

	case TablesLoadedMsg:
		if msg.Err != nil {
			m.sidebar.SetNodeError(msg.ConnName, msg.Schema, "")
		} else {
			m.sidebar.SetTables(msg.ConnName, msg.Schema, msg.Tables)
			m.sidebar.ClampCursor()
			m.saveTreeCache(msg.ConnName)
		}
		m.refreshCompletions()
		return m, nil

	case ColumnsLoadedMsg:
		if msg.Err != nil {
			m.sidebar.SetNodeError(msg.ConnName, msg.Schema, msg.Table)
		} else {
			m.sidebar.SetColumns(msg.ConnName, msg.Schema, msg.Table, msg.Columns)
			m.sidebar.ClampCursor()
			m.saveTreeCache(msg.ConnName)
		}
		m.refreshCompletions()
		return m, nil

	case searchPathMsg:
		if msg.ConnName == m.activeConn {
			m.query.SetActiveSchema(msg.SearchPath)
		}
		return m, nil

	// ── Insert SELECT from sidebar ───────────────────────
	case InsertSelectMsg:
		sql := fmt.Sprintf("SELECT * FROM %s.%s LIMIT 100;", msg.Schema, msg.Table)
		m.query.AppendText(sql)
		m.focus = appFocusEditor
		return m, m.applyFocus()

	// ── Query execution ──────────────────────────────────
	case ExecQueryMsg:
		d := m.connections[m.activeConn]
		if d == nil {
			return m, nil
		}
		config.SaveQueries(m.activeConn, m.query.EditorContent())
		sql := msg.SQL
		m.lastExecSQL = sql
		return m, func() tea.Msg {
			result, err := d.Exec(context.Background(), sql)
			return QueryResultMsg{Result: result, Err: err}
		}

	case CancelQueryMsg:
		if d := m.connections[m.activeConn]; d != nil {
			d.CancelQuery()
		}
		return m, nil
	}

	// ── Query result — delegate + refresh search_path if needed ──
	if _, ok := msg.(QueryResultMsg); ok {
		var cmd tea.Cmd
		m.query, cmd = m.query.Update(msg)
		if strings.Contains(strings.ToLower(m.lastExecSQL), "search_path") {
			connName := m.activeConn
			d := m.connections[connName]
			if d != nil {
				fetchCmd := func() tea.Msg {
					result, err := d.Exec(context.Background(), "SHOW search_path")
					if err == nil && len(result.Rows) > 0 && len(result.Rows[0]) > 0 {
						return searchPathMsg{ConnName: connName, SearchPath: result.Rows[0][0].Display}
					}
					return searchPathMsg{ConnName: connName, SearchPath: "public"}
				}
				return m, tea.Batch(cmd, fetchCmd)
			}
		}
		return m, cmd
	}

	// ── Delegate to focused view ─────────────────────────
	switch m.currentView {
	case viewConnect:
		var cmd tea.Cmd
		m.connect, cmd = m.connect.Update(msg)
		return m, cmd
	case viewMain:
		switch m.focus {
		case appFocusSidebar:
			var cmd tea.Cmd
			m.sidebar, cmd = m.sidebar.Update(msg)
			return m, cmd
		case appFocusEditor, appFocusResults:
			var cmd tea.Cmd
			m.query, cmd = m.query.Update(msg)
			return m, cmd
		}
	}

	return m, nil
}

func (m AppModel) View() string {
	switch m.currentView {
	case viewConnect:
		return m.connect.View()
	case viewMain:
		return m.mainView()
	}
	return ""
}

func (m AppModel) mainView() string {
	contentHeight := m.height - 2 // 1 for status bar, 1 for breathing room

	// Sidebar — fixed size box
	sidebarStyle := SidebarStyle
	if m.focus == appFocusSidebar {
		sidebarStyle = SidebarFocusedStyle
	}
	sidebarView := sidebarStyle.
		Width(sidebarWidth).
		Height(contentHeight - 2). // subtract border top+bottom
		MaxHeight(contentHeight).
		Render(m.sidebar.View())

	// Main content (editor + results) — constrain to same height
	mainWidth := m.width - sidebarWidth - 5
	if mainWidth < 20 {
		mainWidth = 20
	}
	queryView := lipgloss.NewStyle().
		Width(mainWidth).
		Height(contentHeight).
		MaxHeight(contentHeight).
		Render(m.query.View())

	// Join sidebar and main
	content := lipgloss.JoinHorizontal(lipgloss.Top, sidebarView, " ", queryView)

	// Status bar
	connInfo := "No active connection"
	if m.activeConn != "" {
		connInfo = fmt.Sprintf("🟢 %s", m.activeConn)
	}
	help := "tab: focus • ctrl+n: new conn • ctrl+e: run • ctrl+c: quit"
	if m.focus == appFocusSidebar {
		help = "↑↓: navigate • enter: expand • a: activate • e: edit • s: SELECT • ctrl+d: disconnect"
	} else {
		help = "tab: focus sidebar • ctrl+e: run • ctrl+c: quit"
	}
	statusBar := StatusBarStyle.Width(m.width).Render(
		fmt.Sprintf(" %s │ %s", connInfo, help),
	)

	return lipgloss.JoinVertical(lipgloss.Left, content, statusBar)
}

func (m *AppModel) cycleFocus() {
	switch m.focus {
	case appFocusSidebar:
		m.focus = appFocusEditor
	case appFocusEditor:
		m.focus = appFocusResults
	case appFocusResults:
		m.focus = appFocusSidebar
	}
}

func (m *AppModel) applyFocus() tea.Cmd {
	m.sidebar.SetFocused(m.focus == appFocusSidebar)
	switch m.focus {
	case appFocusEditor:
		return m.query.SetFocus(focusEditor)
	case appFocusResults:
		return m.query.SetFocus(focusTable)
	default:
		return m.query.SetFocus(focusNone)
	}
}

func (m *AppModel) updateSizes() {
	contentHeight := m.height - 2
	mainWidth := m.width - sidebarWidth - 5
	if mainWidth < 20 {
		mainWidth = 20
	}
	// Sidebar content height = contentHeight minus 2 for border
	m.sidebar.SetSize(sidebarWidth, contentHeight-2)
	var cmd tea.Cmd
	m.query, cmd = m.query.Update(tea.WindowSizeMsg{Width: mainWidth, Height: contentHeight})
	_ = cmd
}

func (m *AppModel) findAnyConnected() string {
	for name := range m.connections {
		return name
	}
	return ""
}

func (m *AppModel) saveAllState() {
	if m.activeConn != "" {
		config.SaveQueries(m.activeConn, m.query.EditorContent())
	}
}

func (m *AppModel) refreshCompletions() {
	items := m.sidebar.CompletionItems("")
	m.query.SetCompletions(items)
}

func (m *AppModel) saveTreeCache(connName string) {
	if tree := m.sidebar.ExportTree(connName); tree != nil {
		config.SaveTreeCache(connName, *tree)
	}
}

type connectResultMsg struct {
	name string
	db   *db.DB
	err  error
}

type autoConnectMsg struct {
	Name string
	DSN  string
}

type searchPathMsg struct {
	ConnName   string
	SearchPath string
}
