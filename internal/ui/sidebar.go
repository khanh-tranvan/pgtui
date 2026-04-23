package ui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/tvkhanh/pgtui/internal/db"
)

// NodeKind identifies the type of a tree node.
type NodeKind int

const (
	KindConnection NodeKind = iota
	KindSchema
	KindTable
	KindColumn
)

// LoadState tracks async loading progress for a tree node.
type LoadState int

const (
	StateUnloaded LoadState = iota
	StateLoading
	StateLoaded
	StateError
)

// TreeNode is a single node in the object browser tree.
type TreeNode struct {
	Kind      NodeKind
	Label     string
	Expanded  bool
	State     LoadState
	Children  []*TreeNode
	ConnName  string
	Schema    string
	Table     string
	DataType  string // for columns
	Connected bool   // for connections
	Active    bool   // for connections: is this the active one?
}

type flatNode struct {
	node  *TreeNode
	depth int
}

// SidebarModel manages the database object browser tree.
type SidebarModel struct {
	roots   []*TreeNode
	cursor  int
	width   int
	height  int
	offset  int
	focused bool
}

// NewSidebarModel creates an empty sidebar.
func NewSidebarModel() SidebarModel {
	return SidebarModel{width: 30}
}

// AddConnection adds a connection node to the tree.
func (m *SidebarModel) AddConnection(name string, connected bool) {
	for _, root := range m.roots {
		if root.ConnName == name {
			root.Connected = connected
			return
		}
	}
	m.roots = append(m.roots, &TreeNode{
		Kind:      KindConnection,
		Label:     name,
		ConnName:  name,
		Connected: connected,
	})
}

// SetActive marks a connection as active and clears others.
func (m *SidebarModel) SetActive(name string) {
	for _, root := range m.roots {
		root.Active = (root.ConnName == name)
	}
}

// SetConnected updates a connection's connected state.
func (m *SidebarModel) SetConnected(name string, connected bool) {
	for _, root := range m.roots {
		if root.ConnName == name {
			root.Connected = connected
			if !connected {
				root.Expanded = false
				root.State = StateUnloaded
				root.Children = nil
				root.Active = false
			}
			return
		}
	}
}

// SetSchemas populates the schema children for a connection.
func (m *SidebarModel) SetSchemas(connName string, schemas []string) {
	for _, root := range m.roots {
		if root.ConnName == connName {
			root.Children = nil
			for _, s := range schemas {
				root.Children = append(root.Children, &TreeNode{
					Kind:     KindSchema,
					Label:    s,
					ConnName: connName,
					Schema:   s,
				})
			}
			root.State = StateLoaded
			root.Expanded = true
			return
		}
	}
}

// SetTables populates the table children for a schema.
func (m *SidebarModel) SetTables(connName, schema string, tables []db.TableInfo) {
	node := m.findSchema(connName, schema)
	if node == nil {
		return
	}
	node.Children = nil
	for _, t := range tables {
		icon := t.Name
		node.Children = append(node.Children, &TreeNode{
			Kind:     KindTable,
			Label:    icon,
			ConnName: connName,
			Schema:   schema,
			Table:    t.Name,
		})
	}
	node.State = StateLoaded
	node.Expanded = true
}

// SetColumns populates the column children for a table.
func (m *SidebarModel) SetColumns(connName, schema, table string, columns []db.ColumnInfo) {
	node := m.findTable(connName, schema, table)
	if node == nil {
		return
	}
	node.Children = nil
	for _, c := range columns {
		label := c.Name
		dtype := c.DataType
		if c.Nullable {
			dtype += "?"
		}
		node.Children = append(node.Children, &TreeNode{
			Kind:     KindColumn,
			Label:    label,
			ConnName: connName,
			Schema:   schema,
			Table:    table,
			DataType: dtype,
		})
	}
	node.State = StateLoaded
	node.Expanded = true
}

// SetNodeError marks a node as having a load error.
func (m *SidebarModel) SetNodeError(connName, schema, table string) {
	var node *TreeNode
	if table != "" {
		node = m.findTable(connName, schema, table)
	} else if schema != "" {
		node = m.findSchema(connName, schema)
	} else {
		for _, r := range m.roots {
			if r.ConnName == connName {
				node = r
				break
			}
		}
	}
	if node != nil {
		node.State = StateError
	}
}

func (m *SidebarModel) findSchema(connName, schema string) *TreeNode {
	for _, root := range m.roots {
		if root.ConnName == connName {
			for _, child := range root.Children {
				if child.Schema == schema {
					return child
				}
			}
		}
	}
	return nil
}

func (m *SidebarModel) findTable(connName, schema, table string) *TreeNode {
	schemaNode := m.findSchema(connName, schema)
	if schemaNode == nil {
		return nil
	}
	for _, child := range schemaNode.Children {
		if child.Table == table {
			return child
		}
	}
	return nil
}

