-- Schema only this fork has. It stays out of the numbered migrations so that their numbers are
-- upstream's (sting8k/piggery) and upstream's next migration applies here unchanged. Every
-- statement is idempotent: Open runs this file after the migrations, every time.

-- The board: upstream's v30 drops its view and index; the fork's board reads them.
CREATE INDEX IF NOT EXISTS messages_board ON messages(team_id, seq) WHERE to_id='board';
CREATE VIEW IF NOT EXISTS pins AS
  SELECT m.* FROM messages m
  WHERE m.to_id='board' AND (m.op IS NULL OR m.op='replace')
    AND NOT EXISTS (SELECT 1 FROM messages x WHERE x.target = m.id AND x.op IN ('replace','remove'));

-- The max_rework_across watch rule counts the rework mails a member sent, every tick; without
-- this index that is a scan of all mail. Only reworks are indexed.
CREATE INDEX IF NOT EXISTS messages_rework ON messages(from_id, seq) WHERE kind = 'rework';
