package charcontract

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/repotest"
)

// lfsPointer：没做 git lfs pull 的 checkout 里 .riv 的内容（约 132 字节）。
const lfsPointer = "version https://git-lfs.github.com/spec/v1\n" +
	"oid sha256:0000000000000000000000000000000000000000000000000000000000000000\n" +
	"size 7549872\n"

// rivePackEntries：最小的 rive 包（与 validatePack.test.ts 的 fixtures 同形）。
type memPack struct {
	json map[string]any
	text map[string]string
	size map[string]int64
}

func newRivePack(remote bool) *memPack {
	p := &memPack{json: map[string]any{}, text: map[string]string{}, size: map[string]int64{}}
	assets := map[string]any{"mode": "rive", "rive": "rive/character.riv"}
	if remote {
		assets["remote"] = []any{"rive"}
	}
	p.json[FileManifest] = map[string]any{"schema": 1, "id": "lfs-test", "contractVersion": 1, "assets": assets}
	p.text["rive/character.riv"] = lfsPointer
	p.size["rive/character.riv"] = int64(len(lfsPointer))
	for _, f := range OnboardingFiles {
		p.json["onboarding/"+f] = "img"
	}
	return p
}

func (p *memPack) source() PackSource {
	var files []string
	for k := range p.json {
		files = append(files, k)
	}
	for k := range p.text {
		files = append(files, k)
	}
	return PackSource{
		Files: files,
		ReadJSON: func(path string) (any, error) {
			v, ok := p.json[path]
			if !ok {
				return Undef, nil
			}
			return toJS(v), nil
		},
		ReadText: func(path string) (string, bool) {
			v, ok := p.text[path]
			return v, ok
		},
		SizeOf: func(path string) (int64, bool) {
			v, ok := p.size[path]
			return v, ok
		},
	}
}

// toJS：测试数据（普通 map / []any / 标量）转成 JS 值的 Go 表示（*Obj）。
func toJS(v any) any {
	switch x := v.(type) {
	case map[string]any:
		o := NewObj()
		for k, val := range x {
			o.Set(k, toJS(val))
		}
		return o
	case []any:
		out := make([]any, len(x))
		for i, val := range x {
			out[i] = toJS(val)
		}
		return out
	case int:
		return float64(x)
	case int64:
		return float64(x)
	default:
		return v
	}
}

func errorCodes(r ValidateResult) []string {
	out := []string{}
	for _, e := range r.Errors {
		out = append(out, e.Code+" "+e.File)
	}
	return out
}

func TestValidatePackLfsPointerRemote(t *testing.T) {
	r := ValidatePack(newRivePack(true).source(), ValidateOptions{})
	if !r.OK || len(r.Errors) != 0 {
		t.Fatalf("pointer + remote 应通过，errors=%v", errorCodes(r))
	}
	rive := jsGet(jsGet(r.Pack, "assets"), "rive")
	if rive != "rive/character.riv" {
		t.Fatalf("assets.rive = %v", rive)
	}
	remote, _ := jsGet(jsGet(r.Pack, "assets"), "remote").([]any)
	if len(remote) != 1 || remote[0] != "rive" {
		t.Fatalf("assets.remote = %v", remote)
	}
}

func TestValidatePackLfsPointerRequired(t *testing.T) {
	r := ValidatePack(newRivePack(false).source(), ValidateOptions{})
	if r.OK || r.Pack != nil {
		t.Fatal("pointer 且未声明 remote 不能静默通过")
	}
	codes := errorCodes(r)
	if len(codes) != 1 || codes[0] != "asset-missing rive/character.riv" {
		t.Fatalf("errors = %v", codes)
	}
	msg := r.Errors[0].Message
	if !strings.Contains(msg, "Git LFS pointer") || !strings.Contains(msg, "git lfs pull") {
		t.Fatalf("message 应说明是 Git LFS 指针：%q", msg)
	}
}

func TestValidatePackLfsPointerHook(t *testing.T) {
	p := newRivePack(false)
	p.text = map[string]string{} // 只有 isLfsPointer 能认出来
	src := p.source()
	src.IsLFSPointer = func(path string) bool { return path == "rive/character.riv" }
	r := ValidatePack(src, ValidateOptions{})
	if got := errorCodes(r); len(got) != 1 || got[0] != "asset-missing rive/character.riv" {
		t.Fatalf("errors = %v", got)
	}
}

