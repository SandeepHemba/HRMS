DROP TRIGGER IF EXISTS users_password_history_ins ON users;
DROP TRIGGER IF EXISTS users_password_history_upd ON users;
DROP FUNCTION IF EXISTS record_password_history();
DROP TABLE IF EXISTS password_history;
