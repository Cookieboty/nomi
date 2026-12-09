//go:build windows

package cli

import "golang.org/x/sys/windows/registry"

const winInetSettingsKey = `Software\Microsoft\Windows\CurrentVersion\Internet Settings`

func readOSSystemProxy() map[string]string {
	k, err := registry.OpenKey(registry.CURRENT_USER, winInetSettingsKey, registry.QUERY_VALUE)
	if err != nil {
		return nil
	}
	defer k.Close()

	enable, _, _ := k.GetIntegerValue("ProxyEnable")
	server, _, _ := k.GetStringValue("ProxyServer")
	override, _, _ := k.GetStringValue("ProxyOverride")
	autoConfigURL, _, _ := k.GetStringValue("AutoConfigURL")
	return ParseWindowsProxySettingsWithPAC(enable, server, override, autoConfigURL, fetchLoopbackPAC)
}
