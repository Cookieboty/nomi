# Third-party provider plugins

From 2.6, non-first-party model relays move out of built-in presets into the official market repo [`nomi-agents/nomi-plugins`](https://github.com/nomi-agents/nomi-plugins). The main Nomi repo keeps:

1. **Official vendor presets** (first-party APIs / coding plans, plus local Ollama / LM Studio);
2. **Paid sponsor slots** (reviewed by the Nomi team, versioned, clearly marked as sponsored);
3. **Bundled seed index `seed_catalog.json`** (built from `nomi-plugins` for offline use).

## Plugin package shape

Each provider plugin is a **declarative (zero executable code)** directory with `nomi-plugin.json` and an optional static `icon.svg`:

```text
my-provider-plugin/
├── nomi-plugin.json
└── icon.svg          # optional, <= 256 KiB; no scripts, remote links, or event attrs
```

Templates and the first official plugins live under [`nomi-agents/nomi-plugins`](https://github.com/nomi-agents/nomi-plugins) `plugins/` and `templates/`.

## Local test

1. Clone [`nomi-agents/nomi-plugins`](https://github.com/nomi-agents/nomi-plugins) and scaffold with `npm run init -- my-relay --name "My Relay"`.
2. Run `npm run validate && npm test`.
3. In the app: **Settings → Plugin Marketplace** (or **Add third-party provider → From marketplace…**) → **Load local plugin**.

## Submit a market PR

Open a PR against [`nomi-agents/nomi-plugins`](https://github.com/nomi-agents/nomi-plugins) without committing `dist/` or `catalog.json`. Prefer keeping source under `plugins/<id>/`, or point `catalog/<id>.json` at an external repo commit.

Full field and security rules are in the Chinese source page; when in doubt, follow `nomi-plugins` validation.
