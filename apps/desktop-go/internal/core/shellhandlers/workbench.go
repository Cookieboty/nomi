package shellhandlers

import (
	"context"
	"errors"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract/gen"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/workbench"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/i18n"
)

var noPickedMedia gen.WorkbenchPickMediaOutputT

func workbenchError(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, workbench.ErrUnsupportedMedia), errors.Is(err, workbench.ErrMediaTooLarge):
		return &contract.Error{Code: "BAD_INPUT", Message: err.Error()}
	default:
		return err
	}
}

func installWorkbench(r *contract.Router, svc *workbench.Service, dlg ThemeDialogs) {
	contract.CallTyped(r, gen.ProcWorkbenchGet, func(context.Context, contract.Caller, gen.WorkbenchGetInputT) (gen.WorkbenchGetOutputT, error) {
		return contract.Transcode[gen.WorkbenchGetOutputT](svc.Get())
	})

	contract.CallTyped(r, gen.ProcWorkbenchSetSafeMode, func(_ context.Context, _ contract.Caller, in gen.WorkbenchSetSafeModeInputT) (gen.WorkbenchSetSafeModeOutputT, error) {
		st, err := svc.SetSafeMode(in.Enabled)
		if err != nil {
			return gen.WorkbenchSetSafeModeOutputT{}, err
		}
		return contract.Transcode[gen.WorkbenchSetSafeModeOutputT](st)
	})

	contract.CallTyped(r, gen.ProcWorkbenchSaveCssSnippet, func(_ context.Context, _ contract.Caller, in gen.WorkbenchSaveCssSnippetInputT) (gen.WorkbenchSaveCssSnippetOutputT, error) {
		snip, err := contract.Transcode[workbench.CssSnippet](in)
		if err != nil {
			return gen.WorkbenchSaveCssSnippetOutputT{}, &contract.Error{Code: "BAD_INPUT", Message: err.Error()}
		}
		st, err := svc.SaveCssSnippet(snip)
		if err != nil {
			return gen.WorkbenchSaveCssSnippetOutputT{}, err
		}
		return contract.Transcode[gen.WorkbenchSaveCssSnippetOutputT](st)
	})

	contract.CallTyped(r, gen.ProcWorkbenchDeleteCssSnippet, func(_ context.Context, _ contract.Caller, in gen.WorkbenchDeleteCssSnippetInputT) (gen.WorkbenchDeleteCssSnippetOutputT, error) {
		st, err := svc.DeleteCssSnippet(in.Id)
		if err != nil {
			return gen.WorkbenchDeleteCssSnippetOutputT{}, err
		}
		return contract.Transcode[gen.WorkbenchDeleteCssSnippetOutputT](st)
	})

	contract.CallTyped(r, gen.ProcWorkbenchSetBackground, func(_ context.Context, _ contract.Caller, in gen.WorkbenchSetBackgroundInputT) (gen.WorkbenchSetBackgroundOutputT, error) {
		bg, err := contract.Transcode[workbench.BackgroundState](in)
		if err != nil {
			return gen.WorkbenchSetBackgroundOutputT{}, &contract.Error{Code: "BAD_INPUT", Message: err.Error()}
		}
		st, err := svc.SetBackground(bg)
		if err != nil {
			return gen.WorkbenchSetBackgroundOutputT{}, err
		}
		return contract.Transcode[gen.WorkbenchSetBackgroundOutputT](st)
	})

	contract.CallTyped(r, gen.ProcWorkbenchPickMedia, func(_ context.Context, _ contract.Caller, in gen.WorkbenchPickMediaInputT) (gen.WorkbenchPickMediaOutputT, error) {
		if dlg.PickFile == nil {
			return nil, &contract.Error{Code: "UNAVAILABLE", Message: "no file dialog"}
		}
		exts := []string{"png", "jpg", "jpeg", "webp", "gif", "avif", "svg", "mp4", "webm"}
		if in.Kind != nil {
			switch *in.Kind {
			case "image":
				exts = []string{"png", "jpg", "jpeg", "webp", "gif", "avif", "svg"}
			case "video":
				exts = []string{"mp4", "webm"}
			case "font":
				exts = []string{"woff2", "woff", "ttf", "otf"}
			}
		}
		path, err := dlg.PickFile(
			i18n.T("ui.chat-settings.workbench-pick-media"),
			i18n.T("ui.chat-settings.workbench-media-files"),
			exts,
		)
		if err != nil || path == "" {
			return noPickedMedia, err
		}
		asset, err := svc.ImportMediaFile(path)
		if err != nil {
			return nil, workbenchError(err)
		}
		return contract.Transcode[gen.WorkbenchPickMediaOutputT](asset)
	})

	contract.CallTyped(r, gen.ProcWorkbenchSetLayout, func(_ context.Context, _ contract.Caller, in gen.WorkbenchSetLayoutInputT) (gen.WorkbenchSetLayoutOutputT, error) {
		layout, err := contract.Transcode[workbench.LayoutState](in)
		if err != nil {
			return gen.WorkbenchSetLayoutOutputT{}, &contract.Error{Code: "BAD_INPUT", Message: err.Error()}
		}
		st, err := svc.SetLayout(layout)
		if err != nil {
			return gen.WorkbenchSetLayoutOutputT{}, err
		}
		return contract.Transcode[gen.WorkbenchSetLayoutOutputT](st)
	})

	contract.CallTyped(r, gen.ProcWorkbenchSaveLayoutPreset, func(_ context.Context, _ contract.Caller, in gen.WorkbenchSaveLayoutPresetInputT) (gen.WorkbenchSaveLayoutPresetOutputT, error) {
		preset, err := contract.Transcode[workbench.LayoutPreset](in)
		if err != nil {
			return gen.WorkbenchSaveLayoutPresetOutputT{}, &contract.Error{Code: "BAD_INPUT", Message: err.Error()}
		}
		st, err := svc.SaveLayoutPreset(preset)
		if err != nil {
			return gen.WorkbenchSaveLayoutPresetOutputT{}, err
		}
		return contract.Transcode[gen.WorkbenchSaveLayoutPresetOutputT](st)
	})

	contract.CallTyped(r, gen.ProcWorkbenchDeleteLayoutPreset, func(_ context.Context, _ contract.Caller, in gen.WorkbenchDeleteLayoutPresetInputT) (gen.WorkbenchDeleteLayoutPresetOutputT, error) {
		st, err := svc.DeleteLayoutPreset(in.Id)
		if err != nil {
			return gen.WorkbenchDeleteLayoutPresetOutputT{}, err
		}
		return contract.Transcode[gen.WorkbenchDeleteLayoutPresetOutputT](st)
	})

	contract.CallTyped(r, gen.ProcWorkbenchReset, func(context.Context, contract.Caller, gen.WorkbenchResetInputT) (gen.WorkbenchResetOutputT, error) {
		st, err := svc.Reset()
		if err != nil {
			return gen.WorkbenchResetOutputT{}, err
		}
		return contract.Transcode[gen.WorkbenchResetOutputT](st)
	})
}
