-- The whole schema of Version 1.0 with the rows a new game starts with. Later changes are
-- added as 002_<change>.sql and so on; this file stays as it is until the next major version.
--
-- Every table names its collation, so that the result does not depend on the default of the
-- server or the database. A table without a comment holds what its name says.

CREATE TABLE IF NOT EXISTS schema_migrations (
    version VARCHAR(255) NOT NULL,
    applied_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (version)
) COLLATE=utf8mb4_uca1400_ai_ci;

-- Accounts

-- The name to log in with is characters.name. The system row owns what no player does.
CREATE TABLE players (
    id VARCHAR(32) NOT NULL,
    password_hash VARCHAR(255) NOT NULL,
    banned_at DATETIME(6),
    created_at DATETIME(6) NOT NULL,
    updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
    last_ip VARCHAR(45) NOT NULL DEFAULT '',
    PRIMARY KEY (id)
) COLLATE=utf8mb4_uca1400_ai_ci;

INSERT INTO players (id, password_hash, created_at) VALUES ('system', 'system_hash', NOW());

-- A player holds one token; a new one replaces it.
CREATE TABLE player_api_tokens (
    player_id VARCHAR(64) NOT NULL,
    token_hash VARCHAR(64) NOT NULL,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    last_used_at TIMESTAMP NULL,
    expires_at TIMESTAMP NULL,
    PRIMARY KEY (player_id),
    UNIQUE KEY token_hash (token_hash),
    CONSTRAINT fk_player_api_tokens_player FOREIGN KEY (player_id) REFERENCES players (id) ON DELETE CASCADE
) COLLATE=utf8mb4_uca1400_ai_ci;

CREATE TABLE system_maintenance (
    id VARCHAR(64) NOT NULL,
    is_enabled BOOLEAN NOT NULL DEFAULT FALSE,
    message VARCHAR(500) NOT NULL DEFAULT '',
    estimated_end_time DATETIME,
    updated_at DATETIME NOT NULL,
    PRIMARY KEY (id)
) COLLATE=utf8mb4_uca1400_ai_ci;

INSERT INTO system_maintenance (id, message, updated_at)
VALUES ('global', 'System is operating normally.', UTC_TIMESTAMP());

-- Characters

-- Names compare exactly, as the original does, so the collation neither folds case nor pads spaces.
CREATE TABLE characters (
    id CHAR(32) NOT NULL,
    player_id VARCHAR(32) NOT NULL,
    name VARCHAR(32) COLLATE utf8mb4_nopad_bin NOT NULL,
    job_id VARCHAR(64) NOT NULL DEFAULT 'starter',
    gender VARCHAR(32) COLLATE utf8mb4_nopad_bin NOT NULL,
    max_hp INT NOT NULL DEFAULT 30,
    max_mp INT NOT NULL DEFAULT 6,
    hp INT NOT NULL DEFAULT 30,
    mp INT NOT NULL DEFAULT 6,
    attack INT NOT NULL DEFAULT 6,
    defense INT NOT NULL DEFAULT 6,
    agility INT NOT NULL DEFAULT 6,
    money BIGINT NOT NULL DEFAULT 200,
    level INT NOT NULL,
    experience BIGINT NOT NULL,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    small_medals INT NOT NULL DEFAULT 0,
    help_count INT NOT NULL DEFAULT 0,
    hero_count INT NOT NULL DEFAULT 0,
    pvp_wins INT NOT NULL DEFAULT 0,
    casino_wins INT NOT NULL DEFAULT 0,
    monster_kills INT NOT NULL DEFAULT 0,
    mao_count INT NOT NULL DEFAULT 0,
    over_level BOOLEAN NOT NULL DEFAULT FALSE,
    over_depot INT NOT NULL DEFAULT 0,
    over_monster INT NOT NULL DEFAULT 0,
    over_future INT NOT NULL DEFAULT 0,
    over_flea INT NOT NULL DEFAULT 0,
    over_store INT NOT NULL DEFAULT 0,
    sp INT NOT NULL DEFAULT 0,
    orb VARCHAR(16) NOT NULL DEFAULT '',
    job_level INT NOT NULL DEFAULT 0,
    old_job_id VARCHAR(64) NOT NULL DEFAULT '',
    old_sp INT NOT NULL DEFAULT 0,
    job_memory_job_id VARCHAR(64) NOT NULL DEFAULT '',
    job_memory_sp INT NOT NULL DEFAULT 0,
    job_memory_old_job_id VARCHAR(64) NOT NULL DEFAULT '',
    job_memory_old_sp INT NOT NULL DEFAULT 0,
    job_memory_kind VARCHAR(32) NOT NULL DEFAULT 'persistent',
    covered_job_memory_job_id VARCHAR(64) NOT NULL DEFAULT '',
    covered_job_memory_sp INT NOT NULL DEFAULT 0,
    covered_job_memory_old_job_id VARCHAR(64) NOT NULL DEFAULT '',
    covered_job_memory_old_sp INT NOT NULL DEFAULT 0,
    tired INT NOT NULL DEFAULT 0,
    color VARCHAR(7) NOT NULL DEFAULT '#ffffff',
    deposit BIGINT NOT NULL DEFAULT 0,
    crystal INT NOT NULL DEFAULT 0,
    wea_seal INT NOT NULL DEFAULT 0,
    wea_name VARCHAR(60) NOT NULL DEFAULT '',
    arm_name VARCHAR(60) NOT NULL DEFAULT '',
    pending_wake BOOLEAN NOT NULL DEFAULT FALSE,
    login_message VARCHAR(60) COLLATE utf8mb4_bin NOT NULL DEFAULT '',
    god_visit VARCHAR(16) NOT NULL DEFAULT '',
    PRIMARY KEY (id),
    UNIQUE KEY uq_characters_name (name),
    UNIQUE KEY uq_characters_player (player_id),
    INDEX idx_characters_help (help_count DESC, level DESC, id),
    INDEX idx_characters_casino_wins (casino_wins DESC, level DESC, id),
    INDEX idx_characters_monster_kills (monster_kills DESC, level DESC, id),
    INDEX idx_characters_mao_count (mao_count DESC, level DESC, id),
    INDEX idx_characters_hero_count (hero_count DESC, level DESC, id),
    CONSTRAINT fk_characters_player FOREIGN KEY (player_id) REFERENCES players (id),
    CONSTRAINT chk_characters_gender CHECK (gender IN ('m', 'f'))
) COLLATE=utf8mb4_uca1400_ai_ci;

CREATE TABLE character_profiles (
    character_id CHAR(32) NOT NULL,
    avatar_url VARCHAR(512) NOT NULL DEFAULT '',
    bio_data JSON,
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    aura_effect INT NOT NULL DEFAULT 0,
    PRIMARY KEY (character_id),
    FOREIGN KEY (character_id) REFERENCES characters (id) ON DELETE CASCADE
) COLLATE=utf8mb4_uca1400_ai_ci;

-- UTC epoch seconds of the last gameplay save, independent of login. Writes to it follow lock rank 9.
CREATE TABLE character_activity (
    character_id CHAR(32) NOT NULL,
    last_gameplay_at BIGINT NOT NULL,
    presence_sampled_at BIGINT,
    PRIMARY KEY (character_id),
    CONSTRAINT fk_character_activity_character FOREIGN KEY (character_id) REFERENCES characters (id) ON DELETE CASCADE
) COLLATE=utf8mb4_uca1400_ai_ci;

