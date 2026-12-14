package project

import (
	"fmt"
	"os"

	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/functionfly/ff-cli/internal/tui"
)

var (
	spinnerStyle = lipgloss.NewStyle().Foreground(tui.ColorNeon)
	messageStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("white"))
)

// isInteractive reports whether the project subcommands can render a live
// spinner (real terminal, no verbose/debug flags requested via env).
func isInteractive() bool {
	if v := os.Getenv("FF_VERBOSE"); v != "" && v != "0" {
		return false
	}
	fi, err := os.Stdout.Stat()
	if err != nil {
		return false
	}
	return (fi.Mode() & os.ModeCharDevice) != 0
}

// spinnerModel renders a braille-dot spinner with a neon message line.
type spinnerModel struct {
	spinner spinner.Model
	message string
}

func (m spinnerModel) Init() tea.Cmd { return m.spinner.Tick }

func (m spinnerModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if msg, ok := msg.(spinner.TickMsg); ok {
		m.spinner, _ = m.spinner.Update(msg)
		return m, m.spinner.Tick
	}
	return m, nil
}

func (m spinnerModel) View() string {
	return fmt.Sprintf("%s %s", spinnerStyle.Render(m.spinner.View()), messageStyle.Render(m.message))
}

// withSpinner runs fn while rendering a cyberpunk spinner. Falls back to a
// plain status line when stdout is not an interactive terminal.
func withSpinner(message string, fn func() error) error {
	if !isInteractive() {
		fmt.Printf("%s...\n", message)
		return fn()
	}

	model := spinnerModel{
		spinner: newNeonSpinner(),
		message: message,
	}
	program := tea.NewProgram(model)

	done := make(chan error, 1)
	quit := make(chan struct{})
	go func() {
		done <- fn()
		close(quit)
	}()
	go func() {
		<-quit
		program.Quit()
	}()

	if _, err := program.Run(); err != nil {
		return fmt.Errorf("spinner error: %w", err)
	}
	return <-done
}

func newNeonSpinner() spinner.Model {
	s := spinner.New()
	s.Spinner = spinner.Spinner{
		Frames: []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"},
	}
	s.Style = spinnerStyle
	return s
}
