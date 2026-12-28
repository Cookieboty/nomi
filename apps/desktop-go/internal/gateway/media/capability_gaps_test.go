package media

import "testing"

func mmSize(model string, aspect Aspect) (string, bool) {
	b := DashScopeMultimodal.Build(GenInput{BaseURL: "https://dashscope.aliyuncs.com", Model: model, Prompt: "cat", Aspect: aspect})
	s, ok := obj(b.Body["parameters"])["size"].(string)
	return s, ok
}

func TestDashScopeMultimodalSizeFollowsModelCapability(t *testing.T) {
	// wan2.6 文生图：总像素 [1280*1280, 1440*1440]，用官方推荐尺寸
	want := map[Aspect]string{"1:1": "1280*1280", "16:9": "1696*960", "9:16": "960*1696", "3:2": "1584*1056", "2:3": "1056*1584"}
	for _, model := range []string{"wan2.6-t2i", "wan2.7-t2i"} {
		for aspect, w := range want {
			if s, ok := mmSize(model, aspect); !ok || s != w {
				t.Errorf("%s %s: got %q, want %q", model, aspect, s, w)
			}
		}
	}
	// wan2.7-image(-pro) / qwen-image-2.x / 3.0 接受原来的尺寸
	for _, model := range []string{"wan2.7-image", "wan2.7-image-pro", "qwen-image-2.0", "qwen-image-3.0"} {
		for aspect, w := range dashSize {
			if s, ok := mmSize(model, aspect); !ok || s != w {
				t.Errorf("%s %s: got %q, want %q", model, aspect, s, w)
			}
		}
	}
	// wan2.6-image 带参考图（编辑模式）仍用原来的尺寸；纯文生图（图文混排）用官方推荐尺寸
	ref := []Ref{{Mime: "image/png", B64: "PNG"}}
	for aspect, w := range dashSize {
		b := DashScopeMultimodal.Build(GenInput{BaseURL: "https://dashscope.aliyuncs.com", Model: "wan2.6-image", Prompt: "edit", Aspect: aspect, Refs: ref})
		if s := str(obj(b.Body["parameters"])["size"]); s != w {
			t.Errorf("wan2.6-image edit %s: got %q, want %q", aspect, s, w)
		}
		if s, ok := mmSize("wan2.6-image", aspect); !ok || s != dashWan26ImageInterleaveSize[aspect] {
			t.Errorf("wan2.6-image t2i %s: got %q, want %q", aspect, s, dashWan26ImageInterleaveSize[aspect])
		}
	}
	// auto / 省略：不传 size
	for _, model := range []string{"wan2.6-t2i", "qwen-image-2.0"} {
		for _, aspect := range []Aspect{"auto", ""} {
			if s, ok := mmSize(model, aspect); ok {
				t.Errorf("%s %q should omit size, got %q", model, aspect, s)
			}
		}
	}
	// 旧 text2image 尺寸不变
	b := DashScope.Build(GenInput{BaseURL: "https://dashscope.aliyuncs.com", Model: "wan2.5-t2i-preview", Prompt: "cat", Aspect: "16:9"})
	if s := str(obj(b.Body["parameters"])["size"]); s != "1280*720" {
		t.Errorf("legacy size changed: %q", s)
	}
}

