package ui

import "github.com/charmbracelet/lipgloss"

var (
	// Colors
	primaryColor   = lipgloss.Color("#7C3AED") // purple
	secondaryColor = lipgloss.Color("#06B6D4") // cyan
	successColor   = lipgloss.Color("#10B981") // green
	errorColor     = lipgloss.Color("#EF4444") // red
	warningColor   = lipgloss.Color("#F59E0B") // amber
	mutedColor     = lipgloss.Color("#6B7280") // gray
	textColor      = lipgloss.Color("#F9FAFB") // near-white
	bgColor        = lipgloss.Color("#1F2937") // dark gray
	surfaceColor   = lipgloss.Color("#374151") // medium gray

	// Title / Header
	TitleStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(primaryColor).
			PaddingLeft(1)

	// Status bar
	StatusBarStyle = lipgloss.NewStyle().
			Foreground(textColor).
			Background(surfaceColor).
			PaddingLeft(1).
			PaddingRight(1)

	StatusSuccessStyle = StatusBarStyle.
				Foreground(successColor)

	StatusErrorStyle = StatusBarStyle.
				Foreground(errorColor)

	// Form
	FocusedFieldStyle = lipgloss.NewStyle().
				Foreground(primaryColor).
				Bold(true)

	BlurredFieldStyle = lipgloss.NewStyle().
				Foreground(mutedColor)

	LabelStyle = lipgloss.NewStyle().
			Foreground(secondaryColor).
			Width(12).
			Align(lipgloss.Right).
			PaddingRight(1)

	// Editor
	EditorBorderStyle = lipgloss.NewStyle().
				Border(lipgloss.RoundedBorder()).
				BorderForeground(primaryColor).
				Padding(0, 1)

	// Results table
	TableHeaderStyle = lipgloss.NewStyle().
				Foreground(primaryColor).
				Bold(true).
				Padding(0, 1)

	TableCellStyle = lipgloss.NewStyle().
			Foreground(textColor).
			Padding(0, 1)

	TableSelectedStyle = lipgloss.NewStyle().
				Foreground(textColor).
				Background(surfaceColor).
				Bold(true).
				Padding(0, 1)

	NullStyle = lipgloss.NewStyle().
			Foreground(warningColor).
			Italic(true)

	// Help
	HelpStyle = lipgloss.NewStyle().
			Foreground(mutedColor).
			PaddingLeft(1)

	// Logo
	LogoStyle = lipgloss.NewStyle().
			Foreground(primaryColor).
			Bold(true)

	// Sidebar
	SidebarStyle = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(mutedColor).
			Padding(0, 1)

	SidebarFocusedStyle = lipgloss.NewStyle().
				Border(lipgloss.RoundedBorder()).
				BorderForeground(primaryColor).
				Padding(0, 1)

	SidebarCursorStyle = lipgloss.NewStyle().
				Background(surfaceColor).
				Foreground(textColor).
				Bold(true)

	SidebarActiveConnStyle = lipgloss.NewStyle().
				Foreground(successColor).
				Bold(true)

	SidebarConnectedStyle = lipgloss.NewStyle().
				Foreground(secondaryColor)

	SidebarDisconnectedStyle = lipgloss.NewStyle().
					Foreground(mutedColor)

	SidebarColumnStyle = lipgloss.NewStyle().
				Foreground(mutedColor)
)
