package server

// 压缩、记忆召回、标题补全这些后台请求与主对话共用 client=nomi，
// 界面靠 RetryEvent.Scope 区分：只有 turn 才是「这一轮在重试」。
// 这里固定序列化形状（scope / reqId 能带出去、空 reqId 不占位）。

import (
	"encoding/json"
	"testing"
)

func TestRetryEventCarriesScopeAndTurn(t *testing.T) {
	b, err := json.Marshal(RetryEvent{
		Client:   "nomi",
		Provider: "XY Mass",
		Previous: "XY Mass",
		Status:   502,
		Attempt:  2,
		WaitMs:   1000,
		Scope:    "helper",
		ReqID:    "req_mxd2m3n8_qfrdfk",
	})
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if got["scope"] != "helper" {
		t.Fatalf("scope = %v, want helper (%s)", got["scope"], b)
	}
	if got["reqId"] != "req_mxd2m3n8_qfrdfk" {
		t.Fatalf("reqId = %v (%s)", got["reqId"], b)
	}
}

func TestRetryEventOmitsEmptyScopeAndTurn(t *testing.T) {
	b, err := json.Marshal(RetryEvent{Client: "claude", Provider: "P", Previous: "P", Attempt: 1})
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	// 老客户端不认识这两个字段，缺省时不应出现（omitempty 保持向后兼容）
	if _, ok := got["scope"]; ok {
		t.Fatalf("empty scope should be omitted: %s", b)
	}
	if _, ok := got["reqId"]; ok {
		t.Fatalf("empty reqId should be omitted: %s", b)
	}
}