-- Display fields are a copy taken at publication; published_at orders rows recorded in one second.
CREATE TABLE character_presence_snapshots (
    character_id CHAR(32) NOT NULL,
    kind VARCHAR(8) NOT NULL,
    recorded_at BIGINT NOT NULL,
    published_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    name VARCHAR(32) COLLATE utf8mb4_bin NOT NULL,
    color VARCHAR(7) NOT NULL,
    guild_id CHAR(32) NOT NULL DEFAULT '',
    guild_name VARCHAR(64) COLLATE utf8mb4_bin NOT NULL DEFAULT '',
    icon_url VARCHAR(512) NOT NULL DEFAULT '',
    aura_effect INT NOT NULL DEFAULT 0,
    login_message VARCHAR(60) COLLATE utf8mb4_bin NOT NULL DEFAULT '',
    PRIMARY KEY (character_id, kind),
    INDEX idx_presence_recorded (recorded_at),
    CONSTRAINT fk_presence_activity FOREIGN KEY (character_id) REFERENCES character_activity (character_id) ON DELETE CASCADE
) COLLATE=utf8mb4_uca1400_ai_ci;

-- Each row keeps who the character was when it was written.
CREATE TABLE character_memories (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    character_id CHAR(32) NOT NULL,
    kind VARCHAR(32) NOT NULL,
    content VARCHAR(255) NOT NULL,
    name VARCHAR(64) NOT NULL,
    guild_name VARCHAR(64) NOT NULL DEFAULT '',
    color VARCHAR(16) NOT NULL DEFAULT '',
    level INT NOT NULL,
    job_id VARCHAR(32) NOT NULL,
    gender VARCHAR(8) COLLATE utf8mb4_nopad_bin NOT NULL,
    sp INT NOT NULL,
    created_at DATETIME(6) NOT NULL,
    PRIMARY KEY (id),
    INDEX idx_character_memories_character (character_id, id),
    CONSTRAINT fk_character_memories_character FOREIGN KEY (character_id) REFERENCES characters (id) ON DELETE CASCADE,
    CONSTRAINT chk_character_memories_gender CHECK (gender IN ('m', 'f'))
) COLLATE=utf8mb4_uca1400_ai_ci;

CREATE TABLE character_blessings (
    character_id CHAR(32) NOT NULL,
    active_blessing VARCHAR(32) NOT NULL DEFAULT 'NONE',
    prayed_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    PRIMARY KEY (character_id),
    CONSTRAINT fk_character_blessings_char FOREIGN KEY (character_id) REFERENCES characters (id) ON DELETE CASCADE
) COLLATE=utf8mb4_uca1400_ai_ci;

CREATE TABLE character_custom_skills (
    character_id VARCHAR(64) NOT NULL,
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    skill_name VARCHAR(255) NOT NULL DEFAULT '',
    skill_comment VARCHAR(255) NOT NULL DEFAULT '',
    need_cmp INT NOT NULL DEFAULT 0,
    gem1 VARCHAR(64) NOT NULL DEFAULT '',
    gem2 VARCHAR(64) NOT NULL DEFAULT '',
    gem3 VARCHAR(64) NOT NULL DEFAULT '',
    PRIMARY KEY (character_id)
) COLLATE=utf8mb4_uca1400_ai_ci;

-- sleep_until is the penalty that is owed until it reaches the sleep timer.
CREATE TABLE rescue_records (
    id VARCHAR(36) NOT NULL,
    character_id VARCHAR(32) NOT NULL,
    reason VARCHAR(128) NOT NULL,
    penalty_seconds INT NOT NULL DEFAULT 0,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    sleep_until DATETIME(6) NOT NULL,
    PRIMARY KEY (id),
    UNIQUE KEY uk_rescue_records_character (character_id)
) COLLATE=utf8mb4_uca1400_ai_ci;

-- Jobs

CREATE TABLE character_jobs (
    character_id CHAR(32) NOT NULL,
    current_job_id VARCHAR(64) NOT NULL,
    all_jobs_mastered BOOLEAN NOT NULL DEFAULT FALSE,
    PRIMARY KEY (character_id),
    CONSTRAINT fk_character_jobs_character FOREIGN KEY (character_id) REFERENCES characters (id)
) COLLATE=utf8mb4_uca1400_ai_ci;

CREATE TABLE character_job_masteries (
    character_id CHAR(32) NOT NULL,
    job_id VARCHAR(64) NOT NULL,
    mastered_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (character_id, job_id),
    CONSTRAINT fk_character_job_masteries_character FOREIGN KEY (character_id) REFERENCES characters (id)
) COLLATE=utf8mb4_uca1400_ai_ci;

-- The only record of the SP left in a job.
CREATE TABLE character_job_points (
    character_id CHAR(32) NOT NULL,
    job_id VARCHAR(64) NOT NULL,
    earned_sp INT NOT NULL CHECK (earned_sp >= 0),
    PRIMARY KEY (character_id, job_id),
    CONSTRAINT fk_character_job_points_character FOREIGN KEY (character_id) REFERENCES characters (id) ON DELETE CASCADE
) COLLATE=utf8mb4_uca1400_ai_ci;

CREATE TABLE character_future_memories (
    id VARCHAR(64) NOT NULL,
    character_id CHAR(32) NOT NULL,
    job_id VARCHAR(64) NOT NULL,
    old_job_id VARCHAR(64) NOT NULL,
    level INT NOT NULL,
    experience INT NOT NULL,
    max_hp INT NOT NULL,
    max_mp INT NOT NULL,
    attack INT NOT NULL,
    defense INT NOT NULL,
    agility INT NOT NULL,
    over_level BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (id),
    INDEX idx_future_memories_char (character_id),
    CONSTRAINT fk_character_future_memories_character FOREIGN KEY (character_id) REFERENCES characters (id) ON DELETE CASCADE
) COLLATE=utf8mb4_uca1400_ai_ci;

CREATE TABLE job_popularity_stats (
    job_id VARCHAR(64) NOT NULL,
    male_points BIGINT NOT NULL DEFAULT 0,
    female_points BIGINT NOT NULL DEFAULT 0,
    total_points BIGINT NOT NULL DEFAULT 0,
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    PRIMARY KEY (job_id),
    INDEX idx_job_popularity_stats_total (total_points DESC, job_id)
) COLLATE=utf8mb4_uca1400_ai_ci;

CREATE TABLE weekly_job_changes (
    character_id CHAR(32) NOT NULL,
    change_count INT NOT NULL DEFAULT 0,
    guild_name VARCHAR(64) NOT NULL DEFAULT '',
    color VARCHAR(16) NOT NULL DEFAULT '',
    icon VARCHAR(64) NOT NULL DEFAULT '',
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    PRIMARY KEY (character_id),
    INDEX idx_weekly_job_changes_count (change_count DESC),
    CONSTRAINT fk_weekly_job_changes_character FOREIGN KEY (character_id) REFERENCES characters (id) ON DELETE CASCADE
) COLLATE=utf8mb4_uca1400_ai_ci;

-- Items and storage

CREATE TABLE inventory_items (
    id CHAR(32) NOT NULL,
    character_id CHAR(32) NOT NULL,
    definition_id VARCHAR(64) NOT NULL,
    quantity INT NOT NULL,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    enhancement_level INT NOT NULL DEFAULT 0,
    PRIMARY KEY (id),
    INDEX idx_inventory_items_character (character_id),
    CONSTRAINT fk_inventory_items_character FOREIGN KEY (character_id) REFERENCES characters (id),
    CONSTRAINT chk_inventory_items_quantity CHECK (quantity > 0)
) COLLATE=utf8mb4_uca1400_ai_ci;

