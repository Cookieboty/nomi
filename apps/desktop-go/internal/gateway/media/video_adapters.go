package media

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

var dashVideoSize = map[string]string{
	"1:1": "960*960", "3:2": "1088*832", "2:3": "832*1088",
	"16:9": "1280*720", "9:16": "720*1280",
}

func dashVideoRatio(a Aspect) string {
	switch a {
	case "1:1", "3:2", "2:3", "16:9", "9:16", "4:3", "3:4":
		return a
	case "auto", "":
		return "16:9"
	}
	return "16:9"
}

// ArkVideo：火山方舟 Seedance 异步视频生成
// POST /contents/generations/tasks → GET /contents/generations/tasks/{id}
var ArkVideo = &Adapter{
	ID: "ark-video", Auth: AuthBearer, TimeoutMs: 600_000,
	Build: func(i GenInput) HTTPRequest {
		content := []any{map[string]any{"type": "text", "text": i.Prompt}}
		for n, r := range i.Refs {
			img := map[string]any{
				"type": "image_url",
				"image_url": map[string]any{
					"url": "data:" + r.Mime + ";base64," + r.B64,
				},
			}
			if n == 0 {
				img["role"] = "first_frame"
			}
			content = append(content, img)
		}
		b := map[string]any{
			"model":      i.Model,
			"content":    content,
			"resolution": "720p",
			"ratio":      dashVideoRatio(i.Aspect),
			"watermark":  false,
		}
		lo, hi := arkSeedanceDurationRange(i.Model)
		b["duration"] = clampDuration(i.DurationSec, lo, hi)
		return HTTPRequest{Method: "POST", URL: trimSlash(i.BaseURL) + "/contents/generations/tasks", Body: b}
	},
	Parse: func(body any, i GenInput) Parse {
		j := obj(body)
		status := strings.ToLower(str(j["status"]))
		id := str(j["id"])
		switch status {
		case "succeeded":
			u := str(obj(j["content"])["video_url"])
			vids := []Video{}
			if u != "" {
				vids = append(vids, Video{URL: u, Mime: "video/mp4"})
			}
			return Parse{Kind: "videos", Videos: vids}
		case "failed", "cancelled", "canceled", "expired":
			msg := str(obj(j["error"])["message"])
			if msg == "" {
				msg = status
			}
			return Parse{Kind: "failed", Message: msg}
		}
		// 创建任务时通常只回 id，无 status 或 queued/running
		if id != "" && (status == "" || status == "queued" || status == "running") {
			return Parse{Kind: "poll", AfterMs: 5000,
				Next: &HTTPRequest{Method: "GET", URL: trimSlash(i.BaseURL) + "/contents/generations/tasks/" + url.PathEscape(id)}}
		}
		if status == "" && id != "" {
			return Parse{Kind: "poll", AfterMs: 5000,
				Next: &HTTPRequest{Method: "GET", URL: trimSlash(i.BaseURL) + "/contents/generations/tasks/" + url.PathEscape(id)}}
		}
		return Parse{Kind: "failed", Message: "unexpected video task response"}
	},
}

