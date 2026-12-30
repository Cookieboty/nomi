# Make, import, and ship character plugins (`.nomiplugin`)

For character creators, users, and fork maintainers: export a template, build a self-contained `.nomiplugin`, and import / hot-reload / switch it in the app without cloning the main repo. OEM / white-label forks can still pass `CHARACTER_PACK=<dir>` at build time.

Full contract: [CONTRACT.md](./CONTRACT.md). Designer checklist: [designer-checklist.md](./designer-checklist.md).

---

## Recommended: `.nomiplugin` character plugins

### 1. Get a template (no main-repo clone)

Grab a template from [`nomi-agents/nomi-characters`](https://github.com/nomi-agents/nomi-characters) `templates/` (or run `npm run init -- my-character` there):

- **`static` (starter)**: one transparent `.webp` / `.png` / `.svg` illustration is enough.
- **`sprite`**: frame sheet + mapping.
- **`rive`**: `character.riv` plus optional static fallback art.

### 2. Install in Nomi

Open **Settings → Plugin Marketplace**, then **Import local plugin**, and pick the packed `.nomiplugin` (or a validated pack directory after `npm run pack`). Pure asset character packs enable automatically after validation. Switch or disable anytime under **Settings → General**.

### 3. Publish

Publish to the official characters market via PR to [`nomi-agents/nomi-characters`](https://github.com/nomi-agents/nomi-characters), or host your own HTTPS catalog. The desktop app also accepts URL / deeplink import.

### OEM build-time pack

`CHARACTER_PACK=<dir> pnpm build` still embeds one pack into a custom installer for white-label builds. The default public installer stays zero-character.
