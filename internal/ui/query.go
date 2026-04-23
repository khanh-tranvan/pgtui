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
	focusNone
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
	colOffset int // horizontal scroll: first visible column index

	// Active schema for display
	activeSchema string

	// Autocomplete
	completing      bool
	completionItems []CompletionItem
	allCompletions  []CompletionItem
	compSelected    int
	compPrefix      string
}

// CompletionItem represents a completable identifier.
type CompletionItem struct {
	Label    string // display text
	Insert   string // text to insert
	Kind     string // "table", "column", "schema"
	Detail   string // e.g. data type for columns
}

func NewQueryModel() QueryModel {
	editor := textarea.New()
	editor.Placeholder = "SELECT * FROM ..."
	editor.ShowLineNumbers = true
	editor.SetHeight(8)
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
		focus:  focusNone,
		status: "Ctrl+E = run statement at cursor, Ctrl+Shift+E = run all",
	}
}

func (m QueryModel) Init() tea.Cmd {
	return textarea.Blink
}

// SetFocus sets focus to editor, table, or none.
func (m *QueryModel) SetFocus(f focus) tea.Cmd {
	m.focus = f
	switch f {
	case focusEditor:
		m.table.Blur()
		return m.editor.Focus()
	case focusTable:
		m.editor.Blur()
		m.table.Focus()
		return nil
	default:
		m.editor.Blur()
		m.table.Blur()
		return nil
	}
}

// IsLoading returns whether a query is currently executing.
func (m QueryModel) IsLoading() bool {
	return m.loading
}

// AppendText adds text to the editor (used for inserting SELECT from sidebar).
func (m *QueryModel) AppendText(text string) {
	current := m.editor.Value()
	if current != "" && !strings.HasSuffix(current, "\n") {
		current += "\n"
	}
	m.editor.SetValue(current + text)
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
		// Handle completion mode first
		if m.completing {
			switch msg.String() {
			case "up":
				if m.compSelected > 0 {
					m.compSelected--
				}
				return m, nil
			case "down":
				if m.compSelected < len(m.completionItems)-1 {
					m.compSelected++
				}
				return m, nil
			case "enter", "tab":
				if m.compSelected >= 0 && m.compSelected < len(m.completionItems) {
					m.insertCompletion(m.completionItems[m.compSelected])
				}
				m.completing = false
				return m, nil
			case "esc":
				m.completing = false
				return m, nil
			default:
				// Let the keypress go to the editor, then re-filter
				var cmd tea.Cmd
				m.editor, cmd = m.editor.Update(msg)
				cmds = append(cmds, cmd)
				m.compPrefix = m.wordAtCursor()
				m.filterCompletions()
				if len(m.completionItems) == 0 {
					m.completing = false
				}
				return m, tea.Batch(cmds...)
			}
		}

		// Trigger autocomplete with Ctrl+P
		switch msg.String() {
		case "ctrl+p":
			if m.focus == focusEditor {
				m.compPrefix = m.wordAtCursor()
				m.filterCompletions()
				if len(m.completionItems) > 0 {
					m.completing = true
					m.compSelected = 0
				} else if len(m.allCompletions) == 0 {
					m.status = "⚠ No completions — expand schemas in sidebar first"
					m.statusErr = true
				} else {
					m.status = "⚠ No matches found"
					m.statusErr = true
				}
				return m, nil
			}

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

		case "left":
			if m.focus == focusTable && m.colOffset > 0 {
				m.colOffset--
				m.updateVisibleColumns()
				return m, nil
			}

		case "right":
			if m.focus == focusTable && m.result != nil {
				maxOffset := len(m.result.Columns) - 1
				if maxOffset < 0 {
					maxOffset = 0
				}
				if m.colOffset < maxOffset {
					m.colOffset++
					m.updateVisibleColumns()
				}
				return m, nil
			}

		case "home":
			if m.focus == focusTable {
				m.colOffset = 0
				m.updateVisibleColumns()
				return m, nil
			}

		case "end":
			if m.focus == focusTable && m.result != nil {
				maxOffset := len(m.result.Columns) - 1
				if maxOffset < 0 {
					maxOffset = 0
				}
				m.colOffset = maxOffset
				m.updateVisibleColumns()
				return m, nil
			}
		}
	}

	// Update focused component
	if m.focus == focusEditor {
		var cmd tea.Cmd
		m.editor, cmd = m.editor.Update(msg)
		cmds = append(cmds, cmd)
	} else if m.focus == focusTable {
		var cmd tea.Cmd
		m.table, cmd = m.table.Update(msg)
		cmds = append(cmds, cmd)
	}

	return m, tea.Batch(cmds...)
}

