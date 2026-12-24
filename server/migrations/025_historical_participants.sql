-- A null profile explicitly denotes an external participant. This association
-- never creates a membership, a chat message or a notification.
CREATE TABLE finance_participants (
    source uuid NOT NULL REFERENCES finance_sources,
    author text NOT NULL CHECK (author <> ''),
    profile uuid REFERENCES users,
    confirmation uuid NOT NULL REFERENCES finance_operations,
    PRIMARY KEY(source,author)
);
CREATE TRIGGER immutable_participant BEFORE UPDATE OR DELETE ON finance_participants
    FOR EACH ROW EXECUTE FUNCTION protect_finance_history();
