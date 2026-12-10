package screen

import (
	"github.com/TheJumpCloud/jc-cli/internal/tui"
	"github.com/TheJumpCloud/jc-cli/internal/tui/component"
	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
)

// HelpScreen is the compatibility fallback for callers not using the app overlay.
type HelpScreen struct{ modal component.HelpModal }

func NewHelpScreen() *HelpScreen    { return &HelpScreen{} }
func (h *HelpScreen) Title() string { return "Help" }
func (h *HelpScreen) Init() tea.Cmd { return nil }
func (h *HelpScreen) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		h.modal.Width, h.modal.Height = msg.Width, msg.Height
	case tea.KeyMsg:
		if key.Matches(msg, tui.GlobalKeyMap.Back) || key.Matches(msg, tui.ContractKeyMap.Help) {
			return h, func() tea.Msg { return tui.PopScreenMsg{} }
		}
		h.modal.Update(msg)
	}
	return h, nil
}
func (h *HelpScreen) View() string { return h.modal.View() }
