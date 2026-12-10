package bootstrap

import (
	"context"
	"errors"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/deps"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/hostports"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/shell"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/shell/fileclip"
)

// hostPorts：对话框 / shell / 电源等宿主端口，外壳晚于服务创建，按需取 shell 端口接口
type hostPorts struct{ sh *shell.Shell }

func (p hostPorts) dialogs() shell.Dialogs {
	if p.sh == nil || *p.sh == nil {
		return nil
	}
	d, _ := (*p.sh).(shell.Dialogs)
	return d
}

func (p hostPorts) env() shell.HostEnv {
	if p.sh == nil || *p.sh == nil {
		return nil
	}
	e, _ := (*p.sh).(shell.HostEnv)
	return e
}

func (p hostPorts) icons() shell.AppIcons {
	if p.sh == nil || *p.sh == nil {
		return nil
	}
	a, _ := (*p.sh).(shell.AppIcons)
	return a
}

func (p hostPorts) focus() shell.WindowFocus {
	if p.sh == nil || *p.sh == nil {
		return nil
	}
	f, _ := (*p.sh).(shell.WindowFocus)
	return f
}

var _ deps.Ports = hostPorts{}

func (p hostPorts) PickDirectory(_ context.Context, title, buttonLabel string) (string, error) {
	return p.PickDir(title, buttonLabel, "")
}

// PickDir：desktop.Ports.PickDirectory 的签名
func (p hostPorts) PickDir(title, buttonLabel, defaultPath string) (string, error) {
	if d := p.dialogs(); d != nil {
		return d.PickDirectory(title, buttonLabel, defaultPath, false)
	}
	return "", nil
}

// PickDirs：多选文件夹（附加项目文件夹）
func (p hostPorts) PickDirs(title, buttonLabel, defaultPath string) ([]string, error) {
	if d := p.dialogs(); d != nil {
		return d.PickDirectories(title, buttonLabel, defaultPath, false)
	}
	return nil, nil
}

func (p hostPorts) SaveFile(_ context.Context, title, defaultName string, filters []deps.FileFilter) (string, error) {
	d := p.dialogs()
	if d == nil {
		return "", nil
	}
	fs := make([]shell.FileFilter, 0, len(filters))
	for _, f := range filters {
		fs = append(fs, shell.FileFilter{Name: f.Name, Extensions: f.Extensions})
	}
	return d.SaveFile(title, defaultName, fs)
}

func (p hostPorts) OpenPath(path string) string {
	if e := p.env(); e != nil {
		return e.OpenPath(path)
	}
	return "no shell"
}

// OpenExternal：用系统默认程序打开链接
func (p hostPorts) OpenExternal(url string) error {
	if e := p.env(); e != nil {
		return e.OpenExternal(url)
	}
	return errors.New("no shell")
}

func (p hostPorts) ShowItemInFolder(path string) {
	if e := p.env(); e != nil {
		e.ShowItemInFolder(path)
	}
}

// SetClipboardFiles：把文件本身写进系统剪贴板（文件列表 / 顶栏右键菜单的复制、剪切）
func (p hostPorts) SetClipboardFiles(paths []string, cut bool) error {
	return fileclip.Set(paths, cut)
}

func (p hostPorts) IdleSeconds() int { return hostports.IdleSeconds() }

// ClipboardRead / ClipboardWrite：剪贴板（desktop.Ports 用）
func (p hostPorts) ClipboardRead() (string, error) {
	if e := p.env(); e != nil {
		return e.ClipboardText(), nil
	}
	return "", nil
}

func (p hostPorts) ClipboardWrite(text string) error {
	if e := p.env(); e != nil {
		e.ClipboardSetText(text)
	}
	return nil
}
