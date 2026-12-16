package main

import tea "github.com/charmbracelet/bubbletea"

func updateInbox(m *model, msg tea.Msg) tea.Cmd {
	next, cmd := m.Update(msg)
	*m = next.(model)
	return cmd
}
