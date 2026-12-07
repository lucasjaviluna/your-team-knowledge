package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"os"
	"path/filepath"

	"github.com/corporate-knowledge/ytk-memory/internal/core"
)

// A backup/restore-to-new-file copies the entire database, not just the
// project/area labels. Never replaces an existing DB or edits host config.
type snapshotReport struct {
	storageReport
	Destination string `json:"destination"`
}

func runStorageBackup(args []string, output io.Writer) error {
	return runStorageSnapshot("storage-backup", args, output)
}

func runStorageMigration(args []string, output io.Writer) error {
	return runStorageSnapshot("storage-migrate-copy", args, output)
}

// Both operations stage a consistent copy. Only the migration command may
// apply the target migrator, exclusively to that private copy.
func runStorageSnapshot(operation string, args []string, output io.Writer) error {
	migrate := operation == "storage-migrate-copy"
	fs := flag.NewFlagSet(operation, flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	project := fs.String("project", "", "explicit project label")
	area := fs.String("area", "", "explicit area label")
	database := fs.String("database", "", "existing source")
	to := fs.String("to", "", "new destination")
	confirm := fs.Bool("confirm", false, "approve full database snapshot")
	jsonOutput := fs.Bool("json", false, "JSON report")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || !*confirm || !*jsonOutput || !storageLabel(*project, 200) ||
		(*area != "" && !storageLabel(*area, 100)) {
		return errors.New("storage snapshot requires explicit source, new destination, scope, --confirm and --json")
	}
	source, err := storagePath(*database)
	if err != nil || source != *database {
		return errors.New("source must be canonical")
	}
	target, err := storagePath(*to)
	if err != nil || target != *to || source == target {
		return errors.New("destination must be canonical and distinct")
	}
	exists, err := storageExists(source)
	if err != nil || !exists {
		return errors.New("source missing or invalid")
	}
	for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
		if _, err := os.Lstat(target + suffix); !os.IsNotExist(err) {
			return errors.New("destination or sidecar exists; no replacement")
		}
	}
	before, err := os.Lstat(source)
	if err != nil {
		return err
	}
	stage, err := os.MkdirTemp(filepath.Dir(target), ".ytk-backup-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	temp := filepath.Join(stage, "memory.sqlite")
	st, err := core.OpenSnapshotSource(source)
	if err != nil {
		return err
	}
	inspection, inspectErr := st.InspectSchema(context.Background())
	if inspectErr != nil || (!migrate && !inspection.Ready) || (migrate && len(inspection.Incompatibilities) != 0) {
		st.Close()
		return errors.New("source schema not ready; no migration")
	}
	_, backupErr := st.Backup(context.Background(), temp)
	closeErr := st.Close()
	if backupErr != nil || closeErr != nil {
		return errors.New("snapshot failed")
	}
	status := "backed-up"
	if migrate {
		if err = core.MigratePrivateSnapshot(temp); err != nil {
			return errors.New("private snapshot migration failed; source preserved")
		}
		status = "migrated-copy"
	}
	check, err := core.OpenReadOnly(temp, nil)
	if err != nil {
		return err
	}
	schema, schemaErr := check.InspectSchema(context.Background())
	integrityErr := check.IntegrityCheck(context.Background())
	closeErr = check.Close()
	if schemaErr != nil || !schema.Ready || integrityErr != nil || closeErr != nil {
		return errors.New("snapshot validation failed")
	}
	entries, err := os.ReadDir(stage)
	if err != nil || len(entries) != 1 || entries[0].Name() != "memory.sqlite" {
		return errors.New("snapshot has unexpected sidecars")
	}
	if err = os.Chmod(temp, 0600); err != nil {
		return err
	}
	file, err := os.OpenFile(temp, os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	syncErr := file.Sync()
	closeErr = file.Close()
	if syncErr != nil || closeErr != nil {
		return errors.New("snapshot sync failed")
	}
	current, err := os.Lstat(source)
	if err != nil || !os.SameFile(before, current) {
		return errors.New("source replaced")
	}
	for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
		if _, err := os.Lstat(target + suffix); !os.IsNotExist(err) {
			return errors.New("destination changed; no replacement")
		}
	}
	if err = os.Link(temp, target); err != nil {
		return errors.New("exclusive snapshot publication failed")
	}
	return json.NewEncoder(output).Encode(snapshotReport{
		storageReport: storageReport{Schema: 1, Operation: operation, Status: status, ProjectID: *project, Database: source, Area: *area},
		Destination:   target,
	})
}
