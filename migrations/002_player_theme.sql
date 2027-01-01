-- The image pack that draws a player's own screen: empty until chosen, else the pack's ID or @hours.
ALTER TABLE players ADD COLUMN IF NOT EXISTS theme VARCHAR(255) NOT NULL DEFAULT '';