func (m QueryModel) View() string {
	header := TitleStyle.Render("📝 Query Editor") + "  "
	if m.activeSchema != "" {
		header += lipgloss.NewStyle().Foreground(secondaryColor).Render("[" + m.activeSchema + "]") + "  "
	}
	if m.focus == focusEditor {
		header += lipgloss.NewStyle().Foreground(primaryColor).Render("(active)")
	}
	if m.focus == focusEditor {
		header += lipgloss.NewStyle().Foreground(mutedColor).Render("  ctrl+p: suggest")
	}

	editorView := EditorBorderStyle.Width(m.width - 4).Render(m.editor.View())

	// Completion popup overlay
	if m.completing && len(m.completionItems) > 0 {
		editorView += "\n" + m.renderCompletionPopup()
	}

	resultsHeader := TitleStyle.Render("📊 Results") + "  "
	if m.focus == focusTable {
		resultsHeader += lipgloss.NewStyle().Foreground(primaryColor).Render("(active)")
	}
	if m.result != nil && len(m.result.Columns) > 0 {
		totalCols := len(m.result.Columns)
		resultsHeader += lipgloss.NewStyle().Foreground(mutedColor).Render(
			fmt.Sprintf("  col %d-%d of %d  ←→ scroll", m.colOffset+1, m.lastVisibleCol(), totalCols))
	}

	tableView := m.table.View()

	// Status bar
	var statusView string
	if m.statusErr {
		statusView = StatusErrorStyle.Width(m.width).Render(m.status)
	} else {
		statusView = StatusSuccessStyle.Width(m.width).Render(m.status)
	}

	return lipgloss.JoinVertical(lipgloss.Left,
		header,
		editorView,
		"",
		resultsHeader,
		tableView,
		"",
		statusView,
	)
}

func (m *QueryModel) updateTable() {
	if m.result == nil || len(m.result.Columns) == 0 {
		return
	}
	m.colOffset = 0
	m.updateVisibleColumns()
}

