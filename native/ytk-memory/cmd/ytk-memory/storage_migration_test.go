package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestStandaloneMigrationCopyPreservesSourceAndData(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(dir, "legacy.sqlite")
	target := filepath.Join(dir, "migrated.sqlite")
	if err = createStorage(source); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", source)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO sessions(id,workspace_id,started_at) VALUES ('s1','demo','2026-01-01'); DROP INDEX memory_items_lifecycle_idx;`)
	closeErr := db.Close()
	if err != nil || closeErr != nil {
		t.Fatalf("legacy fixture: %v %v", err, closeErr)
	}
	if err = inspectStorage(source); err == nil {
		t.Fatal("legacy schema unexpectedly ready")
	}
	before, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	args := []string{"--project", "demo", "--database", source, "--to", target, "--json"}
	if err = runStorageMigration(args, &bytes.Buffer{}); err == nil {
		t.Fatal("missing confirmation accepted")
	}
	var out bytes.Buffer
	args = append(args, "--confirm")
	if err = runStorageMigration(args, &out); err != nil {
		t.Fatal(err)
	}
	var report snapshotReport
	if err = json.Unmarshal(out.Bytes(), &report); err != nil || report.Operation != "storage-migrate-copy" || report.Status != "migrated-copy" || report.Destination != target {
		t.Fatalf("%+v %v", report, err)
	}
	if err = inspectStorage(target); err != nil {
		t.Fatal(err)
	}
	db, err = sql.Open("sqlite", target)
	if err != nil {
		t.Fatal(err)
	}
	var count int
	err = db.QueryRow("SELECT count(*) FROM sessions WHERE id='s1' AND workspace_id='demo'").Scan(&count)
	closeErr = db.Close()
	if err != nil || closeErr != nil || count != 1 {
		t.Fatalf("session lost: %d %v %v", count, err, closeErr)
	}
	after, err := os.ReadFile(source)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("source changed", err)
	}
	if err = runStorageMigration(args, &bytes.Buffer{}); err == nil {
		t.Fatal("existing destination accepted")
	}
}

func TestStandaloneMigrationRejectsUnrelatedDatabase(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(dir, "unrelated.sqlite")
	target := filepath.Join(dir, "migrated.sqlite")
	db, err := sql.Open("sqlite", source)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec("CREATE TABLE unrelated (id INTEGER)")
	closeErr := db.Close()
	if err != nil || closeErr != nil {
		t.Fatalf("fixture: %v %v", err, closeErr)
	}
	args := []string{"--project", "demo", "--database", source, "--to", target, "--json", "--confirm"}
	if err = runStorageMigration(args, &bytes.Buffer{}); err == nil {
		t.Fatal("unrelated database accepted")
	}
	if _, err = os.Stat(target); !os.IsNotExist(err) {
		t.Fatal("migration published invalid database", err)
	}
}
