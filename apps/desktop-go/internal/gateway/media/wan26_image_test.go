package media

import "testing"

func TestWan26ImageTextOnlyUsesAsyncInterleave(t *testing.T) {
	i := GenInput{BaseURL: "https://dashscope.aliyuncs.com", Model: "wan2.6-image", Prompt: "a cat", Aspect: "16:9"}
	r := DashScopeMultimodal.Build(i)
	if r.URL != "https://dashscope.aliyuncs.com/api/v1/services/aigc/image-generation/generation" {
		t.Fatalf("url %s", r.URL)
	}
	if r.Headers["X-DashScope-Async"] != "enable" || r.Headers["X-DashScope-Sse"] != "" {
		t.Fatalf("headers %v", r.Headers)
	}
	p := obj(r.Body["parameters"])
	if p["enable_interleave"] != true || p["n"] != 1 {
		t.Fatalf("params %v", p)
	}
	if _, ok := p["stream"]; ok {
		t.Fatalf("async must not set stream: %v", p)
	}
	if p["size"] != "1280*720" {
		t.Fatalf("size %v", p["size"])
	}
	content := arr(arr(obj(r.Body["input"])["messages"])[0]["content"])
	if len(content) != 1 || str(content[0]["text"]) != "a cat" {
		t.Fatalf("content %v", content)
	}
	// 大小写 / 带前缀的模型名
	if !dashscopeWan26ImageTextOnly(GenInput{Model: " Wan2.6-Image "}) {
		t.Fatal("case-insensitive match")
	}

	// 创建任务 → 轮询
	created := DashScopeMultimodal.Parse(map[string]any{"output": map[string]any{"task_status": "PENDING", "task_id": "t1"}}, i)
	if created.Kind != "poll" || created.Next == nil || created.Next.URL != "https://dashscope.aliyuncs.com/api/v1/tasks/t1" {
		t.Fatalf("created %+v", created)
	}
	running := DashScopeMultimodal.Parse(map[string]any{"output": map[string]any{"task_status": "RUNNING", "task_id": "t1"}}, i)
	if running.Kind != "poll" {
		t.Fatalf("running %+v", running)
	}
	done := DashScopeMultimodal.Parse(map[string]any{"output": map[string]any{
		"task_status": "SUCCEEDED", "task_id": "t1", "finished": true,
		"choices": []any{
			map[string]any{"finish_reason": "stop", "message": map[string]any{"role": "assistant", "content": []any{
				map[string]any{"type": "text", "text": "一只猫"},
				map[string]any{"type": "image", "image": "https://example.com/a.png"},
			}}},
		},
	}}, i)
	if done.Kind != "images" || len(done.Images) != 1 || done.Images[0].URL != "https://example.com/a.png" {
		t.Fatalf("done %+v", done)
	}
	failed := DashScopeMultimodal.Parse(map[string]any{"output": map[string]any{"task_status": "FAILED", "task_id": "t1", "message": "bad"}}, i)
	if failed.Kind != "failed" {
		t.Fatalf("failed %+v", failed)
	}
	failedNoID := DashScopeMultimodal.Parse(map[string]any{"output": map[string]any{"task_status": "FAILED", "message": "bad"}}, i)
	if failedNoID.Kind != "failed" || failedNoID.Message != "bad" {
		t.Fatalf("failed without task_id %+v", failedNoID)
	}
}

func TestWan26ImageWithRefsKeepsEditMode(t *testing.T) {
	for _, refs := range [][]Ref{
		{{Mime: "image/png", B64: "PNG"}},
		{{Mime: "image/png", B64: "A"}, {Mime: "image/png", B64: "B"}},
	} {
		r := DashScopeMultimodal.Build(GenInput{BaseURL: "https://dashscope.aliyuncs.com", Model: "wan2.6-image", Prompt: "edit", Refs: refs})
		if r.URL != "https://dashscope.aliyuncs.com/api/v1/services/aigc/multimodal-generation/generation" {
			t.Fatalf("url %s", r.URL)
		}
		if r.Headers["X-DashScope-Async"] != "" {
			t.Fatalf("edit should stay sync: %v", r.Headers)
		}
		if v, ok := obj(r.Body["parameters"])["enable_interleave"]; ok && v != false {
			t.Fatalf("edit must not enable interleave: %v", v)
		}
	}
}

func TestOtherDashScopeImageModelsUnchangedByWan26Image(t *testing.T) {
	for _, model := range []string{"wan2.6-t2i", "wan2.7-image", "wan2.7-image-pro", "qwen-image-2.0", "qwen-image-3.0"} {
		r := DashScopeMultimodal.Build(GenInput{BaseURL: "https://dashscope.aliyuncs.com", Model: model, Prompt: "cat"})
		if r.URL != "https://dashscope.aliyuncs.com/api/v1/services/aigc/multimodal-generation/generation" || r.Headers["X-DashScope-Async"] != "" {
			t.Errorf("%s changed: %s %v", model, r.URL, r.Headers)
		}
		if _, ok := obj(r.Body["parameters"])["enable_interleave"]; ok {
			t.Errorf("%s got enable_interleave", model)
		}
	}
	r := DashScope.Build(GenInput{BaseURL: "https://dashscope.aliyuncs.com", Model: "wan2.5-t2i-preview", Prompt: "cat"})
	if r.URL != "https://dashscope.aliyuncs.com/api/v1/services/aigc/text2image/image-synthesis" {
		t.Errorf("legacy changed: %s", r.URL)
	}
}