CREATE TABLE equipment_slots (
    character_id CHAR(32) NOT NULL,
    slot VARCHAR(32) NOT NULL,
    instance_id CHAR(32) NOT NULL,
    PRIMARY KEY (character_id, slot),
    INDEX fk_equipment_slots_item (instance_id),
    CONSTRAINT fk_equipment_slots_character FOREIGN KEY (character_id) REFERENCES characters (id),
    CONSTRAINT fk_equipment_slots_item FOREIGN KEY (instance_id) REFERENCES inventory_items (id)
) COLLATE=utf8mb4_uca1400_ai_ci;

CREATE TABLE character_depots (
    character_id CHAR(32) NOT NULL,
    capacity INT NOT NULL DEFAULT 5,
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    ex_depot INT NOT NULL DEFAULT 0,
    PRIMARY KEY (character_id),
    CONSTRAINT fk_character_depots_character FOREIGN KEY (character_id) REFERENCES characters (id),
    CONSTRAINT chk_character_depots_capacity CHECK (capacity > 0),
    CONSTRAINT chk_character_depots_ex_depot CHECK (ex_depot >= 0 AND ex_depot <= 20)
) COLLATE=utf8mb4_uca1400_ai_ci;

CREATE TABLE depot_items (
    id CHAR(32) NOT NULL,
    character_id CHAR(32) NOT NULL,
    definition_id VARCHAR(64) NOT NULL,
    quantity INT NOT NULL,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    enhancement_level INT NOT NULL DEFAULT 0,
    sort_position INT NOT NULL DEFAULT 0,
    PRIMARY KEY (id),
    INDEX idx_depot_items_character (character_id),
    CONSTRAINT fk_depot_items_character FOREIGN KEY (character_id) REFERENCES characters (id),
    CONSTRAINT chk_depot_items_quantity CHECK (quantity > 0),
    CONSTRAINT chk_depot_items_sort_position CHECK (sort_position >= 0)
) COLLATE=utf8mb4_uca1400_ai_ci;

CREATE TABLE character_gem_boxes (
    character_id CHAR(32) NOT NULL,
    capacity INT NOT NULL DEFAULT 5,
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    PRIMARY KEY (character_id),
    CONSTRAINT fk_character_gem_boxes_character FOREIGN KEY (character_id) REFERENCES characters (id),
    CONSTRAINT chk_character_gem_boxes_capacity CHECK (capacity > 0)
) COLLATE=utf8mb4_uca1400_ai_ci;

CREATE TABLE gem_box_items (
    id CHAR(32) NOT NULL,
    character_id CHAR(32) NOT NULL,
    definition_id VARCHAR(64) NOT NULL,
    slot_index INT NOT NULL DEFAULT 0,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (id),
    INDEX idx_gem_box_items_character (character_id, slot_index),
    CONSTRAINT fk_gem_box_items_character FOREIGN KEY (character_id) REFERENCES characters (id)
) COLLATE=utf8mb4_uca1400_ai_ci;

CREATE TABLE blacksmith_deposits (
    id CHAR(32) NOT NULL,
    character_id CHAR(32) NOT NULL,
    slot INT NOT NULL,
    item_definition_id VARCHAR(64) NOT NULL,
    seal_id INT NOT NULL DEFAULT 0,
    custom_name VARCHAR(60) NOT NULL DEFAULT '',
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (id),
    UNIQUE KEY uq_blacksmith_deposits_char_slot (character_id, slot),
    CONSTRAINT fk_blacksmith_deposits_character FOREIGN KEY (character_id) REFERENCES characters (id) ON DELETE CASCADE
) COLLATE=utf8mb4_uca1400_ai_ci;

-- Gold held for a recipient until it is collected at the Depot.
CREATE TABLE character_pending_remittances (
    id CHAR(32) NOT NULL,
    character_id CHAR(32) NOT NULL,
    amount INT NOT NULL,
    source VARCHAR(32) NOT NULL,
    sender_name VARCHAR(50) NOT NULL,
    created_at DATETIME(6) NOT NULL,
    PRIMARY KEY (id),
    INDEX idx_pending_remittances_character (character_id, created_at, id),
    CONSTRAINT fk_pending_remittances_character FOREIGN KEY (character_id) REFERENCES characters (id) ON DELETE CASCADE,
    CONSTRAINT chk_pending_remittances_amount CHECK (amount > 0)
) COLLATE=utf8mb4_uca1400_ai_ci;

CREATE TABLE character_delivery_notices (
    id VARCHAR(32) NOT NULL,
    character_id VARCHAR(32) NOT NULL,
    notice_type VARCHAR(32) NOT NULL DEFAULT 'item_transfer',
    message VARCHAR(500) NOT NULL,
    created_at DATETIME(6) NOT NULL,
    PRIMARY KEY (id),
    INDEX idx_delivery_notices_character (character_id, created_at DESC),
    CONSTRAINT fk_delivery_notices_char FOREIGN KEY (character_id) REFERENCES characters (id) ON DELETE CASCADE
) COLLATE=utf8mb4_uca1400_ai_ci;

-- Collections and rankings

CREATE TABLE character_item_collection (
    character_id CHAR(32) NOT NULL,
    item_id VARCHAR(64) NOT NULL,
    item_name VARCHAR(64) NOT NULL,
    category VARCHAR(32) NOT NULL,
    discovered_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (character_id, item_id),
    INDEX idx_item_collection_char (character_id),
    CONSTRAINT fk_item_collection_char FOREIGN KEY (character_id) REFERENCES characters (id) ON DELETE CASCADE
) COLLATE=utf8mb4_uca1400_ai_ci;

CREATE TABLE character_monster_book (
    character_id CHAR(32) NOT NULL,
    monster_id VARCHAR(64) NOT NULL,
    monster_name VARCHAR(64) NOT NULL,
    habitat VARCHAR(64) NOT NULL DEFAULT '',
    defeated_count INT NOT NULL DEFAULT 1,
    first_defeated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    last_defeated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    icon VARCHAR(64) NOT NULL DEFAULT '',
    strong INT NOT NULL DEFAULT 0,
    hp INT NOT NULL DEFAULT 0,
    mp INT NOT NULL DEFAULT 0,
    attack INT NOT NULL DEFAULT 0,
    defense INT NOT NULL DEFAULT 0,
    agility INT NOT NULL DEFAULT 0,
    exp_reward INT NOT NULL DEFAULT 0,
    gold_reward INT NOT NULL DEFAULT 0,
    PRIMARY KEY (character_id, monster_id),
    INDEX idx_monster_book_char (character_id),
    CONSTRAINT fk_monster_book_char FOREIGN KEY (character_id) REFERENCES characters (id) ON DELETE CASCADE
) COLLATE=utf8mb4_uca1400_ai_ci;

CREATE TABLE character_collection_completions (
    character_id CHAR(32) NOT NULL,
    kind VARCHAR(32) NOT NULL,
    completed_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (character_id, kind),
    INDEX idx_char_col_completions_char (character_id),
    CONSTRAINT fk_char_col_completions FOREIGN KEY (character_id) REFERENCES characters (id) ON DELETE CASCADE
) COLLATE=utf8mb4_uca1400_ai_ci;