// updateVisibleColumns sets table columns/rows starting from colOffset,
// fitting as many columns as possible within the available width.
func (m *QueryModel) updateVisibleColumns() {
	if m.result == nil || len(m.result.Columns) == 0 {
		return
	}

	// Calculate each column's ideal width
	allWidths := make([]int, len(m.result.Columns))
	for i, c := range m.result.Columns {
		w := len(c.Name)
		for _, row := range m.result.Rows {
			if i < len(row) && len(row[i].Display) > w {
				w = len(row[i].Display)
			}
		}
		if w > 40 {
			w = 40
		}
		if w < 4 {
			w = 4
		}
		allWidths[i] = w
	}

	// Determine how many columns fit starting from colOffset
	availWidth := m.width - 6
	if availWidth < 20 {
		availWidth = 20
	}
	usedWidth := 0
	endCol := m.colOffset
	for endCol < len(m.result.Columns) {
		// Each column takes width + 2 (padding)
		colW := allWidths[endCol] + 2
		if usedWidth+colW > availWidth && endCol > m.colOffset {
			break
		}
		usedWidth += colW
		endCol++
	}

	// Build visible columns
	visibleCols := make([]table.Column, endCol-m.colOffset)
	for i := m.colOffset; i < endCol; i++ {
		visibleCols[i-m.colOffset] = table.Column{
			Title: m.result.Columns[i].Name,
			Width: allWidths[i],
		}
	}

	// Build visible rows
	visibleRows := make([]table.Row, len(m.result.Rows))
	for ri, r := range m.result.Rows {
		row := make(table.Row, endCol-m.colOffset)
		for ci := m.colOffset; ci < endCol; ci++ {
			if ci < len(r) {
				cell := r[ci]
				if cell.IsNull {
					row[ci-m.colOffset] = NullStyle.Render("NULL")
				} else {
					display := cell.Display
					if len(display) > 40 {
						display = display[:37] + "..."
					}
					display = strings.ReplaceAll(display, "\n", "↵")
					row[ci-m.colOffset] = display
				}
			}
		}
		visibleRows[ri] = row
	}

	// Clear rows first to prevent index-out-of-range panic during re-render.
	// Both SetRows and SetColumns trigger UpdateViewport which renders with
	// whatever columns/rows are currently set. Clearing rows first ensures
	// no row data is accessed with a mismatched column count.
	m.table.SetRows(nil)
	m.table.SetColumns(visibleCols)
	m.table.SetRows(visibleRows)
}

// lastVisibleCol returns the 1-based index of the last visible column.
func (m QueryModel) lastVisibleCol() int {
	if m.result == nil || len(m.result.Columns) == 0 {
		return 0
	}
	availWidth := m.width - 6
	if availWidth < 20 {
		availWidth = 20
	}
	usedWidth := 0
	endCol := m.colOffset
	for endCol < len(m.result.Columns) {
		w := len(m.result.Columns[endCol].Name)
		for _, row := range m.result.Rows {
			if endCol < len(row) && len(row[endCol].Display) > w {
				w = len(row[endCol].Display)
			}
		}
		if w > 40 {
			w = 40
		}
		if w < 4 {
			w = 4
		}
		colW := w + 2
		if usedWidth+colW > availWidth && endCol > m.colOffset {
			break
		}
		usedWidth += colW
		endCol++
	}
	return endCol
}

// SetCompletions updates the available completion items from sidebar data.
func (m *QueryModel) SetCompletions(items []CompletionItem) {
	m.allCompletions = items
}

// SetActiveSchema sets the active schema displayed in the editor title.
func (m *QueryModel) SetActiveSchema(schema string) {
	m.activeSchema = schema
}

// wordAtCursor extracts the partial word before the cursor position.
func (m QueryModel) wordAtCursor() string {
	text := m.editor.Value()
	lines := strings.Split(text, "\n")
	cursorLine := m.editor.Line()
	if cursorLine >= len(lines) {
		return ""
	}

	line := lines[cursorLine]
	// Get cursor column — use length of current line as approximation
	// since textarea.Model exposes Line() but not Col() directly
	col := m.editor.LineInfo().ColumnOffset
	if col > len(line) {
		col = len(line)
	}

	// Walk backwards from cursor to find word start
	start := col
	for start > 0 {
		ch := line[start-1]
		if ch == '_' || ch == '.' || (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') {
			start--
		} else {
			break
		}
	}
	return line[start:col]
}

// filterCompletions filters allCompletions by the current prefix.
func (m *QueryModel) filterCompletions() {
	prefix := strings.ToLower(m.compPrefix)
	m.completionItems = nil
	seen := make(map[string]bool)
	for _, item := range m.allCompletions {
		lower := strings.ToLower(item.Label)
		if prefix == "" || strings.Contains(lower, prefix) {
			key := item.Label + "|" + item.Kind
			if !seen[key] {
				seen[key] = true
				m.completionItems = append(m.completionItems, item)
			}
		}
	}
	// Cap at 15 items for usability
	if len(m.completionItems) > 15 {
		m.completionItems = m.completionItems[:15]
	}
	if m.compSelected >= len(m.completionItems) {
		m.compSelected = len(m.completionItems) - 1
	}
	if m.compSelected < 0 {
		m.compSelected = 0
	}
}

