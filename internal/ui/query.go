package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/table"
	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/tvkhanh/pgtui/internal/db"
)

type focus int

const (
	focusEditor focus = iota
	focusTable
)

type QueryModel struct {
	editor    textarea.Model
	table     table.Model
	focus     focus
	result    *db.QueryResult
	status    string
	statusErr bool
	loading   bool
	width     int
	height    int
}

func NewQueryModel() QueryModel {
	editor := textarea.New()
	editor.Placeholder = "SELECT * FROM ..."
	editor.ShowLineNumbers = true
	editor.SetHeight(8)
	editor.Focus()
	editor.CharLimit = 0 // unlimited

	t := table.New(
		table.WithFocused(false),
		table.WithHeight(5),
	)
	s := table.DefaultStyles()
	s.Header = TableHeaderStyle
	s.Cell = TableCellStyle
	s.Selected = TableSelectedStyle
	t.SetStyles(s)

	return QueryModel{
		editor: editor,
		table:  t,
		focus:  focusEditor,
		status: "Connected. Ctrl+E = run statement at cursor, Ctrl+Shift+E = run all.",
	}
}

func (m QueryModel) Init() tea.Cmd {
	return textarea.Blink
}

func (m QueryModel) Update(msg tea.Msg) (QueryModel, tea.Cmd) {
	var cmds []tea.Cmd

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m = m.recalcLayout()

	case QueryResultMsg:
		m.loading = false
		if msg.Err != nil {
			m.status = fmt.Sprintf("✗ Error: %s", msg.Err)
			m.statusErr = true
		} else {
			m.result = msg.Result
			m.updateTable()
			rowInfo := fmt.Sprintf("%d rows", len(msg.Result.Rows))
			if msg.Result.Truncated {
				rowInfo += fmt.Sprintf(" (limited to %d)", db.MaxRows)
			}
			m.status = fmt.Sprintf("✓ %s — %s in %s",
				msg.Result.CommandTag, rowInfo, msg.Result.Duration.Round(1e6))
			m.statusErr = false
		}
		return m, nil

	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+e":
			sql := m.statementAtCursor()
			if sql == "" {
				m.status = "⚠ No statement at cursor"
				m.statusErr = true
				return m, nil
			}
			m.loading = true
			m.status = "⏳ Executing current statement..."
			m.statusErr = false
			return m, func() tea.Msg {
				return ExecQueryMsg{SQL: sql}
			}

		case "ctrl+shift+e":
			sql := strings.TrimSpace(m.editor.Value())
			if sql == "" {
				return m, nil
			}
			m.loading = true
			m.status = "⏳ Executing all..."
			m.statusErr = false
			return m, func() tea.Msg {
				return ExecQueryMsg{SQL: sql}
			}

		case "tab":
			if m.focus == focusEditor {
				m.focus = focusTable
				m.editor.Blur()
				m.table.Focus()
			} else {
				m.focus = focusEditor
				m.table.Blur()
				cmds = append(cmds, m.editor.Focus())
			}
			return m, tea.Batch(cmds...)

		case "esc":
			return m, func() tea.Msg {
				return DisconnectMsg{}
			}

		case "ctrl+c":
			if m.loading {
				return m, func() tea.Msg {
					return CancelQueryMsg{}
				}
			}
			return m, tea.Quit
		}
	}

	// Update focused component
	if m.focus == focusEditor {
		var cmd tea.Cmd
		m.editor, cmd = m.editor.Update(msg)
		cmds = append(cmds, cmd)
	} else {
		var cmd tea.Cmd
		m.table, cmd = m.table.Update(msg)
		cmds = append(cmds, cmd)
	}

	return m, tea.Batch(cmds...)
}