func TestValidatePackTinyNonPointer(t *testing.T) {
	for _, tiny := range []string{"not-a-pointer", "\x00RIVE\x00\x00\x00\x00"} {
		p := newRivePack(false)
		p.text["rive/character.riv"] = tiny
		p.size["rive/character.riv"] = int64(len(tiny))
		r := ValidatePack(p.source(), ValidateOptions{})
		if got := errorCodes(r); len(got) != 1 || got[0] != "asset-too-small rive/character.riv" {
			t.Fatalf("%q: errors = %v", tiny, got)
		}
	}
}

func TestIsLfsPointerText(t *testing.T) {
	cases := map[string]bool{
		lfsPointer:                              true,
		" " + lfsPointer:                        false,
		"version https://example.com/spec/v1\n": false,
		"\x00RIVE\x00\x00\x00\x00":              false,
		"":                                      false,
		"version https://git-lfs.github.com/spec/v2\n": true,
	}
	for text, want := range cases {
		if got := IsLfsPointerText(text); got != want {
			t.Errorf("IsLfsPointerText(%q) = %v", text, got)
		}
	}
}

// 目录来源：没拉取 LFS 的 checkout 里，指令针文件要能让校验当缺文件处理；真二进制不受影响。
func TestReadPackDirSyncDetectsPointer(t *testing.T) {
	root := t.TempDir()
	write := func(rel, content string) {
		abs := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(abs, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("manifest.json", `{"schema":1,"id":"lfs-test","contractVersion":1,"assets":{"mode":"rive","remote":["rive"]}}`)
	for _, f := range OnboardingFiles {
		write("onboarding/"+f, "img")
	}
	write("rive/character.riv", lfsPointer)
	src, err := ReadPackDirSync(root)
	if err != nil {
		t.Fatal(err)
	}
	if !src.isLfsPointer("rive/character.riv") {
		t.Fatal("目录来源应认出 LFS 指针")
	}
	if r := ValidatePack(src, ValidateOptions{}); !r.OK {
		t.Fatalf("pointer + remote 应通过：%v", errorCodes(r))
	}

	// 换成真二进制（> minRiveBytes）：不是指针，也不再读成文本
	big := make([]byte, minRiveBytes+1)
	big[0] = 'R'
	if err := os.WriteFile(filepath.Join(root, "rive/character.riv"), big, 0o644); err != nil {
		t.Fatal(err)
	}
	src, err = ReadPackDirSync(root)
	if err != nil {
		t.Fatal(err)
	}
	if src.isLfsPointer("rive/character.riv") {
		t.Fatal("真二进制不是指针")
	}
	if _, ok := src.ReadText("rive/character.riv"); ok {
		t.Fatal("大文件不应预读成文本")
	}
}

// 远程 Rive 声明为 LFS 指针时照样通过校验，且 .riv 保留在 assets.remote。
func TestRemoteRivePointerPassesValidation(t *testing.T) {
	dir := t.TempDir()
	copyTree(t, repotest.RepoPath("characters/test-dummy"), dir)
	if err := os.MkdirAll(filepath.Join(dir, "rive"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "rive/character.riv"), []byte(lfsPointer), 0o644); err != nil {
		t.Fatal(err)
	}
	manifest := `{"schema":1,"id":"remote-rive-test","contractVersion":1,"assets":{"mode":"rive","rive":"rive/character.riv","static":"static/character.webp","remote":["rive"]}}`
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	r := ValidatePackDirSync(dir, ValidateOptions{})
	if !r.OK {
		t.Fatalf("远程 rive 包在 pointer checkout 应通过：%v", errorCodes(r))
	}
	remote, _ := jsGet(jsGet(r.Pack, "assets"), "remote").([]any)
	if len(remote) != 1 || remote[0] != "rive" {
		t.Fatalf("assets.remote = %v", remote)
	}
}

// copyTree：复制目录（测试用；不跟随符号链接）。
func copyTree(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}
