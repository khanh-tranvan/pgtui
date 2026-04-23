package ui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/tvkhanh/pgtui/internal/config"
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

// SetLoading marks a node as currently loading data.
func (m *SidebarModel) SetLoading(connName, schema, table string) {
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
		node.State = StateLoading
		node.Expanded = true
		m.ClampCursor()
	}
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

// ExportTree exports the tree for a connection as a CachedTree for persistence.
func (m *SidebarModel) ExportTree(connName string) *config.CachedTree {
	for _, root := range m.roots {
		if root.ConnName != connName {
			continue
		}
		if root.State != StateLoaded || len(root.Children) == 0 {
			return nil
		}
		var tree config.CachedTree
		for _, schemaNode := range root.Children {
			cs := config.CachedSchema{Name: schemaNode.Schema}
			for _, tableNode := range schemaNode.Children {
				ct := config.CachedTable{Name: tableNode.Table, Type: ""}
				for _, colNode := range tableNode.Children {
					ct.Columns = append(ct.Columns, config.CachedColumn{
						Name:     colNode.Label,
						DataType: colNode.DataType,
					})
				}
				cs.Tables = append(cs.Tables, ct)
			}
			tree.Schemas = append(tree.Schemas, cs)
		}
		return &tree
	}
	return nil
}

