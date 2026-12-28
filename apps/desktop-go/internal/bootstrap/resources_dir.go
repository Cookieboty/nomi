package bootstrap

import (
	"os"
	"path/filepath"
	"runtime"
)

// 打包后的只读资源目录：
//
//	mac:     Nomi.app/Contents/Resources/assets
//	win:     <安装目录>/resources/assets
//	linux:   <exe 所在目录>/resources/assets
//
// 零内置角色内核不再自动把 NOMI_CHARACTER_PACK 指向内置角色；OEM 定制构建可显式设置该环境变量。
func init() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	if r, e := filepath.EvalSymlinks(exe); e == nil {
		exe = r
	}
	res := packagedResourcesDir(exe)
	if res == "" {
		return
	}
	if _, err := os.Stat(res); err != nil {
		return
	}
	if os.Getenv("NOMI_RESOURCES") == "" {
		_ = os.Setenv("NOMI_RESOURCES", res)
	}
}

func packagedResourcesDir(exe string) string {
	dir := filepath.Dir(exe)
	if runtime.GOOS == "darwin" {
		if filepath.Base(dir) == "MacOS" && filepath.Base(filepath.Dir(dir)) == "Contents" {
			return filepath.Join(filepath.Dir(dir), "Resources")
		}
		return ""
	}
	return filepath.Join(dir, "resources")
}
