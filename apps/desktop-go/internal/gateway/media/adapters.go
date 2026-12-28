package media

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// 各家接口的适配器

var OpenAIImages = &Adapter{
	ID: "openai-images", Auth: AuthBearer, Edit: true,
	Build: func(i GenInput) HTTPRequest {
		if len(i.Refs) > 0 {
			// 改图 / 参考图：/images/edits，multipart，图片放 image[]
			f := map[string]string{"model": i.Model, "prompt": i.Prompt, "n": "1"}
			if s := OpenAISizeFor(i.Aspect); s != "" {
				f["size"] = s
			}
			files := []MultipartFile{}
			for n, r := range i.Refs {
				ext := "png"
				if p := strings.SplitN(r.Mime, "/", 2); len(p) == 2 && p[1] != "" {
					ext = p[1]
				}
				files = append(files, MultipartFile{Field: "image[]", Name: "image-" + strconv.Itoa(n) + "." + ext, Mime: r.Mime, B64: r.B64})
			}
			return HTTPRequest{Method: "POST", URL: trimSlash(i.BaseURL) + "/images/edits", Multipart: &Multipart{Fields: f, Files: files}}
		}
		b := map[string]any{"model": i.Model, "prompt": i.Prompt, "n": 1}
		if s := OpenAISizeFor(i.Aspect); s != "" {
			b["size"] = s
		}
		return HTTPRequest{Method: "POST", URL: trimSlash(i.BaseURL) + "/images/generations", Body: b}
	},
	Parse: func(body any, _ GenInput) Parse {
		data := arr(obj(body)["data"])
		p := Parse{Kind: "images", Images: dataImages(data)}
		if len(data) > 0 {
			p.RevisedPrompt = str(data[0]["revised_prompt"])
		}
		return p
	},
}

// arkSupportsSequentialImageGeneration：方舟 sequential_image_generation 是否受该模型支持。
// 火山方舟文档写明仅 Seedream-4.0 支持配置该参数；BytePlus ModelArk 另列 Seedream-4.5 与 Seedream-5.0-lite。
// Seedream-5.5、Seedream-5.0-pro、Seedream-5.0-flash 不支持，带上该参数（即使值为 disabled）会返回 400。
// 模型 ID 大小写、点号、下划线和空格不统一，先归一成小写并用连字符分隔再判断。
// 接入点 ID（ep-...）和无法识别的名称视为能力未知，不发送该参数；该参数默认值就是 disabled，省略后仍只生成一张图。
func arkSupportsSequentialImageGeneration(model string) bool {
	m := strings.ToLower(strings.TrimSpace(model))
	m = strings.NewReplacer(".", "-", "_", "-", " ", "-").Replace(m)
	for _, family := range []string{"seedream-4-0", "seedream-4-5", "seedream-5-0-lite"} {
		if strings.Contains(m, family) {
			return true
		}
	}
	return false
}

var ArkImage = &Adapter{
	ID: "ark-image", Auth: AuthBearer, Edit: true,
	Build: func(i GenInput) HTTPRequest {
		b := map[string]any{
			"model": i.Model, "prompt": i.Prompt, "size": PixelSizeFor(i.Aspect, 2048, "x"),
			"response_format": "b64_json", "watermark": false,
		}
		if arkSupportsSequentialImageGeneration(i.Model) {
			b["sequential_image_generation"] = "disabled"
		}
		if len(i.Refs) > 0 {
			imgs := []any{}
			for _, r := range i.Refs {
				imgs = append(imgs, "data:"+r.Mime+";base64,"+r.B64)
			}
			b["image"] = imgs
		}
		return HTTPRequest{Method: "POST", URL: trimSlash(i.BaseURL) + "/images/generations", Body: b}
	},
	Parse: func(body any, _ GenInput) Parse {
		return Parse{Kind: "images", Images: dataImages(arr(obj(body)["data"]))}
	},
}

func modelPath(m string) string { return url.PathEscape(strings.TrimPrefix(m, "models/")) }