func (m QueryModel) View() string {
	header := TitleStyle.Render("📝 Query Editor") + "  "
	if m.focus == focusEditor {
		header += lipgloss.NewStyle().Foreground(primaryColor).Render("(active)")
	}

	editorView := EditorBorderStyle.Width(m.width - 4).Render(m.editor.View())

	resultsHeader := TitleStyle.Render("📊 Results") + "  "
	if m.focus == focusTable {
		resultsHeader += lipgloss.NewStyle().Foreground(primaryColor).Render("(active)")
	}

	tableView := m.table.View()

	// Status bar
	var statusView string
	if m.statusErr {
		statusView = StatusErrorStyle.Width(m.width).Render(m.status)
	} else {
		statusView = StatusSuccessStyle.Width(m.width).Render(m.status)
	}

	help := HelpStyle.Render("ctrl+e: run statement • ctrl+shift+e: run all • tab: switch focus • ↑↓: scroll • esc: disconnect • ctrl+c: quit/cancel")

	return lipgloss.JoinVertical(lipgloss.Left,
		header,
		editorView,
		"",
		resultsHeader,
		tableView,
		"",
		statusView,
		help,
	)
}

func (m *QueryModel) updateTable() {
	if m.result == nil || len(m.result.Columns) == 0 {
		return
	}

	// Build columns with auto-width
	cols := make([]table.Column, len(m.result.Columns))
	for i, c := range m.result.Columns {
		w := len(c.Name)
		for _, row := range m.result.Rows {
			if i < len(row) && len(row[i].Display) > w {
				w = len(row[i].Display)
			}
		}
		if w > 40 {
			w = 40 // cap column width
		}
		if w < 4 {
			w = 4
		}
		cols[i] = table.Column{Title: c.Name, Width: w}
	}

	// Build rows with NULL styling
	rows := make([]table.Row, len(m.result.Rows))
	for i, r := range m.result.Rows {
		row := make(table.Row, len(r))
		for j, cell := range r {
			if cell.IsNull {
				row[j] = NullStyle.Render("NULL")
			} else {
				display := cell.Display
				if len(display) > 40 {
					display = display[:37] + "..."
				}
				// Replace newlines for table display
				display = strings.ReplaceAll(display, "\n", "↵")
				row[j] = display
			}
		}
		rows[i] = row
	}

	m.table.SetColumns(cols)
	m.table.SetRows(rows)
}

func (m QueryModel) recalcLayout() QueryModel {
	editorHeight := m.height/3 - 2
	if editorHeight < 5 {
		editorHeight = 5
	}
	tableHeight := m.height - editorHeight - 10
	if tableHeight < 3 {
		tableHeight = 3
	}

	m.editor.SetWidth(m.width - 6)
	m.editor.SetHeight(editorHeight)
	m.table.SetHeight(tableHeight)
	m.table.SetWidth(m.width - 2)

	return m
}

// Messages
type ExecQueryMsg struct{ SQL string }
type QueryResultMsg struct {
	Result *db.QueryResult
	Err    error
}
type DisconnectMsg struct{}
type CancelQueryMsg struct{}

// EditorContent returns the full text in the query editor.
func (m QueryModel) EditorContent() string {
	return m.editor.Value()
}

// SetEditorContent replaces the editor text with saved content.
func (m *QueryModel) SetEditorContent(content string) {
	m.editor.SetValue(content)
}

// statementAtCursor finds the SQL statement the cursor is currently inside.
// Statements are delimited by lines ending with ';'.
func (m QueryModel) statementAtCursor() string {
	text := m.editor.Value()
	if strings.TrimSpace(text) == "" {
		return ""
	}

	lines := strings.Split(text, "\n")
	cursorLine := m.editor.Line()

	// Build a list of statement ranges: [startLine, endLine]
	type stmtRange struct{ start, end int }
	var stmts []stmtRange
	start := 0
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasSuffix(trimmed, ";") {
			stmts = append(stmts, stmtRange{start, i})
			start = i + 1
		}
	}
	// Trailing statement without semicolon
	if start < len(lines) {
		stmts = append(stmts, stmtRange{start, len(lines) - 1})
	}

	// Find which statement the cursor falls in
	for _, s := range stmts {
		if cursorLine >= s.start && cursorLine <= s.end {
			block := strings.TrimSpace(strings.Join(lines[s.start:s.end+1], "\n"))
			// Strip trailing semicolon for clean execution
			block = strings.TrimRight(block, "; \t\n\r")
			if block != "" {
				return block
			}
		}
	}

	return ""
}
