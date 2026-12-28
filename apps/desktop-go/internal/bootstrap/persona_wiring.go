package bootstrap

import (
	"fmt"
	"log"
	"os"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/chatbg"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/companion/character"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/companion/charcontract"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/companion/persona"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/i18n"
)

// newPersona：当前包 → 内置包 → 中性兜底；换包 / 换语言时有变化才发 persona.changed
func newPersona(cs *character.Service, router *contract.Router) *persona.Service {
	act := func(p *character.Pack) *persona.ActivePack {
		if p == nil {
			return nil
		}
		return &persona.ActivePack{Root: p.Root, Manifest: p.ManifestObj}
	}
	svc, err := persona.New([]persona.Source{
		persona.PackSource("", func() *persona.ActivePack { return act(cs.Resolved()) }, nil),
		persona.PackSource("builtin-pack", func() *persona.ActivePack { return act(cs.Builtin()) }, nil),
		persona.NeutralSource(),
	}, i18n.Locale)
	if err != nil {
		log.Fatal(err)
	}
	cs.OnChange(func() { svc.Reload() })
	svc.OnChange(func(p persona.Persona) { router.Emit("persona.changed", p) })
	p := svc.Get()
	log.Printf("persona: %s (%s)", p.CharacterID, p.DisplayName)
	return svc
}

func assetsDir() string        { return chatbg.AssetsDir() }
func chatBgPresetFile() string { return chatbg.PresetFile() }

// newCharacterService：角色包解析抛出的 TypeError → 启动失败并 exit(1)
func newCharacterService(userData, resources, builtin string) (cs *character.Service) {
	defer func() {
		if r := recover(); r != nil {
			if t, ok := r.(charcontract.JSThrow); ok {
				fmt.Fprintln(os.Stderr, "❌ 应用启动失败:", "TypeError: "+t.Message)
				os.Exit(1)
			}
			panic(r)
		}
	}()
	return character.NewService(userData, resources, builtin)
}
