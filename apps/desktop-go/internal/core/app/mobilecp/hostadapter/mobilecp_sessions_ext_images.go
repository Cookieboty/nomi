package hostadapter

// 多模态聊天图片导入、分块读取与带图发送（与 mobilecp_sessions_ext.go 同包）。

import (
	"context"
	"encoding/base64"
	"errors"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/mobilecp"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/chatassets"
	cr "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/conversationruntime"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/convstore"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/mainchat"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

var safeAssetFileRe = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// ---- 多模态聊天图片导入、分块读取与带图发送（chatAssetExtensions & imageSendExtensions） ----

func (m *mobilecpSessionSource) resolveAssetFilePath(assetURL string) (string, string, error) {
	const prefix = "chat-asset://images/"
	if !strings.HasPrefix(assetURL, prefix) {
		return "", "", mobilecp.NewError(mobilecp.CodeBadInput, "invalid asset url")
	}
	name := strings.TrimPrefix(assetURL, prefix)
	if !safeAssetFileRe.MatchString(name) {
		return "", "", mobilecp.NewError(mobilecp.CodeBadInput, "invalid asset filename")
	}
	mime := mimeForExt(filepath.Ext(name))
	if mime == "" {
		return "", "", mobilecp.NewError(mobilecp.CodeBadInput, "unsupported image type")
	}
	dir := strings.TrimSpace(m.chatImagesDir)
	if dir == "" {
		return "", "", mobilecp.NewError(mobilecp.CodeUnavailable, "chat image store is not configured")
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return "", "", err
	}
	target := filepath.Join(absDir, name)
	realDir, err := filepath.EvalSymlinks(absDir)
	if err != nil {
		realDir = absDir
	}
	realTarget, err := filepath.EvalSymlinks(target)
	if err != nil {
		if os.IsNotExist(err) {
			return "", "", mobilecp.NewError(mobilecp.CodeNotFound, "image not found")
		}
		return "", "", err
	}
	rel, err := filepath.Rel(realDir, realTarget)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", "", mobilecp.NewError(mobilecp.CodeForbidden, "asset path escapes store")
	}
	return realTarget, mime, nil
}

func mimeForExt(ext string) string {
	switch strings.ToLower(ext) {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	}
	return ""
}

func (m *mobilecpSessionSource) ImportChatImage(ctx context.Context, sessionID, mime string, raw []byte) (mobilecp.ImportedChatImage, error) {
	if err := ctx.Err(); err != nil {
		return mobilecp.ImportedChatImage{}, err
	}
	if m.chatAssets == nil {
		return mobilecp.ImportedChatImage{}, mobilecp.NewError(mobilecp.CodeUnavailable, "chat image library is not available")
	}
	cid := strings.TrimPrefix(sessionID, mobilecpConvPrefix)
	item, err := m.chatAssets.ImportImage(chatassets.ImportReq{
		Mime:           mime,
		Data:           base64.StdEncoding.EncodeToString(raw),
		ConversationID: cid,
	})
	if err != nil {
		return mobilecp.ImportedChatImage{}, mobilecp.NewError(mobilecp.CodeBadInput, err.Error())
	}
	w, h := decodeImageDims(raw)
	return mobilecp.ImportedChatImage{
		URL:    "chat-asset://images/" + item.File,
		Mime:   mime,
		Width:  w,
		Height: h,
	}, nil
}

