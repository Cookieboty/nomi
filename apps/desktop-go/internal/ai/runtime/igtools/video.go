package igtools

// video_generate：用「模型」页给 Nomi 分配的视频模型
// （clients.nomi.models.video，`供应商/模型`）生成视频。各家接口差异在 gateway/media。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/runtime/aifacade"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/security"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/i18n"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/gateway/media"
	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

const (
	VideoTool             = "video_generate"
	maxVideoBytes         = 200 * 1024 * 1024
	defaultVideoTimeoutMs = 600_000
	videoToolDesc         = "Generate a short video with the video model the user configured for Nomi (Seedance, Wan, etc.). Write a clear cinematic prompt. To animate an existing image (required for image-to-video models such as Wan i2v, optional as the first frame for Seedance), pass its chat-asset://images/... or chat-asset://attachments/... link as reference_image; otherwise leave it out. The generated video is shown to the user automatically under this step; reply briefly and do not paste the video link."
)

var videoSchemaJSON = `{` + draft + `"type":"object","properties":{"prompt":{"type":"string","minLength":1,"maxLength":4000,"description":"What to film"},"aspect_ratio":{"description":"Aspect ratio; omit for 16:9","type":"string","enum":["auto","1:1","3:2","2:3","16:9","9:16"]},"duration_sec":{"description":"Duration in seconds when the model allows it; omit for the model default. Adjusted to the range the selected model supports","type":"integer","minimum":2,"maximum":30},"reference_image":{"description":"Optional first-frame image: a chat-asset://images/... or chat-asset://attachments/... link. Required when the configured video model is image-to-video","type":"string","maxLength":300}},"required":["prompt"],"additionalProperties":false}`

var videoIn = aifacade.ObjOf('S', "prompt", str(1, 4000),
	"aspect_ratio", aifacade.Opt(aifacade.Enum(media.Aspects...)),
	"duration_sec", aifacade.Opt(aifacade.Unknown),
	"reference_image", aifacade.Opt(str(0, 300)))

// VideoDeps：生视频工具依赖（读 clients.nomi.models.video）
type VideoDeps struct {
	VideoRef      func() string
	VideoProvider func(providerID string) *ImageAccess
	VideosDir     string
	// Images：读参考图（复用生图的素材库 / 会话附件读取）
	Images    ImageDeps
	Client    *http.Client
	Sleep     func(time.Duration)
	Now       func() time.Time
	LookupAll security.LookupAll
}

type videoTarget struct {
	model    string
	endpoint *media.Endpoint
	access   *ImageAccess
}

func (d VideoDeps) target() *videoTarget {
	if d.VideoProvider == nil || d.VideoRef == nil {
		return nil
	}
	ref := strings.TrimSpace(d.VideoRef())
	p, model, ok := SplitImageRef(ref)
	if !ok {
		return nil
	}
	a := d.VideoProvider(p)
	if a == nil {
		return nil
	}
	ep := media.ResolveVideo(a.Info, model, nil)
	if ep == nil {
		return nil
	}
	return &videoTarget{model: model, endpoint: ep, access: a}
}

func (d VideoDeps) client() *http.Client {
	if d.Client != nil {
		return d.Client
	}
	return &http.Client{Timeout: 5 * time.Minute}
}

func (d VideoDeps) send(ctx context.Context, r media.HTTPRequest, headers map[string]string) (any, error) {
	return sendMediaHTTP(ctx, d.client(), r, headers, "electron.video.service-returned", "electron.video.no-video-in-response")
}

