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
Browser → Flask (Python 3.12) → LibreOffice headless → Flask → Browser
                ↑
           /tmp (ephemeral, auto-cleaned)
```

Single Docker container. No database. No external services. Two HTTP routes:

| Route | Method | Purpose |
|---|---|---|
| `/` | GET | Serve frontend |
| `/convert` | POST | Accept file upload, return converted file |

## Frontend

Single-page HTML/CSS/JS — no framework, served by Flask.

**Behavior:**
- Drop zone accepts drag-and-drop or click-to-browse
- Accepts `.pdf`, `.docx`, `.doc`
- Auto-detects input format on file selection; pre-selects output format toggle accordingly
- "Convert to" radio: Word / PDF (only the valid opposite direction is selectable)
- Spinner/progress indicator during conversion
- On success: download triggers automatically, UI resets to ready state
- On error: friendly message — "Something went wrong — try a different file"
- Disclaimer beneath the button: *"Conversion quality depends on the source file's formatting."*
- File size enforced client-side (UI warning) and server-side (HTTP 413)

## Backend

**Files:**
- `app.py` — Flask app, routes, request validation, temp file lifecycle
- `converter.py` — thin wrapper around LibreOffice headless CLI

**File lifecycle:**
1. File received via `multipart/form-data` POST
2. Written to `tempfile.NamedTemporaryFile` in `/tmp`
3. LibreOffice converts: `soffice --headless --convert-to <ext> --outdir /tmp <infile>`
4. Output file streamed back as `Content-Disposition: attachment`
5. Both temp files deleted in a `finally` block — guaranteed regardless of success/error

**Validation:**
- Allowed MIME types: `application/pdf`, `application/vnd.openxmlformats-officedocument.wordprocessingml.document`, `application/msword`
- File extension check (defense in depth)
- Max file size: configurable via `MAX_FILE_MB` env var (default: 50)
- Conversion timeout: configurable via `CONVERT_TIMEOUT_SEC` env var (default: 60)

## Docker

- Base image: `python:3.12-slim` with `libreoffice` installed via apt
- Runs as non-root user inside container
- Port `5000` exposed (host mapping configurable)
- Started with `docker compose up` or `docker run`
- No volumes — stateless

## Configuration (env vars)

| Variable | Default | Purpose |
|---|---|---|
| `MAX_FILE_MB` | `50` | Maximum upload file size |
| `CONVERT_TIMEOUT_SEC` | `60` | LibreOffice subprocess timeout |
| `FLASK_ENV` | `production` | Flask environment |

## Future SaaS Considerations

These are design constraints, not implementation tasks:
- No hardcoded `localhost` references
- All limits configurable via env vars (ready for deployment config)
- Rate limiting can be added in front (nginx, Cloudflare) without app changes
- Auth layer can be added as Flask middleware without touching converter logic

## File Structure

```
docbridge/
├── app.py
├── converter.py
├── templates/
│   └── index.html
├── static/
│   ├── style.css
│   └── app.js
├── Dockerfile
├── docker-compose.yml
├── requirements.txt
├── Makefile
└── docs/
    └── superpowers/
        └── specs/
            └── 2026-03-16-docbridge-design.md
```

## Security Notes

- Non-root Docker user
- MIME type + extension validation on upload
- Temp files always cleaned up (no leakage between requests)
- File size cap prevents DoS via large uploads
- Conversion timeout prevents hung LibreOffice processes
- No shell injection risk: subprocess args are passed as a list, not a shell string