// LoadFromCache restores a connection's tree from a CachedTree.
func (m *SidebarModel) LoadFromCache(connName string, tree *config.CachedTree) {
	if tree == nil {
		return
	}
	for _, root := range m.roots {
		if root.ConnName != connName {
			continue
		}
		root.Children = nil
		for _, cs := range tree.Schemas {
			schemaState := StateUnloaded
			if len(cs.Tables) > 0 {
				schemaState = StateLoaded
			}
			schemaNode := &TreeNode{
				Kind:     KindSchema,
				Label:    cs.Name,
				ConnName: connName,
				Schema:   cs.Name,
				State:    schemaState,
			}
			for _, ct := range cs.Tables {
				tableState := StateUnloaded
				if len(ct.Columns) > 0 {
					tableState = StateLoaded
				}
				tableNode := &TreeNode{
					Kind:     KindTable,
					Label:    ct.Name,
					ConnName: connName,
					Schema:   cs.Name,
					Table:    ct.Name,
					State:    tableState,
				}
				for _, cc := range ct.Columns {
					tableNode.Children = append(tableNode.Children, &TreeNode{
						Kind:     KindColumn,
						Label:    cc.Name,
						ConnName: connName,
						Schema:   cs.Name,
						Table:    ct.Name,
						DataType: cc.DataType,
					})
				}
				schemaNode.Children = append(schemaNode.Children, tableNode)
			}
			root.Children = append(root.Children, schemaNode)
		}
		root.State = StateLoaded
		root.Expanded = true
		return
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

// CompletionItems extracts table names and columns for autocomplete (no schemas).
func (m SidebarModel) CompletionItems(connName string) []CompletionItem {
	var items []CompletionItem
	seen := make(map[string]bool)
	for _, root := range m.roots {
		if connName != "" && root.ConnName != connName {
			continue
		}
		if !root.Connected {
			continue
		}
		for _, schema := range root.Children {
			for _, tbl := range schema.Children {
				// Add unqualified table name (deduplicate across schemas)
				if !seen["tbl:"+tbl.Table] {
					seen["tbl:"+tbl.Table] = true
					items = append(items, CompletionItem{
						Label:  tbl.Table,
						Insert: tbl.Table,
						Kind:   "table",
						Detail: schema.Schema,
					})
				}
				for _, col := range tbl.Children {
					key := "col:" + col.Label
					if !seen[key] {
						seen[key] = true
						items = append(items, CompletionItem{
							Label:  col.Label,
							Insert: col.Label,
							Kind:   "column",
							Detail: tbl.Table + " " + col.DataType,
						})
					}
				}
			}
		}
	}
	return items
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
				// Set as active connection
				if !node.Active {
					name := node.ConnName
					cmd := func() tea.Msg {
						return SidebarSetActiveMsg{Name: name}
					}
					// Also expand if needed
					if node.State == StateUnloaded || node.State == StateError {
						node.State = StateLoading
						node.Expanded = true
						m.ClampCursor()
						loadCmd := func() tea.Msg {
							return SidebarLoadSchemasMsg{ConnName: name}
						}
						return m, tea.Batch(cmd, loadCmd)
					}
					if node.State == StateLoaded {
						node.Expanded = !node.Expanded
						m.ClampCursor()
					}
					return m, cmd
				}
				// Already active — just toggle expand
				if node.State == StateLoaded {
					node.Expanded = !node.Expanded
					m.ClampCursor()
				} else if node.State == StateUnloaded || node.State == StateError {
					node.State = StateLoading
					node.Expanded = true
					m.ClampCursor()
					name := node.ConnName
					return m, func() tea.Msg {
						return SidebarLoadSchemasMsg{ConnName: name}
					}
				}
			case KindSchema:
				if node.State == StateUnloaded || node.State == StateError {
					node.State = StateLoading
					node.Expanded = true
					m.ClampCursor()
					cn, s := node.ConnName, node.Schema
					return m, func() tea.Msg {
						return SidebarLoadTablesMsg{ConnName: cn, Schema: s}
					}
				}
				node.Expanded = !node.Expanded
				m.ClampCursor()
			case KindTable:
				if node.State == StateUnloaded || node.State == StateError {
					node.State = StateLoading
					node.Expanded = true
					m.ClampCursor()
					cn, s, t := node.ConnName, node.Schema, node.Table
					return m, func() tea.Msg {
						return SidebarLoadColumnsMsg{ConnName: cn, Schema: s, Table: t}
					}
				}
				node.Expanded = !node.Expanded
				m.ClampCursor()
			}

		case "right":
			if m.cursor < len(flat) {
				node := flat[m.cursor].node
				if !node.Expanded {
					if node.State == StateLoaded || node.Kind == KindColumn {
						node.Expanded = true
						m.ClampCursor()
					} else if node.State == StateUnloaded || node.State == StateError {
						node.State = StateLoading
						node.Expanded = true
						m.ClampCursor()
						return m, m.emitLoadCmd(node)
					}
				}
			}

		case "left":
			if m.cursor < len(flat) {
				node := flat[m.cursor].node
				if node.Expanded {
					node.Expanded = false
					m.ClampCursor()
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

		case "a":
			// Set active connection (connect first if needed)
			if m.cursor < len(flat) {
				connNode := m.findConnNode(flat, m.cursor)
				if connNode == nil {
					break
				}
				name := connNode.ConnName
				if connNode.Connected {
					return m, func() tea.Msg {
						return SidebarSetActiveMsg{Name: name}
					}
				}
				// Not connected yet — connect (which auto-activates)
				return m, func() tea.Msg {
					return SidebarConnectMsg{Name: name}
				}
			}

		case "e":
			// Edit connection properties
			if m.cursor < len(flat) {
				connNode := m.findConnNode(flat, m.cursor)
				if connNode != nil {
					name := connNode.ConnName
					return m, func() tea.Msg {
						return SidebarEditConnMsg{Name: name}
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

// ClampCursor ensures the cursor is within bounds after tree changes (collapse, data load, etc.)
func (m *SidebarModel) ClampCursor() {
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
	// Reserve 1 line for title, 1 line for scroll indicator
	h := m.height - 2
	if h < 1 {
		h = 1
	}
	return h
}

// View renders the sidebar tree with a strictly fixed height of m.height lines.
func (m SidebarModel) View() string {
	flat := m.flatten()

	maxW := m.width - 4
	if maxW < 10 {
		maxW = 10
	}

	// Build all output lines, enforcing exact m.height total
	var allLines []string

	// Line 1: title
	title := "📂 Browser"
	if m.focused {
		title += " (active)"
	} else {
		title += " (Tab to focus)"
	}
	allLines = append(allLines, TitleStyle.Render(title))

	contentHeight := m.viewHeight()

	if len(flat) == 0 {
		allLines = append(allLines, BlurredFieldStyle.Render("  No connections"))
		allLines = append(allLines, BlurredFieldStyle.Render("  Press Ctrl+N"))
	} else {
		for i := m.offset; i < len(flat) && len(allLines) < contentHeight+1; i++ {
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
				} else if fn.node.State == StateError {
					expandIcon = "!"
				} else if fn.node.Expanded {
					expandIcon = "▾"
				} else {
					expandIcon = "▸"
				}
			}

			label := fn.node.Label
			dtype := ""
			if fn.node.Kind == KindColumn && fn.node.DataType != "" {
				dtype = " " + fn.node.DataType
			}

			line := fmt.Sprintf("%s%s %s %s", indent, expandIcon, icon, label)

			// Truncate to maxW to prevent wrapping (before adding styled dtype)
			plainLine := line + dtype
			lineRunes := []rune(plainLine)
			if len(lineRunes) > maxW {
				// Truncate, prioritize column name over dtype
				lineRunes = []rune(line)
				if len(lineRunes) > maxW-1 {
					line = string(lineRunes[:maxW-1]) + "…"
					dtype = ""
				} else {
					remaining := maxW - len(lineRunes) - 1
					dtRunes := []rune(dtype)
					if remaining > 0 && len(dtRunes) > remaining {
						dtype = string(dtRunes[:remaining]) + "…"
					}
				}
			}

			// Now add styled dtype
			if dtype != "" {
				line = line + lipgloss.NewStyle().Foreground(mutedColor).Render(dtype)
			}

			if i == m.cursor && m.focused {
				line = SidebarCursorStyle.MaxWidth(maxW).Render(line)
			} else {
				style := lipgloss.NewStyle()
				switch fn.node.Kind {
				case KindConnection:
					if fn.node.Active {
						style = SidebarActiveConnStyle
					} else if fn.node.Connected {
						style = SidebarConnectedStyle
					} else {
						style = SidebarDisconnectedStyle
					}
				case KindColumn:
					style = SidebarColumnStyle
				}
				line = style.MaxWidth(maxW).Render(line)
			}

			allLines = append(allLines, line)
		}
	}

	// Pad content area to fixed height (title + contentHeight)
	for len(allLines) < contentHeight+1 {
		allLines = append(allLines, strings.Repeat(" ", maxW))
	}

	// Last line: scroll indicator
	scrollInfo := ""
	if len(flat) > contentHeight {
		scrollInfo = lipgloss.NewStyle().Foreground(mutedColor).Render(
			fmt.Sprintf(" %d/%d", m.cursor+1, len(flat)))
	}
	allLines = append(allLines, scrollInfo)

	// Strictly enforce total height = m.height
	for len(allLines) < m.height {
		allLines = append(allLines, "")
	}
	if len(allLines) > m.height {
		allLines = allLines[:m.height]
	}

	return strings.Join(allLines, "\n")
}

// Sidebar messages (outgoing)
type SidebarConnectMsg struct{ Name string }
type SidebarDisconnectMsg struct{ Name string }
type SidebarSetActiveMsg struct{ Name string }
type SidebarEditConnMsg struct{ Name string }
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