CREATE TABLE legend_records (
    id BIGINT NOT NULL AUTO_INCREMENT,
    category VARCHAR(32) NOT NULL,
    character_id CHAR(32) NOT NULL,
    character_name VARCHAR(64) NOT NULL,
    guild_name VARCHAR(64) NOT NULL DEFAULT '',
    color VARCHAR(16) NOT NULL DEFAULT '',
    icon VARCHAR(64) NOT NULL DEFAULT '',
    message VARCHAR(255) NOT NULL DEFAULT '',
    inducted_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (id),
    UNIQUE KEY uk_legend_category_character (category, character_id),
    INDEX fk_legend_records_character (character_id),
    INDEX idx_legend_records_category (category, inducted_at),
    CONSTRAINT fk_legend_records_character FOREIGN KEY (character_id) REFERENCES characters (id) ON DELETE CASCADE
) COLLATE=utf8mb4_uca1400_ai_ci;

-- weekly_rotation_due is NULL until weekly scheduling has started.
CREATE TABLE ranking_snapshots (
    ranking_type VARCHAR(64) NOT NULL,
    snapshot_data MEDIUMTEXT NOT NULL,
    total_count INT NOT NULL DEFAULT 0,
    calculated_at DATETIME(6) NOT NULL,
    updated_at DATETIME(6) NOT NULL,
    weekly_rotation_due DATETIME,
    PRIMARY KEY (ranking_type)
) COLLATE=utf8mb4_uca1400_ai_ci;

-- Homes, monsters and letters

CREATE TABLE character_homes (
    character_id VARCHAR(32) NOT NULL,
    updated_at DATETIME(6) NOT NULL,
    bgimg VARCHAR(64) NOT NULL DEFAULT '',
    town_id VARCHAR(32) NOT NULL DEFAULT '',
    house_style VARCHAR(32) NOT NULL DEFAULT '',
    expires_at DATETIME(6),
    PRIMARY KEY (character_id),
    INDEX idx_character_homes_town_expires (town_id, expires_at),
    CONSTRAINT fk_character_homes_char FOREIGN KEY (character_id) REFERENCES characters (id) ON DELETE CASCADE
) COLLATE=utf8mb4_uca1400_ai_ci;

-- Its rows are locked to keep the house limit of a town under concurrent building.
CREATE TABLE house_town_capacity_lock (
    town_id VARCHAR(32) NOT NULL,
    PRIMARY KEY (town_id)
) COLLATE=utf8mb4_unicode_ci;

INSERT INTO house_town_capacity_lock (town_id) VALUES ('town1'), ('town2'), ('town3'), ('town4');

CREATE TABLE home_members (
    id VARCHAR(32) NOT NULL,
    character_id VARCHAR(32) NOT NULL,
    is_npc BOOLEAN NOT NULL DEFAULT TRUE,
    name VARCHAR(64) NOT NULL,
    icon VARCHAR(64) NOT NULL,
    color VARCHAR(32) NOT NULL DEFAULT '',
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (id),
    INDEX idx_home_members_character (character_id, created_at),
    CONSTRAINT fk_home_members_character FOREIGN KEY (character_id) REFERENCES characters (id) ON DELETE CASCADE
) COLLATE=utf8mb4_uca1400_ai_ci;

CREATE TABLE character_companion_phrases (
    id VARCHAR(32) NOT NULL,
    character_id VARCHAR(32) NOT NULL,
    phrase VARCHAR(200) NOT NULL,
    created_at DATETIME(6) NOT NULL,
    PRIMARY KEY (id),
    INDEX idx_companion_phrases_char (character_id, created_at),
    CONSTRAINT fk_companion_phrases_char FOREIGN KEY (character_id) REFERENCES characters (id) ON DELETE CASCADE
) COLLATE=utf8mb4_uca1400_ai_ci;

CREATE TABLE character_monsters (
    id CHAR(32) NOT NULL,
    character_id CHAR(32) NOT NULL,
    monster_id VARCHAR(64) NOT NULL,
    custom_name VARCHAR(64) NOT NULL,
    location VARCHAR(32) NOT NULL DEFAULT 'box',
    box_order BIGINT NOT NULL DEFAULT 0,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    PRIMARY KEY (id),
    INDEX idx_char_monsters_char_loc (character_id, location),
    INDEX idx_char_monsters_created (created_at),
    INDEX idx_char_monsters_order (character_id, box_order, id),
    CONSTRAINT fk_char_monsters_character FOREIGN KEY (character_id) REFERENCES characters (id) ON DELETE CASCADE
) COLLATE=utf8mb4_uca1400_ai_ci;

-- Each copy outlives the other side's character, so the IDs have no foreign key.
CREATE TABLE character_letters (
    id VARCHAR(32) NOT NULL,
    sender_character_id VARCHAR(32) NOT NULL,
    sender_name VARCHAR(64) NOT NULL,
    recipient_character_id VARCHAR(32) NOT NULL,
    recipient_name VARCHAR(64) NOT NULL,
    content TEXT NOT NULL,
    color VARCHAR(32) NOT NULL DEFAULT '#000000',
    is_read BOOLEAN NOT NULL DEFAULT FALSE,
    read_at DATETIME(6),
    is_deleted_by_sender BOOLEAN NOT NULL DEFAULT FALSE,
    is_deleted_by_recipient BOOLEAN NOT NULL DEFAULT FALSE,
    created_at DATETIME(6) NOT NULL,
    PRIMARY KEY (id),
    INDEX idx_character_letters_recipient_active_unread (recipient_character_id, is_deleted_by_recipient, is_read, created_at DESC),
    INDEX idx_character_letters_recipient_active (recipient_character_id, is_deleted_by_recipient, created_at DESC),
    INDEX idx_character_letters_sender_active (sender_character_id, is_deleted_by_sender, created_at DESC)
) COLLATE=utf8mb4_uca1400_ai_ci;

-- Player stores and the flea market

-- Store names compare exactly, like character names.
CREATE TABLE character_stores (
    id VARCHAR(64) NOT NULL,
    character_id CHAR(32) COLLATE utf8mb4_uca1400_ai_ci NOT NULL,
    town_id VARCHAR(32) NOT NULL,
    store_name VARCHAR(64) COLLATE utf8mb4_nopad_bin NOT NULL,
    house_style VARCHAR(32) NOT NULL,
    wallpaper VARCHAR(32) NOT NULL DEFAULT 'bg_none',
    expires_at DATETIME(6) NOT NULL,
    created_at DATETIME(6) NOT NULL,
    updated_at DATETIME(6) NOT NULL,
    PRIMARY KEY (id),
    UNIQUE KEY character_id (character_id),
    INDEX idx_character_stores_town_expires (town_id, expires_at),
    INDEX idx_character_stores_store_name (store_name)
) COLLATE=utf8mb4_unicode_ci;

CREATE TABLE store_sales (
    id VARCHAR(64) NOT NULL,
    store_id VARCHAR(64) NOT NULL,
    character_id CHAR(32) COLLATE utf8mb4_uca1400_ai_ci NOT NULL,
    slot_number INT NOT NULL,
    item_definition_id VARCHAR(64) NOT NULL,
    quantity INT NOT NULL DEFAULT 1,
    enhancement_level INT NOT NULL DEFAULT 0,
    sale_type VARCHAR(16) NOT NULL,
    price INT NOT NULL DEFAULT 0,
    created_at DATETIME(6) NOT NULL,
    wish_item_definition_id VARCHAR(64) NOT NULL DEFAULT '',
    PRIMARY KEY (id),
    INDEX idx_store_sales_store (store_id),
    INDEX idx_store_sales_character (character_id)
) COLLATE=utf8mb4_unicode_ci;

