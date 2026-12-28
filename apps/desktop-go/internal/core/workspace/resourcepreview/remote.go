package resourcepreview

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"mime"
	"net/http"
	"path"
	"strings"
	"unicode/utf8"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/sshremote"
)

func (s *Service) remoteProjectAllowed(uri string) (string, sshremote.ParsedURI, bool) {
	if s.Remote == nil || !sshremote.IsURI(uri) {
		return "", sshremote.ParsedURI{}, false
	}
	parsed, err := sshremote.ParseURI(uri)
	if err != nil {
		return "", sshremote.ParsedURI{}, false
	}
	if s.ProjectRoots != nil {
		allowed := false
		for _, r := range s.ProjectRoots(parsed.Raw) {
			if sshremote.IsURI(r) && sshremote.InsideURI(parsed.Raw, r) {
				allowed = true
				break
			}
		}
		if !allowed {
			return "", parsed, false
		}
	}
	pid, _, ok := s.Remote.ProjectIDForURI(parsed.Raw)
	if !ok {
		return "", parsed, false
	}
	if sshremote.IsSensitiveRemotePath(parsed.RemotePath) != "" {
		return "", parsed, false
	}
	return pid, parsed, true
}

func (s *Service) grantRemoteCap(uri, editRoot string, revision string) (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	token := hex.EncodeToString(raw[:])
	s.mu.Lock()
	s.items[token] = capability{
		path:     uri,
		at:       s.now(),
		editRoot: editRoot,
		revision: revision,
	}
	s.mu.Unlock()
	return Prefix + token, nil
}

