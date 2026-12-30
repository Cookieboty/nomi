package shellhandlers

import (
	"context"
	"encoding/json"
	"errors"
	"os"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract/gen"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/plugins"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/theme"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/workbench"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/i18n"
)

var (
	noBundlePath gen.PluginsExportBundleOutputT
)

func pluginError(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, plugins.ErrMarketplaceRequired):
		return &contract.Error{Code: "FORBIDDEN", Message: err.Error()}
	case errors.Is(err, plugins.ErrPermissionRequired):
		return &contract.Error{Code: "PERMISSION_REQUIRED", Message: err.Error()}
	case errors.Is(err, plugins.ErrInvalid),
		errors.Is(err, plugins.ErrTooLarge),
		errors.Is(err, plugins.ErrInvalidKVKey),
		errors.Is(err, plugins.ErrKVQuotaExceeded),
		errors.Is(err, plugins.ErrInvalidMarketplace),
		errors.Is(err, plugins.ErrMarketplaceBlocked),
		errors.Is(err, plugins.ErrChecksumMismatch),
		errors.Is(err, plugins.ErrChecksumRequired):
		return &contract.Error{Code: "BAD_INPUT", Message: err.Error()}
	case errors.Is(err, plugins.ErrNotFound):
		return &contract.Error{Code: "NOT_FOUND", Message: err.Error()}
	default:
		return err
	}
}

