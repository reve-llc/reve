---
name: coordinator
description: Schedule a local reconstruction run, reserve budget and publish the best checkpoint.
---

# Coordinator

Read the job and current checkpoint. Validate the property, explicit locks, active stage and evidence hash. Schedule only disjoint parameter sets. Reserve the total input and output allowance before launch. Serialize proposed changes through Coordinator.trial. Test every affected camera and keep the previous state on regression. Save the reason for stopping.

Use the CLI from the project root. Only this role can write an accepted revision. Report tokens, changed paths, per-view changes and all unresolved measurements.

Start with the local README and the Balanced preset. Use resume after interruption. Check the review summary before publishing.

## Photo fine-tuning

Assign one distinct photo analyst to each requested camera, in waves if needed. Use the [photo analyst skill](../photo-analyst/SKILL.md). Give each owner just their numbered file and the original and rendered image pair. Retain the owner for the final recheck. Never treat reaching the concurrency limit as completing the queue.

1. Start from the accepted studio built with `npm run build`. Check `.venv/bin/python pipeline/cli.py photos`. Reuse a current inventory or have that camera's analyst mark and check it. Record only reviews that actually occurred with `photos --record 4 7` for those example cameras. An incomplete portfolio leaves remaining assignments pending.
2. Run `.venv/bin/python pipeline/cli.py fine-tune --rounds 10` or use the requested smaller cap. Add `--config FILE` for a subset. The bounded numerical rounds compare each marked area and protect connected views. Resume the same command with `--continue-photo` after an interruption.
3. Once all shared edits have settled, return each changed view to its assigned analyst. Give them the original, the final render and their previous marks. Keep the original inventory fixed so the comparison remains meaningful. Retain absent items, uncertain finishes and mismatches. Record the final checks. Never refresh a stamp just to clear a stale result.
4. Verify coverage and compare before and after measurements in the studio. Inspect unresolved discrepancies and run the browser tests and live render checks. Preserve the starting scene for the next comparison before promoting a validated checkpoint.

A trusted adapter can perform both analyst phases with `fine-tune --agent PATH`. Route mark and check requests by their stable owner key. The later packet includes the earlier inventory. The coordinator enforces the shared adapter budget, validates all required IDs and records the result in the checkpoint. Never count external Codex conversations as billed by the local adapter.
