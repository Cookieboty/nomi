//go:build linux

package cli

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

func runGSettings(ctx context.Context, schema, key string) string {
	out, err := exec.CommandContext(ctx, "gsettings", "get", schema, key).Output()
	if err != nil {
		return ""
	}
	return string(out)
}

func readGNOMEProxy() map[string]string {
	if _, err := exec.LookPath("gsettings"); err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	mode := runGSettings(ctx, "org.gnome.system.proxy", "mode")
	if mode == "" {
		return nil
	}
	return ParseGSettingsProxy(
		mode,
		runGSettings(ctx, "org.gnome.system.proxy.http", "host"),
		runGSettings(ctx, "org.gnome.system.proxy.http", "port"),
		runGSettings(ctx, "org.gnome.system.proxy.https", "host"),
		runGSettings(ctx, "org.gnome.system.proxy.https", "port"),
		runGSettings(ctx, "org.gnome.system.proxy.socks", "host"),
		runGSettings(ctx, "org.gnome.system.proxy.socks", "port"),
		runGSettings(ctx, "org.gnome.system.proxy", "ignore-hosts"),
		runGSettings(ctx, "org.gnome.system.proxy", "autoconfig-url"),
		fetchLoopbackPAC,
	)
}

func readKDEProxy() map[string]string {
	cfgDir := os.Getenv("XDG_CONFIG_HOME")
	if cfgDir == "" {
		home, err := os.UserHomeDir()
		if err != nil || home == "" {
			return nil
		}
		cfgDir = filepath.Join(home, ".config")
	}
	b, err := os.ReadFile(filepath.Join(cfgDir, "kioslaverc"))
	if err != nil {
		return nil
	}
	return ParseKDEKioslavercProxy(string(b), fetchLoopbackPAC)
}

func readOSSystemProxy() map[string]string {
	if m := readGNOMEProxy(); len(m) > 0 {
		return m
	}
	return readKDEProxy()
}