// insertCompletion replaces the current word prefix with the selected completion.
func (m *QueryModel) insertCompletion(item CompletionItem) {
	text := m.editor.Value()
	lines := strings.Split(text, "\n")
	cursorLine := m.editor.Line()
	if cursorLine >= len(lines) {
		return
	}

	line := lines[cursorLine]
	col := m.editor.LineInfo().ColumnOffset
	if col > len(line) {
		col = len(line)
	}

	// Find word start
	start := col
	for start > 0 {
		ch := line[start-1]
		if ch == '_' || ch == '.' || (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') {
			start--
		} else {
			break
		}
	}

	// Replace the prefix with the completion
	newLine := line[:start] + item.Insert + line[col:]
	lines[cursorLine] = newLine
	m.editor.SetValue(strings.Join(lines, "\n"))
}

// renderCompletionPopup renders the autocomplete popup.
func (m QueryModel) renderCompletionPopup() string {
	popupStyle := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(secondaryColor).
		Padding(0, 1).
		Width(50)

	var items []string
	for i, item := range m.completionItems {
		icon := "  "
		switch item.Kind {
		case "schema":
			icon = "📁"
		case "table":
			icon = "📋"
		case "column":
			icon = "  "
		}

		label := fmt.Sprintf("%s %s", icon, item.Label)
		detail := ""
		if item.Detail != "" {
			detail = lipgloss.NewStyle().Foreground(mutedColor).Render(" " + item.Detail)
		}

		line := label + detail
		if i == m.compSelected {
			line = SidebarCursorStyle.Width(46).Render(line)
		} else {
			line = lipgloss.NewStyle().Width(46).Render(line)
		}
		items = append(items, line)
	}

	header := lipgloss.NewStyle().Foreground(secondaryColor).Bold(true).Render("Suggestions") +
		lipgloss.NewStyle().Foreground(mutedColor).Render(
			fmt.Sprintf(" (%d)", len(m.completionItems)))
	footer := HelpStyle.Render("↑↓: select • enter/tab: insert • esc: close")

	return popupStyle.Render(header + "\n" + strings.Join(items, "\n") + "\n" + footer)
}

func (m QueryModel) recalcLayout() QueryModel {
	editorHeight := m.height/3 - 2
	if editorHeight < 5 {
		editorHeight = 5
	}
	tableHeight := m.height - editorHeight - 8
	if tableHeight < 3 {
		tableHeight = 3
	}

	m.editor.SetWidth(m.width - 6)
	m.editor.SetHeight(editorHeight)
	m.table.SetHeight(tableHeight)
	m.table.SetWidth(m.width - 2)

	// Re-apply visible columns for new width
	if m.result != nil && len(m.result.Columns) > 0 {
		m.updateVisibleColumns()
	}

	return m
}

// Messages
type ExecQueryMsg struct{ SQL string }
type QueryResultMsg struct {
	Result *db.QueryResult
	Err    error
}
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
func (m QueryModel) statementAtCursor() string {
	text := m.editor.Value()
	if strings.TrimSpace(text) == "" {
		return ""
	}

	lines := strings.Split(text, "\n")
	cursorLine := m.editor.Line()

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
	if start < len(lines) {
		stmts = append(stmts, stmtRange{start, len(lines) - 1})
	}

	for _, s := range stmts {
		if cursorLine >= s.start && cursorLine <= s.end {
			block := strings.TrimSpace(strings.Join(lines[s.start:s.end+1], "\n"))
			block = strings.TrimRight(block, "; \t\n\r")
			if block != "" {
				return block
			}
		}
	}

	return ""
}
