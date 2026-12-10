package database

import (
	"database/sql"
	"errors"
)

type GvGRepository struct {
	db *sql.DB
}

func NewGvGRepository(db *sql.DB) (*GvGRepository, error) {
	if db == nil {
		return nil, errors.New("nil database connection")
	}
	return &GvGRepository{db: db}, nil
}
