package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/corporate-knowledge/ytk-memory/internal/core"
)

func TestStandaloneStorageLifecycle(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "memory.sqlite")
	args := []string{"--project", "demo", "--database", path, "--area", "engineering", "--json"}
	call := func(command string, flags ...string) storageReport {
		t.Helper()
		var b bytes.Buffer
		err := runStorage(command, append(append([]string{}, args...), flags...), &b)
		if err != nil {
			t.Fatal(err)
		}
		var report storageReport
		if err = json.Unmarshal(b.Bytes(), &report); err != nil {
			t.Fatal(err)
		}
		if report.Schema != 1 || report.ProjectID != "demo" || report.Area != "engineering" || report.Operation != command {
			t.Fatalf("wrong report: %+v", report)
		}
		return report
	}
	if r := call("init", "--dry-run"); r.Status != "create" {
		t.Fatalf("%+v", r)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatal("preview changed filesystem", err)
	}
	if r := call("init", "--confirm", "--expect", "create"); r.Status != "created" {
		t.Fatalf("%+v", r)
	}
	before, err := os.ReadFile(path)
	if err != nil || len(before) == 0 {
		t.Fatal("missing DB", err)
	}
	if r := call("storage-doctor"); r.Status != "ready" {
		t.Fatalf("%+v", r)
	}
	if r := call("init", "--dry-run"); r.Status != "reuse" {
		t.Fatalf("%+v", r)
	}
	if r := call("init", "--confirm", "--expect", "reuse"); r.Status != "reused" {
		t.Fatalf("%+v", r)
	}
	if err := runStorage("init", append(args, "--confirm", "--expect", "create"), &bytes.Buffer{}); err == nil {
		t.Fatal("changed preview accepted")
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("existing database changed", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		switch entry.Name() {
		case "memory.sqlite", "memory.sqlite-wal", "memory.sqlite-shm":
		default:
			t.Fatal("unexpected host config or staging", entry.Name())
		}
	}
}

func TestStandaloneStorageRejectsUnsafeOrMissingDatabase(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "missing.sqlite")
	args := []string{"--project", "demo", "--database", path, "--json"}
	for _, c := range []struct {
		command string
		flags   []string
	}{
		{"storage-doctor", nil}, {"init", nil}, {"init", []string{"--confirm", "--dry-run"}}, {"storage-doctor", []string{"--confirm"}},
		{"init", []string{"--confirm", "--expect", "reuse"}},
	} {
		var b bytes.Buffer
		if err := runStorage(c.command, append(append([]string{}, args...), c.flags...), &b); err == nil {
			t.Fatal("expected rejection", c)
		}
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("missing database was created")
	}
	if err := os.WriteFile(path+"-wal", []byte("orphan"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := runStorage("init", append(args, "--confirm", "--expect", "create"), &bytes.Buffer{}); err == nil {
		t.Fatal("orphan accepted")
	}
	if err := os.Remove(path + "-wal"); err != nil {
		t.Fatal(err)
	}
	for _, data := range [][]byte{nil, []byte("not a database")} {
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		if err := runStorage("init", append(args, "--confirm", "--expect", "reuse"), &bytes.Buffer{}); err == nil {
			t.Fatal("invalid database accepted")
		}
		got, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(got, data) {
			t.Fatal("invalid DB replaced", err)
		}
	}
	for _, bad := range []string{"relative.sqlite", filepath.Join(dir, "absent", "x.sqlite"), path + "?mode=rw"} {
		if err := runStorage("init", []string{"--project", "demo", "--database", bad, "--json", "--dry-run"}, &bytes.Buffer{}); err == nil {
			t.Fatal("unsafe path accepted", bad)
		}
	}
}

func TestCreateStorageNeverReplacesExistingDestination(t *testing.T) {
	path := filepath.Join(t.TempDir(), "memory.sqlite")
	if err := os.WriteFile(path, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := createStorage(path); err == nil {
		t.Fatal("expected exclusive publication failure")
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "keep" {
		t.Fatal("destination replaced", err)
	}
}

func TestStandaloneMCPIgnoresHostScope(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "memory.sqlite")
	t.Setenv("YTK_MEMORY_PROJECT_ID", "wrong")
	t.Setenv("YTK_MEMORY_DATABASE", filepath.Join(dir, "other.sqlite"))
	t.Setenv("YTK_MEMORY_AREA", "wrong")
	if _, err := resolveStandaloneMCP("demo", path, ""); err == nil {
		t.Fatal("missing database accepted")
	}
	if _, err := core.OpenExisting(path, nil); err == nil {
		t.Fatal("mode=rw created missing file")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("missing database was created")
	}
	if err := createStorage(path); err != nil {
		t.Fatal(err)
	}
	cfg, err := resolveStandaloneMCP("demo", path, "")
	if err != nil {
		t.Fatal(err)
	}
	expected, err := storagePath(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.project != "demo" || cfg.area != "" || cfg.database != expected {
		t.Fatalf("wrong explicit scope: %+v", cfg)
	}
	st, err := core.OpenExisting(cfg.database, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = st.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestStandaloneBackupNeverReplaces(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(dir, "source.sqlite")
	target := filepath.Join(dir, "copy.sqlite")
	if err = createStorage(source); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	args := []string{"--project", "demo", "--database", source, "--to", target, "--json"}
	if err = runStorageBackup(args, &bytes.Buffer{}); err == nil {
		t.Fatal("missing confirmation")
	}
	var out bytes.Buffer
	args = append(args, "--confirm")
	if err = runStorageBackup(args, &out); err != nil {
		t.Fatal(err)
	}
	var report snapshotReport
	if err = json.Unmarshal(out.Bytes(), &report); err != nil || report.Status != "backed-up" || report.Destination != target {
		t.Fatalf("%+v %v", report, err)
	}
	if err = inspectStorage(target); err != nil {
		t.Fatal(err)
	}
	copyBefore, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if err = runStorageBackup(args, &bytes.Buffer{}); err == nil {
		t.Fatal("existing destination accepted")
	}
	copyAfter, _ := os.ReadFile(target)
	after, _ := os.ReadFile(source)
	if !bytes.Equal(before, after) || !bytes.Equal(copyBefore, copyAfter) {
		t.Fatal("source or destination modified")
	}
}
