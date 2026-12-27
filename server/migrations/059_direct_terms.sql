-- Keep the quote that the guest saw. A later edit to the calendar must not
-- rewrite that history. Pre-migration trips have only an original total.
ALTER TABLE direct_trips ADD COLUMN quoted_nights jsonb
    CHECK (jsonb_typeof(quoted_nights) = 'array');

-- Each stay revision already has a unique event. Changes to the expected
-- rental value are projections, never automatic payouts or guest refunds.
CREATE VIEW direct_booking_changes AS
SELECT e.id,e.stay_id,e.connection_id,e.property_id,e.revision,e.kind,e.arrival,e.departure,
       d.amount AS quoted,d.currency,
       CASE WHEN e.state IN ('cancelled','no_show') THEN 0 ELSE d.amount END AS projected,
       CASE WHEN e.state IN ('cancelled','no_show') THEN -d.amount
            WHEN e.kind='confirmed' THEN d.amount ELSE 0 END AS delta
FROM booking_reservation_events e
JOIN booking_inquiries i ON i.stay_id=e.stay_id AND i.unit_id=e.unit_id AND i.connection_id=e.connection_id
JOIN direct_trips d ON d.inquiry_id=i.id
WHERE e.kind IN ('confirmed','modified','cancelled','no_show');

-- Count a quoted room once even when a provider repeats a delivery. A
-- conflicting record or currency change requires a separate comparison.
CREATE VIEW booking_quote_changes AS
WITH imported AS (
    SELECT DISTINCT ON (stay_id,stream_id,record_key,revision)
        stay_id,connection_id,unit_id,stream_id,record_key,revision,state,arrival,departure,
        (data->'gross'->>'Amount')::bigint AS quoted,
        data->'gross'->>'Currency' AS currency
    FROM booking_source_links
    WHERE method='api' AND kind='reservation.read' AND result IN ('applied','linked')
      AND stay_id IS NOT NULL AND (data->'gross'->>'Amount' IS NOT NULL OR state IN ('cancelled','no_show'))
    ORDER BY stay_id,stream_id,record_key,revision,position
), series AS (
    SELECT i.*,count(quoted) OVER (PARTITION BY stay_id ORDER BY revision) AS price_version
    FROM imported i
    WHERE NOT EXISTS(SELECT FROM imported other WHERE other.stay_id=i.stay_id
       AND (other.stream_id,other.record_key)<>(i.stream_id,i.record_key))
), priced AS (
    -- A terminal event can omit the amount. Retire the most recent known
    -- quote in its own currency, leaving unpriced stays outside this view.
    SELECT stay_id,connection_id,unit_id,revision,state,arrival,departure,
        first_value(quoted) OVER w AS quoted,first_value(currency) OVER w AS currency,
        CASE WHEN state IN ('cancelled','no_show') THEN 0 ELSE quoted END AS projected
    FROM series WHERE price_version>0
    WINDOW w AS (PARTITION BY stay_id,price_version ORDER BY revision)
), compared AS (
    SELECT p.*,lag(currency) OVER w AS previous_currency,lag(projected) OVER w AS previous_value
    FROM priced p WINDOW w AS (PARTITION BY stay_id ORDER BY revision)
)
SELECT stay_id,connection_id,property_id,revision,kind,arrival,departure,quoted,currency,projected,delta
FROM direct_booking_changes
UNION ALL
SELECT e.stay_id,e.connection_id,u.property_id,e.revision,e.state,e.arrival,e.departure,
    e.quoted,e.currency,e.projected,CASE WHEN e.previous_currency IS NULL OR e.currency=e.previous_currency
        THEN e.projected-coalesce(e.previous_value,0) END
FROM compared e JOIN booking_units u ON u.id=e.unit_id;
