// Package headlessshell implements shell.Shell with no GUI, Wails, or GTK dependencies
// so cmd/nomi-daemon can run Nomi Core on headless Linux servers.
package headlessshell

import (
	"os"
	"os/signal"
	"sync"
	"syscall"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/shell"
)

// Shell blocks in Run until Quit or SIGINT/SIGTERM, running OnShutdown cleanly on exit.
type Shell struct {
	cfg      shell.Config
	once     sync.Once
	quitCh   chan struct{}
	shutdown sync.Once
}

// New constructs a headless shell matching bootstrap.Options.NewShell.
func New(cfg shell.Config) shell.Shell {
	return &Shell{
		cfg:    cfg,
		quitCh: make(chan struct{}),
	}
}

func (s *Shell) Show(shell.WindowKind) {}

func (s *Shell) Destroy(shell.WindowKind) {}

func (s *Shell) Visible(shell.WindowKind) bool { return false }

func (s *Shell) TrayAvailable() bool { return false }

func (s *Shell) Run() error {
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sigCh)
	select {
	case <-sigCh:
	case <-s.quitCh:
	}
	s.runShutdown()
	return nil
}

func (s *Shell) Quit() {
	s.once.Do(func() { close(s.quitCh) })
}

func (s *Shell) runShutdown() {
	s.shutdown.Do(func() {
		if s.cfg.OnShutdown != nil {
			s.cfg.OnShutdown()
		}
	})
}
