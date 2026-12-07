package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/corporate-knowledge/ytk-memory/internal/core"
)

// Host-independent storage contract. Project and area are explicit scope labels,
// not proof of ownership or exclusive membership in a multi-project database.
type storageReport struct {
	Schema    int    `json:"schema"`
	Operation string `json:"operation"`
	Status    string `json:"status"`
	ProjectID string `json:"projectId"`
	Database  string `json:"database"`
	Area      string `json:"area,omitempty"`
}

func storageLabel(value string, max int) bool {
	return value != "" && value == strings.TrimSpace(value) && len([]rune(value)) <= max &&
		strings.IndexFunc(value, unicode.IsControl) < 0
}

// Require explicit absolute path and existing canonical parent. No host
// configuration discovery, automatic directory creation, URI or DSN options.
func storagePath(value string) (string, error) {
	if !filepath.IsAbs(value) || strings.ContainsAny(value, "?#") || strings.IndexFunc(value, unicode.IsControl) >= 0 {
		return "", errors.New("storage requires an explicit absolute database path without URI options")
	}
	clean := filepath.Clean(value)
	parent, err := filepath.EvalSymlinks(filepath.Dir(clean))
	if err != nil {
		return "", errors.New("database parent must exist")
	}
	parent, err = filepath.Abs(parent)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(parent)
	if err != nil || !info.IsDir() {
		return "", errors.New("database parent must be a directory")
	}
	return filepath.Join(parent, filepath.Base(clean)), nil
}

func storageExists(path string) (bool, error) {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return false, errors.New("existing database is not a nonempty regular file; inspect manually")
	}
	return true, nil
}

func inspectStorage(path string) error {
	st, err := core.OpenReadOnly(path, nil)
	if err != nil {
		return errors.New("database cannot be inspected read-only")
	}
	inspection, inspectErr := st.InspectSchema(context.Background())
	closeErr := st.Close()
	if inspectErr != nil || closeErr != nil || !inspection.Ready {
		return errors.New("database schema is not ready; use explicit maintenance, not init")
	}
	return nil
}

// Initialize using YTK's existing migrator on a private sibling directory.
// Publish a completed DB without replacing an existing path. Hard-link support
// is required; no fallback to a replacing rename or in-place migration.
func createStorage(path string) error {
	stage, err := os.MkdirTemp(filepath.Dir(path), ".ytk-init-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	temp := filepath.Join(stage, "memory.sqlite")
	file, err := os.OpenFile(temp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	if err = file.Close(); err != nil {
		return err
	}
	if err = core.InitializePrivateDatabase(temp); err != nil {
		return err
	}
	// A standalone database must contain all committed data, not depend on
	// unlinked WAL/SHM files. Fail closed if the driver leaves sidecars.
	entries, err := os.ReadDir(stage)
	if err != nil || len(entries) != 1 || entries[0].Name() != "memory.sqlite" {
		return errors.New("database initialization left sidecars; cannot publish")
	}
	file, err = os.OpenFile(temp, os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	err = file.Sync()
	closeErr := file.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err = os.Link(temp, path); err != nil {
		return errors.New("cannot exclusively publish database; inspect destination and filesystem")
	}
	return nil
}

func runStorage(command string, args []string, output io.Writer) error {
	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	project := fs.String("project", "", "explicit project ID")
	database := fs.String("database", "", "absolute SQLite path")
	area := fs.String("area", "", "optional area")
	dryRun := fs.Bool("dry-run", false, "preview new database or reuse")
	confirm := fs.Bool("confirm", false, "authorize init")
	expect := fs.String("expect", "", "reviewed init action: create or reuse")
	jsonOutput := fs.Bool("json", false, "machine-readable report")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || !*jsonOutput || !storageLabel(*project, 200) ||
		(*area != "" && !storageLabel(*area, 100)) {
		return errors.New("usage: init --project ID --database ABSOLUTE_PATH [--area AREA] --json --dry-run|--confirm --expect create|reuse; storage-doctor requires explicit scope and --json")
	}
	if (command == "init" && *dryRun == *confirm) || (command == "storage-doctor" && (*dryRun || *confirm)) {
		return errors.New("init requires exactly one of --dry-run or --confirm; storage-doctor accepts neither")
	}
	if (*confirm && *expect != "create" && *expect != "reuse") || (!*confirm && *expect != "") {
		return errors.New("confirmed init requires --expect create or reuse from the preview")
	}
	path, err := storagePath(*database)
	if err != nil {
		return err
	}
	exists, err := storageExists(path)
	if err != nil {
		return err
	}
	if *confirm && (exists != (*expect == "reuse")) {
		return errors.New("database existence changed since preview; no init performed")
	}
	report := storageReport{Schema: 1, Operation: command, ProjectID: *project, Database: path, Area: *area}
	if exists {
		if err = inspectStorage(path); err != nil {
			return err
		}
		switch {
		case command == "storage-doctor":
			report.Status = "ready"
		case *dryRun:
			report.Status = "reuse"
		default:
			report.Status = "reused"
		}
	} else {
		if command == "storage-doctor" {
			return errors.New("database missing; no creation requested")
		}
		// Orphan sidecars are a repair concern, not a new database.
		for _, suffix := range []string{"-wal", "-shm", "-journal"} {
			if _, err := os.Lstat(path + suffix); !os.IsNotExist(err) {
				return errors.New("database sidecar exists or cannot be inspected; repair manually")
			}
		}
		if *dryRun {
			report.Status = "create"
		} else {
			if err = createStorage(path); err != nil {
				return err
			}
			report.Status = "created"
		}
	}
	if err = json.NewEncoder(output).Encode(report); err != nil {
		return fmt.Errorf("storage operation completed but report could not be written: %w", err)
	}
	return nil
}

// resolveStandaloneMCP does not discover workspace files or environment scope.
// Missing or incompatible storage is never initialized by MCP startup.
func resolveStandaloneMCP(project, database, area string) (config, error) {
	if !storageLabel(project, 200) || (area != "" && !storageLabel(area, 100)) {
		return config{}, errors.New("standalone MCP requires explicit project and valid area")
	}
	path, err := storagePath(database)
	if err != nil {
		return config{}, err
	}
	exists, err := storageExists(path)
	if err != nil || !exists {
		return config{}, errors.New("standalone MCP requires an existing regular database")
	}
	if err = inspectStorage(path); err != nil {
		return config{}, err
	}
	root, err := os.Getwd()
	if err != nil {
		return config{}, err
	}
	return config{project: project, database: path, area: area, root: root}, nil
}