CREATE TABLE store_interiors (
    id VARCHAR(64) NOT NULL,
    store_id VARCHAR(64) NOT NULL,
    character_id CHAR(32) COLLATE utf8mb4_uca1400_ai_ci NOT NULL,
    furniture_id VARCHAR(32) NOT NULL,
    name VARCHAR(32) NOT NULL,
    slot_index INT NOT NULL DEFAULT 0,
    created_at DATETIME(6) NOT NULL,
    PRIMARY KEY (id),
    INDEX idx_store_interiors_store (store_id),
    INDEX idx_store_interiors_character (character_id)
) COLLATE=utf8mb4_unicode_ci;

-- Its rows are locked to keep the store limit of a town under concurrent building.
CREATE TABLE store_town_capacity_lock (
    town_id VARCHAR(32) NOT NULL,
    PRIMARY KEY (town_id)
) COLLATE=utf8mb4_unicode_ci;

INSERT INTO store_town_capacity_lock (town_id) VALUES ('town1'), ('town2'), ('town3'), ('town4');

-- Its row is locked to keep store names unique across towns, expired ones included.
CREATE TABLE store_name_lock (
    id TINYINT NOT NULL,
    PRIMARY KEY (id)
) COLLATE=utf8mb4_unicode_ci;

INSERT INTO store_name_lock (id) VALUES (1);

-- listing_no is the lowest free number, which players see.
CREATE TABLE fleamarket_listings (
    id CHAR(32) NOT NULL,
    listing_no INT NOT NULL DEFAULT 0,
    seller_character_id CHAR(32) NOT NULL,
    seller_name VARCHAR(64) NOT NULL,
    item_id VARCHAR(64) NOT NULL,
    item_name VARCHAR(64) NOT NULL,
    item_category VARCHAR(32) NOT NULL DEFAULT 'misc',
    enhancement_level INT NOT NULL DEFAULT 0,
    price INT NOT NULL,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (id),
    INDEX idx_fleamarket_seller (seller_character_id),
    CONSTRAINT fk_fleamarket_seller FOREIGN KEY (seller_character_id) REFERENCES characters (id) ON DELETE CASCADE,
    CONSTRAINT chk_fleamarket_price CHECK (price > 0 AND price <= 999999)
) COLLATE=utf8mb4_uca1400_ai_ci;

-- Its row is locked to keep the listing limit.
CREATE TABLE fleamarket_capacity_lock (
    id TINYINT NOT NULL,
    PRIMARY KEY (id)
) COLLATE=utf8mb4_uca1400_ai_ci;

INSERT INTO fleamarket_capacity_lock (id) VALUES (1);

-- Facilities

CREATE TABLE character_alchemy (
    character_id CHAR(32) NOT NULL,
    recipe_id VARCHAR(64),
    state VARCHAR(16) NOT NULL DEFAULT 'none',
    started_at TIMESTAMP NULL,
    total_crafts INT NOT NULL DEFAULT 0,
    comp_alc BOOLEAN NOT NULL DEFAULT FALSE,
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    PRIMARY KEY (character_id),
    INDEX idx_character_alchemy_crafts (total_crafts DESC),
    CONSTRAINT fk_character_alchemy_character FOREIGN KEY (character_id) REFERENCES characters (id) ON DELETE CASCADE
) COLLATE=utf8mb4_uca1400_ai_ci;

CREATE TABLE character_alchemy_recipes (
    character_id CHAR(32) NOT NULL,
    recipe_id VARCHAR(64) NOT NULL,
    is_crafted BOOLEAN NOT NULL DEFAULT FALSE,
    discovered_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    crafted_at TIMESTAMP NULL,
    PRIMARY KEY (character_id, recipe_id),
    CONSTRAINT fk_character_alchemy_recipes_character FOREIGN KEY (character_id) REFERENCES characters (id) ON DELETE CASCADE
) COLLATE=utf8mb4_uca1400_ai_ci;

CREATE TABLE plantation_plots (
    character_id CHAR(32) NOT NULL,
    seed_id VARCHAR(32) NOT NULL,
    fertilizer_id VARCHAR(32),
    sown_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    matures_at TIMESTAMP NOT NULL,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    PRIMARY KEY (character_id),
    CONSTRAINT fk_plantation_plots_character FOREIGN KEY (character_id) REFERENCES characters (id) ON DELETE CASCADE
) COLLATE=utf8mb4_uca1400_ai_ci;

CREATE TABLE tavern_character_status (
    character_id CHAR(32) NOT NULL,
    is_full BOOLEAN NOT NULL DEFAULT FALSE,
    last_eaten_at TIMESTAMP NULL,
    total_meals_eaten INT NOT NULL DEFAULT 0,
    total_gold_spent BIGINT NOT NULL DEFAULT 0,
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    PRIMARY KEY (character_id),
    CONSTRAINT fk_tavern_char_status FOREIGN KEY (character_id) REFERENCES characters (id) ON DELETE CASCADE
) COLLATE=utf8mb4_uca1400_ai_ci;

CREATE TABLE tavern_deliveries (
    character_id CHAR(32) NOT NULL,
    item_id VARCHAR(64) NOT NULL,
    item_name VARCHAR(128) NOT NULL,
    price INT NOT NULL,
    hp_heal INT NOT NULL,
    mp_heal INT NOT NULL,
    tickets INT NOT NULL DEFAULT 0,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (character_id),
    CONSTRAINT fk_tavern_deliveries_char FOREIGN KEY (character_id) REFERENCES characters (id) ON DELETE CASCADE
) COLLATE=utf8mb4_uca1400_ai_ci;

CREATE TABLE blackmarket_character_points (
    character_id CHAR(32) NOT NULL,
    rare_points INT NOT NULL DEFAULT 0,
    u_rare_points INT NOT NULL DEFAULT 0,
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    PRIMARY KEY (character_id),
    CONSTRAINT fk_blackmarket_points_character FOREIGN KEY (character_id) REFERENCES characters (id) ON DELETE CASCADE
) COLLATE=utf8mb4_uca1400_ai_ci;

CREATE TABLE helper_quests (
    id VARCHAR(36) NOT NULL,
    title VARCHAR(64) NOT NULL,
    kind TINYINT NOT NULL,
    target_id VARCHAR(64) NOT NULL,
    target_name VARCHAR(64) NOT NULL,
    required_count INT NOT NULL,
    reward_item_id VARCHAR(64) NOT NULL,
    is_rare BOOLEAN NOT NULL DEFAULT FALSE,
    is_guild BOOLEAN NOT NULL DEFAULT FALSE,
    expires_at TIMESTAMP NOT NULL,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (id),
    INDEX idx_helper_quests_expires (expires_at)
) COLLATE=utf8mb4_uca1400_ai_ci;

CREATE TABLE altar_ramia_awakening (
    id TINYINT NOT NULL,
    character_id VARCHAR(64) NOT NULL,
    character_name VARCHAR(64) NOT NULL,
    expires_at TIMESTAMP NOT NULL,
    PRIMARY KEY (id)
) COLLATE=utf8mb4_uca1400_ai_ci;

-- Casino and lotteries

CREATE TABLE casino_accounts (
    character_id CHAR(32) NOT NULL,
    coins BIGINT NOT NULL DEFAULT 0,
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    PRIMARY KEY (character_id),
    CONSTRAINT fk_casino_accounts_character FOREIGN KEY (character_id) REFERENCES characters (id) ON DELETE CASCADE
) COLLATE=utf8mb4_uca1400_ai_ci;

