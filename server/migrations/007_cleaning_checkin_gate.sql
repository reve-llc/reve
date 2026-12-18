ALTER TABLE job_entry_requirements
    DROP CONSTRAINT job_entry_requirements_requirement_check,
    ADD CHECK (requirement IN ('checkout', 'cleaning'));
