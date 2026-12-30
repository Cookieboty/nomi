# Character packs (plugin characters)

Since the Zero-Character Core change, the main app and default installer **ship with no desktop character**. The official `Nomi·诺米` character is published as a self-contained `.nomiplugin` in [`nomi-agents/nomi-characters`](https://github.com/nomi-agents/nomi-characters). Install it from the Plugin Marketplace or import a local `.nomiplugin`.

> **Design notes → [character-plugin-decoupling.md](../design/character-plugin-decoupling.md)** (Chinese)
> **Make & import guide → [REPLACING.md](./REPLACING.md)**

## Quick start

```bash
# Validate the contract fixture pack characters/test-dummy (default)
pnpm character:check

# Validate any local character pack directory
pnpm character:check -- ../my-character.pack

# Create a static character pack from the template
pnpm character:init -- ../my-character.pack my-character

# Zero-character build (default: no embedded character or static art)
pnpm build

# Optional OEM single-character build
CHARACTER_PACK=../my-character.pack pnpm build
```

## Design highlights

1. **Zero built-in character by default**: when `CHARACTER_PACK` is unset, the Vite plugin emits empty character data and the installer includes no character art, voice, or Rive files.
2. **Self-contained `.nomiplugin`**: each character plugin packs `static/`, `rive/character.riv`, `voice/`, and matching `backgrounds/` into one archive for offline use after install.
3. **Templates live in the market repo**: `static` / `sprite` / `rive` starter templates are maintained in [`nomi-agents/nomi-characters`](https://github.com/nomi-agents/nomi-characters); the desktop app imports via a native file picker (`plugins.importLocal`).
4. **Multi-character pool and hot-swap**: `character.Service` collects enabled plugin contributions (`userData/character-pack` overrides win); `character.list` / `character.select` and `character.packChanged` switch without restart.
5. **Leaner contract**: onboarding art is optional; `mode: "rive"` may also ship `assets.static` for a low-power default; no hardcoded `Nomi-full` defaults.
6. **Main-repo fixture only**: the main repo keeps the tiny CC0 stand-in [`characters/test-dummy`](../../characters/test-dummy) for contract tests.

## Documentation

- **[REPLACING.md](./REPLACING.md) — make / import / OEM character packs**
- [CONTRACT.md](./CONTRACT.md) — contract
- [designer-checklist.md](./designer-checklist.md) — designer checklist
