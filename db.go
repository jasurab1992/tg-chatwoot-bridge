package main

import (
	"database/sql"
	"fmt"

	_ "modernc.org/sqlite"
)

type DB struct {
	*sql.DB
}

func initDB(path string) (*DB, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open db: %w", err)
	}

	_, err = db.Exec(`
		CREATE TABLE IF NOT EXISTS conversations (
			tg_user_id     INTEGER PRIMARY KEY,
			tg_access_hash INTEGER NOT NULL DEFAULT 0,
			cw_conv_id     INTEGER NOT NULL UNIQUE
		)
	`)
	if err != nil {
		return nil, fmt.Errorf("create table: %w", err)
	}

	return &DB{db}, nil
}

func (db *DB) GetConvID(tgUserID int64) (int64, bool) {
	var convID int64
	err := db.QueryRow(
		"SELECT cw_conv_id FROM conversations WHERE tg_user_id = ?", tgUserID,
	).Scan(&convID)
	return convID, err == nil
}

func (db *DB) GetTGUser(cwConvID int64) (userID, accessHash int64, ok bool) {
	err := db.QueryRow(
		"SELECT tg_user_id, tg_access_hash FROM conversations WHERE cw_conv_id = ?", cwConvID,
	).Scan(&userID, &accessHash)
	return userID, accessHash, err == nil
}

func (db *DB) SaveMapping(tgUserID, tgAccessHash, cwConvID int64) error {
	_, err := db.Exec(
		"INSERT OR REPLACE INTO conversations (tg_user_id, tg_access_hash, cw_conv_id) VALUES (?, ?, ?)",
		tgUserID, tgAccessHash, cwConvID,
	)
	return err
}
