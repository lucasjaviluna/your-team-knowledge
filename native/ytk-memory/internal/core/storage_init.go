package core

import (
	"context"
	"errors"
)

// InitializePrivateDatabase initializes an exclusively reserved, empty private
// staging file. The caller owns that file and must never use an existing DB.
// Use a standalone rollback-journal database for publication; the ordinary
// Open migrator can enable WAL again when the host starts using it.
func InitializePrivateDatabase(path string) error {
	st, err := Open(path, nil)
	if err != nil {
		return err
	}
	return finalizePrivateDatabase(st)
}

// MigratePrivateSnapshot upgrades only a caller-owned private snapshot. Refuse
// incompatible layouts, missing core tables and integrity failures before writes.
func MigratePrivateSnapshot(path string) error {
	ctx := context.Background()
	source, err := OpenReadOnly(path, nil)
	if err != nil {
		return err
	}
	inspection, inspectErr := source.InspectSchema(ctx)
	integrityErr := source.IntegrityCheck(ctx)
	var tables int
	tableErr := source.db.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type='table' AND name IN ('sessions','memory_items')`).Scan(&tables)
	closeErr := source.Close()
	if inspectErr != nil || integrityErr != nil || tableErr != nil || closeErr != nil || tables != 2 || len(inspection.Incompatibilities) != 0 {
		return errors.New("snapshot schema cannot be migrated safely")
	}
	st, err := OpenExisting(path, nil)
	if err != nil {
		return err
	}
	if err = st.IntegrityCheck(ctx); err != nil {
		_ = st.Close()
		return err
	}
	return finalizePrivateDatabase(st)
}

func finalizePrivateDatabase(st *Store) error {
	st.db.SetMaxOpenConns(1)
	inspection, err := st.InspectSchema(context.Background())
	if err != nil || !inspection.Ready {
		_ = st.Close()
		return errors.New("initialized database schema is not ready")
	}
	var mode string
	err = st.db.QueryRowContext(context.Background(), "PRAGMA journal_mode = DELETE").Scan(&mode)
	closeErr := st.Close()
	if err != nil || closeErr != nil || mode != "delete" {
		return errors.New("cannot finalize standalone database")
	}
	return nil
}
