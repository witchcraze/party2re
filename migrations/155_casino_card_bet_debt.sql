ALTER TABLE casino_accounts DROP CONSTRAINT IF EXISTS chk_casino_accounts_coins;

INSERT IGNORE INTO schema_migrations (version) VALUES ('155_casino_card_bet_debt');