var Gemini = &Adapter{
	ID: "gemini", Auth: AuthGoog, Edit: true,
	Build: func(i GenInput) HTTPRequest {
		gc := map[string]any{"responseModalities": []any{"TEXT", "IMAGE"}}
		if i.Aspect != "auto" && i.Aspect != "" {
			gc["imageConfig"] = map[string]any{"aspectRatio": i.Aspect}
		}
		return HTTPRequest{Method: "POST", URL: trimSlash(i.BaseURL) + "/models/" + modelPath(i.Model) + ":generateContent",
			Body: map[string]any{
				"contents":         []any{map[string]any{"role": "user", "parts": geminiParts(i)}},
				"generationConfig": gc,
			}}
	},
	Parse: func(body any, _ GenInput) Parse {
		out := []Image{}
		for _, c := range arr(obj(body)["candidates"]) {
			for _, p := range arr(obj(c["content"])["parts"]) {
				d := obj(p["inlineData"])
				if d == nil {
					d = obj(p["inline_data"])
				}
				if s := str(d["data"]); s != "" {
					m := str(d["mimeType"])
					if m == "" {
						m = str(d["mime_type"])
					}
					out = append(out, Image{B64: s, Mime: m})
				}
			}
		}
		return Parse{Kind: "images", Images: out}
	},
}

var Imagen = &Adapter{
	ID: "imagen", Auth: AuthGoog,
	Build: func(i GenInput) HTTPRequest {
		params := map[string]any{"sampleCount": 1}
		if i.Aspect != "auto" && i.Aspect != "" {
			params["aspectRatio"] = i.Aspect
		}
		return HTTPRequest{Method: "POST", URL: trimSlash(i.BaseURL) + "/models/" + modelPath(i.Model) + ":predict",
			Body: map[string]any{"instances": []any{map[string]any{"prompt": i.Prompt}}, "parameters": params}}
	},
	Parse: func(body any, _ GenInput) Parse {
		out := []Image{}
		for _, p := range arr(obj(body)["predictions"]) {
			if b := str(p["bytesBase64Encoded"]); b != "" {
				out = append(out, Image{B64: b, Mime: str(p["mimeType"])})
			}
		}
		return Parse{Kind: "images", Images: out}
	},
}

var OpenRouterChatImage = &Adapter{
	ID: "openrouter-chat-image", Auth: AuthBearer, Edit: true,
	Build: func(i GenInput) HTTPRequest {
		var content any = i.Prompt
		if len(i.Refs) > 0 {
			parts := []any{map[string]any{"type": "text", "text": i.Prompt}}
			for _, r := range i.Refs {
				parts = append(parts, map[string]any{"type": "image_url", "image_url": map[string]any{"url": "data:" + r.Mime + ";base64," + r.B64}})
			}
			content = parts
		}
		b := map[string]any{"model": i.Model, "modalities": []any{"image", "text"},
			"messages": []any{map[string]any{"role": "user", "content": content}}}
		if i.Aspect != "auto" && i.Aspect != "" {
			b["image_config"] = map[string]any{"aspect_ratio": i.Aspect}
		}
		return HTTPRequest{Method: "POST", URL: trimSlash(i.BaseURL) + "/chat/completions", Body: b}
	},
	Parse: func(body any, _ GenInput) Parse {
		out := []Image{}
		for _, c := range arr(obj(body)["choices"]) {
			for _, im := range arr(obj(c["message"])["images"]) {
				if u := str(obj(im["image_url"])["url"]); u != "" {
					out = append(out, fromDataURL(u))
				}
			}
		}
		return Parse{Kind: "images", Images: out}
	},
}

var falSize = map[string]string{"1:1": "square_hd", "3:2": "landscape_4_3", "2:3": "portrait_4_3", "16:9": "landscape_16_9", "9:16": "portrait_16_9"}

