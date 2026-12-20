ALTER TABLE notification_outbox ADD COLUMN telegram_message_id INTEGER;

CREATE TABLE IF NOT EXISTS telegram_message_bindings (
    chat_id INTEGER NOT NULL,
    telegram_message_id INTEGER NOT NULL,
    conversation_id TEXT NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
    created_at TEXT NOT NULL,
    PRIMARY KEY (chat_id, telegram_message_id)
);

CREATE INDEX IF NOT EXISTS idx_telegram_bindings_conversation
    ON telegram_message_bindings(conversation_id);

CREATE TABLE IF NOT EXISTS telegram_updates (
    update_id INTEGER PRIMARY KEY,
    processed_at TEXT NOT NULL
);
