-- +goose Up

-- The two people who sign in. AUTOINCREMENT, so an id in the audit trail is never reused.
CREATE TABLE users (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    name          TEXT     NOT NULL COLLATE NOCASE UNIQUE,
    password_hash TEXT     NOT NULL,
    created_at    DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- Who is signed in where. Only the SHA-256 of the cookie's token is kept, so that a copy of
-- the database signs nobody in.
CREATE TABLE sessions (
    token_hash TEXT PRIMARY KEY,
    user_id    INTEGER  NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    expires_at DATETIME NOT NULL,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX sessions_user_idx ON sessions(user_id);

-- The actor is a user from here on. Rows from before keep the Telegram id they were written
-- with, and 0 still means the scheduler.
ALTER TABLE events RENAME COLUMN actor_telegram_id TO actor_id;

-- +goose Down
ALTER TABLE events RENAME COLUMN actor_id TO actor_telegram_id;
DROP TABLE sessions;
DROP TABLE users;
