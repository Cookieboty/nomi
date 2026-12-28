package plugins

import (
	"net/url"
	"strings"
)

// InstallOffer describes a pending nomi://plugin/install deep-link awaiting user confirmation.
type InstallOffer struct {
	URL    string `json:"url"`
	Host   string `json:"host"`
	Sha256 string `json:"sha256,omitempty"`
}

// ParseInstallDeepLink validates a nomi://plugin/install?url=<https>[&sha256=<hex>] link.
// It returns (offer, true) only for public HTTPS target URLs.
func ParseInstallDeepLink(raw string) (InstallOffer, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return InstallOffer{}, false
	}
	if !strings.EqualFold(u.Scheme, "nomi") || !strings.EqualFold(u.Host, "plugin") {
		return InstallOffer{}, false
	}
	action := strings.Trim(strings.ToLower(u.Path), "/")
	if action != "install" {
		return InstallOffer{}, false
	}
	target := strings.TrimSpace(u.Query().Get("url"))
	tu, err := url.Parse(target)
	if err != nil || tu.Scheme != "https" || tu.Hostname() == "" {
		return InstallOffer{}, false
	}
	if isBlockedMarketplaceURL(tu.String(), false) {
		return InstallOffer{}, false
	}
	sha := strings.ToLower(strings.TrimSpace(u.Query().Get("sha256")))
	if sha != "" && !isHexSha256(sha) {
		return InstallOffer{}, false
	}
	return InstallOffer{
		URL:    tu.String(),
		Host:   tu.Hostname(),
		Sha256: sha,
	}, true
}
