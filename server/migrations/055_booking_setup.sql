-- Only retain routing fields from an authenticated, parsed reservation that
-- arrived before assignment. Raw mail stays under the relay retention policy.
ALTER TABLE booking_email_deliveries
    ADD COLUMN listing_id text,
    ADD COLUMN external_unit_id text,
    ADD COLUMN arrival date,
    ADD COLUMN departure date;
CREATE INDEX booking_held_mail ON booking_email_deliveries(connection_id, listing_id, external_unit_id)
    WHERE outcome='review' AND listing_id IS NOT NULL;

ALTER TABLE booking_mappings ADD COLUMN matched boolean NOT NULL DEFAULT false;

CREATE TABLE booking_remap_previews (
    mapping_id uuid PRIMARY KEY REFERENCES booking_mappings,
    id uuid NOT NULL DEFAULT gen_random_uuid(),
    revision bigint NOT NULL,
    target jsonb NOT NULL,
    expires timestamptz NOT NULL DEFAULT now() + interval '15 minutes'
);

CREATE VIEW booking_assignment_days AS
SELECT m.id,(now() AT TIME ZONE COALESCE(NULLIF(a.settings->>'zone',''),profile.zone,'UTC'))::date AS today
FROM booking_mappings m JOIN booking_units u ON u.id=m.unit_id
LEFT JOIN property_automation a ON a.property_id=u.property_id AND a.manager_id=m.confirmed_by
LEFT JOIN job_profiles profile ON profile.manager_id=a.manager_id AND profile.name=COALESCE(a.profile,'Default');

-- Share dates only across a remap, never a route, stay, message or grant.
-- Amendments and cancellations on the pinned source update the guard.
CREATE VIEW booking_remapped_dates AS
SELECT DISTINCT current.unit_id,current.id AS mapping_id,h.arrival,h.departure
FROM booking_current_sources h JOIN booking_mappings old ON old.id=h.mapping_id
JOIN booking_mappings current ON current.listing_key=old.listing_key AND current.ended_at IS NULL
JOIN booking_assignment_days d ON d.id=current.id
WHERE h.departure>d.today AND old.unit_id<>current.unit_id AND h.state NOT IN ('cancelled','no_show');

-- Protect known nights as soon as the assignment exists, including when
-- the room still needs an independent provider grant before replay.
CREATE OR REPLACE VIEW booking_unapplied_dates AS
SELECT m.unit_id,m.id AS mapping_id,(e.data->>'arrival')::date arrival,(e.data->>'departure')::date departure
FROM booking_sync_events e JOIN booking_streams s ON s.id=e.stream_id
JOIN booking_listings l ON l.connection_id=s.connection_id AND l.listing_id=e.data->>'listingId'
    AND l.external_unit_id=e.data->>'externalUnitId'
JOIN booking_mappings m ON m.listing_key=l.id AND m.ended_at IS NULL
WHERE e.result IN ('received','waiting') AND e.data->>'state' NOT IN ('cancelled','no_show')
UNION ALL
SELECT m.unit_id,m.id,d.arrival,d.departure FROM booking_email_deliveries d
JOIN booking_listings l USING(connection_id,listing_id,external_unit_id)
JOIN booking_mappings m ON m.listing_key=l.id AND m.ended_at IS NULL
JOIN booking_assignment_days days ON days.id=m.id
WHERE d.outcome='review' AND d.departure>days.today AND NOT EXISTS (
    SELECT FROM booking_email_deliveries r WHERE r.connection_id=d.connection_id
    AND r.fingerprint=d.fingerprint AND r.notice_id IS NOT NULL)
UNION ALL SELECT * FROM booking_remapped_dates;