func (m *mobilecpSessionSource) ReadChatImageChunk(ctx context.Context, assetURL string, offset int64, length int) (mobilecp.ChatImageChunk, error) {
	if err := ctx.Err(); err != nil {
		return mobilecp.ChatImageChunk{}, err
	}
	path, mime, err := m.resolveAssetFilePath(assetURL)
	if err != nil {
		return mobilecp.ChatImageChunk{}, err
	}
	st, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return mobilecp.ChatImageChunk{}, mobilecp.NewError(mobilecp.CodeNotFound, "image not found")
		}
		return mobilecp.ChatImageChunk{}, err
	}
	if !st.Mode().IsRegular() {
		return mobilecp.ChatImageChunk{}, mobilecp.NewError(mobilecp.CodeForbidden, "not a regular image file")
	}
	size := st.Size()
	if offset > size {
		return mobilecp.ChatImageChunk{}, mobilecp.NewError(mobilecp.CodeBadInput, "offset beyond file size")
	}
	f, err := os.Open(path)
	if err != nil {
		return mobilecp.ChatImageChunk{}, err
	}
	defer f.Close()
	if offset > 0 {
		if _, err := f.Seek(offset, io.SeekStart); err != nil {
			return mobilecp.ChatImageChunk{}, err
		}
	}
	buf := make([]byte, length)
	n, rerr := io.ReadFull(f, buf)
	if rerr != nil && !errors.Is(rerr, io.EOF) && !errors.Is(rerr, io.ErrUnexpectedEOF) {
		return mobilecp.ChatImageChunk{}, rerr
	}
	done := offset+int64(n) >= size
	return mobilecp.ChatImageChunk{
		URL:    assetURL,
		Mime:   mime,
		Size:   size,
		Offset: offset,
		Data:   base64.StdEncoding.EncodeToString(buf[:n]),
		Done:   done,
	}, nil
}

func decodeImageDims(raw []byte) (int, int) {
	cfg, _, err := image.DecodeConfig(strings.NewReader(string(raw)))
	if err != nil {
		return 0, 0
	}
	return cfg.Width, cfg.Height
}

func (m *mobilecpSessionSource) resolveSendImage(ctx context.Context, sessionID string, img mobilecp.SendImagePayload) (mime string, rawB64 string, dataURL string, url string, thumb string, w int, h int, err error) {
	if img.URL != "" {
		path, resolvedMime, rerr := m.resolveAssetFilePath(img.URL)
		if rerr != nil {
			return "", "", "", "", "", 0, 0, rerr
		}
		bytes, rerr := os.ReadFile(path)
		if rerr != nil {
			return "", "", "", "", "", 0, 0, rerr
		}
		if len(bytes) > chatassets.ImportMaxBytes {
			return "", "", "", "", "", 0, 0, mobilecp.NewError(mobilecp.CodeBadInput, "image is too large")
		}
		rawB64 = base64.StdEncoding.EncodeToString(bytes)
		mime = resolvedMime
		dataURL = "data:" + mime + ";base64," + rawB64
		url = img.URL
		w, h = img.Width, img.Height
		if w == 0 || h == 0 {
			w, h = decodeImageDims(bytes)
		}
		thumb = img.Thumb
		if thumb == "" && len(rawB64) <= 600_000 {
			thumb = dataURL
		}
		return mime, rawB64, dataURL, url, thumb, w, h, nil
	}

	mime = img.Mime
	data := strings.TrimSpace(img.Data)
	if strings.HasPrefix(data, "data:") {
		if idx := strings.Index(data, ";base64,"); idx > 0 {
			if mime == "" {
				mime = strings.TrimPrefix(data[:idx], "data:")
			}
			rawB64 = data[idx+len(";base64,"):]
		}
	} else {
		rawB64 = data
	}
	if mime == "" || rawB64 == "" {
		return "", "", "", "", "", 0, 0, mobilecp.NewError(mobilecp.CodeBadInput, "invalid inline image")
	}
	decoded, derr := base64.StdEncoding.DecodeString(rawB64)
	if derr != nil || !chatassets.ImageMagicMatches(mime, decoded) {
		return "", "", "", "", "", 0, 0, mobilecp.NewError(mobilecp.CodeBadInput, "image bytes do not match mime")
	}
	dataURL = "data:" + mime + ";base64," + rawB64
	w, h = img.Width, img.Height
	if w == 0 || h == 0 {
		w, h = decodeImageDims(decoded)
	}
	thumb = img.Thumb
	if thumb == "" && len(rawB64) <= 600_000 {
		thumb = dataURL
	}
	if m.chatAssets != nil {
		if imp, ierr := m.ImportChatImage(ctx, sessionID, mime, decoded); ierr == nil {
			url = imp.URL
		}
	}
	return mime, rawB64, dataURL, url, thumb, w, h, nil
}

