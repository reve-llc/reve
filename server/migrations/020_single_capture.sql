-- Preserve step indexes so completed work, queued operations and historical
-- media still refer to the same stop. Old mixed steps keep their first kind.
CREATE FUNCTION single_capture_steps(steps jsonb) RETURNS jsonb
LANGUAGE sql IMMUTABLE STRICT AS $$
    SELECT COALESCE(jsonb_agg(jsonb_set(step, '{requiredEvidence}',
        CASE WHEN step->'requiredEvidence'->>0 = 'video' AND NOT COALESCE((step->>'preEntry')::boolean, false)
             THEN '["video"]'::jsonb ELSE '["photo"]'::jsonb END) ORDER BY n), '[]'::jsonb)
    FROM jsonb_array_elements(steps) WITH ORDINALITY AS item(step,n)
$$;

UPDATE checklist_versions SET steps=single_capture_steps(steps)
WHERE steps<>single_capture_steps(steps);
UPDATE property_checklist_settings SET evidence_steps=single_capture_steps(evidence_steps)
WHERE evidence_steps<>single_capture_steps(evidence_steps);
UPDATE job_plans SET evidence_steps=single_capture_steps(evidence_steps),
    checkout_steps=single_capture_steps(checkout_steps),checkin_steps=single_capture_steps(checkin_steps)
WHERE evidence_steps<>single_capture_steps(evidence_steps)
   OR checkout_steps<>single_capture_steps(checkout_steps)
   OR checkin_steps<>single_capture_steps(checkin_steps);

-- Keep the manager's source and positions. A former extra capture remains on
-- the original job, but is no longer shared with subsequent workers.
UPDATE walkthrough_references SET steps=single_capture_steps(steps);
UPDATE walkthrough_references r SET examples=COALESCE((
    SELECT jsonb_agg(example ORDER BY (example->>'step')::int)
    FROM jsonb_array_elements(r.examples) example
    WHERE r.steps->((example->>'step')::int)->'requiredEvidence'->>0=example->>'kind'
), '[]'::jsonb);
DROP FUNCTION single_capture_steps(jsonb);
