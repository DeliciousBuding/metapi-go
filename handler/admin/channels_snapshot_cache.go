package admin

import (
	"time"

	"github.com/deliciousbuding/metapi-go/service"
)

// Keep the unpaged dashboard snapshot and recently requested pages per status filter.
const channelsSnapshotMaxEntries = 16

var globalChannelsCache = &ttlSnapshotCache[[]byte]{ttl: 10 * time.Second, maxEntries: channelsSnapshotMaxEntries, valid: nonNilSnapshot}
var globalChannelsErrorSummaryCache = &ttlSnapshotCache[[]byte]{ttl: 10 * time.Second, maxEntries: channelsSnapshotMaxEntries, valid: nonNilSnapshot}

func init() {
	service.RegisterSiteProxyCacheInvalidator(invalidateChannelsSnapshotCache)
}

// invalidateChannelsSnapshotCache clears the channels list snapshot cache and
// the error-summary cache. Called from every route_channels mutation so a
// freshly edited fleet shows up immediately instead of up to ttl (10s) later.
func invalidateChannelsSnapshotCache() {
	globalChannelsCache.clear()
	globalChannelsErrorSummaryCache.clear()
}
