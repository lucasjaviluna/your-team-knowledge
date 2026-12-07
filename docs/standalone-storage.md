# Standalone storage contract (schema 1)

For independent harnesses that manage their own MCP registration. Requires an explicit absolute database path with existing parent, project ID and optional area. No host setup, config discovery, changes to AGENTS.md, skills, other hosts or MCP registry. Do not use `setup pi` for this integration.

```
ytk-memory init --project demo --database /absolute/path/memory.sqlite --json --dry-run
ytk-memory init --project demo --database /absolute/path/memory.sqlite --json --confirm --expect create
ytk-memory storage-doctor --project demo --database /absolute/path/memory.sqlite --json
```

Use `--expect reuse` if preview reported reuse. Preview emits schema:1, operation:init, status:create|reuse, projectId, canonical database path, optional area. Confirmation emits created|reused; doctor emits ready. Nonzero exit means stop; never retry blindly after timeout/output failure. Inspect actual filesystem before retrying. A preview of an existing DB and doctor open read-only with no migrations; SQLite may use journal sidecars. Ready means inspected schema, not full integrity, exclusive ownership, identity or semantic compatibility. Scope labels do not attest that existing data belong to that project. An old/incompatible/missing/corrupt database is not repaired automatically. Create uses existing YTK migrations on private staging, finalizes standalone DB, and publishes via exclusive hard link; no overwrite fallback. Existing parent and hard-link-capable filesystem required. No isolation against concurrent hostile processes or crash-durability guarantee. The caller must approve exact scope and target, verify trusted binary, validate response, and authorize its own registry and later MCP startup separately. No release approval is implied by this code. CI and signed-release/pilot validation required.

## Standalone MCP

`ytk-memory mcp --standalone --project demo --database /absolute/path/memory.sqlite [--area engineering]` ignores host config and environment scope (omitted area stays empty). Requires an existing schema-ready database, then opens with SQLite mode=rw to prevent missing-path creation. MCP is a writable service and may use WAL and normal migrations; explicit startup consent still required. The default `mcp` mode remains unchanged for existing hosts. Schema checks and mode=rw do not isolate hostile same-user races. A signed compatible release still needs approval.

### Standalone backup

`ytk-memory storage-backup --project ID --database ABSOLUTE_SOURCE --to ABSOLUTE_NEW_FILE --json --confirm` (optional `--area`). Copies the entire SQLite database, including other projects and committed WAL data, with VACUUM INTO from a read-only source without migrations. Validates schema and quick_check in private staging and publishes exclusively; no overwrite or host configuration. The same command can restore a snapshot into a NEW file, never replace an active database. No compatibility guarantee across schemas; no migration or in-place rollback. A nonzero exit may occur after publication; inspect before retry. No release approval implied.

### Standalone migration copy

`ytk-memory storage-migrate-copy --project ID --database ABSOLUTE_SNAPSHOT --to ABSOLUTE_NEW_FILE --json --confirm` (optional `--area`) produces schema:1, operation:storage-migrate-copy, status:migrated-copy, exact scope, source and destination. The caller must verify the source version and independently approve the target's migration path. The native command snapshots without source writes; checks that the staged copy contains core YTK tables, has no known incompatible layout and passes quick_check; runs only the target's existing migrator on the private copy; finalizes rollback-journal mode; validates schema/integrity and publishes exclusively. An already compatible copy is allowed. No downgrade or arbitrary schema conversion is promised. No automatic rebind or source freeze: concurrent writes after the snapshot are not included. A failed output after publication requires inspection, not replay. The source and prior backups stay intact. No release approval implied.