func (m SidebarModel) flatten() []flatNode {
	var result []flatNode
	var walk func(nodes []*TreeNode, depth int)
	walk = func(nodes []*TreeNode, depth int) {
		for _, n := range nodes {
			result = append(result, flatNode{n, depth})
			if n.Expanded && len(n.Children) > 0 {
				walk(n.Children, depth+1)
			}
		}
	}
	walk(m.roots, 0)
	return result
}

// SetFocused sets whether the sidebar has input focus.
func (m *SidebarModel) SetFocused(f bool) {
	m.focused = f
}

// SetSize updates the sidebar dimensions.
func (m *SidebarModel) SetSize(w, h int) {
	m.width = w
	m.height = h
}

// Update handles keyboard navigation in the tree.
func (m SidebarModel) Update(msg tea.Msg) (SidebarModel, tea.Cmd) {
	if !m.focused {
		return m, nil
	}

	switch msg := msg.(type) {
	case tea.KeyMsg:
		flat := m.flatten()
		if len(flat) == 0 {
			return m, nil
		}

		switch msg.String() {
		case "up", "k":
			if m.cursor > 0 {
				m.cursor--
			}
			m.adjustScroll()

		case "down", "j":
			if m.cursor < len(flat)-1 {
				m.cursor++
			}
			m.adjustScroll()

		case "enter", " ":
			if m.cursor >= len(flat) {
				break
			}
			node := flat[m.cursor].node
			switch node.Kind {
			case KindConnection:
				if !node.Connected {
					name := node.ConnName
					return m, func() tea.Msg {
						return SidebarConnectMsg{Name: name}
					}
				}
				// Toggle expand for connected
				if node.State == StateLoaded {
					node.Expanded = !node.Expanded
					m.clampCursor()
				} else if node.State == StateUnloaded {
					node.State = StateLoading
					name := node.ConnName
					return m, func() tea.Msg {
						return SidebarLoadSchemasMsg{ConnName: name}
					}
				}
			case KindSchema:
				if node.State == StateUnloaded {
					node.State = StateLoading
					cn, s := node.ConnName, node.Schema
					return m, func() tea.Msg {
						return SidebarLoadTablesMsg{ConnName: cn, Schema: s}
					}
				}
				node.Expanded = !node.Expanded
				m.clampCursor()
			case KindTable:
				if node.State == StateUnloaded {
					node.State = StateLoading
					cn, s, t := node.ConnName, node.Schema, node.Table
					return m, func() tea.Msg {
						return SidebarLoadColumnsMsg{ConnName: cn, Schema: s, Table: t}
					}
				}
				node.Expanded = !node.Expanded
				m.clampCursor()
			}

		case "right":
			if m.cursor < len(flat) {
				node := flat[m.cursor].node
				if !node.Expanded {
					if node.State == StateLoaded || node.Kind == KindColumn {
						node.Expanded = true
						m.clampCursor()
					} else if node.State == StateUnloaded {
						node.State = StateLoading
						return m, m.emitLoadCmd(node)
					}
				}
			}

		case "left":
			if m.cursor < len(flat) {
				node := flat[m.cursor].node
				if node.Expanded {
					node.Expanded = false
					m.clampCursor()
				}
			}

		case "s":
			// Insert SELECT for table under cursor
			if m.cursor < len(flat) {
				node := flat[m.cursor].node
				if node.Kind == KindTable {
					schema, table := node.Schema, node.Table
					return m, func() tea.Msg {
						return InsertSelectMsg{Schema: schema, Table: table}
					}
				}
			}

		case "ctrl+d":
			// Disconnect selected connection
			if m.cursor < len(flat) {
				node := flat[m.cursor].node
				connNode := m.findConnNode(flat, m.cursor)
				if connNode != nil && connNode.Connected {
					name := connNode.ConnName
					return m, func() tea.Msg {
						return SidebarDisconnectMsg{Name: name}
					}
				}
				_ = node // suppress unused
			}

		case "r":
			// Refresh: reload children of current node
			if m.cursor < len(flat) {
				node := flat[m.cursor].node
				connNode := m.findConnNode(flat, m.cursor)
				if connNode != nil && connNode.Connected {
					// Reset and reload
					node.State = StateUnloaded
					node.Children = nil
					node.Expanded = false
					node.State = StateLoading
					return m, m.emitLoadCmd(node)
				}
			}
		}
	}

	return m, nil
}

func (m *SidebarModel) findConnNode(flat []flatNode, cursor int) *TreeNode {
	if cursor >= len(flat) {
		return nil
	}
	connName := flat[cursor].node.ConnName
	for _, root := range m.roots {
		if root.ConnName == connName {
			return root
		}
	}
	return nil
}

