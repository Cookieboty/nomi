//go:build !windows && !darwin

package cli

func readOSSystemProxy() map[string]string { return nil }
