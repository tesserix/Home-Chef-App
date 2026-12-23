package mobileversion

import (
	"os"
	"strings"
)

type minVersionResponse struct {
	MinVersion    string `json:"minVersion"`
	LatestVersion string `json:"latestVersion"`
	StoreURL      string `json:"storeUrl"`
	Platform      string `json:"platform"`
	App           string `json:"app"`
}

func Resolve(platform, app string) (int, any) {
	if platform != "ios" && platform != "android" {
		return 400, map[string]string{"error": "platform must be ios or android"}
	}
	if app == "" {
		return 400, map[string]string{"error": "app is required"}
	}

	resp := minVersionResponse{
		MinVersion:    versionEnv("MIN_VERSION", app, platform, "1.0.0"),
		LatestVersion: versionEnv("LATEST_VERSION", app, platform, "1.0.0"),
		StoreURL:      versionEnv("STORE_URL", app, platform, defaultStoreURL(platform)),
		Platform:      platform,
		App:           app,
	}

	return 200, resp
}

// versionEnv resolves an env key of the shape PREFIX_<APP>_<PLATFORM>
// (uppercased), falling back to a default when unset.
func versionEnv(prefix, app, platform, fallback string) string {
	key := prefix + "_" + strings.ToUpper(app) + "_" + strings.ToUpper(platform)
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// defaultStoreURL returns a safe public landing URL by platform when no
// explicit STORE_URL_* env is set. Stops the upgrade gate from showing
// an empty CTA in case of misconfigured prod env.
func defaultStoreURL(platform string) string {
	switch platform {
	case "ios":
		return "https://apps.apple.com/in/"
	case "android":
		return "https://play.google.com/store/"
	default:
		return ""
	}
}
