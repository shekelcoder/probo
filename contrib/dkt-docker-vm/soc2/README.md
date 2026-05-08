# SOC 2 Seeder for the dkt-docker-vm Probo deployment

This directory contains everything needed to seed the running Probo
deployment at `https://docker-vm.taila7f773.ts.net` with SOC 2 controls and
evidence, and to export that data for migration to a different deployment.

## Files

| File | Purpose |
|---|---|
| `evidence-manifest.json` | Inventory of `Type1-Evidence/2026-05-06/` produced once by an inventory pass. 153 entries; some are composite directories. Edit this to change what gets uploaded. |
| `state.json` | **Generated, gitignored.** Run-state shared across the seeder's subcommands. Holds the org id, framework id, control id map, measure id map, and the personal API key token. Delete to start over. |
| `exports/` | **Generated, gitignored.** Tarballs from `seed-soc2 export`. |

The seeder source lives at `cmd/seed-soc2/` in the repo root.

## Prerequisites

- `dkt-docker-vm` deployment is up (see `contrib/dkt-docker-vm/HANDOFF.md`).
- An admin identity exists. See `contrib/dkt-docker-vm/seed-superadmin.sh`.
- Mac host running `go` 1.22+ (used to build/run the seeder).

## Workflow

```bash
# 1. One-time bootstrap: sign in, create the SOC 2 org, mint a personal API
#    key, store everything in contrib/dkt-docker-vm/soc2/state.json.
go run ./cmd/seed-soc2 bootstrap \
  --email valentine@shekel.africa \
  --password '<your password>' \
  --org 'Shekel Mobility — SOC 2'

# 2. Import the SOC 2 framework. Re-running is safe — state.json remembers
#    that the framework already exists and just refreshes the control index.
go run ./cmd/seed-soc2 import-framework

# 3. Upload every evidence file in the manifest. Per-entry crash-safe — the
#    seeder writes state.json after every measure so re-running picks up
#    where it left off and won't double-create measures.
#
#    Useful flags:
#      --limit N           stop after N entries (good for smoke testing)
#      --dry-run           print actions without making API calls
#      --max-per-composite cap files per composite directory (default 50)
go run ./cmd/seed-soc2 import-evidence

# 4. Export everything for migration. Produces a gzipped tarball under
#    contrib/dkt-docker-vm/soc2/exports/ containing manifest.json plus every
#    evidence binary downloaded via the file's presigned URL.
go run ./cmd/seed-soc2 export
go run ./cmd/seed-soc2 export --skip-binaries  # JSON-only, much faster
```

## Data model notes

- Probo attaches Evidence to a **Measure**, not directly to a Control. The
  seeder creates one Measure per manifest entry, links it to every SOC 2
  control listed in `soc2_controls`, then uploads file(s).
- The public GraphQL API has no `createLinkEvidence` mutation. Drive
  back-references are stored in the measure `description` field along with
  status, category, manifest id, and source path. This means an export
  preserves the lineage — `manifest.json` in the tarball captures every
  measure description verbatim.
- Composite manifest entries (`mime_type: application/x-composite`)
  represent collapsed directories — the seeder enumerates them and uploads
  every file as a separate evidence under a single shared measure.

## Server-side guardrails

- `pkg/filevalidation/validator.go` accepts only the extensions/MIME pairs
  in `FileTypes`. The seeder rejects unsupported files locally (mirrored in
  `cmd/seed-soc2/mime.go`) so they don't waste a round-trip and don't kill
  the batch — they just print `SKIP unsupported ext`.
- Authorization on the console API uses Bearer tokens (personal API keys).
  The token is stored in `state.json` (mode 0600); rotate via the UI under
  Identity → Personal API Keys if it leaks.

## Migration to AWS

```bash
# On the source (this dkt-docker-vm deployment)
go run ./cmd/seed-soc2 export

# Copy the resulting tarball to the AWS host, then on the AWS host:
# 1. Bring up an empty Probo deployment.
# 2. Seed an admin via cmd/seed-superadmin.
# 3. Run `seed-soc2 bootstrap` against the new base URL.
# 4. Run `seed-soc2 import-framework`.
# 5. Untar the export, point seed-soc2's manifest at the extracted layout
#    (planned: an `import-export` subcommand that consumes the tarball
#    directly — currently not implemented).
```

> The export tarball is the "system of record" — keep one before any
> destructive operation, and after every fresh evidence drop.

## Troubleshooting

- **`graphql: ... not allowed`** — usually a content-type mismatch. Verify
  that Probo's `pkg/filevalidation` accepts the extension. If a new format
  must be supported, extend `cmd/seed-soc2/mime.go` and
  `pkg/filevalidation/validator.go` together.
- **Sign-in fails with HTTP 422** — schema field name drift. Compare query
  strings in `cmd/seed-soc2/cmd_*.go` against the live `.graphql` files.
- **Crashes mid-import** — re-run `seed-soc2 import-evidence`. Each measure
  is persisted to `state.json` immediately, so previously-completed
  evidence is skipped on retry.
