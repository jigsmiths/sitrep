package tui

import (
	"fmt"
	"os/exec"
	"runtime"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/jigsmiths/sitrep/internal/board"
)

type tickMsg struct{}

type snapshotMsg struct{ snapshot board.Snapshot }

type openedMsg struct{ err error }

func (m Model) tick() tea.Cmd {
	return tea.Tick(m.options.Refresh, func(time.Time) tea.Msg { return tickMsg{} })
}

func (m Model) load() tea.Cmd {
	previous := m.snapshot
	if m.phase == firstLoad {
		previous = board.Snapshot{}
	}
	return func() tea.Msg { return snapshotMsg{m.options.Load(m.ctx, previous)} }
}

func (m Model) open(url string) tea.Cmd {
	return func() tea.Msg { return openedMsg{m.options.Open(url)} }
}

// The link comes from a service's data, which must not start another kind of program.
func OpenURL(url string) error {
	if !strings.HasPrefix(url, "https://") && !strings.HasPrefix(url, "http://") {
		return fmt.Errorf("%q is not a web link", url)
	}
	opener := "xdg-open"
	if runtime.GOOS == "darwin" {
		opener = "open"
	}
	cmd := exec.Command(opener, url)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