func waitPoll(ctx context.Context, customSleep func(time.Duration), wait time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if wait <= 0 {
		return nil
	}
	if customSleep != nil {
		customSleep(wait)
		return ctx.Err()
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func videoExt(mimes ...string) string {
	for _, raw := range mimes {
		m := strings.ToLower(strings.TrimSpace(raw))
		if i := strings.IndexByte(m, ';'); i >= 0 {
			m = strings.TrimSpace(m[:i])
		}
		switch m {
		case "video/webm":
			return "webm"
		case "video/quicktime":
			return "mov"
		case "video/mp4":
			return "mp4"
		}
	}
	return "mp4"
}

func (d VideoDeps) run(ctx context.Context, t *videoTarget, prompt, aspect string, durationSec int, refs []media.Ref) (media.Video, error) {
	now := d.Now
	if now == nil {
		now = time.Now
	}
	a := t.endpoint.Adapter
	in := media.GenInput{BaseURL: t.endpoint.BaseURL, Model: t.model, Prompt: prompt, Aspect: aspect, DurationSec: durationSec, Refs: refs}
	headers := map[string]string{}
	for k, v := range t.access.Headers {
		headers[k] = v
	}
	key := ""
	if t.access.KeyFor != nil {
		key = t.access.KeyFor(t.endpoint.Wire)
	}
	for k, v := range media.AuthHeaders(t.endpoint.Auth, key) {
		headers[k] = v
	}
	timeout := a.TimeoutMs
	if timeout == 0 {
		timeout = defaultVideoTimeoutMs
	}
	deadline := now().Add(time.Duration(timeout) * time.Millisecond)
	body, err := d.send(ctx, a.Build(in), headers)
	for err == nil {
		p := a.Parse(body, in)
		switch p.Kind {
		case "failed":
			return media.Video{}, errors.New(i18n.T("electron.video.task-failed", p.Message))
		case "videos":
			if len(p.Videos) == 0 {
				raw, _ := json.Marshal(body)
				return media.Video{}, errors.New(i18n.T("electron.video.no-video-in-response", clip(string(raw), 200)))
			}
			return p.Videos[0], nil
		}
		if p.Next == nil {
			return media.Video{}, errors.New(i18n.T("electron.video.no-video-in-response", "missing poll request"))
		}
		wait := time.Duration(p.AfterMs) * time.Millisecond
		if now().Add(wait).After(deadline) {
			return media.Video{}, errors.New(i18n.T("electron.video.task-timeout"))
		}
		if err := waitPoll(ctx, d.Sleep, wait); err != nil {
			return media.Video{}, err
		}
		body, err = d.send(ctx, *p.Next, headers)
	}
	return media.Video{}, err
}

func (d VideoDeps) downloadVideo(ctx context.Context, v media.Video) (string, error) {
	if v.URL == "" {
		return "", errors.New(i18n.T("electron.video.no-video-in-response", ""))
	}
	pu, err := security.AssertPublicHttpUrlResolved(v.URL, d.LookupAll)
	if err != nil {
		return "", err
	}
	c := *d.client()
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return errors.New("redirect refused") }
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, pu.URL.String(), nil)
	if err != nil {
		return "", err
	}
	res, err := c.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return "", errors.New(i18n.T("electron.video.download-failed"))
	}
	if res.ContentLength > maxVideoBytes {
		return "", errors.New(i18n.T("electron.video.too-large"))
	}
	if err := os.MkdirAll(d.VideosDir, 0o700); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(d.VideosDir, ".nomi-video-*.tmp")
	if err != nil {
		return "", err
	}
	tmpPath := tmp.Name()
	cleanup := func() { _ = os.Remove(tmpPath) }
	n, copyErr := io.Copy(tmp, io.LimitReader(res.Body, maxVideoBytes+1))
	closeErr := tmp.Close()
	if copyErr != nil {
		cleanup()
		return "", copyErr
	}
	if closeErr != nil {
		cleanup()
		return "", closeErr
	}
	if n > maxVideoBytes {
		cleanup()
		return "", errors.New(i18n.T("electron.video.too-large"))
	}
	now := d.Now
	if now == nil {
		now = time.Now
	}
	ext := videoExt(v.Mime, res.Header.Get("Content-Type"))
	name := fmt.Sprintf("nomi-%s-%06x.%s", strconv.FormatInt(now().UnixMilli(), 36), rand.Uint32()&0xffffff, ext)
	if err := os.Rename(tmpPath, filepath.Join(d.VideosDir, name)); err != nil {
		cleanup()
		return "", err
	}
	return name, nil
}

// VideoTools = createVideoTools
func VideoTools(d VideoDeps) []tools.Definition {
	return []tools.Definition{{
		Name:           VideoTool,
		Description:    videoToolDesc,
		Input:          schema(videoSchemaJSON),
		DangerousUnset: true,
		Available:      func() bool { return d.target() != nil },
		Execute: func(ctx context.Context, in any, ec tools.ExecContext) (any, error) {
			o, err := parse(videoIn, in)
			if err != nil {
				return nil, err
			}
			t := d.target()
			if t == nil {
				return nil, errors.New(i18n.T("electron.video.no-video-model"))
			}
			prompt, _ := o.Get("prompt").(string)
			aspect, _ := o.Get("aspect_ratio").(string)
			if aspect == "" {
				aspect = "16:9"
			}
			durationSec := 0
			switch v := o.Get("duration_sec").(type) {
			case float64:
				durationSec = int(v)
			case int:
				durationSec = v
			}
			var refs []media.Ref
			if ref, _ := o.Get("reference_image").(string); strings.TrimSpace(ref) != "" {
				_, r, err := d.Images.readConversationImage(ctx, ec.ConversationID, strings.TrimSpace(ref))
				if err != nil {
					return nil, err
				}
				refs = []media.Ref{r}
			} else if t.endpoint.Adapter.ID == "dashscope-video" && media.DashScopeVideoNeedsImage(t.model) {
				return nil, errors.New(i18n.T("electron.video.image-required", t.model))
			}
			vid, err := d.run(ctx, t, prompt, aspect, durationSec, refs)
			if err != nil {
				return nil, err
			}
			name, err := d.downloadVideo(ctx, vid)
			if err != nil {
				return nil, err
			}
			url := "chat-asset://videos/" + name
			return u.NewObj("ok", true, "data", u.NewObj(
				"url", url,
				"model", t.access.Info.ID+"/"+t.model,
				"adapter", t.endpoint.Adapter.ID,
				"prompt", prompt,
			)), nil
		},
	}}
}