func (m *mobilecpSessionSource) SendWithImages(ctx context.Context, id, text string, images []mobilecp.SendImagePayload) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	dataURLs := make([]string, 0, len(images))
	tabObjs := make([]any, 0, len(images))
	for _, im := range images {
		mime, rawB64, dataURL, url, thumb, w, h, err := m.resolveSendImage(ctx, id, im)
		if err != nil {
			return err
		}
		dataURLs = append(dataURLs, dataURL)
		obj := util.NewObj("mime", mime, "data", rawB64)
		if thumb != "" {
			obj.Set("thumb", thumb)
		}
		if w > 0 {
			obj.Set("width", float64(w))
		}
		if h > 0 {
			obj.Set("height", float64(h))
		}
		if url != "" {
			obj.Set("url", url)
		}
		tabObjs = append(tabObjs, obj)
	}

	switch {
	case strings.HasPrefix(id, mobilecpConvPrefix):
		cid := id[len(mobilecpConvPrefix):]
		meta, _, ok := m.convMeta(cid)
		if !ok {
			return mobilecp.ErrSessionNotFound
		}
		if m.store != nil && isLegacyCLIMirror(meta, m.store.IsManaged(cid)) {
			tid, err := m.ensureMirrorTab(cid, meta)
			if err != nil {
				return err
			}
			return m.sendToTabWithImages(tid, text, tabObjs)
		}
		if m.runtimes == nil {
			return mobilecp.NewError(mobilecp.CodeUnavailable, "桌面端对话运行时未就绪")
		}
		isManaged := m.store != nil && m.store.IsManaged(cid)
		st, err := m.runtimeState(cid)
		if err != nil {
			if !isManaged && (errors.Is(err, os.ErrNotExist) || errors.Is(err, convstore.ErrNotFound)) {
				if adoptErr := m.runtimes.AdoptWithOptions(cid, "api", true, mainchat.SwitchOptions{}); adoptErr != nil {
					return adoptErr
				}
				m.notifyConvChanged(cid)
				st, err = m.runtimeState(cid)
			}
			if err != nil {
				return err
			}
		}
		if isAutoAbandonable(st) {
			gen := st.Generation
			if resErr := m.runtimes.Resolve(cid, "abandon", true, &gen); resErr == nil {
				if nextSt, stErr := m.runtimeState(cid); stErr == nil {
					st = nextSt
				}
			}
		}
		if st.Phase == cr.PhaseRunning || st.Phase == cr.PhasePreparing || st.Phase == cr.PhaseCanceling {
			return runtimeBusyErr("this conversation is still answering the previous turn")
		}
		if len(st.Approvals) > 0 {
			return runtimeBusyErr("this conversation is waiting for an approval")
		}
		mid := newPhoneMessageID()
		req := cr.Request{MessageID: mid, TurnID: "turn_" + mid, Text: text, Images: dataURLs}
		_, err = m.runtimes.Send(ctx, cid, req, st.Generation)
		if errors.Is(err, cr.ErrStaleBinding) {
			gen := st.Generation
			backend := st.Backend
			if backend == "" {
				backend = "api"
			}
			if _, swErr := m.runtimes.Switch(ctx, cid, mainchat.SwitchOptions{
				Backend:            backend,
				Confirm:            true,
				ConfirmUnsafe:      true,
				ExpectedGeneration: &gen,
			}); swErr == nil {
				if nextSt, stErr := m.runtimeState(cid); stErr == nil {
					_, err = m.runtimes.Send(ctx, cid, req, nextSt.Generation)
				}
			}
		}
		return err
	case strings.HasPrefix(id, mobilecpTabPrefix):
		return m.sendToTabWithImages(id[len(mobilecpTabPrefix):], text, tabObjs)
	}
	return mobilecp.ErrSessionNotFound
}

func (m *mobilecpSessionSource) sendToTabWithImages(tid, text string, imgs []any) error {
	orch := m.orchestrator()
	if orch == nil || !mobilecpTabIDOK(tid) {
		return mobilecp.ErrSessionNotFound
	}
	var has bool
	if err := callOrchSafe(func() { has = orch.HasTab(tid) }); err != nil || !has {
		return mobilecp.ErrSessionNotFound
	}
	tabSID := mobilecpTabPrefix + tid
	fut := orch.SendTab(tid, text, imgs, true)
	go func() {
		var err error
		perr := callOrchSafe(func() { _, err = fut.Wait() })
		if perr != nil {
			err = perr
		}
		if err != nil {
			m.emit(tabSID, mobilecp.SourceEvent{Type: mobilecp.EventError, ErrorText: err.Error()})
		}
	}()
	return nil
}
