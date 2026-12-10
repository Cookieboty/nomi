//go:build !darwin && !windows

package cli

func readOSSystemProxy() map[string]string {
	return nil
}
