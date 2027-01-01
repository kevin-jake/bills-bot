-- +goose Up

-- Where a Board was posted in the chat, and the other names a typed shortcut knew a Bill by.
-- Nothing has read either since Telegram went. The audit trail is left as it is.
ALTER TABLE cycles DROP COLUMN board_message_id;
ALTER TABLE cycles DROP COLUMN board_chat_id;
ALTER TABLE bills DROP COLUMN aliases;

-- +goose Down

-- The columns come back empty.
ALTER TABLE bills ADD COLUMN aliases TEXT NOT NULL DEFAULT '';
ALTER TABLE cycles ADD COLUMN board_chat_id INTEGER;
ALTER TABLE cycles ADD COLUMN board_message_id INTEGER;
