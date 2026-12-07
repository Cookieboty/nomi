//go:build !windows

package wailsshell

import (
	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/shell/filedrag"
)

func dispatchFileDrag(win *application.WebviewWindow, paths []string) error {
	return filedrag.Begin(win.NativeWindow(), paths)
}
