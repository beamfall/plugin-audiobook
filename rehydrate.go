package audiobook

// HydratedFingerprintField is the declared text Media field where Core's
// hydration seam records the key a book was last hydrated from: the content
// fingerprint plus a digest of the mapped plan. Comparing it on the next scan
// lets a re-tagged book re-hydrate while an unchanged one is skipped
// (CORE-3021).
const HydratedFingerprintField = "audiobook-hydrated-fingerprint"

// HydrationWrite is how Core's hydration seam lands a mapped Hydration,
// decided from the recorded and the current key (DecideHydrationWrite).
type HydrationWrite int

const (
	// HydrationWriteFresh: nothing recorded yet. Write absent values only and
	// record the key.
	HydrationWriteFresh HydrationWrite = iota
	// HydrationWriteSkip: the book was already hydrated from this key, or the
	// scan has none. Write nothing.
	HydrationWriteSkip
	// HydrationWriteReplace: the key changed. Replace the tag-derived values;
	// operator locks and removals still win.
	HydrationWriteReplace
)

// DecideHydrationWrite keys hydration on the recorded and the current key, the
// Music plugin's rule: a book never keyed is hydrated fresh, an unchanged or
// unknown key is skipped, and a changed key replaces.
func DecideHydrationWrite(recorded, current string) HydrationWrite {
	switch {
	case recorded == "":
		return HydrationWriteFresh
	case current == "" || recorded == current:
		return HydrationWriteSkip
	default:
		return HydrationWriteReplace
	}
}
