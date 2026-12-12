package harness

import (
	"reflect"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/cliplugins/builtin"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli"
)

func TestLatestCliProtocolUpgrades(t *testing.T) {
	// 1. dsh upgraded to native ACP with exec fallback & disabled elicitation
	if !builtin.UsesAcp("dsh") {
		t.Fatal("dsh should use ACP transport")
	}
	if fb := builtin.FallbackTransport("dsh"); fb != "exec" {
		t.Fatalf("dsh FallbackTransport = %q, want exec", fb)
	}
	if args := builtin.AcpArgs("dsh"); !reflect.DeepEqual(args, []string{"--profile", "acp"}) {
		t.Fatalf("dsh AcpArgs = %v, want [--profile acp]", args)
	}
	if cap := builtin.Acp("dsh"); cap == nil || !cap.DisableElicitation {
		t.Fatalf("dsh must set DisableElicitation=true, got %+v", cap)
	}

	// 2. antigravity supports multi-dir --add-dir on ACP
	if args := cli.AcpExtraArgs("antigravity", []string{"/p1", "/p2"}); !reflect.DeepEqual(args, []string{"--add-dir", "/p1", "--add-dir", "/p2"}) {
		t.Fatalf("antigravity AcpExtraArgs = %v", args)
	}

	// 3. kimi & minimax expose SlashDiscovery while keeping Acp == nil
	for _, id := range []string{"kimi", "minimax"} {
		impl := builtin.Impl(id)
		if impl == nil || impl.Slash == nil {
			t.Fatalf("%s should expose SlashDiscoveryCapability", id)
		}
		if impl.Acp != nil {
			t.Fatalf("%s must keep Acp == nil", id)
		}
	}
}
