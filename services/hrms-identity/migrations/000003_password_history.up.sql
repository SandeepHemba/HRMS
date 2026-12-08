-- identity 000003: last-3 password history per user (reuse prevention).
-- A trigger records every password_hash written to users (insert or change), so every
-- code path (change, reset, admin reset, bulk import) is covered without service changes.
CREATE TABLE password_history (
    id            bigserial PRIMARY KEY,
    user_id       uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    company_id    uuid REFERENCES companies (id) ON DELETE CASCADE,
    password_hash text NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX password_history_user_idx ON password_history (user_id, id DESC);

ALTER TABLE password_history ENABLE ROW LEVEL SECURITY;
ALTER TABLE password_history FORCE  ROW LEVEL SECURITY;
CREATE POLICY password_history_tenant ON password_history
    USING      (app_is_platform() OR company_id = app_company_id())
    WITH CHECK (app_is_platform() OR company_id = app_company_id());
GRANT SELECT, INSERT, DELETE ON password_history TO hrms_app;
GRANT USAGE ON SEQUENCE password_history_id_seq TO hrms_app;

CREATE FUNCTION record_password_history() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO password_history (user_id, company_id, password_hash)
    VALUES (NEW.id, NEW.company_id, NEW.password_hash);
    DELETE FROM password_history
     WHERE user_id = NEW.id
       AND id NOT IN (SELECT id FROM password_history WHERE user_id = NEW.id ORDER BY id DESC LIMIT 3);
    RETURN NEW;
END $$;

CREATE TRIGGER users_password_history_ins
    AFTER INSERT ON users
    FOR EACH ROW EXECUTE FUNCTION record_password_history();
CREATE TRIGGER users_password_history_upd
    AFTER UPDATE OF password_hash ON users
    FOR EACH ROW WHEN (OLD.password_hash IS DISTINCT FROM NEW.password_hash)
    EXECUTE FUNCTION record_password_history();

-- seed current hashes for existing users
INSERT INTO password_history (user_id, company_id, password_hash)
SELECT id, company_id, password_hash FROM users;