// DashScopeVideo：通义万相文生视频（异步 video-synthesis）
// wan2.7+ 用 resolution+ratio；wan2.6 及更早用 size。
var DashScopeVideo = &Adapter{
	ID: "dashscope-video", Auth: AuthBearer, TimeoutMs: 600_000,
	Build: func(i GenInput) HTTPRequest {
		input := map[string]any{"prompt": i.Prompt}
		i2v := DashScopeVideoNeedsImage(i.Model)
		if len(i.Refs) > 0 {
			r := i.Refs[0]
			data := "data:" + r.Mime + ";base64," + r.B64
			if dashscopeWanVideoUsesResolution(i.Model) {
				// wan2.7 图生视频：input.media[{type:first_frame,url}]
				input["media"] = []any{map[string]any{"type": "first_frame", "url": data}}
			} else {
				// wan2.6 及更早图生视频：input.img_url
				input["img_url"] = data
			}
		}
		params := map[string]any{"watermark": false, "prompt_extend": true}
		if dashscopeWanVideoUsesResolution(i.Model) {
			params["resolution"] = "720P"
			// 图生视频的宽高比跟随首帧，不传 ratio
			if !i2v {
				params["ratio"] = dashVideoRatio(i.Aspect)
			}
		} else if i2v {
			// 图生视频用 resolution 档位，宽高比跟随首帧
			params["resolution"] = "720P"
		} else {
			size := dashVideoSize[i.Aspect]
			if size == "" {
				size = "1280*720"
			}
			params["size"] = size
		}
		if d, send := dashscopeWanVideoDuration(i.Model, i.DurationSec); send {
			params["duration"] = d
		}
		return HTTPRequest{Method: "POST",
			URL:     trimSlash(i.BaseURL) + "/api/v1/services/aigc/video-generation/video-synthesis",
			Headers: map[string]string{"X-DashScope-Async": "enable"},
			Body:    map[string]any{"model": i.Model, "input": input, "parameters": params}}
	},
	Parse: func(body any, i GenInput) Parse {
		out := obj(obj(body)["output"])
		status, id := str(out["task_status"]), str(out["task_id"])
		switch status {
		case "SUCCEEDED":
			vids := []Video{}
			if u := str(out["video_url"]); u != "" {
				vids = append(vids, Video{URL: u, Mime: "video/mp4"})
			}
			// 有的响应把结果包在 results 里
			for _, r := range arr(out["results"]) {
				if u := str(r["url"]); u != "" {
					vids = append(vids, Video{URL: u, Mime: "video/mp4"})
				}
			}
			return Parse{Kind: "videos", Videos: vids}
		case "FAILED", "CANCELED", "UNKNOWN":
			msg := str(out["message"])
			if msg == "" {
				msg = status
			}
			return Parse{Kind: "failed", Message: msg}
		}
		if id != "" {
			return Parse{Kind: "poll", AfterMs: 5000,
				Next: &HTTPRequest{Method: "GET", URL: trimSlash(i.BaseURL) + "/api/v1/tasks/" + url.PathEscape(id)}}
		}
		return Parse{Kind: "videos", Videos: []Video{}}
	},
}

func init() {
	for _, a := range []*Adapter{ArkVideo, DashScopeVideo} {
		Adapters[a.ID] = a
	}
}

var (
	dashVideoI2VRe = regexp.MustCompile(`(?i)(^|[-_.])i2v($|[-_.\d])`)
	seedanceVerRe  = regexp.MustCompile(`(?i)seedance[-_.]?(\d+)(?:[-_.](\d+))?`)
)

// DashScopeVideoNeedsImage：万相图生视频（名字里带 i2v）必须给首帧图，只有文字提示词会失败。
func DashScopeVideoNeedsImage(model string) bool {
	b := strings.ToLower(strings.TrimSpace(model))
	b = b[strings.LastIndex(b, "/")+1:]
	return dashVideoI2VRe.MatchString(b)
}

// clampDuration：把请求时长收进 [lo, hi]；未指定（<=0）用 5 秒（超出范围时取最近的边界）。
func clampDuration(d, lo, hi int) int {
	if d <= 0 {
		d = 5
	}
	if d < lo {
		return lo
	}
	if d > hi {
		return hi
	}
	return d
}

// arkSeedanceDurationRange：Seedance 各版本 duration 取值（秒）。
// 官方创建视频生成任务文档：Seedance 2.5 / 2.6 系列 [4, 30]，Seedance 2.0 系列 [4, 15]；
// Seedance 1.0 系列 [2, 12]，Seedance 1.5 pro [4, 12]。认不出的版本按最窄的 [4, 12]。
func arkSeedanceDurationRange(model string) (int, int) {
	m := seedanceVerRe.FindStringSubmatch(model)
	if m == nil {
		return 4, 12
	}
	major, _ := strconv.Atoi(m[1])
	minor := 0
	if m[2] != "" {
		minor, _ = strconv.Atoi(m[2])
	}
	switch {
	case major > 2 || (major == 2 && minor >= 5):
		return 4, 30
	case major == 2:
		return 4, 15
	case major == 1 && minor >= 5:
		return 4, 12
	case major == 1:
		return 2, 12
	}
	return 4, 12
}

// dashscopeWanVideoDuration：万相视频 duration 按模型能力。
// wan2.6 / wan2.7：[2, 15]；wan2.5：5 或 10；wan2.2 及更早：固定 5 秒，不传。
func dashscopeWanVideoDuration(model string, d int) (int, bool) {
	major, minor, ok := dashscopeWanVersion(model)
	if !ok {
		if d > 0 {
			return clampDuration(d, 2, 15), true
		}
		return 5, true
	}
	switch {
	case major > 2 || (major == 2 && minor >= 6):
		return clampDuration(d, 2, 15), true
	case major == 2 && minor == 5:
		if d > 7 {
			return 10, true
		}
		return 5, true
	}
	return 0, false
}
