package harness

import (
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/resourcepreview"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func (o *Orchestrator) AttachPreview(s *resourcepreview.Service) {
	o.mu.Lock()
	o.preview = s
	o.mu.Unlock()
}

func (o *Orchestrator) PreviewOpen(cwd, path string, allowOutside bool, source ...bool) *util.Future[resourcepreview.Result] {
	o.mu.Lock()
	s := o.preview
	home := o.home
	o.mu.Unlock()
	if s == nil {
		return util.ResolvedFuture(resourcepreview.Result{Code: "unavailable"})
	}
	return util.AsyncFuture(func() (resourcepreview.Result, error) {
		root := ""
		if cwd != "" {
			root = o.KnownDir(cwd)
		}
		return s.Open(root, path, home, allowOutside, source...), nil
	})
}

// DragURL：给一个工作区内的绝对路径发一条 http 能力地址（不读内容）。
//
// 拖到系统磁盘靠它：WebKit 的 DownloadURL 需要一条自己能 fetch 的地址，
// 拖放落下时自己去拉，写出去的就是源文件本身。
// 调用方先用 cli.ResolveWorkspacePath 把路径核在工作区内，所以这里不再重复判断。
func (o *Orchestrator) DragURL(abs string) *util.Future[string] {
	o.mu.Lock()
	s := o.preview
	o.mu.Unlock()
	if s == nil {
		return util.ResolvedFuture("")
	}
	return util.AsyncFuture(func() (string, error) {
		url, ok := s.GrantResolved(abs)
		if !ok {
			return "", nil
		}
		return url, nil
	})
}

func (o *Orchestrator) PreviewClose(url string) bool {
	o.mu.Lock()
	s := o.preview
	o.mu.Unlock()
	if s != nil {
		s.Close(url)
	}
	return true
}

func (o *Orchestrator) PreviewWeb(url string) *util.Future[resourcepreview.Result] {
	o.mu.Lock()
	s := o.preview
	o.mu.Unlock()
	return util.AsyncFuture(func() (resourcepreview.Result, error) {
		if s == nil {
			return resourcepreview.Result{Code: "unavailable"}, nil
		}
		return s.Web(url), nil
	})
}

func (o *Orchestrator) PreviewExternal(cwd, path string, allowOutside bool) *util.Future[resourcepreview.Result] {
	o.mu.Lock()
	s := o.preview
	home := o.home
	o.mu.Unlock()
	if s == nil {
		return util.ResolvedFuture(resourcepreview.Result{Code: "unavailable"})
	}
	return util.AsyncFuture(func() (resourcepreview.Result, error) {
		root := ""
		if cwd != "" {
			root = o.KnownDir(cwd)
		}
		return s.External(root, path, home, allowOutside), nil
	})
}

func (o *Orchestrator) PreviewRenew(url string) *util.Future[resourcepreview.Result] {
	o.mu.Lock()
	s := o.preview
	o.mu.Unlock()
	return util.AsyncFuture(func() (resourcepreview.Result, error) {
		if s == nil {
			return resourcepreview.Result{Code: "unavailable"}, nil
		}
		return s.Renew(url), nil
	})
}

func (o *Orchestrator) PreviewSave(url, revision, content string) *util.Future[resourcepreview.SaveResult] {
	o.mu.Lock()
	s := o.preview
	o.mu.Unlock()
	return util.AsyncFuture(func() (resourcepreview.SaveResult, error) {
		if s == nil {
			return resourcepreview.SaveResult{Code: "unavailable"}, nil
		}
		return s.Save(url, revision, content), nil
	})
}

// PreviewListDirectory only delegates preview-local filename browsing; no session cwd changes.
func (o *Orchestrator) PreviewListDirectory(url, path string) *util.Future[resourcepreview.DirectoryResult] {
	o.mu.Lock()
	s := o.preview
	o.mu.Unlock()
	return util.AsyncFuture(func() (resourcepreview.DirectoryResult, error) {
		if s == nil {
			return resourcepreview.DirectoryResult{Code: "unavailable"}, nil
		}
		return s.ListDirectory(url, path), nil
	})
}
