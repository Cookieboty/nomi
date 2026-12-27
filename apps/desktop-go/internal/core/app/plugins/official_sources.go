package plugins

import (
	"os"
	"strings"
)

const (
	// OfficialCharactersSourceID is the built-in federated marketplace source pointing to nomi-agents/nomi-characters.
	OfficialCharactersSourceID = "official-characters"
	// DefaultOfficialCharactersCatalogURL is the default HTTPS release catalog URL for official characters & templates.
	DefaultOfficialCharactersCatalogURL = "https://github.com/nomi-agents/nomi-characters/releases/download/catalog/catalog.json"
	// OfficialCharactersCatalogURLEnv overrides the default characters catalog URL (useful for mirrors/tests).
	OfficialCharactersCatalogURLEnv = "NOMI_CHARACTER_CATALOG_URL"

	// OfficialThemesSourceID is the built-in federated marketplace source pointing to nomi-agents/nomi-themes.
	OfficialThemesSourceID = "official-themes"
	// DefaultOfficialThemesCatalogURL is the default HTTPS release catalog URL for official themes & templates.
	DefaultOfficialThemesCatalogURL = "https://github.com/nomi-agents/nomi-themes/releases/download/catalog/catalog.json"
	// OfficialThemesCatalogURLEnv overrides the default themes catalog URL (useful for mirrors/tests).
	OfficialThemesCatalogURLEnv = "NOMI_THEME_CATALOG_URL"
)

func officialCatalogURL(envKey, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(envKey)); v != "" {
		return v
	}
	return fallback
}

// BuiltinMarketplaceSources returns the built-in official catalog sources seeded on every launch.
func BuiltinMarketplaceSources() []MarketplaceSource {
	charURL := officialCatalogURL(OfficialCharactersCatalogURLEnv, DefaultOfficialCharactersCatalogURL)
	themeURL := officialCatalogURL(OfficialThemesCatalogURLEnv, DefaultOfficialThemesCatalogURL)
	return []MarketplaceSource{
		{
			ID:            OfficialCharactersSourceID,
			Name:          "Nomi Official Characters",
			URL:           charURL,
			Enabled:       true,
			AllowLoopback: isLoopbackHTTPURL(charURL),
			Builtin:       true,
		},
		{
			ID:            OfficialThemesSourceID,
			Name:          "Nomi Official Themes",
			URL:           themeURL,
			Enabled:       true,
			AllowLoopback: isLoopbackHTTPURL(themeURL),
			Builtin:       true,
		},
	}
}

func isBuiltinMarketplaceID(id string) bool {
	norm := strings.ToLower(strings.TrimSpace(id))
	for _, src := range BuiltinMarketplaceSources() {
		if src.ID == norm {
			return true
		}
	}
	return false
}
