# Plugin marketplace install and hot reload

From 2.6.3, desktop `.nomiplugin` packages are installed and managed under **Settings → Plugin Marketplace**. Neither the app installer nor market catalogs enable plugins by themselves. Older registry entries without a verifiable download source are marked “reinstall from marketplace” after upgrade. Existing settings and saved Studio documents stay; no uninstall is required.

## Install and replace

Nomi ships three official read-only federated market sources by default: [`nomi-agents/nomi-characters`](https://github.com/nomi-agents/nomi-characters), [`nomi-agents/nomi-themes`](https://github.com/nomi-agents/nomi-themes), and [`nomi-agents/nomi-workbench`](https://github.com/nomi-agents/nomi-workbench) (first packages include Spatial Canvas `nomi.studio.canvas` and Artifact Library `nomi.artifact-library`). Model-provider plugins come from [`nomi-agents/nomi-plugins`](https://github.com/nomi-agents/nomi-plugins). On launch the app prefetches catalog indexes in the background (via the active system proxy) into `userData/plugins/marketplace-cache.json`, and you can also import a local `.nomiplugin` archive.

1. Open **Settings → Plugin Marketplace** (filters: **All / Characters / Themes / Workbench / Providers / Installed**). Add a publisher HTTPS catalog URL, or refresh an existing one.
2. Pick a plugin and install. Pure asset character/theme packs (`TierSafe`) enable automatically after validation; imported theme `.nomiplugin` packs **enable and activate** immediately. Sandboxed and native plugins need permission confirmation.
3. Reinstall the same version from the same catalog, or pick another version and confirm **Replace version**. Downloads are verified with SHA-256, manifest identity, and entry files.
4. Same source with no added permissions keeps the enabled state. Changing catalog source, raising trust, or adding permissions clears authorization and disables the plugin until you review and re-enable.
5. **Reload plugin** on an installed card re-reads the current package without downloading a new one.

## Publish

Pack with `nomi-plugin pack <dir> [out.nomiplugin]`. Each catalog `plugins` entry needs `id`, `version`, localized `name`, HTTPS `downloadUrl`, and hex `sha256`. Root `manifest.json` must match the catalog id and version.

## Keep canvas view state

The host rebuilds the iframe and channel in the same tab and re-passes the original document `docId`, project, and session. Saved content is owned by Studio. Plugins should save edits promptly; reload destroys in-memory script state.

With `@nomi-ai/plugin-sdk/client`, save view state when zoom or selection changes end. Each view may keep at most 64 KiB of JSON; the host only retains the last successful snapshot in memory.
