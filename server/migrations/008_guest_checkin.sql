ALTER TABLE job_plans
    ADD COLUMN checkin_mode text CHECK (checkin_mode IN ('staffed', 'self')),
    ADD COLUMN checkin_steps jsonb CHECK (jsonb_typeof(checkin_steps) = 'array'),
    ADD CHECK ((checkin_mode IS NULL) = (checkin_steps IS NULL));
