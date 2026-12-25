package records

// SelectTarget changes the selected target. Installations then has the
// installations of this target, and those that are on no target. The
// installations of the former selected target go to OtherTargets.
func (s *StackRecords) SelectTarget(targetID TargetID) {
	if s == nil || targetID.IsZero() {
		return
	}
	if s.Installations == nil {
		s.Installations = map[string]*Installation{}
	}

	previousOperation := s.LastOperation
	for installationName, installation := range s.Installations {
		previousTargetID := installation.TargetID()
		if previousTargetID.IsZero() || previousTargetID == targetID {
			continue
		}
		if s.OtherTargets == nil {
			s.OtherTargets = map[string]*TargetRecords{}
		}
		previousTarget := s.OtherTargets[previousTargetID.String()]
		if previousTarget == nil {
			previousTarget = &TargetRecords{
				Installations: map[string]*Installation{},
				LastOperation: previousOperation,
			}
			s.OtherTargets[previousTargetID.String()] = previousTarget
		}
		previousTarget.Installations[installationName] = installation
		delete(s.Installations, installationName)
		s.LastOperation = Operation{}
	}

	selectedTarget := s.OtherTargets[targetID.String()]
	if selectedTarget == nil {
		return
	}
	s.LastOperation = selectedTarget.LastOperation
	for installationName, installation := range selectedTarget.Installations {
		// This never happens: the planner refuses an installation that is on a
		// target and also on no target.
		if s.Installations[installationName] != nil {
			continue
		}
		s.Installations[installationName] = installation
		delete(selectedTarget.Installations, installationName)
	}
	if len(selectedTarget.Installations) == 0 {
		delete(s.OtherTargets, targetID.String())
	}
}
