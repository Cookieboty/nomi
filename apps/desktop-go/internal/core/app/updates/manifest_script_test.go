package updates

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/repotest"
)

func pythonCommand() (string, []string, bool) {
	// Validate the interpreter because Windows may expose a Microsoft Store
	// alias or a Python launcher with no installed runtime.
	type candidate struct {
		path string
		args []string
	}
	var candidates []candidate
	if py, err := exec.LookPath("py"); err == nil {
		candidates = append(candidates, candidate{path: py, args: []string{"-3"}})
	}
	for _, name := range []string{"python3", "python"} {
		if py, err := exec.LookPath(name); err == nil {
			candidates = append(candidates, candidate{path: py})
		}
	}
	if local := os.Getenv("LOCALAPPDATA"); local != "" {
		paths, _ := filepath.Glob(filepath.Join(local, "Programs", "Python", "Python*", "python.exe"))
		for _, path := range paths {
			candidates = append(candidates, candidate{path: path})
		}
	}
	for _, c := range candidates {
		args := append(append([]string{}, c.args...), "-c", "import sys; raise SystemExit(0 if sys.version_info[0]>=3 else 1)")
		if err := exec.Command(c.path, args...).Run(); err == nil {
			return c.path, c.args, true
		}
	}
	return "", nil, false
}

