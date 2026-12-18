CREATE INDEX conversations_by_scope ON conversations (property_id, job_id, id);

CREATE TABLE chat_messages (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    sequence bigint GENERATED ALWAYS AS IDENTITY UNIQUE,
    conversation_id uuid NOT NULL REFERENCES conversations ON DELETE CASCADE,
    author_id uuid NOT NULL REFERENCES users,
    operation_id uuid NOT NULL,
    body text NOT NULL CHECK (octet_length(body) BETWEEN 1 AND 4000),
    reference_kind text CHECK (reference_kind IN ('job', 'service', 'claim', 'spending', 'income')),
    reference_id uuid,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (conversation_id, sequence),
    UNIQUE (author_id, operation_id),
    CHECK ((reference_kind IS NULL) = (reference_id IS NULL))
);

CREATE TABLE chat_reads (
    conversation_id uuid NOT NULL,
    user_id uuid NOT NULL REFERENCES users ON DELETE CASCADE,
    through_sequence bigint NOT NULL,
    PRIMARY KEY (conversation_id, user_id),
    FOREIGN KEY (conversation_id, through_sequence)
        REFERENCES chat_messages (conversation_id, sequence) ON DELETE CASCADE
);

ALTER TABLE notifications DROP CONSTRAINT notifications_kind_check,
    ADD CHECK (kind IN ('income_received', 'service_completed', 'chat_message'));
