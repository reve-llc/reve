package main

import "slices"

func checkinSteps(steps []checklistStep, mode string) []checklistStep {
	final := checklistStep{
		Title:        "Record access handoff",
		Instructions: "Follow the property's key handoff instructions. Record the handoff after the key has been accepted, or report a blocker if it cannot be completed.",
	}
	if mode == "self" {
		steps = afterPreEntry(steps, []checklistStep{{
			Title:        "Check gate and lockbox",
			Instructions: "Confirm the gate works, the key is inside the lockbox, and the lockbox opens and secures correctly. Report a blocker if access fails.",
		}})
		final = checklistStep{
			Title:        "Record self check-in readiness",
			Instructions: "Confirm the guest can enter using the verified access setup.",
		}
	}
	return slices.Concat(steps, []checklistStep{
		{Title: "Confirm property readiness", Instructions: "Check that the property is ready for the guest. Report a blocker if a readiness check fails."},
		final,
	})
}
