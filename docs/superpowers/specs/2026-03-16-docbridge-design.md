# docbridge — Design Spec

**Date:** 2026-03-16
**Status:** Approved
**Working name:** docbridge

## Overview

A local, Dockerized PDF ↔ Word converter for non-technical users. Drop a file, pick a direction, download the result. Files are never stored — they live only for the duration of a single request. Designed to run locally via Docker with a path to SaaS deployment if needed.

## Goals

- Convert PDF → DOCX and DOCX/DOC → PDF
- Dead-simple UI for non-technical users
- Zero file persistence — temp files cleaned up immediately after response
- Runs as a single Docker container
- Reasonably secure by default (non-root, file size limits, timeout)

## Non-Goals

- Multi-user auth or accounts
- File history or storage
- OCR (scanned PDFs are out of scope)
- Mobile-optimized layout (desktop is fine for v1)

## Architecture

```
Browser → Go (net/http, 1.25) → LibreOffice headless → Go → Browser
                ↑
           /tmp (ephemeral, auto-cleaned)
```

Single Docker container built with a multi-stage Go build. No database. No external services. Three HTTP routes:

| Route | Method | Purpose |
|---|---|---|
| `/` | GET | Serve frontend (embedded via `//go:embed`) |
| `/convert` | POST | Accept file upload, return converted file |
| `/health` | GET | Health check — returns `200 OK` (for Docker healthcheck and future load balancers) |

## Frontend

Single-page HTML/CSS/JS — no framework, embedded into the Go binary via `//go:embed`.

**Behavior:**
- Drop zone accepts drag-and-drop or click-to-browse
- Accepts `.pdf`, `.docx`, `.doc`
- Auto-detects input format on file selection; pre-selects output format toggle accordingly
- "Convert to" radio: Word / PDF (only the valid opposite direction is selectable)
- Spinner/progress indicator during conversion
- On success: download triggers automatically, UI resets to ready state
- On error: distinguish failure modes with actionable messages:
  - Timeout: "This file took too long to convert — it may be too complex or large."
  - Format/corrupt: "Couldn't convert this file — it may be damaged or unsupported."
  - Generic server error: "Something went wrong on our end — please try again."
- Disclaimer beneath the button: *"Conversion quality depends on the source file's formatting."*
- File size enforced client-side (UI warning) and server-side (HTTP 413)

## Backend

**Go module:** `github.com/commandline-johnny/docbridge`
**Go version:** 1.25
**No third-party dependencies** — stdlib only (`net/http`, `os/exec`, `os`, `io`, `path/filepath`, `embed`, `context`)

**Files:**
- `cmd/server/main.go` — entry point, config loading, server startup
- `internal/handler/convert.go` — `/convert` route handler, request validation, temp file lifecycle
- `internal/handler/health.go` — `/health` route handler
- `internal/converter/libreoffice.go` — thin wrapper around LibreOffice headless CLI
- `internal/web/embed.go` — holds the `//go:embed` directive; `static/` lives alongside it at `internal/web/static/`

The embed directive is in `internal/web/embed.go` so the `static/` directory is a sibling — `//go:embed static` resolves correctly relative to that file. The embedded `fs.FS` is exported and passed to the handler at startup.

**File lifecycle:**
1. File received via `multipart/form-data` POST
2. Written to a temp file in `/tmp` — **created with the correct file extension** (e.g. `*.pdf`) so LibreOffice determines format correctly
3. LibreOffice converts: `soffice --headless --norestore --nofirststartwizard --convert-to <ext> --outdir /tmp <infile>`
4. Output path resolved explicitly as `strings.TrimSuffix(filepath.Base(infile), filepath.Ext(infile)) + "." + targetExt` — this must match what LibreOffice actually produces; a mismatch means the output file is never found
5. Output file streamed back as `Content-Disposition: attachment`
6. Both temp files removed in a `defer` — `os.Remove` is called regardless of success/error; not-found errors on the output file (e.g. after a timeout kill) are silently ignored

**Validation:**
- Allowed MIME types checked against upload: `application/pdf`, `application/vnd.openxmlformats-officedocument.wordprocessingml.document`, `application/msword`
- File extension check (defense in depth)
- Max file size enforced via `http.MaxBytesReader` before reading body; client-side limit is a hardcoded JS constant set to match `MAX_FILE_MB` default (50MB) — it's a UX hint only, server enforcement is authoritative
- Conversion runs under a `context.WithTimeout` — subprocess killed on expiry; if LibreOffice is mid-write when killed, the output file may be partial or absent; the deferred cleanup handles this gracefully (ignores not-found errors)
- **Note on MIME spoofing:** Client-supplied MIME type and extension are both untrustworthy. Server-side magic byte inspection (e.g. reading file header bytes) would be the next security layer — deferred for v1, acceptable risk for a local tool, required before any public SaaS deployment.

**Concurrency note:** LibreOffice headless uses a lock file and is not designed for concurrent invocations. For a local single-user tool this is acceptable. For SaaS, a conversion queue or per-request `--userinstallation` flag is required. This is a known limitation.

## Docker

Multi-stage build:
1. **Build stage:** `golang:1.25` — compiles the Go binary
2. **Runtime stage:** `debian:bookworm-slim` — installs LibreOffice via apt, copies in the binary

- Runs as non-root user inside container
- Port `8080` exposed, mapped to `8080` on host (`8080:8080`)
- Started with `docker compose up` or `docker run`
- No volumes — stateless
- `docker-compose.yml` targets **Compose V2 format** (no `version:` key); defines: service `docbridge`, build context `.`, port mapping, env var passthrough, and a `HEALTHCHECK` hitting `/health`
- No `go mod download` step needed in Dockerfile — zero third-party dependencies means no module proxy network traffic required

## Configuration (env vars)

| Variable | Default | Purpose |
|---|---|---|
| `MAX_FILE_MB` | `50` | Maximum upload file size |
| `CONVERT_TIMEOUT_SEC` | `60` | LibreOffice subprocess timeout |
| `PORT` | `8080` | HTTP listen port |

Env vars are passed via `docker-compose.yml` `environment:` block in local dev. For future deployment, use `--env-file .env` or platform secrets injection. A `.env.example` file will be committed; `.env` will be gitignored.

## Future SaaS Considerations

These are design constraints, not implementation tasks:
- No hardcoded `localhost` references
- All limits configurable via env vars (ready for deployment config)
- Rate limiting can be added in front (nginx, Cloudflare) without app changes
- Auth layer can be added as middleware without touching converter logic
- LibreOffice concurrency: queue or `--userinstallation` isolation required at scale

## File Structure

```
docbridge/
├── cmd/
│   └── server/
│       └── main.go
├── internal/
│   ├── handler/
│   │   ├── convert.go
│   │   └── health.go
│   ├── converter/
│   │   └── libreoffice.go
│   └── web/
│       ├── embed.go          ← //go:embed static
│       └── static/
│           ├── index.html
│           ├── style.css
│           └── app.js
├── Dockerfile
├── docker-compose.yml
├── .env.example
├── go.mod
├── Makefile
└── docs/
    └── superpowers/
        └── specs/
            └── 2026-03-16-docbridge-design.md
```

## Security Notes

- Non-root Docker user
- MIME type + extension validation on upload
- `http.MaxBytesReader` enforces file size limit before body is read
- Temp files always cleaned up via `defer` (no leakage between requests)
- Conversion runs under `context.WithTimeout` — no hung processes
- No shell injection risk: `exec.Command` args passed as separate strings, never shell-interpolated
- Multi-stage Docker build — no Go toolchain in the final image
