package bootstrap

import (
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	"slices"
	"testing"
)

func TestBotToolListKeepsPersonalGrantsOptIn(t *testing.T) {
	a := bootstrapApp{toolRegistry: tools.NewInMemory()}
	all := []string{"fs_read", "kb_search", "memory_search", "browser_open", "reminder_list"}
	for _, name := range all {
		a.toolRegistry.Register(tools.Definition{Name: name})
	}
	for _, test := range []struct {
		grants []string
		manual bool
		want   []string
	}{
		{nil, true, all[:1]}, {nil, false, all[:1]}, {[]string{}, true, []string{}}, {all, false, all[:1]}, {all, true, all}, {all[1:], false, []string{}},
	} {
		if got := a.botTools(test.grants, test.manual); got == nil || !slices.Equal(got, test.want) {
			t.Fatalf("%+v: %v", test, got)
		}
	}
}