-- Departures that are not yet published survive the loss of their room.
CREATE TABLE casino_departures (
    room_id VARCHAR(36) NOT NULL,
    version INT NOT NULL DEFAULT 0,
    pending BOOLEAN NOT NULL DEFAULT FALSE,
    departure_json JSON,
    updated_at TIMESTAMP(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
    PRIMARY KEY (room_id),
    INDEX idx_casino_departures_updated (updated_at)
) COLLATE=utf8mb4_uca1400_ai_ci;

CREATE TABLE casino_departure_claims (
    character_id VARCHAR(36) NOT NULL,
    room_id VARCHAR(36) NOT NULL,
    PRIMARY KEY (character_id),
    INDEX idx_casino_departure_room (room_id)
) COLLATE=utf8mb4_uca1400_ai_ci;

CREATE TABLE character_lottery (
    character_id CHAR(32) NOT NULL,
    raffle_tickets INT NOT NULL DEFAULT 0,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    PRIMARY KEY (character_id),
    CONSTRAINT fk_character_lottery FOREIGN KEY (character_id) REFERENCES characters (id) ON DELETE CASCADE,
    CONSTRAINT chk_character_lottery_tickets CHECK (raffle_tickets >= 0)
) COLLATE=utf8mb4_uca1400_ai_ci;

CREATE TABLE takarakuji_rounds (
    round_id INT NOT NULL AUTO_INCREMENT,
    draw_date DATETIME(6) NOT NULL,
    prize_1_item_id VARCHAR(64) NOT NULL,
    prize_1_amount INT NOT NULL DEFAULT 1,
    prize_2_item_id VARCHAR(64) NOT NULL,
    prize_2_amount INT NOT NULL DEFAULT 1,
    prize_3_item_id VARCHAR(64) NOT NULL,
    prize_3_amount INT NOT NULL DEFAULT 2,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    PRIMARY KEY (round_id)
) COLLATE=utf8mb4_uca1400_ai_ci;

CREATE TABLE takarakuji_tickets (
    id CHAR(32) NOT NULL,
    round_id INT NOT NULL,
    character_id CHAR(32) NOT NULL,
    purchased_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    PRIMARY KEY (id),
    UNIQUE KEY uq_takarakuji_round_char (round_id, character_id),
    INDEX idx_takarakuji_tickets_round (round_id),
    INDEX idx_takarakuji_tickets_char (character_id),
    CONSTRAINT fk_takarakuji_tickets_char FOREIGN KEY (character_id) REFERENCES characters (id) ON DELETE CASCADE,
    CONSTRAINT fk_takarakuji_tickets_round FOREIGN KEY (round_id) REFERENCES takarakuji_rounds (round_id) ON DELETE CASCADE
) COLLATE=utf8mb4_uca1400_ai_ci;

-- Guilds

-- Guild names compare exactly, like character names.
CREATE TABLE guilds (
    id CHAR(32) NOT NULL,
    name VARCHAR(64) COLLATE utf8mb4_nopad_bin NOT NULL,
    leader_character_id CHAR(32) NOT NULL,
    points BIGINT NOT NULL DEFAULT 0,
    notice TEXT NOT NULL,
    color VARCHAR(32) NOT NULL DEFAULT '#FFFFFF',
    mark VARCHAR(64) NOT NULL DEFAULT 'mark_000',
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    last_active_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    bgimg VARCHAR(64) NOT NULL DEFAULT '',
    PRIMARY KEY (id),
    UNIQUE KEY name (name),
    INDEX fk_guilds_leader (leader_character_id),
    INDEX idx_guilds_points (points DESC),
    INDEX idx_guilds_last_active (last_active_at),
    CONSTRAINT fk_guilds_leader FOREIGN KEY (leader_character_id) REFERENCES characters (id)
) COLLATE=utf8mb4_uca1400_ai_ci;

-- The roster order is joined_at, then the character, so joined_at needs its precision.
CREATE TABLE guild_members (
    guild_id CHAR(32) NOT NULL,
    character_id CHAR(32) NOT NULL,
    role VARCHAR(16) NOT NULL,
    title VARCHAR(36) NOT NULL DEFAULT '',
    is_pending BOOLEAN NOT NULL DEFAULT FALSE,
    joined_at TIMESTAMP(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    PRIMARY KEY (guild_id, character_id),
    INDEX idx_guild_members_guild_id (guild_id),
    INDEX idx_guild_members_pending (guild_id, is_pending),
    INDEX idx_guild_members_character_id (character_id),
    CONSTRAINT fk_guild_members_character FOREIGN KEY (character_id) REFERENCES characters (id) ON DELETE CASCADE,
    CONSTRAINT fk_guild_members_guild FOREIGN KEY (guild_id) REFERENCES guilds (id) ON DELETE CASCADE
) COLLATE=utf8mb4_uca1400_ai_ci;

CREATE TABLE guild_decorations (
    id CHAR(32) NOT NULL,
    guild_id CHAR(32) NOT NULL,
    kind VARCHAR(32) NOT NULL,
    created_at DATETIME(6) NOT NULL,
    ordinal INT,
    PRIMARY KEY (id),
    INDEX idx_guild_decorations (guild_id, created_at, id),
    CONSTRAINT fk_guild_decorations_guild FOREIGN KEY (guild_id) REFERENCES guilds (id) ON DELETE CASCADE
) COLLATE=utf8mb4_uca1400_ai_ci;

-- The public guild list, taken with the daily point decay.
CREATE TABLE guild_list_snapshot (
    id TINYINT NOT NULL,
    guilds MEDIUMTEXT NOT NULL,
    generated_at DATETIME(6) NOT NULL,
    PRIMARY KEY (id)
) COLLATE=utf8mb4_uca1400_ai_ci;

CREATE TABLE guild_point_decay_runs (
    scheduled_date DATE NOT NULL,
    PRIMARY KEY (scheduled_date)
) COLLATE=utf8mb4_uca1400_ai_ci;

-- One claim per join keeps the effects of a departure from repeating.
CREATE TABLE gvg_exit_claims (
    room_id VARCHAR(36) NOT NULL,
    character_id CHAR(32) NOT NULL,
    join_id VARCHAR(36) NOT NULL,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (room_id, character_id, join_id),
    INDEX fk_gvg_exit_claims_character (character_id),
    INDEX idx_gvg_exit_claims_created (created_at),
    CONSTRAINT fk_gvg_exit_claims_character FOREIGN KEY (character_id) REFERENCES characters (id) ON DELETE CASCADE
) COLLATE=utf8mb4_uca1400_ai_ci;

-- Adventures and battles

CREATE TABLE character_adventure_unlocks (
    character_id CHAR(32) NOT NULL,
    try_mode BOOLEAN NOT NULL DEFAULT FALSE,
    calm_mode BOOLEAN NOT NULL DEFAULT FALSE,
    hard_mode BOOLEAN NOT NULL DEFAULT FALSE,
    image BOOLEAN NOT NULL DEFAULT FALSE,
    avatar BOOLEAN NOT NULL DEFAULT FALSE,
    PRIMARY KEY (character_id),
    FOREIGN KEY (character_id) REFERENCES characters (id) ON DELETE CASCADE
) COLLATE=utf8mb4_uca1400_ai_ci;

CREATE TABLE character_stage_clears (
    character_id CHAR(32) NOT NULL,
    stage_id VARCHAR(64) NOT NULL,
    season VARCHAR(32) NOT NULL DEFAULT '',
    clear_count INT NOT NULL,
    PRIMARY KEY (character_id, stage_id, season),
    CONSTRAINT fk_character_stage_clears_character FOREIGN KEY (character_id) REFERENCES characters (id)
) COLLATE=utf8mb4_uca1400_ai_ci;

CREATE TABLE challenge_hall_of_fame (
    tier_id VARCHAR(32) NOT NULL,
    highest_round INT NOT NULL DEFAULT 0,
    party_name VARCHAR(64) NOT NULL,
    party_color VARCHAR(32) NOT NULL DEFAULT '#FFFFFF',
    cleared_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    members_json JSON NOT NULL,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    PRIMARY KEY (tier_id)
) COLLATE=utf8mb4_uca1400_ai_ci;

CREATE TABLE boss_unseal_clock (
    id TINYINT NOT NULL,
    unsealed_at DATETIME(6) NOT NULL,
    PRIMARY KEY (id),
    CONSTRAINT chk_boss_unseal_clock_singleton CHECK (id = 1)
) COLLATE=utf8mb4_unicode_ci;

-- Settlement survives the expiry of its room.
CREATE TABLE pvp_room_transitions (
    room_id VARCHAR(36) NOT NULL,
    version INT NOT NULL DEFAULT 0,
    pending BOOLEAN NOT NULL DEFAULT FALSE,
    transition_json JSON,
    last_activity_at DATETIME(6),
    PRIMARY KEY (room_id)
) COLLATE=utf8mb4_uca1400_ai_ci;

CREATE TABLE pvp_character_claims (
    character_id VARCHAR(36) NOT NULL,
    room_id VARCHAR(36) NOT NULL,
    PRIMARY KEY (character_id),
    INDEX idx_pvp_claim_room (room_id),
    FOREIGN KEY (character_id) REFERENCES characters (id) ON DELETE CASCADE
) COLLATE=utf8mb4_uca1400_ai_ci;

-- Generated columns let the idle sweep find live runs without reading every state.
CREATE TABLE runs (
    run_id VARCHAR(64) NOT NULL,
    version INT NOT NULL DEFAULT 0,
    admission_json JSON,
    state_json JSON,
    slot VARCHAR(128),
    disposed_at DATETIME(6),
    run_kind VARCHAR(64) AS (JSON_VALUE(state_json, '$.kind')) VIRTUAL,
    timed_out BOOLEAN AS (CASE WHEN state_json IS NULL THEN NULL WHEN JSON_VALUE(state_json, '$.timed_out') = '1' THEN 1 ELSE 0 END) VIRTUAL,
    has_members BOOLEAN AS (CASE WHEN state_json IS NULL THEN NULL WHEN JSON_TYPE(JSON_EXTRACT(state_json, '$.roster')) = 'ARRAY' AND JSON_LENGTH(state_json, '$.roster') > 0 THEN 1 ELSE 0 END) VIRTUAL,
    retained BOOLEAN AS (CASE WHEN state_json IS NULL THEN NULL WHEN JSON_VALUE(state_json, '$.retained') = '1' THEN 1 ELSE 0 END) VIRTUAL,
    -- Nine decimal places, so that the text sorts by time.
    last_activity_utc CHAR(29) CHARACTER SET ascii AS (
        CONCAT(
            LEFT(JSON_VALUE(state_json, '$.last_activity'), 19),
            '.',
            RPAD(
                IF(
                    LOCATE('.', JSON_VALUE(state_json, '$.last_activity')) > 0,
                    SUBSTRING_INDEX(SUBSTRING_INDEX(JSON_VALUE(state_json, '$.last_activity'), '.', -1), 'Z', 1),
                    ''
                ),
                9,
                '0'
            )
        )
    ) VIRTUAL,
    start_key VARCHAR(64),
    lobby_timed_out_at DATETIME(6),
    PRIMARY KEY (run_id),
    UNIQUE KEY uq_runs_slot (slot),
    UNIQUE KEY uq_runs_start_key (start_key),
    INDEX idx_runs_disposed_at (disposed_at),
    INDEX idx_runs_live_idle (run_kind, timed_out, last_activity_utc, run_id, has_members, retained)
) COLLATE=utf8mb4_uca1400_ai_ci;

CREATE TABLE run_enrollments (
    character_id VARCHAR(64) NOT NULL,
    run_id VARCHAR(64) NOT NULL,
    PRIMARY KEY (character_id),
    INDEX idx_normal_enrollment_run (run_id)
) COLLATE=utf8mb4_uca1400_ai_ci;

CREATE TABLE run_recipients (
    run_id VARCHAR(64) NOT NULL,
    character_id VARCHAR(64) NOT NULL,
    roster_order INT NOT NULL,
    disposition VARCHAR(16) NOT NULL DEFAULT '',
    penalty_until DATETIME(6),
    recipient_json JSON NOT NULL,
    PRIMARY KEY (run_id, character_id),
    INDEX idx_normal_recipient_penalty (character_id, disposition, penalty_until)
) COLLATE=utf8mb4_uca1400_ai_ci;

-- Receipts outlive a run's state until the run is retired, so there is no foreign key.
CREATE TABLE run_receipts (
    run_id VARCHAR(64) NOT NULL,
    command_id VARBINARY(128) NOT NULL,
    actor_id VARCHAR(64) NOT NULL,
    player_id VARCHAR(64) NOT NULL,
    receipt_json JSON NOT NULL,
    PRIMARY KEY (run_id, command_id)
) COLLATE=utf8mb4_uca1400_ai_ci;

-- Replays

CREATE TABLE replay_scene_sources (
    run_id VARCHAR(64) NOT NULL,
    scene_count INT NOT NULL DEFAULT 0,
    PRIMARY KEY (run_id)
) COLLATE=utf8mb4_uca1400_ai_ci;

-- Immutable scenes in the order of committed operations. Replays outlive runs, so there is no foreign key.
CREATE TABLE replay_scenes (
    run_id VARCHAR(64) NOT NULL,
    seq INT NOT NULL,
    command_id VARBINARY(128) NOT NULL,
    scene_json MEDIUMTEXT COLLATE utf8mb4_bin NOT NULL,
    PRIMARY KEY (run_id, seq),
    UNIQUE KEY uq_replay_scene_command (run_id, command_id)
) COLLATE=utf8mb4_uca1400_ai_ci;

-- status is pending, published (it became the slot) or superseded; seq orders the exits of a recipient.
CREATE TABLE replay_archive_copies (
    seq BIGINT NOT NULL AUTO_INCREMENT,
    id VARCHAR(64) NOT NULL,
    recipient_id VARCHAR(64) NOT NULL,
    run_id VARCHAR(64) NOT NULL,
    command_id VARBINARY(128) NOT NULL,
    prefix_len INT NOT NULL,
    status VARCHAR(16) NOT NULL DEFAULT 'pending',
    PRIMARY KEY (seq),
    UNIQUE KEY uq_replay_copy_id (id),
    UNIQUE KEY uq_replay_copy_command (run_id, command_id),
    INDEX idx_replay_copy_recipient (recipient_id, status, seq)
) COLLATE=utf8mb4_uca1400_ai_ci;

CREATE TABLE replay_latest_slots (
    recipient_id VARCHAR(64) NOT NULL,
    copy_id VARCHAR(64) NOT NULL,
    copy_seq BIGINT NOT NULL,
    PRIMARY KEY (recipient_id)
) COLLATE=utf8mb4_uca1400_ai_ci;

-- News, photos and the exile board

CREATE TABLE news_articles (
    id VARCHAR(32) NOT NULL,
    category VARCHAR(50) NOT NULL DEFAULT 'announcement',
    title VARCHAR(600) NOT NULL,
    content TEXT NOT NULL,
    published_at DATETIME(6) NOT NULL,
    PRIMARY KEY (id),
    INDEX idx_news_published_at (published_at DESC)
) COLLATE=utf8mb4_uca1400_ai_ci;

CREATE TABLE character_photos (
    id CHAR(32) NOT NULL,
    character_id CHAR(32) NOT NULL,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    capture_json JSON,
    PRIMARY KEY (id),
    INDEX idx_character_photos_char (character_id, created_at DESC),
    CONSTRAINT fk_char_photos_character FOREIGN KEY (character_id) REFERENCES characters (id) ON DELETE CASCADE
) COLLATE=utf8mb4_uca1400_ai_ci;

CREATE TABLE screenshot_feed (
    seq BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    id CHAR(32) NOT NULL,
    capture_json JSON NOT NULL,
    created_at DATETIME(6) NOT NULL,
    PRIMARY KEY (seq),
    UNIQUE KEY id (id),
    INDEX idx_screenshot_feed_seq (seq DESC)
) COLLATE=utf8mb4_uca1400_ai_ci;

-- Its row is locked to keep the size limit of the feed.
CREATE TABLE screenshot_feed_lock (
    id TINYINT NOT NULL,
    PRIMARY KEY (id)
) COLLATE=utf8mb4_unicode_ci;

INSERT INTO screenshot_feed_lock (id) VALUES (1);

CREATE TABLE contest_rounds (
    round INT NOT NULL,
    status VARCHAR(32) NOT NULL DEFAULT 'preparing',
    start_time TIMESTAMP NOT NULL,
    end_time TIMESTAMP NOT NULL,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    PRIMARY KEY (round),
    INDEX idx_contest_rounds_status (status)
) COLLATE=utf8mb4_uca1400_ai_ci;

INSERT INTO contest_rounds (round, start_time, end_time)
VALUES (1, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP + INTERVAL 10 DAY);

-- Titles compare exactly, like character names.
CREATE TABLE contest_entries (
    id CHAR(32) NOT NULL,
    round INT NOT NULL,
    character_id CHAR(32) NOT NULL,
    character_name VARCHAR(64) NOT NULL,
    guild_id CHAR(32) NOT NULL DEFAULT '',
    guild_name VARCHAR(64) NOT NULL DEFAULT '',
    title VARCHAR(128) COLLATE utf8mb4_nopad_bin NOT NULL,
    photo_id CHAR(32) NOT NULL,
    votes INT NOT NULL DEFAULT 0,
    ranking INT NOT NULL DEFAULT 0,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    capture_json JSON,
    PRIMARY KEY (id),
    UNIQUE KEY uq_contest_entries_round_char (round, character_id),
    UNIQUE KEY uq_contest_entries_round_title (round, title),
    INDEX idx_contest_entries_round_votes (round, votes DESC, created_at),
    INDEX fk_contest_entries_character (character_id),
    CONSTRAINT fk_contest_entries_character FOREIGN KEY (character_id) REFERENCES characters (id) ON DELETE CASCADE
) COLLATE=utf8mb4_uca1400_ai_ci;

CREATE TABLE contest_votes (
    id CHAR(32) NOT NULL,
    round INT NOT NULL,
    entry_id CHAR(32) NOT NULL,
    voter_character_id CHAR(32) NOT NULL,
    voter_character_name VARCHAR(64) NOT NULL,
    comment VARCHAR(500) NOT NULL DEFAULT '',
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (id),
    UNIQUE KEY uq_contest_votes_round_voter (round, voter_character_id),
    INDEX idx_contest_votes_entry (entry_id),
    INDEX fk_contest_votes_voter (voter_character_id),
    CONSTRAINT fk_contest_votes_entry FOREIGN KEY (entry_id) REFERENCES contest_entries (id) ON DELETE CASCADE,
    CONSTRAINT fk_contest_votes_voter FOREIGN KEY (voter_character_id) REFERENCES characters (id) ON DELETE CASCADE
) COLLATE=utf8mb4_uca1400_ai_ci;

CREATE TABLE contest_legends (
    round INT NOT NULL,
    entry_id CHAR(32) NOT NULL,
    title VARCHAR(128) NOT NULL,
    character_id CHAR(32) NOT NULL,
    character_name VARCHAR(64) NOT NULL,
    guild_name VARCHAR(64) NOT NULL DEFAULT '',
    votes INT NOT NULL,
    settled_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    capture_json JSON,
    PRIMARY KEY (round),
    INDEX idx_contest_legends_char (character_id)
) COLLATE=utf8mb4_uca1400_ai_ci;

-- updated_at is the last write to the board, which limits withdrawals.
CREATE TABLE exile_board (
    id VARCHAR(16) NOT NULL,
    updated_at DATETIME(6),
    PRIMARY KEY (id)
) COLLATE=utf8mb4_uca1400_ai_ci;

INSERT INTO exile_board (id) VALUES ('global');

-- Applicants and voters have no foreign key: their rows outlive them. A deleted target ends the petition.
CREATE TABLE exile_petitions (
    seq BIGINT NOT NULL AUTO_INCREMENT,
    id CHAR(32) NOT NULL,
    applicant_id CHAR(32) NOT NULL,
    applicant_name VARCHAR(32) COLLATE utf8mb4_bin NOT NULL,
    target_id CHAR(32) NOT NULL,
    target_name VARCHAR(32) COLLATE utf8mb4_bin NOT NULL,
    reason VARCHAR(500) COLLATE utf8mb4_bin NOT NULL,
    created_at DATETIME(6) NOT NULL,
    PRIMARY KEY (seq),
    UNIQUE KEY uq_exile_petition_id (id),
    UNIQUE KEY uq_exile_petition_target (target_id),
    INDEX idx_exile_petition_applicant (applicant_id),
    CONSTRAINT fk_exile_petition_target FOREIGN KEY (target_id) REFERENCES characters (id) ON DELETE CASCADE
) COLLATE=utf8mb4_uca1400_ai_ci;

CREATE TABLE exile_votes (
    seq BIGINT NOT NULL AUTO_INCREMENT,
    petition_id CHAR(32) NOT NULL,
    voter_id CHAR(32) NOT NULL,
    voter_name VARCHAR(32) COLLATE utf8mb4_bin NOT NULL,
    approve BOOLEAN NOT NULL,
    voted_at DATETIME(6) NOT NULL,
    PRIMARY KEY (seq),
    UNIQUE KEY uq_exile_vote (petition_id, voter_id),
    INDEX idx_exile_vote_voter (voter_id),
    CONSTRAINT fk_exile_vote_petition FOREIGN KEY (petition_id) REFERENCES exile_petitions (id) ON DELETE CASCADE
) COLLATE=utf8mb4_uca1400_ai_ci;

-- Sentences that have not yet reached the sleep timer.
CREATE TABLE exile_sentences (
    character_id CHAR(32) NOT NULL,
    sleep_until DATETIME(6) NOT NULL,
    PRIMARY KEY (character_id),
    CONSTRAINT fk_exile_sentence_character FOREIGN KEY (character_id) REFERENCES characters (id) ON DELETE CASCADE
) COLLATE=utf8mb4_uca1400_ai_ci;

INSERT IGNORE INTO schema_migrations (version) VALUES ('001_baseline');