var Fal = &Adapter{
	ID: "fal", Auth: AuthKey,
	Build: func(i GenInput) HTTPRequest {
		b := map[string]any{"prompt": i.Prompt, "num_images": 1, "sync_mode": true}
		if s := falSize[i.Aspect]; s != "" {
			b["image_size"] = s
		}
		return HTTPRequest{Method: "POST", URL: trimSlash(i.BaseURL) + "/" + strings.TrimLeft(i.Model, "/"), Body: b}
	},
	Parse: func(body any, _ GenInput) Parse {
		out := []Image{}
		for _, im := range arr(obj(body)["images"]) {
			if u := str(im["url"]); u != "" {
				img := fromDataURL(u)
				if ct := str(im["content_type"]); ct != "" {
					img.Mime = ct
				}
				out = append(out, img)
			}
		}
		return Parse{Kind: "images", Images: out}
	},
}

var dashSize = map[string]string{"1:1": "1024*1024", "3:2": "1440*960", "2:3": "960*1440", "16:9": "1280*720", "9:16": "720*1280"}

var (
	dashWanVerRe  = regexp.MustCompile(`(?i)^wanx?(\d+)(?:\.(\d+))?`)
	dashQwenImgRe = regexp.MustCompile(`(?i)^qwen-image-(\d+)`)
)

// dashscopeWanVersion：从 wan / wanx 模型名解析主次版本；认不出返回 ok=false。
func dashscopeWanVersion(model string) (major, minor int, ok bool) {
	b := strings.ToLower(strings.TrimSpace(model))
	b = b[strings.LastIndex(b, "/")+1:]
	m := dashWanVerRe.FindStringSubmatch(b)
	if m == nil {
		return 0, 0, false
	}
	major, _ = strconv.Atoi(m[1])
	if m[2] != "" {
		minor, _ = strconv.Atoi(m[2])
	}
	return major, minor, true
}

// dashscopeQwenImageMajor：qwen-image-2.x / qwen-image-3.0 → 主版本；无版本号的 qwen-image 返回 ok=false。
func dashscopeQwenImageMajor(model string) (major int, ok bool) {
	b := strings.ToLower(strings.TrimSpace(model))
	b = b[strings.LastIndex(b, "/")+1:]
	m := dashQwenImgRe.FindStringSubmatch(b)
	if m == nil {
		return 0, false
	}
	major, _ = strconv.Atoi(m[1])
	return major, true
}

// dashscopeUsesMultimodalImage：万相 / 千问生图是否走新版 multimodal-generation（messages）协议。
// 官方文档：wan2.6 及以上、qwen-image-2.x 及以上用新协议；wan2.5 及更早、无版本 qwen-image 仍用旧 text2image。
func dashscopeUsesMultimodalImage(model string) bool {
	if major, minor, ok := dashscopeWanVersion(model); ok {
		if major > 2 {
			return true
		}
		return major == 2 && minor >= 6
	}
	if major, ok := dashscopeQwenImageMajor(model); ok {
		return major >= 2
	}
	return false
}

// dashscopeWanVideoUsesResolution：wan2.7+ 视频用 resolution+ratio；更早用 size（官方文档）。
func dashscopeWanVideoUsesResolution(model string) bool {
	major, minor, ok := dashscopeWanVersion(model)
	if !ok {
		return false
	}
	if major > 2 {
		return true
	}
	return major == 2 && minor >= 7
}

// dashWan26T2ISize：wan2.6 文生图（及后续 wan*-t2i）的推荐尺寸。
// 官方：size 总像素须在 [1280*1280, 1440*1440] 之间，宽高比 [1:4, 4:1]；旧的 1024*1024 / 1280*720 等低于下限会 400。
var dashWan26T2ISize = map[string]string{
	"1:1": "1280*1280", "3:2": "1584*1056", "2:3": "1056*1584",
	"16:9": "1696*960", "9:16": "960*1696", "4:3": "1472*1104", "3:4": "1104*1472",
}

