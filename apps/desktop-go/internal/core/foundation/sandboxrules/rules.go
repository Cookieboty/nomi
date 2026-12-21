package sandboxrules

import (
	"path/filepath"
	"sort"
	"strings"
)

// Category：一类拒读的敏感位置；用户可以按类别授权（本会话 / 始终）
type Category struct {
	ID string
	// Dirs：相对主目录的文件夹（整棵拒读）
	Dirs []string
	// Files：相对主目录的正则（文件名规则，只在主目录下生效，不碰系统证书等）
	Files []string
	// Except：Files 命中但仍然放行的正则（如 .env.example）
	Except []string
}

// Categories：拒读的类别（顺序即界面顺序）。钥匙串不在里面：拒读钥匙串文件会让 CLI 的官方登录失效，
// 钥匙串条目由系统自己的访问控制保护。
var Categories = []Category{
	{ID: "ssh", Dirs: []string{".ssh", ".config/gh"}, Files: []string{`/\.git-credentials$`, `/\.netrc$`}},
	{ID: "cloud", Dirs: []string{".aws", ".azure", ".config/gcloud", ".kube", ".docker", ".oci", ".terraform.d",
		".pypirc", ".gem/credentials"}},
	{ID: "keys", Dirs: []string{".gnupg", ".password-store", ".config/op"}, Files: []string{`\.kdbx?$`}},
	{ID: "browser", Dirs: []string{
		"Library/Application Support/Google/Chrome", "Library/Application Support/Firefox",
		"Library/Application Support/Microsoft Edge", "Library/Application Support/BraveSoftware",
		"Library/Application Support/Arc", "Library/Application Support/Chromium", "Library/Application Support/Vivaldi",
		"Library/Application Support/com.operasoftware.Opera", "Library/Safari", "Library/Cookies",
		".mozilla", ".config/google-chrome", ".config/chromium", ".config/vivaldi", ".config/opera",
	}},
	{ID: "personal", Dirs: []string{
		"Library/Mail", "Library/Messages", "Library/Calendars", "Library/Application Support/AddressBook",
		"Library/Group Containers/group.com.apple.notes", "Pictures/Photos Library.photoslibrary",
		".zsh_history", ".bash_history", ".zsh_sessions", ".local/share/fish/fish_history", ".python_history",
		".node_repl_history", ".psql_history", ".mysql_history",
	}},
	{ID: "secret-files", Files: []string{
		`/\.env(\.[^/]*)?$`, `\.(key|p12|pfx|keystore|jks)$`, `[-_.](key|private)[^/]*\.pem$`,
	}, Except: []string{`/\.env\.(example|sample|template|dist|defaults)$`}},
}

// CategoryByID：按 id 找类别
func CategoryByID(id string) *Category {
	for i := range Categories {
		if Categories[i].ID == id {
			return &Categories[i]
		}
	}
	return nil
}

// broadHome：主目录下不能整个授权的大文件夹
var broadHome = []string{
	"Documents", "Desktop", "Downloads", "Library", "Library/Application Support", "Library/Preferences",
	"Library/Containers", "Library/Group Containers", "Library/Mobile Documents", "Pictures", "Movies", "Music",
	"OneDrive", ".config", ".local", ".local/share", ".local/state",
}

var broadAbs = []string{
	"/System", "/Library", "/Applications", "/Users", "/home", "/usr", "/usr/local", "/bin", "/sbin", "/etc", "/var", "/opt",
	"/private", "/private/var", "/private/etc", "/Volumes", "/root",
}

// IsBroad：太宽、不能整个授权写入的文件夹（根、主目录及其上级、系统目录、主目录下的大文件夹）
func IsBroad(p, home string) bool {
	p = filepath.Clean(p)
	if filepath.Dir(p) == p {
		return true
	}
	for _, h := range Variants(home) {
		if IsInside(h, p) {
			return true
		}
		for _, d := range broadHome {
			if p == filepath.Join(h, d) {
				return true
			}
		}
	}
	for _, d := range broadAbs {
		if p == d {
			return true
		}
	}
	return false
}

// NeverGrantHome：相对主目录、永不授权写入的位置（开机自启、PATH 里的可执行目录、shell 配置）
var NeverGrantHome = []string{
	"Library/LaunchAgents", ".local/bin", "bin", "go/bin", ".cargo/bin", ".bun/bin", ".deno/bin",
	".oh-my-zsh", ".zsh", ".config/fish", ".config/zsh",
	".config/systemd", ".config/autostart", ".bashrc.d",
}

// NeverGrantFiles：相对主目录、永不授权写入的文件（shell 启动脚本、git 全局配置可以挂钩子 / 别名执行命令）
var NeverGrantFiles = []string{
	".zshrc", ".zshenv", ".zprofile", ".zlogin", ".zlogout", ".bashrc", ".bash_profile", ".bash_login",
	".bash_logout", ".profile", ".gitconfig",
}

var neverGrantAbs = []string{"/Library/LaunchAgents", "/Library/LaunchDaemons", "/usr/local/bin", "/opt/homebrew/bin"}

// NeverGrantable：写这个路径（或它所在的文件夹）永远不给授权
func NeverGrantable(p, home string) bool {
	p = filepath.Clean(p)
	for _, d := range neverGrantAbs {
		if IsInside(p, d) {
			return true
		}
	}
	for _, h := range Variants(home) {
		for _, d := range NeverGrantHome {
			if IsInside(p, filepath.Join(h, d)) {
				return true
			}
		}
		for _, f := range NeverGrantFiles {
			if p == filepath.Join(h, f) {
				return true
			}
		}
	}
	return false
}

// Variants returns cleaned p and its resolved realpath (when distinct), sorted.
func Variants(p string) []string {
	if p == "" {
		return nil
	}
	clean := filepath.Clean(p)
	out := []string{clean}
	if r := RealDir(clean); r != clean {
		out = append(out, r)
	}
	sort.Strings(out)
	return out
}

// RealDir resolves symlinks for p; if p does not exist yet it resolves the nearest existing parent.
func RealDir(p string) string {
	if p == "" {
		return p
	}
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	parent := filepath.Dir(p)
	if parent == p {
		return p
	}
	return filepath.Join(RealDir(parent), filepath.Base(p))
}

// IsInside reports whether child is equal to or nested beneath parent.
func IsInside(child, parent string) bool {
	rel, err := filepath.Rel(filepath.Clean(parent), filepath.Clean(child))
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}
