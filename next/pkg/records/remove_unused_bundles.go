package records

// RemoveUnusedBundles removes the bundles that no installation uses any more. A
// bundle is used if it is that of an installation or of its pending run.
func (s *StackRecords) RemoveUnusedBundles() {
	usedDigests := map[string]bool{}
	for _, installation := range s.Installations {
		usedDigests[installation.Bundle.Digest] = true
		if installation.PendingRun != nil {
			usedDigests[installation.PendingRun.Bundle.Digest] = true
		}
	}
	for _, otherTarget := range s.OtherTargets {
		for _, installation := range otherTarget.Installations {
			usedDigests[installation.Bundle.Digest] = true
			if installation.PendingRun != nil {
				usedDigests[installation.PendingRun.Bundle.Digest] = true
			}
		}
	}
	for digest := range s.Bundles {
		if !usedDigests[digest] {
			delete(s.Bundles, digest)
		}
	}
}