// packaging/update-manifest.py 产出的 latest-go.json 必须能被 GitHubUpdater 解析。
func TestUpdateManifestScriptParses(t *testing.T) {
	py, pyArgs, ok := pythonCommand()
	if !ok {
		t.Skip("Python 3 not found")
	}
	const v = "2.0.5"
	dir := t.TempDir()
	files := []string{"Nomi-" + v + "-arm64.dmg", "Nomi-" + v + ".dmg", "Nomi-Setup-" + v + ".exe",
		"Nomi-" + v + ".AppImage", "nomi_" + v + "_amd64.deb", "Nomi-" + v + "-arm64-mac.zip", "Nomi-" + v + "-mac.zip"}
	for _, f := range files {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("payload "+f), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	notes := filepath.Join(t.TempDir(), "v"+v+".md")
	if err := os.WriteFile(notes, []byte("# Nomi "+v+"\n\n- 修复 / Fixed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	script := repotest.RepoPath("apps/desktop-go/packaging/update-manifest.py")
	if out, err := exec.Command(py, append(pyArgs, script, v, dir, "--notes", notes)...).CombinedOutput(); err != nil {
		t.Fatalf("update-manifest.py: %v\n%s", err, out)
	}
	m := checkManifest(t, filepath.Join(dir, "latest-go.json"), dir, true)
	if m.ReleaseNotes != "# Nomi "+v+"\n\n- 修复 / Fixed" {
		t.Fatalf("releaseNotes = %q", m.ReleaseNotes)
	}
	// --mirror-base ""：应急回退模式输出纯 GitHub URL 且不带 originUrl
	if out, err := exec.Command(py, append(pyArgs, script, v, dir, "--notes", notes, "--mirror-base", "")...).CombinedOutput(); err != nil {
		t.Fatalf("update-manifest.py --mirror-base '': %v\n%s", err, out)
	}
	checkManifest(t, filepath.Join(dir, "latest-go.json"), dir, false)
	// 给了 --notes 但文件不存在：失败，不能发出没有说明的清单
	if err := exec.Command(py, append(pyArgs, script, v, dir, "--notes", filepath.Join(dir, "missing.md"))...).Run(); err == nil {
		t.Fatal("missing notes file should fail")
	}
}

// CI manifest 任务：NOMI_LATEST_GO_JSON 指向真实产物生成的 latest-go.json（同目录有安装包）。
func TestUpdateManifestReleaseFile(t *testing.T) {
	p := os.Getenv("NOMI_LATEST_GO_JSON")
	if p == "" {
		t.Skip("NOMI_LATEST_GO_JSON not set")
	}
	if m := checkManifest(t, p, filepath.Dir(p), false); m.ReleaseNotes == "" {
		t.Fatal("release latest-go.json has no releaseNotes (docs/releases/v<version>.md)")
	}
}

func checkManifest(t *testing.T, path, dir string, requireMirror bool) manifest {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var m manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("parse: %v", err)
	}
	v := m.Version
	if m.SchemaVersion != 1 || v == "" || m.Tag != "v"+v {
		t.Fatalf("header: %+v", m)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write(raw) }))
	defer srv.Close()
	checkEntry := func(key string, e manifestEntry) {
		t.Helper()
		f, err := os.Open(filepath.Join(dir, e.File))
		if err != nil {
			t.Fatal(err)
		}
		h := sha256.New()
		n, _ := io.Copy(h, f)
		f.Close()
		wantURLSuffix := "/releases/download/" + m.Tag + "/" + e.File
		if e.Sha256 != hex.EncodeToString(h.Sum(nil)) || e.Size != n {
			t.Fatalf("%s entry hash/size wrong: %+v", key, e)
		}
		if requireMirror {
			if e.URL != "https://download.withnomi.app/github/nomi-agents/nomi"+wantURLSuffix ||
				e.OriginURL != "https://github.com/nomi-agents/nomi"+wantURLSuffix {
				t.Fatalf("%s expected mirror+originUrl, got %+v", key, e)
			}
			return
		}
		if e.OriginURL != "" {
			if !strings.HasPrefix(e.URL, "https://download.withnomi.app/github/") ||
				!strings.HasSuffix(e.URL, wantURLSuffix) ||
				!strings.HasPrefix(e.OriginURL, "https://github.com/") ||
				!strings.HasSuffix(e.OriginURL, wantURLSuffix) {
				t.Fatalf("%s mirror entry wrong: %+v", key, e)
			}
			return
		}
		// 仓库迁移后 CI 的 GITHUB_REPOSITORY 是 nomi-agents/nomi；禁用镜像或 fork 仓时为直连 GitHub URL。
		if !strings.HasPrefix(e.URL, "https://github.com/") || !strings.HasSuffix(e.URL, wantURLSuffix) {
			t.Fatalf("%s entry wrong: %+v", key, e)
		}
	}
	// 旧团队签名的客户端只读 update。必须让它们拿到 DMG，不能走会拒绝跨团队签名的原地替换。
	var legacy struct {
		Platforms map[string]struct {
			File   string          `json:"file"`
			Update json.RawMessage `json:"update"`
		} `json:"platforms"`
	}
	if err := json.Unmarshal(raw, &legacy); err != nil {
		t.Fatal(err)
	}
	zips := map[string]string{"darwin-arm64": "Nomi-" + v + "-arm64-mac.zip", "darwin-amd64": "Nomi-" + v + "-mac.zip"}
	for _, key := range []string{"darwin-arm64", "darwin-amd64", "windows-amd64", "linux-amd64", "linux-amd64-deb"} {
		e, ok := m.Platforms[key]
		if !ok {
			t.Fatalf("missing platform %s", key)
		}
		checkEntry(key, e)
		if zip, mac := zips[key]; mac {
			if old := legacy.Platforms[key]; old.Update != nil || old.File != strings.TrimSuffix(zip, "-mac.zip")+".dmg" {
				t.Fatalf("%s: legacy client must receive only the DMG, got %+v", key, old)
			}
			if e.MacUpdate == nil || e.MacUpdate.File != zip {
				t.Fatalf("%s: macUpdate = %+v, want %s", key, e.MacUpdate, zip)
			}
			checkEntry(key+" macUpdate", *e.MacUpdate)
		} else if e.MacUpdate != nil {
			t.Fatalf("%s: unexpected update entry", key)
		}
		k := key
		g := &GitHubUpdater{URL: srv.URL, Version: func() string { return "2.0.4" }, PlatformKey: func() string { return k }, CacheDir: t.TempDir(),
			SwapTarget: func() (string, bool) { return "", false }}
		if _, err := g.CheckForUpdates(); err != nil {
			t.Fatalf("%s: CheckForUpdates: %v", key, err)
		}
		g.mu.Lock()
		p, info := g.pending, g.info
		g.mu.Unlock()
		if p == nil || p.File != e.File {
			t.Fatalf("%s: pending = %+v", key, p)
		}
		if m.ReleaseNotes != "" && info.ReleaseNotes != m.ReleaseNotes {
			t.Fatalf("%s: releaseNotes not passed to UpdateInfo: %v", key, info.ReleaseNotes)
		}
		if e.MacUpdate != nil {
			// 应用可原地替换时选中 zip
			g.SwapTarget = func() (string, bool) { return "/Applications/Nomi.app", true }
			if _, err := g.CheckForUpdates(); err != nil {
				t.Fatal(err)
			}
			g.mu.Lock()
			p, b := g.pending, g.swapBundle
			g.mu.Unlock()
			if p == nil || p.File != e.MacUpdate.File || b != "/Applications/Nomi.app" {
				t.Fatalf("%s swap: pending %+v bundle %q", key, p, b)
			}
		}
	}
	return m
}
