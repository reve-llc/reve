-- A conversation has its own provider identifier before there is a stay.
-- Only an exact reference on the same account and unit can link it later.
CREATE TABLE booking_inquiries (
    id uuid PRIMARY KEY,
    connection_id uuid NOT NULL REFERENCES booking_connections,
    unit_id uuid NOT NULL REFERENCES booking_units,
    reference text NOT NULL,
    thread_id text NOT NULL,
    guest text NOT NULL,
    arrival date NOT NULL,
    departure date NOT NULL CHECK (departure > arrival),
    state text NOT NULL CHECK (state IN ('inquiry','request','declined','expired','converted')),
    revision bigint NOT NULL DEFAULT 1,
    expires_at timestamptz,
    request_id uuid,
    stay_id uuid UNIQUE REFERENCES booking_sync_stays,
    UNIQUE(connection_id,reference),
    UNIQUE(connection_id,thread_id),
    UNIQUE(connection_id,request_id),
    CHECK ((state='converted')=(stay_id IS NOT NULL)),
    CHECK (state<>'request' OR (expires_at IS NOT NULL AND request_id IS NOT NULL))
);
CREATE INDEX booking_request_expiry ON booking_inquiries(expires_at) WHERE state='request';

CREATE TABLE booking_inquiry_events (
    inquiry_id uuid NOT NULL REFERENCES booking_inquiries,
    revision bigint NOT NULL,
    state text NOT NULL,
    recorded_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY(inquiry_id,revision)
);
CREATE FUNCTION record_inquiry_event() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO booking_inquiry_events(inquiry_id,revision,state)
        VALUES(NEW.id,NEW.revision,NEW.state);
    RETURN NEW;
END $$;
CREATE TRIGGER inquiry_event AFTER INSERT OR UPDATE OF state ON booking_inquiries
    FOR EACH ROW EXECUTE FUNCTION record_inquiry_event();

-- Downstream workflows use the event UUID for deduplication and revision
-- for ordering within one stay. Occupancy blocks never produce stay events.
CREATE TABLE booking_reservation_events (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    stay_id uuid NOT NULL REFERENCES booking_sync_stays,
    connection_id uuid NOT NULL REFERENCES booking_connections,
    property_id uuid NOT NULL REFERENCES properties,
    unit_id uuid NOT NULL REFERENCES booking_units,
    revision bigint NOT NULL,
    kind text NOT NULL,
    state text NOT NULL,
    arrival date NOT NULL,
    departure date NOT NULL,
    recorded_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE(stay_id,revision)
);
CREATE INDEX booking_reservation_timeline ON booking_reservation_events(property_id,recorded_at);
CREATE FUNCTION record_reservation_event() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    event_kind text := NEW.state;
BEGIN
    IF TG_OP='UPDATE' AND OLD.kind='reservation.read' THEN
        IF (NEW.arrival,NEW.departure,NEW.state) IS NOT DISTINCT FROM
           (OLD.arrival,OLD.departure,OLD.state) THEN
            RETURN NEW;
        END IF;
        IF OLD.state=NEW.state THEN
            event_kind := 'modified';
        END IF;
    END IF;
    INSERT INTO booking_reservation_events(stay_id,connection_id,property_id,unit_id,revision,kind,state,arrival,departure)
        SELECT NEW.id,NEW.connection_id,property_id,NEW.unit_id,NEW.revision,event_kind,NEW.state,NEW.arrival,NEW.departure
        FROM booking_units WHERE id=NEW.unit_id;
    UPDATE booking_inquiries SET stay_id=NEW.id,state='converted',revision=revision+1
        WHERE connection_id=NEW.connection_id AND unit_id=NEW.unit_id AND 'stay:'||reference=NEW.identity
        AND state IN ('inquiry','request');
    RETURN NEW;
END $$;
CREATE TRIGGER reservation_event AFTER INSERT OR UPDATE ON booking_sync_stays
    FOR EACH ROW WHEN (NEW.kind='reservation.read') EXECUTE FUNCTION record_reservation_event();

-- Establish a single baseline for stays imported before this migration.
INSERT INTO booking_reservation_events(stay_id,connection_id,property_id,unit_id,revision,kind,state,arrival,departure)
    SELECT s.id,s.connection_id,u.property_id,s.unit_id,s.revision,s.state,s.state,s.arrival,s.departure
    FROM booking_sync_stays s JOIN booking_units u ON u.id=s.unit_id WHERE s.kind='reservation.read';

-- One durable receipt per simulator operation. Actual channel dispatch
-- needs its own adapter and a confirmed response before applying a change.
CREATE TABLE booking_reservation_receipts (
    operation_id uuid PRIMARY KEY REFERENCES booking_proposals,
    stay_id uuid REFERENCES booking_sync_stays,
    inquiry_id uuid REFERENCES booking_inquiries,
    CHECK (num_nonnulls(stay_id,inquiry_id)=1)
);