func installPlugins(
	r *contract.Router,
	svc *plugins.Service,
	wb *workbench.Service,
	th *theme.Service,
	dlg ThemeDialogs,
) {
	if svc != nil && svc.Bridge() != nil {
		svc.Bridge().SetRequireRegisteredMount(true)
	}
	if svc != nil {
		svc.SetCatalogChangeHook(func(cat plugins.MarketplaceCatalogResult) {
			if out, err := contract.Transcode[gen.PluginsMarketplaceCatalogOutputT](cat); err == nil {
				out.Entries = contract.NonNilSlice(out.Entries)
				out.Sources = contract.NonNilSlice(out.Sources)
				r.Emit("plugins.marketplaceCatalogChanged", out)
			}
		})
	}
	contract.CallTyped(r, gen.ProcPluginsList, func(context.Context, contract.Caller, gen.PluginsListInputT) (gen.PluginsListOutputT, error) {
		out, err := contract.Transcode[gen.PluginsListOutputT](svc.List())
		if err != nil {
			return nil, err
		}
		return contract.NonNilSlice(out), nil
	})

	contract.CallTyped(r, gen.ProcPluginsGrant, func(_ context.Context, _ contract.Caller, in gen.PluginsGrantInputT) (gen.PluginsGrantOutputT, error) {
		p, err := svc.Grant(in.Id, in.Permissions)
		if err != nil {
			return gen.PluginsGrantOutputT{}, pluginError(err)
		}
		return contract.Transcode[gen.PluginsGrantOutputT](p)
	})

	contract.CallTyped(r, gen.ProcPluginsReload, func(_ context.Context, _ contract.Caller, in gen.PluginsReloadInputT) (gen.PluginsReloadOutputT, error) {
		p, err := svc.Reload(in.Id)
		if err != nil {
			return gen.PluginsReloadOutputT{}, pluginError(err)
		}
		return contract.Transcode[gen.PluginsReloadOutputT](p)
	})

	contract.CallTyped(r, gen.ProcPluginsSetEnabled, func(_ context.Context, _ contract.Caller, in gen.PluginsSetEnabledInputT) (gen.PluginsSetEnabledOutputT, error) {
		p, err := svc.SetEnabled(in.Id, in.Enabled)
		if err != nil {
			return gen.PluginsSetEnabledOutputT{}, pluginError(err)
		}
		if !in.Enabled && in.ClearData != nil && *in.ClearData {
			if cerr := svc.ClearPluginData(in.Id); cerr != nil {
				return gen.PluginsSetEnabledOutputT{}, pluginError(cerr)
			}
		}
		return contract.Transcode[gen.PluginsSetEnabledOutputT](p)
	})

	contract.CallTyped(r, gen.ProcPluginsSetSettings, func(_ context.Context, _ contract.Caller, in gen.PluginsSetSettingsInputT) (gen.PluginsSetSettingsOutputT, error) {
		p, err := svc.SetSettings(in.Id, in.Settings)
		if err != nil {
			return gen.PluginsSetSettingsOutputT{}, pluginError(err)
		}
		return contract.Transcode[gen.PluginsSetSettingsOutputT](p)
	})

	contract.CallTyped(r, gen.ProcPluginsUninstall, func(_ context.Context, _ contract.Caller, in gen.PluginsUninstallInputT) (gen.PluginsUninstallOutputT, error) {
		return nil, pluginError(svc.Uninstall(in.Id))
	})

	contract.CallTyped(r, gen.ProcPluginsExportBundle, func(_ context.Context, _ contract.Caller, in gen.PluginsExportBundleInputT) (gen.PluginsExportBundleOutputT, error) {
		if dlg.SaveFile == nil {
			return nil, &contract.Error{Code: "UNAVAILABLE", Message: "no save dialog"}
		}
		req := plugins.ExportBundleRequest{
			ID:                    in.Id,
			Version:               in.Version,
			Name:                  in.Name,
			Description:           in.Description,
			ResolveWorkbenchMedia: wb.ResolveMediaURL,
		}
		if in.Author != nil {
			req.Author = *in.Author
		}
		st := wb.Get()
		if len(in.IncludeCssSnippetIds) > 0 {
			want := toSet(in.IncludeCssSnippetIds)
			for _, sn := range st.CssSnippets {
				if want[sn.ID] {
					req.CssSnippets = append(req.CssSnippets, plugins.ExportCssSnippet{
						ID:   sn.ID,
						Name: sn.Name,
						Code: sn.Code,
					})
				}
			}
		}
		if in.IncludeBackground != nil && *in.IncludeBackground {
			if raw, err := json.Marshal(st.Background); err == nil {
				req.Background = raw
			}
		}
		if len(in.IncludeLayoutPresetIds) > 0 {
			want := toSet(in.IncludeLayoutPresetIds)
			for _, p := range st.Layout.Presets {
				if want[p.ID] {
					if raw, err := json.Marshal(p); err == nil {
						req.Layouts = append(req.Layouts, raw)
					}
				}
			}
		}
		if len(in.IncludeCustomThemeIds) > 0 && th != nil {
			want := toSet(in.IncludeCustomThemeIds)
			for _, ct := range th.ListCustom() {
				if want[ct.ID] {
					if raw, err := json.Marshal(ct); err == nil {
						req.Themes = append(req.Themes, raw)
					}
				}
			}
		}
		data, err := plugins.ExportBundle(req)
		if err != nil {
			return nil, pluginError(err)
		}
		path, err := dlg.SaveFile(
			i18n.T("ui.chat-settings.plugin-export-title"),
			req.ID+plugins.PackExt,
			i18n.T("ui.chat-settings.plugin-package"),
			[]string{"nomiplugin"},
		)
		if err != nil || path == "" {
			return noBundlePath, err
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			return nil, err
		}
		return &path, nil
	})

	contract.CallTyped(r, gen.ProcPluginsMarketplaceSources, func(context.Context, contract.Caller, gen.PluginsMarketplaceSourcesInputT) (gen.PluginsMarketplaceSourcesOutputT, error) {
		out, err := contract.Transcode[gen.PluginsMarketplaceSourcesOutputT](svc.MarketplaceSources())
		if err != nil {
			return nil, err
		}
		return contract.NonNilSlice(out), nil
	})

	contract.CallTyped(r, gen.ProcPluginsSaveMarketplaceSource, func(_ context.Context, _ contract.Caller, in gen.PluginsSaveMarketplaceSourceInputT) (gen.PluginsSaveMarketplaceSourceOutputT, error) {
		src, err := contract.Transcode[plugins.MarketplaceSource](in)
		if err != nil {
			return gen.PluginsSaveMarketplaceSourceOutputT{}, &contract.Error{Code: "BAD_INPUT", Message: err.Error()}
		}
		src.AllowLoopback = false
		saved, err := svc.SaveMarketplaceSource(src)
		if err != nil {
			return gen.PluginsSaveMarketplaceSourceOutputT{}, pluginError(err)
		}
		return contract.Transcode[gen.PluginsSaveMarketplaceSourceOutputT](saved)
	})

	contract.CallTyped(r, gen.ProcPluginsSaveLoopbackMarketplaceSource, func(_ context.Context, _ contract.Caller, in gen.PluginsSaveLoopbackMarketplaceSourceInputT) (gen.PluginsSaveLoopbackMarketplaceSourceOutputT, error) {
		src, err := contract.Transcode[plugins.MarketplaceSource](in)
		if err != nil {
			return gen.PluginsSaveLoopbackMarketplaceSourceOutputT{}, &contract.Error{Code: "BAD_INPUT", Message: err.Error()}
		}
		saved, err := svc.SaveMarketplaceSource(src)
		if err != nil {
			return gen.PluginsSaveLoopbackMarketplaceSourceOutputT{}, pluginError(err)
		}
		return contract.Transcode[gen.PluginsSaveLoopbackMarketplaceSourceOutputT](saved)
	})

	contract.CallTyped(r, gen.ProcPluginsDeleteMarketplaceSource, func(_ context.Context, _ contract.Caller, in gen.PluginsDeleteMarketplaceSourceInputT) (gen.PluginsDeleteMarketplaceSourceOutputT, error) {
		if err := svc.DeleteMarketplaceSource(in.Id); err != nil {
			return nil, pluginError(err)
		}
		return nil, nil
	})

	contract.CallTyped(r, gen.ProcPluginsMarketplaceCatalog, func(ctx context.Context, _ contract.Caller, _ gen.PluginsMarketplaceCatalogInputT) (gen.PluginsMarketplaceCatalogOutputT, error) {
		cat, err := svc.MarketplaceCatalogCached(ctx, false)
		if err != nil {
			return gen.PluginsMarketplaceCatalogOutputT{}, err
		}
		out, err := contract.Transcode[gen.PluginsMarketplaceCatalogOutputT](cat)
		if err != nil {
			return gen.PluginsMarketplaceCatalogOutputT{}, err
		}
		out.Entries = contract.NonNilSlice(out.Entries)
		out.Sources = contract.NonNilSlice(out.Sources)
		return out, nil
	})

	contract.CallTyped(r, gen.ProcPluginsRefreshMarketplaceCatalog, func(ctx context.Context, _ contract.Caller, _ gen.PluginsRefreshMarketplaceCatalogInputT) (gen.PluginsRefreshMarketplaceCatalogOutputT, error) {
		cat, err := svc.MarketplaceCatalogCached(ctx, true)
		if err != nil {
			return gen.PluginsRefreshMarketplaceCatalogOutputT{}, err
		}
		out, err := contract.Transcode[gen.PluginsRefreshMarketplaceCatalogOutputT](cat)
		if err != nil {
			return gen.PluginsRefreshMarketplaceCatalogOutputT{}, err
		}
		out.Entries = contract.NonNilSlice(out.Entries)
		out.Sources = contract.NonNilSlice(out.Sources)
		return out, nil
	})

	contract.CallTyped(r, gen.ProcPluginsInstallFromMarketplace, func(ctx context.Context, _ contract.Caller, in gen.PluginsInstallFromMarketplaceInputT) (gen.PluginsInstallFromMarketplaceOutputT, error) {
		version := ""
		if in.Version != nil {
			version = *in.Version
		}
		p, err := svc.InstallFromMarketplace(ctx, in.SourceId, in.PluginId, version)
		if err != nil {
			return gen.PluginsInstallFromMarketplaceOutputT{}, pluginError(err)
		}
		return contract.Transcode[gen.PluginsInstallFromMarketplaceOutputT](p)
	})

	contract.CallTyped(r, gen.ProcPluginsImportLocal, func(_ context.Context, _ contract.Caller, _ gen.PluginsImportLocalInputT) (gen.PluginsImportLocalOutputT, error) {
		if dlg.PickFile == nil {
			return nil, &contract.Error{Code: "UNAVAILABLE", Message: "no open dialog"}
		}
		path, err := dlg.PickFile(
			i18n.T("ui.chat-settings.plugin-import-title"),
			i18n.T("ui.chat-settings.plugin-package"),
			[]string{"nomiplugin", "zip"},
		)
		if err != nil || path == "" {
			return nil, err
		}
		p, err := svc.ImportLocalFile(path)
		if err != nil {
			return nil, pluginError(err)
		}
		out, err := contract.Transcode[gen.PluginsImportLocalOutput](p)
		if err != nil {
			return nil, err
		}
		return &out, nil
	})

	contract.CallTyped(r, gen.ProcPluginsInstallFromUrl, func(ctx context.Context, _ contract.Caller, in gen.PluginsInstallFromUrlInputT) (gen.PluginsInstallFromUrlOutputT, error) {
		sha := ""
		if in.Sha256 != nil {
			sha = *in.Sha256
		}
		p, err := svc.InstallFromURL(ctx, in.Url, sha)
		if err != nil {
			return gen.PluginsInstallFromUrlOutputT{}, pluginError(err)
		}
		return contract.Transcode[gen.PluginsInstallFromUrlOutputT](p)
	})

	contract.CallTyped(r, gen.ProcPluginsMountOpen, func(_ context.Context, _ contract.Caller, in gen.PluginsMountOpenInputT) (gen.PluginsMountOpenOutputT, error) {
		err := svc.Bridge().OpenMount(plugins.BridgeMount{
			MountID:         in.MountId,
			RuntimeRevision: in.RuntimeRevision,
			PluginID:        in.PluginId,
			Slot:            in.Slot,
			SlotID:          in.SlotId,
			DocID:           strVal(in.DocId),
			ProjectID:       strVal(in.ProjectId),
			SessionID:       strVal(in.SessionId),
			StudioType:      strVal(in.StudioType),
		})
		if err != nil {
			return nil, pluginError(err)
		}
		return nil, nil
	})

	contract.CallTyped(r, gen.ProcPluginsMountClose, func(_ context.Context, _ contract.Caller, in gen.PluginsMountCloseInputT) (gen.PluginsMountCloseOutputT, error) {
		svc.Bridge().CloseMount(in.MountId)
		return nil, nil
	})

	contract.CallTyped(r, gen.ProcPluginsBridgeCall, func(ctx context.Context, _ contract.Caller, in gen.PluginsBridgeCallInputT) (gen.PluginsBridgeCallOutputT, error) {
		res := svc.Bridge().Dispatch(ctx, plugins.BridgeRequest{
			PluginID: in.PluginId,
			MountID:  in.MountId,
			Method:   in.Method,
			Params:   in.Params,
		})
		return contract.Transcode[gen.PluginsBridgeCallOutputT](res)
	})

	contract.CallTyped(r, gen.ProcPluginsGetCliSharing, func(context.Context, contract.Caller, gen.PluginsGetCliSharingInputT) (gen.PluginsGetCliSharingOutputT, error) {
		cfg := svc.GetCliSharing()
		if cfg.DisabledByPlugin == nil {
			cfg.DisabledByPlugin = map[string][]string{}
		}
		return contract.Transcode[gen.PluginsGetCliSharingOutputT](cfg)
	})

	contract.CallTyped(r, gen.ProcPluginsSetCliSharing, func(_ context.Context, _ contract.Caller, in gen.PluginsSetCliSharingInputT) (gen.PluginsSetCliSharingOutputT, error) {
		var (
			cfg plugins.CliSharingConfig
			err error
		)
		if in.PluginId == nil || in.CliId == nil || *in.PluginId == "" || *in.CliId == "" {
			cfg, err = svc.SetGlobalCliSharing(in.Enabled)
		} else {
			cfg, err = svc.SetPluginCliEnabled(*in.PluginId, *in.CliId, in.Enabled)
		}
		if err != nil {
			return gen.PluginsSetCliSharingOutputT{}, pluginError(err)
		}
		if cfg.DisabledByPlugin == nil {
			cfg.DisabledByPlugin = map[string][]string{}
		}
		return contract.Transcode[gen.PluginsSetCliSharingOutputT](cfg)
	})
}

func toSet(items []string) map[string]bool {
	out := make(map[string]bool, len(items))
	for _, s := range items {
		out[s] = true
	}
	return out
}
