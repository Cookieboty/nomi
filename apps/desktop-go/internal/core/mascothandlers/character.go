package mascothandlers

import (
	"context"
	"errors"
	"os"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract/gen"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/companion/character"
)

func installCharacterHandlers(r *contract.Router, d Deps) {
	contract.CallTyped(r, gen.ProcCharacterGetActivePack, func(context.Context, contract.Caller, gen.CharacterGetActivePackInputT) (gen.CharacterGetActivePackOutputT, error) {
		return contract.Transcode[gen.CharacterGetActivePackOutputT](d.Character.Active())
	})
	contract.CallTyped(r, gen.ProcCharacterList, func(context.Context, contract.Caller, gen.CharacterListInputT) (gen.CharacterListOutputT, error) {
		return contract.Transcode[gen.CharacterListOutputT](d.Character.List())
	})
	contract.CallTyped(r, gen.ProcCharacterSelect, func(_ context.Context, _ contract.Caller, in gen.CharacterSelectInputT) (gen.CharacterSelectOutputT, error) {
		uid := ""
		if in.Uid != nil {
			uid = *in.Uid
		}
		snap, err := d.Character.SelectActive(uid)
		if err != nil {
			if errors.Is(err, character.ErrNotInstalled) {
				return gen.CharacterSelectOutputT{}, &contract.Error{Code: "CHARACTER_NOT_INSTALLED", Message: err.Error()}
			}
			return gen.CharacterSelectOutputT{}, err
		}
		return contract.Transcode[gen.CharacterSelectOutputT](snap)
	})
	contract.CallTyped(r, gen.ProcCharacterExportTemplate, func(_ context.Context, _ contract.Caller, in gen.CharacterExportTemplateInputT) (gen.CharacterExportTemplateOutputT, error) {
		if d.SaveFile == nil {
			return nil, &contract.Error{Code: "UNAVAILABLE", Message: "no save dialog"}
		}
		data, defaultName, err := character.BuildTemplateZip(in.Mode)
		if err != nil {
			return nil, bad(err)
		}
		title := "Export character starter template"
		if d.T != nil {
			if translated := d.T("ui.chat-settings.character-template-export-title"); translated != "" && translated != "ui.chat-settings.character-template-export-title" {
				title = translated
			}
		}
		path, err := d.SaveFile(title, defaultName, "Zip Archive", []string{"zip"})
		if err != nil || path == "" {
			return nil, err
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			return nil, err
		}
		return &path, nil
	})
	// 远程 .riv 下载链路已随自包含 .nomiplugin 角色插件下线；保留轻量兼容过程避免破坏既有契约调用方。
	idleAssets := func() gen.CharacterAssetsOutputT {
		var packID *string
		if p := d.Character.Resolved(); p != nil {
			id := p.Manifest.ID
			packID = &id
		}
		return gen.CharacterAssetsOutput{PackId: packID, Remote: false, Status: "idle"}
	}
	contract.CallTyped(r, gen.ProcCharacterAssets, func(context.Context, contract.Caller, gen.CharacterAssetsInputT) (gen.CharacterAssetsOutputT, error) {
		return idleAssets(), nil
	})
	contract.CallTyped(r, gen.ProcCharacterEnsureAssets, func(context.Context, contract.Caller, gen.CharacterEnsureAssetsInputT) (gen.CharacterEnsureAssetsOutputT, error) {
		return gen.CharacterEnsureAssetsOutputT(idleAssets()), nil
	})
}