func (s *Service) openRemote(cwd, input string, source bool) Result {
	if s.Remote == nil {
		return fail("unavailable")
	}
	base := cwd
	if !sshremote.IsURI(base) {
		base = input
	}
	if !sshremote.IsURI(base) {
		return fail("invalid")
	}
	baseParsed, err := sshremote.ParseURI(base)
	if err != nil {
		return fail("invalid")
	}
	var targetURI string
	if sshremote.IsURI(input) {
		targetURI = sshremote.CleanURI(input)
	} else {
		rel := strings.ReplaceAll(input, `\`, "/")
		if strings.HasPrefix(rel, "/") {
			targetURI, err = sshremote.FormatURI(baseParsed.Host, baseParsed.User, baseParsed.Port, rel)
		} else {
			targetURI, err = sshremote.JoinURI(baseParsed.Raw, rel)
		}
		if err != nil {
			return fail("invalid")
		}
	}
	pid, parsed, ok := s.remoteProjectAllowed(targetURI)
	if !ok {
		return fail("denied")
	}
	data, st, err := s.Remote.ReadFile(context.Background(), pid, parsed.RemotePath, textLimit)
	if err != nil {
		if strings.Contains(err.Error(), "ENOENT") {
			return fail("missing")
		}
		if strings.Contains(err.Error(), "too large") {
			return fail("size")
		}
		return fail("read")
	}
	if st.IsDir {
		return fail("dir")
	}
	k := kindOf(parsed.RemotePath)
	if source && (k == "html" || k == "svg") {
		k = "text"
	}
	typ := mime.TypeByExtension(path.Ext(parsed.RemotePath))
	if typ == "" {
		typ = "application/octet-stream"
	}
	if k == "image" || k == "pdf" || k == "audio" || k == "video" {
		url, gerr := s.grantRemoteCap(parsed.Raw, "", "")
		if gerr != nil {
			return fail("read")
		}
		return Result{OK: true, Kind: k, MIME: typ, Path: parsed.Raw, URL: url}
	}
	if !utf8.Valid(data) || strings.ContainsRune(string(data), 0) {
		url, gerr := s.grantRemoteCap(parsed.Raw, "", "")
		if gerr != nil {
			return fail("read")
		}
		return Result{OK: true, Kind: "binary", MIME: typ, Path: parsed.Raw, URL: url}
	}
	text := string(data)
	rev := revisionOf(text)
	url, gerr := s.grantRemoteCap(parsed.Raw, baseParsed.Raw, rev)
	if gerr != nil {
		return fail("read")
	}
	if k == "" || k == "external" {
		k = "text"
	}
	return Result{
		OK:       true,
		Kind:     k,
		MIME:     typ,
		Path:     parsed.Raw,
		URL:      url,
		Content:  text,
		Editable: true,
		Revision: rev,
	}
}

func (s *Service) serveRemoteSSH(w http.ResponseWriter, uri string) {
	pid, parsed, ok := s.remoteProjectAllowed(uri)
	if !ok {
		http.NotFound(w, &http.Request{})
		return
	}
	data, _, err := s.Remote.ReadFile(context.Background(), pid, parsed.RemotePath, textLimit)
	if err != nil {
		http.NotFound(w, &http.Request{})
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'; style-src 'unsafe-inline'; img-src data:; media-src 'none'")
	typ := mime.TypeByExtension(path.Ext(parsed.RemotePath))
	if typ == "" {
		typ = "application/octet-stream"
	}
	w.Header().Set("Content-Type", typ)
	_, _ = w.Write(data)
}

func (s *Service) saveRemoteSSH(cap capability, revision, content string) SaveResult {
	if cap.revision == "" {
		return saveFail("readonly")
	}
	if revision != cap.revision {
		return saveFail("conflict")
	}
	pid, parsed, ok := s.remoteProjectAllowed(cap.path)
	if !ok {
		return saveFail("denied")
	}
	before, st, err := s.Remote.ReadFile(context.Background(), pid, parsed.RemotePath, textLimit)
	if err != nil {
		return saveFail("write")
	}
	if revisionOf(string(before)) != revision {
		return saveFail("conflict")
	}
	if err := s.Remote.WriteFileAtomic(context.Background(), pid, parsed.RemotePath, []byte(content), st.Mode, false, false); err != nil {
		return saveFail("write")
	}
	nextRev := revisionOf(content)
	return SaveResult{OK: true, Revision: nextRev}
}

func (s *Service) renewRemoteSSH(token string, cap capability) Result {
	if cap.revision == "" {
		return fail("readonly")
	}
	pid, parsed, ok := s.remoteProjectAllowed(cap.path)
	if !ok {
		return fail("denied")
	}
	before, _, err := s.Remote.ReadFile(context.Background(), pid, parsed.RemotePath, textLimit)
	if err != nil {
		return fail("read")
	}
	if revisionOf(string(before)) != cap.revision {
		return fail("conflict")
	}
	fresh, gerr := s.grantRemoteCap(cap.path, cap.editRoot, cap.revision)
	if gerr != nil {
		return fail("read")
	}
	s.mu.Lock()
	delete(s.items, token)
	s.mu.Unlock()
	return Result{OK: true, URL: fresh, Revision: cap.revision, Editable: true, Path: cap.path}
}

func (s *Service) listRemoteDirectory(cap capability, input string) DirectoryResult {
	dirFail := func(code string) DirectoryResult { return DirectoryResult{Code: code} }
	targetURI := input
	if !sshremote.IsURI(targetURI) {
		p, err := sshremote.ParseURI(cap.path)
		if err != nil {
			return dirFail("invalid")
		}
		targetURI, err = sshremote.FormatURI(p.Host, p.User, p.Port, input)
		if err != nil {
			return dirFail("invalid")
		}
	}
	pid, parsed, ok := s.remoteProjectAllowed(targetURI)
	if !ok {
		return dirFail("denied")
	}
	items, err := s.Remote.ReadDir(context.Background(), pid, parsed.RemotePath)
	if err != nil {
		return dirFail("read")
	}
	out := make([]DirectoryEntry, 0, len(items))
	for _, it := range items {
		kind := "file"
		if it.IsDir {
			kind = "dir"
		}
		itemURI, err := sshremote.FormatURI(parsed.Host, parsed.User, parsed.Port, it.Path)
		if err != nil {
			continue
		}
		out = append(out, DirectoryEntry{Name: it.Name, Path: itemURI, Kind: kind})
	}
	return DirectoryResult{OK: true, Entries: out}
}
