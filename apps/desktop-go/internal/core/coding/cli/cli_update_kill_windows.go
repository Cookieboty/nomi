//go:build windows

package cli

import "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/nodeproc"

// killUpdateTree terminates the update subprocess and its descendants via procbox Job Object.
func killUpdateTree(c *nodeproc.Child, _ func() bool) {
	if c == nil {
		return
	}
	c.Kill("SIGTERM")
}
