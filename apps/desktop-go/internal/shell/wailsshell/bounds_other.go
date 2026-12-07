//go:build !darwin || !cgo

package wailsshell

import (
	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/shell"
)

func setWindowBoundsNoAnimate(win *application.WebviewWindow, r shell.Rect) {
	if win == nil {
		return
	}
	win.SetBounds(application.Rect{X: r.X, Y: r.Y, Width: r.Width, Height: r.Height})
}
