-- The one row that creating a helper board's first request locks; an empty board has no row of its own.
CREATE TABLE IF NOT EXISTS helper_board_lock (
    id TINYINT NOT NULL,
    PRIMARY KEY (id)
);
