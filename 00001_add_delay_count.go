package main

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/pressly/goose/v3"
)

func init() {
	goose.AddMigrationContext(addDelayColumnUp, addDelayColumnDown)
}

func addDelayColumnUp(ctx context.Context, tx *sql.Tx) error {
	exists, err := columnExists(tx, "tasks", "delay_count")
	if err != nil {
		return err
	}
	if exists {
		return nil
	}
	_, err = tx.ExecContext(ctx, "ALTER TABLE tasks ADD COLUMN delay_count INTEGER NOT NULL DEFAULT 0")
	return err
}

func addDelayColumnDown(ctx context.Context, tx *sql.Tx) error {
	// SQLite does not support DROP COLUMN in older versions; no-op for safety.
	return nil
}

func columnExists(tx *sql.Tx, table, column string) (bool, error) {
	rows, err := tx.Query("PRAGMA table_info(" + table + ")")
	if err != nil {
		return false, fmt.Errorf("check column: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull, pk int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			return false, err
		}
		if name == column {
			return true, nil
		}
	}
	return false, rows.Err()
}
