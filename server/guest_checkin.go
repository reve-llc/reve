package main

import "slices"

func checkinSteps(steps []checklistStep, mode string) []checklistStep {
	final := photoStop("Record access handoff", "Stand outside facing the entrance. Keep guests and keys out of view.", "Photograph the entrance after the guest accepts the key. Report a blocker if handoff fails.")
	if mode == "self" {
		steps = afterPreEntry(steps, lockboxStops())
		final = photoStop("Record self check-in readiness", "Stand outside facing the secured entrance. Keep codes and keys out of view.", "Photograph the entrance once the guest can enter.")
	}
	return slices.Concat(steps, []checklistStep{
		photoStop("Confirm property readiness", "Stand inside the main doorway facing the prepared room.", "Photograph the room when it is ready. Report a blocker if it is not ready."),
		final,
	})
}
