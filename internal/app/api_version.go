package app

import (
	"net/http"

	"proxy-box/internal/brand"
	"proxy-box/internal/core"
	"proxy-box/internal/platform"
	"proxy-box/internal/updater"
	"proxy-box/internal/web"
)

func handleVersion(appUpdater *updater.Updater) http.HandlerFunc {
	return func(rw http.ResponseWriter, r *http.Request) {
		repoURL, releasesURL := appUpdater.RepoURL(), appUpdater.ReleasesURL()
		if brand.Current().DisableUpdate {
			repoURL, releasesURL = "", ""
		}
		web.WriteJSON(rw, http.StatusOK, map[string]any{
			"appName":      brand.Current().AppName,
			"version":      appUpdater.CurrentVersion,
			"repoUrl":      repoURL,
			"releasesUrl":  releasesURL,
			"platform":     platform.Current(),
			"privacyMode":  brand.Stealth(),
			"embeddedCore": core.HasEmbeddedBinary(),
		})
	}
}
