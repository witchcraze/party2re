package database

import (
	"database/sql"
	"errors"
)

// ChallengeRepository persists the Challenge stages' world records.
type ChallengeRepository struct {
	db *sql.DB
}

func NewChallengeRepository(db *sql.DB) (*ChallengeRepository, error) {
	if db == nil {
		return nil, errors.New("database is nil")
	}
	return &ChallengeRepository{db: db}, nil
}
