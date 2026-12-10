//go:build windows

package cli

import (
	"golang.org/x/sys/windows/registry"
)

func readOSSystemProxy() map[string]string {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Internet Settings`, registry.QUERY_VALUE)
	if err != nil {
		return nil
	}
	defer k.Close()

	enable, _, err := k.GetIntegerValue("ProxyEnable")
	if err != nil {
		enable = 0
	}
	server, _, _ := k.GetStringValue("ProxyServer")
	override, _, _ := k.GetStringValue("ProxyOverride")
	autoConfigURL, _, _ := k.GetStringValue("AutoConfigURL")
	return ParseWindowsProxySettingsWithPAC(enable, server, override, autoConfigURL, fetchLoopbackPAC)
}
