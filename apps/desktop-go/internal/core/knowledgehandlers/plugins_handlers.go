package knowledgehandlers

import (
	"context"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract/gen"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/extensions"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/extensions/plugins"
)

func needPlugins(s *extensions.Service) (*plugins.Service, error) {
	p := s.Plugins()
	if p == nil {
		return nil, unavailable("ext.plugins")
	}
	return p, nil
}

func optStr(s string) *string {
	if s == "" {
		return nil
	}
	v := s
	return &v
}

func optTs(ms int64) *float64 {
	if ms <= 0 {
		return nil
	}
	v := float64(ms)
	return &v
}

func toCatalogItem(v plugins.CatalogItemView) gen.ExtPluginCatalogOutputItemsItem {
	return gen.ExtPluginCatalogOutputItemsItem{
		Id:               v.ID,
		Kind:             v.Kind,
		Tier:             v.Tier,
		Source:           v.Source,
		Name:             v.Name,
		Description:      v.Description,
		Hint:             optStr(v.Hint),
		Version:          v.Version,
		Author:           v.Author,
		License:          v.License,
		Homepage:         optStr(v.Homepage),
		Repo:             optStr(v.Repo),
		Commit:           optStr(v.Commit),
		IconSvg:          optStr(v.IconSvg),
		IconMono:         v.IconMono,
		Keywords:         v.Keywords,
		Installed:        v.Installed,
		Enabled:          v.Enabled,
		InstalledVersion: optStr(v.InstalledVersion),
		UpdateAvailable:  v.UpdateAvailable,
	}
}

func toRefreshItem(v plugins.CatalogItemView) gen.ExtPluginRefreshCatalogOutputItemsItem {
	return gen.ExtPluginRefreshCatalogOutputItemsItem{
		Id:               v.ID,
		Kind:             v.Kind,
		Tier:             v.Tier,
		Source:           v.Source,
		Name:             v.Name,
		Description:      v.Description,
		Hint:             optStr(v.Hint),
		Version:          v.Version,
		Author:           v.Author,
		License:          v.License,
		Homepage:         optStr(v.Homepage),
		Repo:             optStr(v.Repo),
		Commit:           optStr(v.Commit),
		IconSvg:          optStr(v.IconSvg),
		IconMono:         v.IconMono,
		Keywords:         v.Keywords,
		Installed:        v.Installed,
		Enabled:          v.Enabled,
		InstalledVersion: optStr(v.InstalledVersion),
		UpdateAvailable:  v.UpdateAvailable,
	}
}

func toInstallOutput(v plugins.CatalogItemView) gen.ExtPluginInstallOutput {
	return gen.ExtPluginInstallOutput{
		Id:               v.ID,
		Kind:             v.Kind,
		Tier:             v.Tier,
		Source:           v.Source,
		Name:             v.Name,
		Description:      v.Description,
		Hint:             optStr(v.Hint),
		Version:          v.Version,
		Author:           v.Author,
		License:          v.License,
		Homepage:         optStr(v.Homepage),
		Repo:             optStr(v.Repo),
		Commit:           optStr(v.Commit),
		IconSvg:          optStr(v.IconSvg),
		IconMono:         v.IconMono,
		Keywords:         v.Keywords,
		Installed:        v.Installed,
		Enabled:          v.Enabled,
		InstalledVersion: optStr(v.InstalledVersion),
		UpdateAvailable:  v.UpdateAvailable,
	}
}

func toImportLocalOutput(v *plugins.CatalogItemView) *gen.ExtPluginImportLocalOutput {
	if v == nil {
		return nil
	}
	return &gen.ExtPluginImportLocalOutput{
		Id:               v.ID,
		Kind:             v.Kind,
		Tier:             v.Tier,
		Source:           v.Source,
		Name:             v.Name,
		Description:      v.Description,
		Hint:             optStr(v.Hint),
		Version:          v.Version,
		Author:           v.Author,
		License:          v.License,
		Homepage:         optStr(v.Homepage),
		Repo:             optStr(v.Repo),
		Commit:           optStr(v.Commit),
		IconSvg:          optStr(v.IconSvg),
		IconMono:         v.IconMono,
		Keywords:         v.Keywords,
		Installed:        v.Installed,
		Enabled:          v.Enabled,
		InstalledVersion: optStr(v.InstalledVersion),
		UpdateAvailable:  v.UpdateAvailable,
	}
}