// dashscopeMultimodalSize：新协议生图按模型能力选尺寸；auto / 省略时不传 size（用模型默认）。
// - wan2.6+ 的文生图（wan*-t2i）：总像素 [1280*1280, 1440*1440]
// - wan2.6-image：编辑模式 [768*768, 2048*2048]，图文混排 [768*768, 1280*1280]
// - wan2.7-image / wan2.7-image-pro：[768*768, 2048*2048]（pro 文生图到 4096*4096）
// - qwen-image-2.x / 3.0：512*512 到 2048*2048
// 后三类都接受原来的 dashSize。
func dashscopeMultimodalSize(model string, aspect Aspect) string {
	b := strings.ToLower(strings.TrimSpace(model))
	b = b[strings.LastIndex(b, "/")+1:]
	if major, minor, ok := dashscopeWanVersion(b); ok && (major > 2 || (major == 2 && minor >= 6)) &&
		strings.Contains(b, "t2i") && !strings.Contains(b, "image") {
		return dashWan26T2ISize[aspect]
	}
	return dashSize[aspect]
}

func dashscopeMultimodalContent(i GenInput) []any {
	content := []any{}
	for _, r := range i.Refs {
		content = append(content, map[string]any{"image": "data:" + r.Mime + ";base64," + r.B64})
	}
	content = append(content, map[string]any{"text": i.Prompt})
	return content
}

func dashscopeParseMultimodalImages(body any) []Image {
	out := []Image{}
	for _, c := range arr(obj(obj(body)["output"])["choices"]) {
		for _, part := range arr(obj(c["message"])["content"]) {
			if u := str(part["image"]); u != "" {
				out = append(out, fromDataURL(u))
			}
		}
	}
	return out
}

func dashscopeParseAsyncImages(body any, i GenInput) Parse {
	out := obj(obj(body)["output"])
	status, id := str(out["task_status"]), str(out["task_id"])
	switch status {
	case "SUCCEEDED":
		imgs := []Image{}
		for _, r := range arr(out["results"]) {
			if u := str(r["url"]); u != "" {
				imgs = append(imgs, Image{URL: u})
			}
		}
		// 新异步 image-generation 也可能把图放在 choices 里
		if len(imgs) == 0 {
			imgs = dashscopeParseMultimodalImages(body)
		}
		return Parse{Kind: "images", Images: imgs}
	case "FAILED", "CANCELED", "UNKNOWN":
		msg := str(out["message"])
		if msg == "" {
			msg = status
		}
		return Parse{Kind: "failed", Message: msg}
	}
	if id != "" {
		return Parse{Kind: "poll", AfterMs: 2000,
			Next: &HTTPRequest{Method: "GET", URL: trimSlash(i.BaseURL) + "/api/v1/tasks/" + url.PathEscape(id)}}
	}
	return Parse{Kind: "images", Images: []Image{}}
}

// dashscopeWan26ImageTextOnly：wan2.6-image 且没有参考图。
// 官方：enable_interleave 默认 false 是图像编辑模式，必须给 1～4 张输入图；纯文生图要 enable_interleave=true。
// 同步接口在 enable_interleave=true 时只支持流式（X-DashScope-Sse + parameters.stream），异步接口不需要流式。
func dashscopeWan26ImageTextOnly(i GenInput) bool {
	b := strings.ToLower(strings.TrimSpace(i.Model))
	b = b[strings.LastIndex(b, "/")+1:]
	return b == "wan2.6-image" && len(i.Refs) == 0
}

// dashWan26ImageInterleaveSize：图文混排模式指定像素时总像素须在 [768*768, 1280*1280]，用官方推荐尺寸。
var dashWan26ImageInterleaveSize = map[string]string{
	"1:1": "1280*1280", "3:2": "1200*800", "2:3": "800*1200", "4:3": "1280*960", "3:4": "960*1280",
	"16:9": "1280*720", "9:16": "720*1280",
}