func TestVideoDurationFollowsModelCapability(t *testing.T) {
	arkDur := func(model string, d int) any {
		return ArkVideo.Build(GenInput{BaseURL: "https://ark.cn-beijing.volces.com/api/v3", Model: model, Prompt: "cat", DurationSec: d}).Body["duration"]
	}
	cases := []struct {
		model string
		in    int
		want  int
	}{
		{"doubao-seedance-2-5-260601", 2, 4},
		{"doubao-seedance-2-5-260601", 30, 30},
		{"doubao-seedance-2-6", 45, 30},
		{"doubao-seedance-2-6", 0, 5},
		{"doubao-seedance-2-0-260128", 30, 15},
		{"doubao-seedance-2-0-260128", 3, 4},
		{"doubao-seedance-1-5-pro-251215", 2, 4},
		{"doubao-seedance-1-5-pro-251215", 20, 12},
		{"seedance-1.0", 2, 2},
		{"doubao-seedance-1-0-pro-250528", 15, 12},
	}
	for _, c := range cases {
		if got := arkDur(c.model, c.in); got != c.want {
			t.Errorf("%s duration %d: got %v, want %d", c.model, c.in, got, c.want)
		}
	}

	wanDur := func(model string, d int) (any, bool) {
		p := obj(DashScopeVideo.Build(GenInput{BaseURL: "https://dashscope.aliyuncs.com", Model: model, Prompt: "cat", DurationSec: d}).Body["parameters"])
		v, ok := p["duration"]
		return v, ok
	}
	for _, c := range []struct {
		model string
		in    int
		want  int
	}{
		{"wan2.7-t2v", 30, 15},
		{"wan2.6-t2v", 30, 15},
		{"wan2.6-t2v", 8, 8},
		{"wan2.5-t2v-preview", 3, 5},
		{"wan2.5-t2v-preview", 9, 10},
		{"wan2.7-t2v", 0, 5},
	} {
		if got, ok := wanDur(c.model, c.in); !ok || got != c.want {
			t.Errorf("%s duration %d: got %v, want %d", c.model, c.in, got, c.want)
		}
	}
	if _, ok := wanDur("wan2.2-t2v-plus", 10); ok {
		t.Error("wan2.2 duration is fixed at 5s; should not send duration")
	}
}

func TestDashScopeImageToVideoUsesReferenceImage(t *testing.T) {
	ref := []Ref{{Mime: "image/png", B64: "PNG"}}
	old := DashScopeVideo.Build(GenInput{BaseURL: "https://dashscope.aliyuncs.com", Model: "wan2.6-i2v", Prompt: "move", Aspect: "16:9", Refs: ref})
	in := obj(old.Body["input"])
	if str(in["img_url"]) != "data:image/png;base64,PNG" {
		t.Fatalf("wan2.6-i2v should send img_url: %v", in)
	}
	if _, ok := in["media"]; ok {
		t.Fatal("wan2.6-i2v should not send media")
	}
	if str(obj(old.Body["parameters"])["resolution"]) != "720P" {
		t.Fatalf("i2v uses resolution: %v", old.Body["parameters"])
	}
	newer := DashScopeVideo.Build(GenInput{BaseURL: "https://dashscope.aliyuncs.com", Model: "wan2.7-i2v", Prompt: "move", Refs: ref})
	m := arr(obj(newer.Body["input"])["media"])
	if len(m) != 1 || str(m[0]["type"]) != "first_frame" || str(m[0]["url"]) != "data:image/png;base64,PNG" {
		t.Fatalf("wan2.7-i2v should send media first_frame: %v", newer.Body["input"])
	}
	if _, ok := obj(newer.Body["parameters"])["ratio"]; ok {
		t.Fatal("i2v aspect follows the first frame; should not send ratio")
	}
	// 文生视频不带图时请求不变
	t2v := obj(DashScopeVideo.Build(GenInput{BaseURL: "https://dashscope.aliyuncs.com", Model: "wan2.6-t2v", Prompt: "move"}).Body["input"])
	if _, ok := t2v["img_url"]; ok {
		t.Fatal("t2v should not send img_url")
	}
	for _, id := range []string{"wan2.6-i2v", "wan2.6-i2v-flash", "wan2.5-i2v-preview", "wan2.7-i2v-2026-04-25"} {
		if !DashScopeVideoNeedsImage(id) {
			t.Errorf("%s should require an image", id)
		}
	}
	for _, id := range []string{"wan2.6-t2v", "wan2.7-t2v"} {
		if DashScopeVideoNeedsImage(id) {
			t.Errorf("%s should not require an image", id)
		}
	}
	ark := arr(ArkVideo.Build(GenInput{BaseURL: "x", Model: "doubao-seedance-2-0", Prompt: "move", Refs: ref}).Body["content"])
	if len(ark) != 2 || str(ark[1]["role"]) != "first_frame" {
		t.Fatalf("seedance reference image should be first_frame: %v", ark)
	}
}