func installPlugins(r *contract.Router, ext func() *extensions.Service) {
	contract.CallTyped(r, gen.ProcExtPluginCatalog, callSvc[extensions.Service, gen.ExtPluginCatalogInputT, gen.ExtPluginCatalogOutputT](ext, "ext", func(_ context.Context, s *extensions.Service, _ gen.ExtPluginCatalogInputT) (gen.ExtPluginCatalogOutputT, error) {
		p, err := needPlugins(s)
		if err != nil {
			return gen.ExtPluginCatalogOutput{}, err
		}
		st := p.Catalog()
		items := make([]gen.ExtPluginCatalogOutputItemsItem, 0, len(st.Items))
		for _, it := range st.Items {
			items = append(items, toCatalogItem(it))
		}
		return gen.ExtPluginCatalogOutput{
			Items:      items,
			FetchedAt:  optTs(st.FetchedAt),
			CatalogUrl: st.Catalog,
		}, nil
	}))

	contract.CallTyped(r, gen.ProcExtPluginRefreshCatalog, callSvc[extensions.Service, gen.ExtPluginRefreshCatalogInputT, gen.ExtPluginRefreshCatalogOutputT](ext, "ext", func(ctx context.Context, s *extensions.Service, _ gen.ExtPluginRefreshCatalogInputT) (gen.ExtPluginRefreshCatalogOutputT, error) {
		p, err := needPlugins(s)
		if err != nil {
			return gen.ExtPluginRefreshCatalogOutput{}, err
		}
		st, err := p.RefreshCatalog(ctx)
		if err != nil {
			return gen.ExtPluginRefreshCatalogOutput{}, err
		}
		items := make([]gen.ExtPluginRefreshCatalogOutputItemsItem, 0, len(st.Items))
		for _, it := range st.Items {
			items = append(items, toRefreshItem(it))
		}
		return gen.ExtPluginRefreshCatalogOutput{
			Items:      items,
			FetchedAt:  optTs(st.FetchedAt),
			CatalogUrl: st.Catalog,
		}, nil
	}))

	contract.CallTyped(r, gen.ProcExtPluginInstall, callSvc[extensions.Service, gen.ExtPluginInstallInputT, gen.ExtPluginInstallOutputT](ext, "ext", func(ctx context.Context, s *extensions.Service, in gen.ExtPluginInstallInputT) (gen.ExtPluginInstallOutputT, error) {
		p, err := needPlugins(s)
		if err != nil {
			return gen.ExtPluginInstallOutput{}, err
		}
		item, err := p.Install(ctx, in.Id)
		if err != nil {
			return gen.ExtPluginInstallOutput{}, err
		}
		return toInstallOutput(item), nil
	}))

	contract.CallTyped(r, gen.ProcExtPluginImportLocal, callSvc[extensions.Service, gen.ExtPluginImportLocalInputT, gen.ExtPluginImportLocalOutputT](ext, "ext", func(ctx context.Context, s *extensions.Service, _ gen.ExtPluginImportLocalInputT) (gen.ExtPluginImportLocalOutputT, error) {
		p, err := needPlugins(s)
		if err != nil {
			return nil, err
		}
		item, err := p.ImportLocal(ctx)
		if err != nil {
			return nil, err
		}
		return toImportLocalOutput(item), nil
	}))

	contract.CallTyped(r, gen.ProcExtPluginToggle, callSvc[extensions.Service, gen.ExtPluginToggleInputT, gen.ExtPluginToggleOutputT](ext, "ext", func(_ context.Context, s *extensions.Service, in gen.ExtPluginToggleInputT) (gen.ExtPluginToggleOutputT, error) {
		p, err := needPlugins(s)
		if err != nil {
			return false, err
		}
		return p.Toggle(in.Id, in.Enabled)
	}))

	contract.CallTyped(r, gen.ProcExtPluginUninstall, callSvc[extensions.Service, gen.ExtPluginUninstallInputT, gen.ExtPluginUninstallOutputT](ext, "ext", func(_ context.Context, s *extensions.Service, in gen.ExtPluginUninstallInputT) (gen.ExtPluginUninstallOutputT, error) {
		p, err := needPlugins(s)
		if err != nil {
			return false, err
		}
		return p.Uninstall(in.Id)
	}))
}
