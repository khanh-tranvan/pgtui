package ui

import (
	"context"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/tvkhanh/pgtui/internal/config"
	"github.com/tvkhanh/pgtui/internal/db"
)

type view int

const (
	viewConnect view = iota
	viewQuery
)

type AppModel struct {
	currentView view
	connect     ConnectModel
	query       QueryModel
	db          *db.DB
	cfg         *config.Config
	profile     string // current connection profile name
	width       int
	height      int
}

func NewApp() AppModel {
	cfg, _ := config.Load()
	return AppModel{
		currentView: viewConnect,
		connect:     NewConnectModel(cfg),
		query:       NewQueryModel(),
		cfg:         cfg,
	}
}

func (m AppModel) Init() tea.Cmd {
	return m.connect.Init()
}

func (m AppModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height

	case tea.KeyMsg:
		if msg.String() == "ctrl+c" {
			if m.currentView == viewQuery {
				config.SaveQueries(m.profile, m.query.EditorContent())
			}
			return m, tea.Quit
		}

	case ConnectRequestMsg:
		dsn := msg.DSN
		return m, func() tea.Msg {
			conn, err := db.Connect(context.Background(), dsn)
			if err != nil {
				return connectResultMsg{err: err}
			}
			return connectResultMsg{db: conn}
		}

	case connectResultMsg:
		if msg.err != nil {
			m.connect.SetError(msg.err.Error())
			return m, nil
		}
		m.db = msg.db
		m.profile = m.connect.ProfileName()
		m.currentView = viewQuery
		m.query = NewQueryModel()
		// Restore saved queries for this profile
		if saved := config.LoadQueries(m.profile); saved != "" {
			m.query.SetEditorContent(saved)
		}
		// Forward window size
		var cmd tea.Cmd
		m.query, cmd = m.query.Update(tea.WindowSizeMsg{
			Width: m.width, Height: m.height,
		})
		return m, cmd

	case ExecQueryMsg:
		// Auto-save queries on every execution
		config.SaveQueries(m.profile, m.query.EditorContent())
		database := m.db
		sql := msg.SQL
		return m, func() tea.Msg {
			result, err := database.Exec(context.Background(), sql)
			return QueryResultMsg{Result: result, Err: err}
		}

	case CancelQueryMsg:
		if m.db != nil {
			m.db.CancelQuery()
		}
		return m, nil

	case DisconnectMsg:
		// Save queries before disconnecting
		config.SaveQueries(m.profile, m.query.EditorContent())
		if m.db != nil {
			m.db.Close(context.Background())
			m.db = nil
		}
		m.profile = ""
		m.currentView = viewConnect
		m.connect = NewConnectModel(m.cfg)
		var cmd tea.Cmd
		m.connect, cmd = m.connect.Update(tea.WindowSizeMsg{
			Width: m.width, Height: m.height,
		})
		return m, cmd
	}

	// Delegate to current view
	switch m.currentView {
	case viewConnect:
		var cmd tea.Cmd
		m.connect, cmd = m.connect.Update(msg)
		return m, cmd
	case viewQuery:
		var cmd tea.Cmd
		m.query, cmd = m.query.Update(msg)
		return m, cmd
	}

	return m, nil
}

func (m AppModel) View() string {
	switch m.currentView {
	case viewConnect:
		return m.connect.View()
	case viewQuery:
		return m.query.View()
	}
	return ""
}

type connectResultMsg struct {
	db  *db.DB
	err error
}
