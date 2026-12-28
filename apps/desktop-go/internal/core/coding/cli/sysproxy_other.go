//go:build !darwin && !windows && !linux

package cli

func readOSSystemProxy() map[string]string {
	return nil
}
