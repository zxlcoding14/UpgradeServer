package upgrade

import (
	"hash/fnv"
	"sort"
)

// SortReleasesDesc sorts releases newest-first by version.
func SortReleasesDesc(rels []Release) {
	sort.Slice(rels, func(i, j int) bool {
		return CompareVersion(rels[i].Version, rels[j].Version) > 0
	})
}

// RolloutAllows reports whether this device is inside the given rollout bucket.
// Bucketing is deterministic per (device_id, version) via FNV-1a, so the same
// device sees the same decision server-by-request and across replicas, and the
// rollout is stable until the percentage is changed.
func RolloutAllows(deviceID, version string, pct int) bool {
	if pct >= 100 {
		return true
	}
	if pct <= 0 {
		return false
	}
	// Cannot bucket an anonymous caller; fail closed (no update).
	if deviceID == "" {
		return false
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(deviceID + "|" + version))
	return int(h.Sum32()%100) < pct
}

// Resolve picks the best release to offer for the given current version and
// device. rels must already be filtered to (product, channel, arch) by the
// store. It walks newest-first and returns the first release that is active,
// strictly newer than current, and inside the device's rollout bucket.
func Resolve(rels []Release, current, deviceID string) (Release, bool) {
	sorted := append([]Release(nil), rels...)
	SortReleasesDesc(sorted)
	for _, r := range sorted {
		if !r.Active {
			continue
		}
		if CompareVersion(r.Version, current) <= 0 {
			continue // not newer than what the client reports
		}
		if !RolloutAllows(deviceID, r.Version, r.Rollout) {
			continue
		}
		return r, true
	}
	return Release{}, false
}