func (m SidebarModel) emitLoadCmd(node *TreeNode) tea.Cmd {
	switch node.Kind {
	case KindConnection:
		name := node.ConnName
		return func() tea.Msg {
			return SidebarLoadSchemasMsg{ConnName: name}
		}
	case KindSchema:
		cn, s := node.ConnName, node.Schema
		return func() tea.Msg {
			return SidebarLoadTablesMsg{ConnName: cn, Schema: s}
		}
	case KindTable:
		cn, s, t := node.ConnName, node.Schema, node.Table
		return func() tea.Msg {
			return SidebarLoadColumnsMsg{ConnName: cn, Schema: s, Table: t}
		}
	}
	return nil
}

func (m *SidebarModel) adjustScroll() {
	viewHeight := m.viewHeight()
	if m.cursor < m.offset {
		m.offset = m.cursor
	}
	if m.cursor >= m.offset+viewHeight {
		m.offset = m.cursor - viewHeight + 1
	}
}

// clampCursor ensures the cursor is within bounds after tree changes (collapse etc.)
func (m *SidebarModel) clampCursor() {
	flat := m.flatten()
	if m.cursor >= len(flat) {
		m.cursor = len(flat) - 1
	}
	if m.cursor < 0 {
		m.cursor = 0
	}
	m.adjustScroll()
}

func (m SidebarModel) viewHeight() int {
	h := m.height - 4
	if h < 1 {
		h = 1
	}
	return h
}

// View renders the sidebar tree.
func (m SidebarModel) View() string {
	flat := m.flatten()

	title := TitleStyle.Render("📂 Browser")

	viewHeight := m.viewHeight()

	var lines []string
	for i := m.offset; i < len(flat) && i < m.offset+viewHeight; i++ {
		fn := flat[i]
		indent := strings.Repeat("  ", fn.depth)

		icon := ""
		switch fn.node.Kind {
		case KindConnection:
			if fn.node.Active {
				icon = "🟢"
			} else if fn.node.Connected {
				icon = "🔵"
			} else {
				icon = "⬚ "
			}
		case KindSchema:
			icon = "📁"
		case KindTable:
			icon = "📋"
		case KindColumn:
			icon = "   "
		}

		expandIcon := " "
		if fn.node.Kind != KindColumn {
			if fn.node.State == StateLoading {
				expandIcon = "⏳"
			} else if fn.node.Expanded {
				expandIcon = "▾"
			} else {
				expandIcon = "▸"
			}
		}

		label := fn.node.Label
		if fn.node.Kind == KindColumn && fn.node.DataType != "" {
			label = fmt.Sprintf("%s %s", label,
				lipgloss.NewStyle().Foreground(mutedColor).Render(fn.node.DataType))
		}

		line := fmt.Sprintf("%s%s %s %s", indent, expandIcon, icon, label)

		maxW := m.width - 4
		if maxW < 10 {
			maxW = 10
		}

		if i == m.cursor && m.focused {
			line = SidebarCursorStyle.Width(maxW).Render(line)
		} else {
			switch fn.node.Kind {
			case KindConnection:
				if fn.node.Active {
					line = SidebarActiveConnStyle.Width(maxW).Render(line)
				} else if fn.node.Connected {
					line = SidebarConnectedStyle.Width(maxW).Render(line)
				} else {
					line = SidebarDisconnectedStyle.Width(maxW).Render(line)
				}
			case KindColumn:
				line = SidebarColumnStyle.Width(maxW).Render(line)
			default:
				line = lipgloss.NewStyle().Width(maxW).Render(line)
			}
		}

		lines = append(lines, line)
	}

	if len(flat) == 0 {
		lines = append(lines, BlurredFieldStyle.Render("  No connections"))
		lines = append(lines, BlurredFieldStyle.Render("  Press Ctrl+N"))
	}

	// Pad to fixed height so the sidebar never resizes
	for len(lines) < viewHeight {
		lines = append(lines, "")
	}

	content := strings.Join(lines, "\n")

	// Scroll indicator
	scrollInfo := ""
	if len(flat) > viewHeight {
		scrollInfo = lipgloss.NewStyle().Foreground(mutedColor).Render(
			fmt.Sprintf(" %d/%d", m.cursor+1, len(flat)))
	}

	return lipgloss.JoinVertical(lipgloss.Left, title, content, scrollInfo)
}

// Sidebar messages (outgoing)
type SidebarConnectMsg struct{ Name string }
type SidebarDisconnectMsg struct{ Name string }
type SidebarSetActiveMsg struct{ Name string }
type SidebarLoadSchemasMsg struct{ ConnName string }
type SidebarLoadTablesMsg struct {
	ConnName string
	Schema   string
}
type SidebarLoadColumnsMsg struct {
	ConnName string
	Schema   string
	Table    string
}
type InsertSelectMsg struct {
	Schema string
	Table  string
}

// Sidebar messages (incoming from app)
type SchemasLoadedMsg struct {
	ConnName string
	Schemas  []string
	Err      error
}
type TablesLoadedMsg struct {
	ConnName string
	Schema   string
	Tables   []db.TableInfo
	Err      error
}
type ColumnsLoadedMsg struct {
	ConnName string
	Schema   string
	Table    string
	Columns  []db.ColumnInfo
	Err      error
}
