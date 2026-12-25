-- A person can go by a nickname in chat, and an admin can set one for anybody. The real name stays in display_name; chat_name is what chat
-- shows (the nickname when there is one, the real name when there is not), kept by the database so no query can drift from it.

-- +goose Up
ALTER TABLE principals ADD COLUMN nickname text
    CONSTRAINT principals_nickname_check CHECK (nickname IS NULL OR char_length(nickname) BETWEEN 1 AND 40);
ALTER TABLE principals ADD COLUMN chat_name text
    GENERATED ALWAYS AS (COALESCE(NULLIF(nickname, ''), display_name)) STORED;

-- +goose Down
ALTER TABLE principals DROP COLUMN chat_name;
ALTER TABLE principals DROP COLUMN nickname;
