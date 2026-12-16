package app

import (
	"net/http"

	"proxy-box/internal/platform"
	"proxy-box/internal/updater"
	"proxy-box/internal/web"
)

func handleVersion(appUpdater *updater.Updater) http.HandlerFunc {
	return func(rw http.ResponseWriter, r *http.Request) {
		web.WriteJSON(rw, http.StatusOK, map[string]any{
			"version":     appUpdater.CurrentVersion,
			"repoUrl":     appUpdater.RepoURL(),
			"releasesUrl": appUpdater.ReleasesURL(),
			"platform":    platform.Current(),
		})
	}
}
