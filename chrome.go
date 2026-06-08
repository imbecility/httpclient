package httpclient

import (
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bogdanfinn/tls-client/profiles"
	"github.com/imbecility/go-fake-useragent/useragent"
)

var (
	latestChromeOnce    sync.Once
	latestChromeProfile profiles.ClientProfile
	uaGen               = getUAgen()
)

// GetLatestChrome returns the most recent Chrome client profile available in the TLS client profiles map.
// It dynamically parses version numbers from profile keys, caches the result on the first call,
// and falls back to the default profile if no Chrome profiles are found.
func GetLatestChrome() profiles.ClientProfile {
	latestChromeOnce.Do(func() {
		var maxVersion int
		found := false

		for key, profile := range profiles.MappedTLSClients {
			if !strings.HasPrefix(key, "chrome_") {
				continue
			}
			versionStr := strings.TrimPrefix(key, "chrome_")
			if idx := strings.Index(versionStr, "_"); idx != -1 {
				versionStr = versionStr[:idx]
			}
			version, err := strconv.Atoi(versionStr)
			if err != nil {
				continue
			}
			if version > maxVersion {
				maxVersion = version
				latestChromeProfile = profile
				found = true
			}
		}

		if !found {
			latestChromeProfile = profiles.DefaultClientProfile
		}
	})
	return latestChromeProfile
}

// getUAgen returns a user-agent generator configured with a seven-day disk cache.
func getUAgen() *useragent.Generator {
	gen, _ := useragent.NewGenerator(useragent.WithDiskCache("", 24*time.Hour*7))
	return gen
}
