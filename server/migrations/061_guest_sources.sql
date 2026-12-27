-- Bind the provider recipient on the first authorized read. An inquiry
-- never needs a stay. Advance only after the whole page has been merged.
ALTER TABLE guest_threads
    ADD COLUMN participant text NOT NULL DEFAULT '',
    ADD COLUMN source_position bigint NOT NULL DEFAULT 0 CHECK(source_position>=0),
    ADD COLUMN source_conflict boolean NOT NULL DEFAULT false,
    ADD COLUMN source_more boolean NOT NULL DEFAULT false,
    ADD COLUMN source_endpoint bytea;

-- Each transport must independently support a display or download. The
-- preferred copy may change when an API page follows an email.
CREATE TABLE guest_message_sources (
    message_id uuid REFERENCES guest_messages ON DELETE CASCADE,
    source text CHECK(source IN ('api','email')),
    PRIMARY KEY(message_id,source)
);
INSERT INTO guest_message_sources SELECT id,source FROM guest_messages WHERE source IN ('api','email');
INSERT INTO guest_message_sources SELECT guest_message_id,'email' FROM booking_email_notices
    WHERE guest_message_id IS NOT NULL ON CONFLICT DO NOTHING;

CREATE TABLE guest_file_sources (
    file_id uuid REFERENCES guest_files ON DELETE CASCADE,
    source text CHECK(source IN ('api','email')),
    PRIMARY KEY(file_id,source)
);
INSERT INTO guest_file_sources SELECT id,source FROM guest_files WHERE source IN ('api','email');
INSERT INTO guest_file_sources
    SELECT g.id,'email' FROM guest_files g JOIN booking_email_notices n ON n.guest_message_id=g.message_id
    JOIN booking_email_files f ON f.notice_id=n.id AND f.fingerprint=g.fingerprint
    ON CONFLICT DO NOTHING;