// dashscopeWan26ImageInterleaveAsync：wan2.6-image 纯文生图走异步 image-generation，
// enable_interleave=true、n=1（该模式下 n 必须为 1），不带 stream / SSE。
// 结果由 /api/v1/tasks/{task_id} 轮询，成功时图片在 output.choices[].message.content[].image。
func dashscopeWan26ImageInterleaveAsync(i GenInput) HTTPRequest {
	params := map[string]any{"n": 1, "enable_interleave": true}
	if s := dashWan26ImageInterleaveSize[i.Aspect]; s != "" {
		params["size"] = s
	}
	return HTTPRequest{Method: "POST", URL: trimSlash(i.BaseURL) + "/api/v1/services/aigc/image-generation/generation",
		Headers: map[string]string{"X-DashScope-Async": "enable"},
		Body: map[string]any{
			"model": i.Model,
			"input": map[string]any{
				"messages": []any{map[string]any{"role": "user", "content": dashscopeMultimodalContent(i)}},
			},
			"parameters": params,
		}}
}

// DashScope：旧版异步文生图（wan2.5 及更早、无版本号的 qwen-image）
var DashScope = &Adapter{
	ID: "dashscope-async", Auth: AuthBearer, TimeoutMs: 180_000,
	Build: func(i GenInput) HTTPRequest {
		params := map[string]any{"n": 1}
		if s := dashSize[i.Aspect]; s != "" {
			params["size"] = s
		}
		return HTTPRequest{Method: "POST", URL: trimSlash(i.BaseURL) + "/api/v1/services/aigc/text2image/image-synthesis",
			Headers: map[string]string{"X-DashScope-Async": "enable"},
			Body:    map[string]any{"model": i.Model, "input": map[string]any{"prompt": i.Prompt}, "parameters": params}}
	},
	Parse: dashscopeParseAsyncImages,
}

// DashScopeMultimodal：新版同步 multimodal-generation（wan2.6+、qwen-image-2.x+），支持参考图编辑
var DashScopeMultimodal = &Adapter{
	ID: "dashscope-multimodal", Auth: AuthBearer, Edit: true, TimeoutMs: 180_000,
	Build: func(i GenInput) HTTPRequest {
		if dashscopeWan26ImageTextOnly(i) {
			return dashscopeWan26ImageInterleaveAsync(i)
		}
		params := map[string]any{"n": 1}
		if s := dashscopeMultimodalSize(i.Model, i.Aspect); s != "" {
			params["size"] = s
		}
		return HTTPRequest{Method: "POST", URL: trimSlash(i.BaseURL) + "/api/v1/services/aigc/multimodal-generation/generation",
			Body: map[string]any{
				"model": i.Model,
				"input": map[string]any{
					"messages": []any{map[string]any{"role": "user", "content": dashscopeMultimodalContent(i)}},
				},
				"parameters": params,
			}}
	},
	Parse: func(body any, i GenInput) Parse {
		imgs := dashscopeParseMultimodalImages(body)
		if len(imgs) == 0 {
			// 偶发异步包装（含仅返回 task_status=FAILED 而无 task_id 的错误响应）
			out := obj(obj(body)["output"])
			if str(out["task_id"]) != "" || str(out["task_status"]) != "" {
				return dashscopeParseAsyncImages(body, i)
			}
		}
		return Parse{Kind: "images", Images: imgs}
	},
}

// geminiParts：参考图作为 inline_data 放在文字前面
func geminiParts(i GenInput) []any {
	parts := []any{}
	for _, r := range i.Refs {
		parts = append(parts, map[string]any{"inline_data": map[string]any{"mime_type": r.Mime, "data": r.B64}})
	}
	return append(parts, map[string]any{"text": i.Prompt})
}

// Adapters：注册表（id → 适配器）
var Adapters = map[string]*Adapter{}

func init() {
	for _, a := range []*Adapter{OpenAIImages, ArkImage, Gemini, Imagen, OpenRouterChatImage, Fal, DashScope, DashScopeMultimodal} {
		Adapters[a.ID] = a
	}
}
