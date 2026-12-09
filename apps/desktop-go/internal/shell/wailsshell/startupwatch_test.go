package wailsshell

import (
	"strings"
	"testing"
)

func TestStartupProbeVerdict(t *testing.T) {
	cases := []struct {
		name     string
		state    string
		answered bool
		reloads  int
		want     startupProbeVerdict
	}{
		// 页面活着：任何回话都说明 JS 线程还在跑，只有「开屏还在」才需要动手
		{"alive and splash gone", splashProbeGone, true, 0, startupProbeOK},
		{"alive but splash stuck", splashProbeStuck, true, 0, startupProbeHideSplash},
		{"alive after reloads, splash gone", splashProbeGone, true, 2, startupProbeOK},
		{"alive after reloads but splash stuck", splashProbeStuck, true, 2, startupProbeHideSplash},
		// 没回话：JS 线程停摆，重载；次数用尽就放弃（不能无限刷渲染进程）
		{"silent first time", "", false, 0, startupProbeReload},
		{"silent with one reload spent", "", false, 1, startupProbeReload},
		{"silent with budget exhausted", "", false, splashProbeAttempts, startupProbeGiveUp},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := startupProbeVerdictFor(c.state, c.answered, c.reloads); got != c.want {
				t.Fatalf("startupProbeVerdictFor(%q, %v, %d) = %v, want %v", c.state, c.answered, c.reloads, got, c.want)
			}
		})
	}
}

// 探针要把两种结果都报出来，并且只读页面状态（查节点 + postMessage）
func TestSplashProbeScriptReportsSplashState(t *testing.T) {
	for _, want := range []string{"[data-nomi-splash]", splashProbePrefix, splashProbeStuck, splashProbeGone} {
		if !strings.Contains(splashProbeScript, want) {
			t.Fatalf("splashProbeScript missing %q:\n%s", want, splashProbeScript)
		}
	}
	// 藏开屏必须是「隐藏」而不是摘节点：React 之后还要卸载它
	if !strings.Contains(splashHideScript, "display") || strings.Contains(splashHideScript, "removeChild") {
		t.Fatalf("splashHideScript should hide, not remove:\n%s", splashHideScript)
	}
}
