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
