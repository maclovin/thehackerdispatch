-- +goose Up
ALTER TABLE login_attempts RENAME TO sign_in_attempts;
ALTER TABLE sign_in_attempts RENAME COLUMN login TO email;
ALTER INDEX login_attempts_pkey RENAME TO sign_in_attempts_pkey;
ALTER TABLE users RENAME COLUMN last_login_at TO last_sign_in_at;
UPDATE audit_log SET action = 'sign_in.' || substr(action, 7) WHERE action LIKE 'login.%';
UPDATE settings SET value = value - 'max_failed_logins' - 'login_wait_minutes'
    || jsonb_strip_nulls(jsonb_build_object('max_failed_sign_ins', value -> 'max_failed_logins',
                                            'sign_in_wait_minutes', value -> 'login_wait_minutes'))
WHERE key = 'auth';

-- +goose Down
UPDATE settings SET value = value - 'max_failed_sign_ins' - 'sign_in_wait_minutes'
    || jsonb_strip_nulls(jsonb_build_object('max_failed_logins', value -> 'max_failed_sign_ins',
                                            'login_wait_minutes', value -> 'sign_in_wait_minutes'))
WHERE key = 'auth';
UPDATE audit_log SET action = 'login.' || substr(action, 9) WHERE action LIKE 'sign\_in.%';
ALTER TABLE users RENAME COLUMN last_sign_in_at TO last_login_at;
ALTER INDEX sign_in_attempts_pkey RENAME TO login_attempts_pkey;
ALTER TABLE sign_in_attempts RENAME COLUMN email TO login;
ALTER TABLE sign_in_attempts RENAME TO login_attempts;
