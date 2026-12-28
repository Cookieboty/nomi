package chatbg

import (
	"os"
	"path/filepath"
)

// AssetsDir locates the read-only assets directory (packaged resources/assets or dev apps/desktop-go/assets)
// via assets/icon.ico without depending on any character artwork.
func AssetsDir() string {
	if r := os.Getenv("NOMI_RESOURCES"); r != "" {
		return filepath.Join(r, "assets")
	}
	marker := filepath.Join("assets", "icon.ico")
	var starts []string
	if exe, err := os.Executable(); err == nil {
		starts = append(starts, filepath.Dir(exe))
	}
	if wd, err := os.Getwd(); err == nil {
		starts = append(starts, wd)
	}
	for _, d := range starts {
		for i := 0; i < 8; i++ {
			for _, c := range []string{filepath.Join(d, marker), filepath.Join(d, "apps", "desktop-go", marker)} {
				if _, err := os.Stat(c); err == nil {
					return filepath.Dir(c)
				}
			}
			d = filepath.Dir(d)
		}
	}
	return filepath.Join(filepath.Dir(os.Args[0]), "assets")
}

// PresetFile returns the path to the default character-free chat background preset image.
func PresetFile() string {
	return filepath.Join(AssetsDir(), "backgrounds", "default-preset.jpg")
}
