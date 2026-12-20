-- Card-game debt lasts only within the paying action (#4297).
UPDATE casino_accounts SET coins = 0 WHERE coins < 0;

INSERT IGNORE INTO schema_migrations (version) VALUES ('178_clear_casino_card_debt');
