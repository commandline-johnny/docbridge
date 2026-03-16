# docbridge Implementation Plan

> **For agentic workers:** REQUIRED: Use superpowers:subagent-driven-development (if subagents available) or superpowers:executing-plans to implement this plan. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build a local Dockerized PDF ↔ Word converter — Go 1.25 backend, LibreOffice headless for conversion, single-page frontend embedded in the binary.

**Architecture:** `net/http` server with three routes (`/`, `/convert`, `/health`). Upload → temp file → LibreOffice subprocess → stream output → cleanup. All state is ephemeral; no database or volumes.

**Tech Stack:** Go 1.25 (stdlib only), LibreOffice headless, Docker multi-stage build (golang:1.25 → debian:bookworm-slim), vanilla HTML/CSS/JS embedded via `//go:embed`.

---

## File Map

| File | Responsibility |
|---|---|
| `go.mod` | Module declaration (`github.com/commandline-johnny/docbridge`, go 1.25) |
| `cmd/server/main.go` | Entry point: load config, wire routes, start server |
| `internal/converter/libreoffice.go` | Wrap LibreOffice CLI; define `Converter`, `Result`, sentinel errors |
| `internal/converter/libreoffice_test.go` | Unit tests with injected mock runner |
| `internal/handler/health.go` | `GET /health` — returns 200 OK |
| `internal/handler/health_test.go` | Test 200 and body |
| `internal/handler/convert.go` | `POST /convert` — validate, temp file lifecycle, call converter, stream download |
| `internal/handler/convert_test.go` | Table-driven tests: bad MIME, too large, timeout, success |
| `internal/web/embed.go` | `//go:embed static` + export `FS` |
| `internal/web/static/index.html` | Single-page UI |
| `internal/web/static/style.css` | Styles |
| `internal/web/static/app.js` | Drop zone, format detection, fetch, download trigger |
| `Dockerfile` | Multi-stage: go build → debian:bookworm-slim + libreoffice |
| `docker-compose.yml` | Compose V2, service `docbridge`, port 8080:8080, healthcheck |
| `.env.example` | Document all env vars with defaults |
| `.gitignore` | Ignore `.env`, binaries, test artifacts |
| `Makefile` | Targets: `build`, `test`, `lint`, `clean`, `docker-build`, `docker-up`, `docker-down` |

---

## Chunk 1: Project Scaffold

### Task 1: Initialize Go module and directory structure

**Files:**
- Create: `go.mod`
- Create: `.gitignore`
- Create: `.env.example`

- [ ] **Step 1: Create directory structure**

```bash
cd "$(git rev-parse --show-toplevel)"
mkdir -p cmd/server internal/converter internal/handler internal/web/static
```

- [ ] **Step 2: Initialize Go module**

```bash
go mod init github.com/commandline-johnny/docbridge
```

Then write `go.mod` to pin Go 1.25 exactly (overwrite what `go mod init` produced):

```
module github.com/commandline-johnny/docbridge

go 1.25
```

- [ ] **Step 3: Create `.gitignore`**

```
.env
docbridge
*.test
CLAUDE.md
```

- [ ] **Step 4: Create `.env.example`**

```bash
# docbridge environment variables
# Copy to .env for local overrides (never commit .env)

MAX_FILE_MB=50
CONVERT_TIMEOUT_SEC=60
PORT=8080
```

- [ ] **Step 5: Verify module**

```bash
go env GOMOD
```
Expected: path to `go.mod` in project root.

- [ ] **Step 6: Commit**

```bash
git add go.mod .gitignore .env.example
git commit -m "chore: initialize Go module and project scaffold"
```

---

### Task 2: Makefile

**Files:**
- Create: `Makefile`

- [ ] **Step 1: Create Makefile**

```makefile
.PHONY: build test test-integration lint clean docker-build docker-up docker-down

BINARY := docbridge

build:
	go build -o $(BINARY) ./cmd/server

test:
	go test ./...

test-integration:
	go test -tags integration ./...

lint:
	go vet ./...

clean:
	rm -f $(BINARY)

docker-build:
	docker compose build

docker-up:
	docker compose up --build

docker-down:
	docker compose down
```

- [ ] **Step 2: Verify Makefile parses**

```bash
make -n test
```
Expected: prints the `go test` command without running it — confirms the Makefile is syntactically valid. Do NOT run `make build` yet; source files don't exist yet.

- [ ] **Step 3: Commit**

```bash
git add Makefile
git commit -m "chore: add Makefile with standard targets"
```

---

## Chunk 2: Converter

### Task 3: LibreOffice converter — test first

**Files:**
- Create: `internal/converter/libreoffice.go`
- Create: `internal/converter/libreoffice_test.go`

The converter wraps `soffice` CLI. To keep it testable without LibreOffice installed, the run function is injected. The exported type is `Converter`; the constructor is `New`. Errors are sentinel values so handlers can distinguish timeout from failure.

**Interface the handler will use:**
```go
type Result struct {
    OutPath      string // temp file path of output — caller must delete
    DownloadName string // suggested filename for Content-Disposition
}

func (c *Converter) Convert(ctx context.Context, inPath, targetExt, originalName string) (Result, error)
```

- [ ] **Step 1: Write the failing tests**

Create `internal/converter/libreoffice_test.go`:

```go
package converter_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/commandline-johnny/docbridge/internal/converter"
)

// fakeRun simulates a successful soffice invocation by creating the expected output file.
func fakeRun(outDir string) func(ctx context.Context, name string, args []string) error {
	return func(ctx context.Context, name string, args []string) error {
		// Determine output path: same dir, same stem, new ext extracted from --convert-to arg.
		var targetExt string
		for i, a := range args {
			if a == "--convert-to" && i+1 < len(args) {
				targetExt = args[i+1]
			}
		}
		// Last arg is input file.
		inPath := args[len(args)-1]
		stem := strings.TrimSuffix(filepath.Base(inPath), filepath.Ext(inPath))
		outPath := filepath.Join(outDir, stem+"."+targetExt)
		return os.WriteFile(outPath, []byte("fake output"), 0600)
	}
}

func TestConvert_Success(t *testing.T) {
	tmp := t.TempDir()
	c := converter.NewWithRunner(time.Minute, fakeRun(tmp), tmp)

	// Create a fake input file.
	in, err := os.CreateTemp(tmp, "docbridge-*.pdf")
	if err != nil {
		t.Fatal(err)
	}
	in.Close()

	result, err := c.Convert(context.Background(), in.Name(), "docx", "my_report.pdf")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	defer os.Remove(result.OutPath)

	if _, err := os.Stat(result.OutPath); err != nil {
		t.Errorf("output file not found: %v", err)
	}
	if result.DownloadName != "my_report.docx" {
		t.Errorf("want download name my_report.docx, got %s", result.DownloadName)
	}
}

func TestConvert_MissingOutputFile(t *testing.T) {
	// Runner exits 0 but creates no output file — converter must return ErrConversionFailed.
	tmp := t.TempDir()
	noOutput := func(ctx context.Context, name string, args []string) error {
		return nil // success exit, but no file written
	}
	c := converter.NewWithRunner(time.Minute, noOutput, tmp)

	in, err := os.CreateTemp(tmp, "docbridge-*.pdf")
	if err != nil {
		t.Fatal(err)
	}
	in.Close()

	_, err = c.Convert(context.Background(), in.Name(), "docx", "x.pdf")
	if !errors.Is(err, converter.ErrConversionFailed) {
		t.Errorf("want ErrConversionFailed when output file missing, got %v", err)
	}
}

func TestConvert_Timeout(t *testing.T) {
	tmp := t.TempDir()
	slow := func(ctx context.Context, name string, args []string) error {
		<-ctx.Done()
		return ctx.Err()
	}
	c := converter.NewWithRunner(10*time.Millisecond, slow, tmp)

	in, err := os.CreateTemp(tmp, "docbridge-*.pdf")
	if err != nil {
		t.Fatal(err)
	}
	in.Close()

	_, err = c.Convert(context.Background(), in.Name(), "docx", "x.pdf")
	if !errors.Is(err, converter.ErrTimeout) {
		t.Errorf("want ErrTimeout, got %v", err)
	}
}

func TestConvert_Failure(t *testing.T) {
	tmp := t.TempDir()
	fail := func(ctx context.Context, name string, args []string) error {
		return errors.New("soffice: exit status 1")
	}
	c := converter.NewWithRunner(time.Minute, fail, tmp)

	in, err := os.CreateTemp(tmp, "docbridge-*.pdf")
	if err != nil {
		t.Fatal(err)
	}
	in.Close()

	_, err = c.Convert(context.Background(), in.Name(), "docx", "x.pdf")
	if !errors.Is(err, converter.ErrConversionFailed) {
		t.Errorf("want ErrConversionFailed, got %v", err)
	}
}
```

- [ ] **Step 2: Run tests — expect compile failure (not implemented yet)**

```bash
go test ./internal/converter/...
```
Expected: compile error — `converter.NewWithRunner`, `converter.ErrTimeout`, etc. not defined.

- [ ] **Step 3: Implement `internal/converter/libreoffice.go`**

```go
package converter

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

var (
	ErrTimeout          = errors.New("conversion timed out")
	ErrConversionFailed = errors.New("conversion failed")
)

// Result holds the output of a successful conversion.
type Result struct {
	OutPath      string // path to output temp file; caller must remove
	DownloadName string // user-facing filename for Content-Disposition
}

// runFunc is the subprocess runner signature. Swapped out in tests.
type runFunc func(ctx context.Context, name string, args []string) error

// Converter wraps LibreOffice headless CLI.
type Converter struct {
	timeout time.Duration
	run     runFunc
	outDir  string
}

// New returns a Converter that shells out to the real soffice binary.
func New(timeout time.Duration) *Converter {
	return NewWithRunner(timeout, realRun, os.TempDir())
}

// NewWithRunner is the testable constructor — inject a mock runner and output dir.
func NewWithRunner(timeout time.Duration, run runFunc, outDir string) *Converter {
	return &Converter{timeout: timeout, run: run, outDir: outDir}
}

// Convert converts inPath to targetExt (e.g. "docx" or "pdf").
// originalName is the user's uploaded filename, used to build the download name.
// Caller must remove Result.OutPath when done.
func (c *Converter) Convert(ctx context.Context, inPath, targetExt, originalName string) (Result, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	args := []string{
		"--headless",
		"--norestore",
		"--nofirststartwizard",
		"--convert-to", targetExt,
		"--outdir", c.outDir,
		inPath,
	}

	if err := c.run(ctx, "soffice", args); err != nil {
		if ctx.Err() != nil {
			return Result{}, fmt.Errorf("%w: %v", ErrTimeout, ctx.Err())
		}
		return Result{}, fmt.Errorf("%w: %v", ErrConversionFailed, err)
	}

	// Build output path: LibreOffice derives output filename from the input file stem.
	stem := strings.TrimSuffix(filepath.Base(inPath), filepath.Ext(inPath))
	outPath := filepath.Join(c.outDir, stem+"."+targetExt)

	// Verify the output file actually exists — a 0-exit from soffice doesn't guarantee it.
	if _, err := os.Stat(outPath); err != nil {
		return Result{}, fmt.Errorf("%w: output file not found at %s", ErrConversionFailed, outPath)
	}

	// Build user-facing download filename from the original uploaded name.
	origStem := strings.TrimSuffix(originalName, filepath.Ext(originalName))
	downloadName := origStem + "." + targetExt

	return Result{OutPath: outPath, DownloadName: downloadName}, nil
}

func realRun(ctx context.Context, name string, args []string) error {
	return exec.CommandContext(ctx, name, args...).Run()
}
```

- [ ] **Step 4: Run tests — expect pass**

```bash
go test ./internal/converter/... -v
```
Expected:
```
--- PASS: TestConvert_Success
--- PASS: TestConvert_MissingOutputFile
--- PASS: TestConvert_Timeout
--- PASS: TestConvert_Failure
PASS
```

- [ ] **Step 5: Commit**

```bash
git add internal/converter/
git commit -m "feat: add LibreOffice converter with injected runner for testability"
```

---

## Chunk 3: Handlers

### Task 4: Health handler

**Files:**
- Create: `internal/handler/health.go`
- Create: `internal/handler/health_test.go`

- [ ] **Step 1: Write the failing test**

Create `internal/handler/health_test.go`:

```go
package handler_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/commandline-johnny/docbridge/internal/handler"
)

func TestHealth(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	w := httptest.NewRecorder()

	handler.Health(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("want 200, got %d", w.Code)
	}
	if body := w.Body.String(); body != "ok" {
		t.Errorf("want body 'ok', got %q", body)
	}
}
```

- [ ] **Step 2: Run — expect compile failure**

```bash
go test ./internal/handler/...
```
Expected: `handler.Health undefined`.

- [ ] **Step 3: Implement health handler**

Create `internal/handler/health.go`:

```go
package handler

import (
	"fmt"
	"net/http"
)

// Health handles GET /health. Used by Docker HEALTHCHECK and load balancers.
func Health(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
	fmt.Fprint(w, "ok")
}
```

- [ ] **Step 4: Run — expect pass**

```bash
go test ./internal/handler/... -run TestHealth -v
```
Expected: `PASS`.

- [ ] **Step 5: Commit**

```bash
git add internal/handler/health.go internal/handler/health_test.go
git commit -m "feat: add health handler"
```

---

### Task 5: Convert handler

**Files:**
- Create: `internal/handler/convert.go`
- Modify: `internal/handler/health_test.go` — add package-level mock converter helper
- Create: `internal/handler/convert_test.go`

The handler depends on the converter. To keep tests isolated, define a `Converter` interface in the handler package that `*converter.Converter` satisfies.

- [ ] **Step 1: Write the failing tests**

Create `internal/handler/convert_test.go`:

```go
package handler_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/commandline-johnny/docbridge/internal/converter"
	"github.com/commandline-johnny/docbridge/internal/handler"
)

// mockConverter implements handler.Converter.
type mockConverter struct {
	result converter.Result
	err    error
}

func (m *mockConverter) Convert(_ context.Context, inPath, targetExt, originalName string) (converter.Result, error) {
	return m.result, m.err
}

// buildUpload creates a multipart request with the given filename and content.
func buildUpload(t *testing.T, filename, content string) *http.Request {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile("file", filename)
	if err != nil {
		t.Fatal(err)
	}
	io.WriteString(fw, content)
	mw.Close()

	req := httptest.NewRequest(http.MethodPost, "/convert", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	return req
}

func TestConvert_MissingFile(t *testing.T) {
	h := handler.NewConvertHandler(&mockConverter{}, 50)
	req := httptest.NewRequest(http.MethodPost, "/convert", strings.NewReader(""))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("want 400, got %d", w.Code)
	}
}

func TestConvert_InvalidExtension(t *testing.T) {
	h := handler.NewConvertHandler(&mockConverter{}, 50)
	req := buildUpload(t, "evil.exe", "not a doc")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusUnsupportedMediaType {
		t.Errorf("want 415, got %d", w.Code)
	}
}

func TestConvert_Timeout(t *testing.T) {
	mc := &mockConverter{err: fmt.Errorf("wrap: %w", converter.ErrTimeout)}
	h := handler.NewConvertHandler(mc, 50)
	req := buildUpload(t, "doc.pdf", "%PDF-fake")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusGatewayTimeout {
		t.Errorf("want 504, got %d", w.Code)
	}
}

func TestConvert_ConversionFailure(t *testing.T) {
	mc := &mockConverter{err: fmt.Errorf("wrap: %w", converter.ErrConversionFailed)}
	h := handler.NewConvertHandler(mc, 50)
	req := buildUpload(t, "doc.pdf", "%PDF-fake")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusUnprocessableEntity {
		t.Errorf("want 422, got %d", w.Code)
	}
}

func TestConvert_TooLarge(t *testing.T) {
	h := handler.NewConvertHandler(&mockConverter{}, 1) // 1 MB limit
	// Build a body larger than 1 MB.
	big := strings.Repeat("x", 1<<20+1)
	req := buildUpload(t, "doc.pdf", big)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("want 413, got %d", w.Code)
	}
}

func TestConvert_Success(t *testing.T) {
	// Create a real temp file for the mock to return.
	f, err := os.CreateTemp("", "docbridge-test-*.docx")
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString("fake docx content")
	f.Close()
	outPath := f.Name()

	mc := &mockConverter{result: converter.Result{
		OutPath:      outPath,
		DownloadName: "doc.docx",
	}}
	h := handler.NewConvertHandler(mc, 50)
	req := buildUpload(t, "doc.pdf", "%PDF-fake")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("want 200, got %d", w.Code)
	}
	cd := w.Header().Get("Content-Disposition")
	if !strings.Contains(cd, "doc.docx") {
		t.Errorf("want Content-Disposition with doc.docx, got %q", cd)
	}
	// Verify the handler cleaned up the output temp file.
	if _, err := os.Stat(outPath); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("expected output temp file to be deleted after response, but it still exists")
		os.Remove(outPath) // cleanup in case test assertion fails
	}
}

- [ ] **Step 2: Run — expect compile failure**

```bash
go test ./internal/handler/...
```
Expected: `handler.NewConvertHandler undefined`.

- [ ] **Step 3: Implement convert handler**

Create `internal/handler/convert.go`:

```go
package handler

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/commandline-johnny/docbridge/internal/converter"
)

// Converter is the interface the handler depends on. *converter.Converter satisfies it.
type Converter interface {
	Convert(ctx context.Context, inPath, targetExt, originalName string) (converter.Result, error)
}

// allowedExts maps accepted input extensions to their output counterpart.
var allowedExts = map[string]string{
	".pdf":  "docx",
	".docx": "pdf",
	".doc":  "pdf",
}

// convertHandler handles POST /convert.
type convertHandler struct {
	conv      Converter
	maxFileMB int64
}

// NewConvertHandler returns an http.Handler for /convert.
func NewConvertHandler(conv Converter, maxFileMB int64) http.Handler {
	return &convertHandler{conv: conv, maxFileMB: maxFileMB}
}

func (h *convertHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Enforce max body size before parsing. http.MaxBytesError is checked below.
	r.Body = http.MaxBytesReader(w, r.Body, h.maxFileMB<<20)

	if err := r.ParseMultipartForm(h.maxFileMB << 20); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			http.Error(w, "File too large.", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "Could not read upload.", http.StatusBadRequest)
		return
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		http.Error(w, "No file provided.", http.StatusBadRequest)
		return
	}
	defer file.Close()

	originalName := header.Filename
	ext := strings.ToLower(filepath.Ext(originalName))
	targetExt, ok := allowedExts[ext]
	if !ok {
		http.Error(w, "Unsupported file type. Upload a PDF, .docx, or .doc.", http.StatusUnsupportedMediaType)
		return
	}

	// Write upload to a temp file with the correct extension so LibreOffice detects format.
	tmp, err := os.CreateTemp("", "docbridge-*"+ext)
	if err != nil {
		http.Error(w, "Internal error.", http.StatusInternalServerError)
		return
	}
	defer os.Remove(tmp.Name())

	if _, err := io.Copy(tmp, file); err != nil {
		tmp.Close()
		http.Error(w, "Internal error.", http.StatusInternalServerError)
		return
	}
	tmp.Close() // Must close before LibreOffice opens the file.

	result, err := h.conv.Convert(r.Context(), tmp.Name(), targetExt, originalName)
	if result.OutPath != "" {
		defer os.Remove(result.OutPath)
	}
	if err != nil {
		switch {
		case errors.Is(err, converter.ErrTimeout):
			http.Error(w, "This file took too long to convert — it may be too complex or large.", http.StatusGatewayTimeout)
		case errors.Is(err, converter.ErrConversionFailed):
			http.Error(w, "Couldn't convert this file — it may be damaged or unsupported.", http.StatusUnprocessableEntity)
		default:
			http.Error(w, "Something went wrong on our end — please try again.", http.StatusInternalServerError)
		}
		return
	}

	// Open the output file and stream it. Use http.ServeContent (not http.ServeFile) to
	// avoid path-cleaning redirects and header interference.
	outFile, err := os.Open(result.OutPath)
	if err != nil {
		http.Error(w, "Something went wrong on our end — please try again.", http.StatusInternalServerError)
		return
	}
	defer outFile.Close()

	// Set Content-Disposition manually. Do NOT also set Content-Type — http.ServeContent
	// derives it from result.DownloadName and setting it twice produces duplicate headers.
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, result.DownloadName))
	http.ServeContent(w, r, result.DownloadName, time.Time{}, outFile)
}
```

- [ ] **Step 4: Run tests — expect pass**

```bash
go test ./internal/handler/... -v
```
Expected: all tests pass.

- [ ] **Step 5: Run full test suite**

```bash
go test ./...
```
Expected: all pass.

- [ ] **Step 6: Commit**

```bash
git add internal/handler/
git commit -m "feat: add convert and health handlers with table-driven tests"
```

---

## Chunk 4: Web Embed and Frontend

### Task 6: Embed package

**Files:**
- Create: `internal/web/embed.go`

- [ ] **Step 1: Create embed.go**

```go
package web

import (
	"embed"
	"io/fs"
	"net/http"
)

//go:embed static
var staticFiles embed.FS

// FS returns an http.FileSystem rooted at the static/ subdirectory.
// Pass this to http.FileServer.
func FS() http.FileSystem {
	sub, err := fs.Sub(staticFiles, "static")
	if err != nil {
		panic("web: could not sub static FS: " + err.Error())
	}
	return http.FS(sub)
}
```

- [ ] **Step 2: Create placeholder static files so the package compiles**

```bash
touch internal/web/static/index.html internal/web/static/style.css internal/web/static/app.js
```

- [ ] **Step 3: Verify package compiles**

```bash
go build ./internal/web/...
```
Expected: no errors.

- [ ] **Step 4: Commit**

```bash
git add internal/web/
git commit -m "feat: add web embed package"
```

---

### Task 7: Frontend — HTML

**Files:**
- Modify: `internal/web/static/index.html`

- [ ] **Step 1: Write index.html**

```html
<!DOCTYPE html>
<html lang="en">
<head>
  <meta charset="UTF-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1.0" />
  <title>docbridge</title>
  <link rel="stylesheet" href="/style.css" />
</head>
<body>
  <div class="container">
    <header>
      <h1>docbridge</h1>
      <p class="tagline">Convert between PDF and Word — drop a file to get started.</p>
    </header>

    <main>
      <div id="drop-zone" class="drop-zone" role="button" tabindex="0" aria-label="Drop file here or click to browse">
        <div class="drop-icon" aria-hidden="true">📄</div>
        <p class="drop-primary">Drop your file here</p>
        <p class="drop-secondary">or <span class="browse-link">click to browse</span></p>
        <p class="drop-types">PDF, .docx, or .doc accepted</p>
        <input type="file" id="file-input" accept=".pdf,.docx,.doc" hidden />
      </div>

      <div id="file-info" class="file-info hidden">
        <span id="file-name" class="file-name"></span>
        <button id="clear-btn" class="clear-btn" aria-label="Remove file">✕</button>
      </div>

      <div id="format-row" class="format-row hidden">
        <span class="format-label">Convert to:</span>
        <label class="radio-label">
          <input type="radio" name="format" value="pdf" id="fmt-pdf" /> PDF
        </label>
        <label class="radio-label">
          <input type="radio" name="format" value="docx" id="fmt-docx" /> Word (.docx)
        </label>
      </div>

      <button id="convert-btn" class="convert-btn hidden" type="button">Convert &amp; Download</button>

      <div id="spinner" class="spinner hidden" aria-live="polite" aria-label="Converting…">
        <div class="spinner-ring"></div>
        <span>Converting…</span>
      </div>

      <p id="error-msg" class="error-msg hidden" role="alert"></p>

      <p class="disclaimer">Conversion quality depends on the source file's formatting.</p>
    </main>
  </div>

  <script src="/app.js"></script>
</body>
</html>
```

- [ ] **Step 2: Verify embed still compiles with the real HTML file in place**

```bash
go build ./...
```
Expected: no errors. This confirms the `//go:embed static` directive picks up the new file.

- [ ] **Step 3: Commit**

```bash
git add internal/web/static/index.html
git commit -m "feat: add frontend HTML structure"
```

---

### Task 8: Frontend — CSS

**Files:**
- Modify: `internal/web/static/style.css`

- [ ] **Step 1: Write style.css**

```css
/* === Reset & Base === */
*, *::before, *::after { box-sizing: border-box; margin: 0; padding: 0; }

body {
  font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif;
  background: #f5f5f7;
  color: #1d1d1f;
  min-height: 100vh;
  display: flex;
  align-items: center;
  justify-content: center;
}

/* === Layout === */
.container {
  width: 100%;
  max-width: 520px;
  padding: 2rem 1.5rem;
}

header {
  text-align: center;
  margin-bottom: 2rem;
}

h1 {
  font-size: 2rem;
  font-weight: 700;
  letter-spacing: -0.5px;
}

.tagline {
  color: #6e6e73;
  margin-top: 0.4rem;
  font-size: 0.95rem;
}

/* === Drop Zone === */
.drop-zone {
  border: 2px dashed #c7c7cc;
  border-radius: 16px;
  padding: 3rem 2rem;
  text-align: center;
  cursor: pointer;
  transition: border-color 0.15s, background 0.15s;
  background: #fff;
}

.drop-zone:hover,
.drop-zone.drag-over {
  border-color: #0071e3;
  background: #f0f6ff;
}

.drop-zone:focus-visible {
  outline: 3px solid #0071e3;
  outline-offset: 2px;
}

.drop-icon { font-size: 2.5rem; margin-bottom: 0.75rem; }
.drop-primary { font-size: 1.1rem; font-weight: 600; }
.drop-secondary { color: #6e6e73; margin-top: 0.4rem; font-size: 0.9rem; }
.browse-link { color: #0071e3; text-decoration: underline; cursor: pointer; }
.drop-types { color: #aeaeb2; font-size: 0.8rem; margin-top: 0.5rem; }

/* === File Info === */
.file-info {
  display: flex;
  align-items: center;
  justify-content: space-between;
  background: #fff;
  border: 1px solid #d1d1d6;
  border-radius: 10px;
  padding: 0.75rem 1rem;
  margin-top: 1rem;
}

.file-name { font-size: 0.9rem; color: #1d1d1f; word-break: break-all; }
.clear-btn {
  background: none; border: none; cursor: pointer; color: #aeaeb2;
  font-size: 1rem; padding: 0 0.25rem; flex-shrink: 0;
}
.clear-btn:hover { color: #1d1d1f; }

/* === Format Row === */
.format-row {
  display: flex;
  align-items: center;
  gap: 1rem;
  margin-top: 1.25rem;
}

.format-label { font-size: 0.9rem; font-weight: 500; color: #6e6e73; }
.radio-label { display: flex; align-items: center; gap: 0.35rem; font-size: 0.95rem; cursor: pointer; }
.radio-label input { accent-color: #0071e3; }

/* === Convert Button === */
.convert-btn {
  display: block;
  width: 100%;
  margin-top: 1.5rem;
  padding: 0.85rem;
  font-size: 1rem;
  font-weight: 600;
  color: #fff;
  background: #0071e3;
  border: none;
  border-radius: 12px;
  cursor: pointer;
  transition: background 0.15s;
}

.convert-btn:hover { background: #0077ed; }
.convert-btn:active { background: #005bbf; }
.convert-btn:disabled { background: #b3b3b3; cursor: not-allowed; }

/* === Spinner === */
.spinner {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 0.75rem;
  margin-top: 1.5rem;
  color: #6e6e73;
  font-size: 0.9rem;
}

.spinner-ring {
  width: 22px; height: 22px;
  border: 3px solid #d1d1d6;
  border-top-color: #0071e3;
  border-radius: 50%;
  animation: spin 0.7s linear infinite;
}

@keyframes spin { to { transform: rotate(360deg); } }

/* === Error === */
.error-msg {
  margin-top: 1rem;
  padding: 0.75rem 1rem;
  background: #fff2f2;
  border: 1px solid #ffb3b3;
  border-radius: 10px;
  color: #c0392b;
  font-size: 0.9rem;
}

/* === Disclaimer === */
.disclaimer {
  margin-top: 1.5rem;
  text-align: center;
  font-size: 0.8rem;
  color: #aeaeb2;
}

/* === Utility === */
.hidden { display: none !important; }
```

- [ ] **Step 2: Commit**

```bash
git add internal/web/static/style.css
git commit -m "feat: add frontend CSS — clean drop-zone UI"
```

---

### Task 9: Frontend — JavaScript

**Files:**
- Modify: `internal/web/static/app.js`

The JS does: file selection → format auto-detect → POST to /convert → trigger download. Client-side size limit constant is 50 (matches MAX_FILE_MB default; a comment flags the coupling).

- [ ] **Step 1: Write app.js**

```javascript
// MAX_FILE_MB must match the server's MAX_FILE_MB env var default (50).
// If you change the server default, update this constant too.
const MAX_FILE_MB = 50;
const MAX_FILE_BYTES = MAX_FILE_MB * 1024 * 1024;

const dropZone   = document.getElementById('drop-zone');
const fileInput  = document.getElementById('file-input');
const fileInfo   = document.getElementById('file-info');
const fileName   = document.getElementById('file-name');
const clearBtn   = document.getElementById('clear-btn');
const formatRow  = document.getElementById('format-row');
const fmtPdf     = document.getElementById('fmt-pdf');
const fmtDocx    = document.getElementById('fmt-docx');
const convertBtn = document.getElementById('convert-btn');
const spinner    = document.getElementById('spinner');
const errorMsg   = document.getElementById('error-msg');

let selectedFile = null;

// === File Selection ===

dropZone.addEventListener('click', () => fileInput.click());
dropZone.addEventListener('keydown', e => { if (e.key === 'Enter' || e.key === ' ') fileInput.click(); });
fileInput.addEventListener('change', () => handleFile(fileInput.files[0]));

dropZone.addEventListener('dragover', e => { e.preventDefault(); dropZone.classList.add('drag-over'); });
dropZone.addEventListener('dragleave', () => dropZone.classList.remove('drag-over'));
dropZone.addEventListener('drop', e => {
  e.preventDefault();
  dropZone.classList.remove('drag-over');
  handleFile(e.dataTransfer.files[0]);
});

clearBtn.addEventListener('click', resetUI);

function handleFile(file) {
  if (!file) return;

  const ext = file.name.split('.').pop().toLowerCase();
  if (!['pdf', 'docx', 'doc'].includes(ext)) {
    showError("Unsupported file type. Please upload a PDF, .docx, or .doc file.");
    return;
  }

  if (file.size > MAX_FILE_BYTES) {
    showError(`File is too large. Maximum size is ${MAX_FILE_MB} MB.`);
    return;
  }

  selectedFile = file;
  fileName.textContent = file.name;
  fileInfo.classList.remove('hidden');
  formatRow.classList.remove('hidden');
  convertBtn.classList.remove('hidden');
  dropZone.classList.add('hidden');
  hideError();

  // Auto-select output format and disable the invalid direction.
  // The server also enforces this — disabling here is purely UX.
  if (ext === 'pdf') {
    fmtDocx.checked = true;
    fmtDocx.disabled = false;
    fmtPdf.checked = false;
    fmtPdf.disabled = true;
  } else {
    fmtPdf.checked = true;
    fmtPdf.disabled = false;
    fmtDocx.checked = false;
    fmtDocx.disabled = true;
  }
}

// === Conversion ===

convertBtn.addEventListener('click', async () => {
  if (!selectedFile) return;

  const format = document.querySelector('input[name="format"]:checked')?.value;
  if (!format) {
    showError("Please select an output format.");
    return;
  }

  setConverting(true);

  const formData = new FormData();
  formData.append('file', selectedFile);
  formData.append('format', format);

  try {
    const response = await fetch('/convert', { method: 'POST', body: formData });

    if (!response.ok) {
      const text = await response.text();
      showError(text.trim() || "Something went wrong on our end — please try again.");
      setConverting(false);
      return;
    }

    // Trigger download.
    const blob = await response.blob();
    const cd = response.headers.get('Content-Disposition') || '';
    const match = cd.match(/filename="([^"]+)"/);
    const dlName = match ? match[1] : `converted.${format}`;

    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = dlName;
    document.body.appendChild(a);
    a.click();
    a.remove();
    URL.revokeObjectURL(url);

    resetUI();
  } catch (err) {
    showError("Something went wrong on our end — please try again.");
    setConverting(false);
  }
});

// === UI State Helpers ===

function setConverting(converting) {
  convertBtn.disabled = converting;
  spinner.classList.toggle('hidden', !converting);
  if (converting) hideError();
}

function showError(msg) {
  errorMsg.textContent = msg;
  errorMsg.classList.remove('hidden');
}

function hideError() {
  errorMsg.classList.add('hidden');
}

function resetUI() {
  selectedFile = null;
  fileInput.value = '';
  fileInfo.classList.add('hidden');
  formatRow.classList.add('hidden');
  convertBtn.classList.add('hidden');
  spinner.classList.add('hidden');
  dropZone.classList.remove('hidden');
  // Re-enable both radios so the next file gets a clean state.
  fmtPdf.disabled = false;
  fmtDocx.disabled = false;
  hideError();
  setConverting(false);
}
```

- [ ] **Step 2: Commit**

```bash
git add internal/web/static/app.js
git commit -m "feat: add frontend JS — drop zone, format detect, fetch + download"
```

---

## Chunk 5: Server Wiring

### Task 10: Main server entry point

**Files:**
- Create: `cmd/server/main.go`

- [ ] **Step 1: Write main.go**

```go
package main

import (
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/commandline-johnny/docbridge/internal/converter"
	"github.com/commandline-johnny/docbridge/internal/handler"
	"github.com/commandline-johnny/docbridge/internal/web"
)

func main() {
	port := envStr("PORT", "8080")
	maxFileMB := envInt("MAX_FILE_MB", 50)
	timeoutSec := envInt("CONVERT_TIMEOUT_SEC", 60)

	conv := converter.New(time.Duration(timeoutSec) * time.Second)

	mux := http.NewServeMux()
	mux.Handle("GET /health", http.HandlerFunc(handler.Health))
	mux.Handle("POST /convert", handler.NewConvertHandler(conv, int64(maxFileMB)))
	mux.Handle("/", http.FileServer(web.FS()))

	addr := ":" + port
	log.Printf("docbridge listening on %s (max %dMB, timeout %ds)", addr, maxFileMB, timeoutSec)
	if err := http.ListenAndServe(addr, mux); err != nil {
		fmt.Fprintf(os.Stderr, "server error: %v\n", err)
		os.Exit(1)
	}
}

func envStr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func envInt(key string, def int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
		log.Printf("warning: invalid %s value, using default %d", key, def)
	}
	return def
}
```

Note: `http.NewServeMux()` method-prefixed routing (`"GET /health"`, `"POST /convert"`) requires Go 1.22+. Go 1.25 supports this.

- [ ] **Step 2: Build and verify**

```bash
make build
```
Expected: binary `docbridge` created with no errors.

```bash
go vet ./...
```
Expected: no issues.

- [ ] **Step 3: Quick smoke test (requires LibreOffice not needed for startup)**

```bash
./docbridge &
sleep 1
curl -s http://localhost:8080/health
kill %1
```
Expected output: `ok`

- [ ] **Step 4: Run full test suite**

```bash
make test
```
Expected: all pass.

- [ ] **Step 5: Commit**

```bash
git add cmd/server/main.go
git commit -m "feat: wire up server — routes, config from env, startup logging"
```

---

## Chunk 6: Docker

### Task 11: Dockerfile

**Files:**
- Create: `Dockerfile`

- [ ] **Step 1: Write Dockerfile**

```dockerfile
# Stage 1: Build
FROM golang:1.25 AS builder
WORKDIR /app
COPY go.mod ./
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o docbridge ./cmd/server

# Stage 2: Runtime
FROM debian:bookworm-slim

# Install LibreOffice (writer+calc covers docx<->pdf), curl for HEALTHCHECK.
# libreoffice-writer pulls libreoffice-common which handles PDF export.
RUN apt-get update && \
    apt-get install -y --no-install-recommends \
      libreoffice-writer \
      libreoffice-calc \
      curl && \
    rm -rf /var/lib/apt/lists/*

# Non-root user with a real home directory.
# LibreOffice needs a writable home to create its user profile (~/.config/libreoffice).
# Without a home dir, soffice fails silently on first run.
RUN useradd -r -u 1001 -g root -m -d /home/docbridge docbridge

WORKDIR /app
COPY --from=builder /app/docbridge .
RUN chown docbridge /app/docbridge

USER docbridge

EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=15s --retries=3 \
  CMD curl -f http://localhost:8080/health || exit 1

ENTRYPOINT ["./docbridge"]
```

Notes:
- `libreoffice-writer` + `libreoffice-calc` cover .docx↔.pdf without the full suite (~300MB lighter). Add `libreoffice-impress libreoffice-draw` if complex files fail.
- `-m -d /home/docbridge` creates a real home dir — LibreOffice writes its user profile there on first run.

- [ ] **Step 2: Commit**

```bash
git add Dockerfile
git commit -m "feat: multi-stage Dockerfile — Go builder + debian:bookworm-slim runtime"
```

---

### Task 12: Docker Compose and final wiring

**Files:**
- Create: `docker-compose.yml`

- [ ] **Step 1: Write docker-compose.yml**

```yaml
services:
  docbridge:
    build: .
    ports:
      - "8080:8080"
    environment:
      PORT: "8080"
      MAX_FILE_MB: "50"
      CONVERT_TIMEOUT_SEC: "60"
    healthcheck:
      test: ["CMD", "curl", "-f", "http://localhost:8080/health"]
      interval: 30s
      timeout: 5s
      start_period: 15s
      retries: 3
    restart: unless-stopped
```

- [ ] **Step 2: Build Docker image**

```bash
make docker-build
```
Expected: image builds successfully (this will take a few minutes first time — LibreOffice is ~300MB of apt packages).

- [ ] **Step 3: Start and verify**

```bash
docker compose up -d
# Poll until healthy (up to 60s)
curl --retry 15 --retry-delay 4 --retry-connrefused -s http://localhost:8080/health
```
Expected: `ok`. (`--retry-connrefused` handles the window before the port opens.)

- [ ] **Step 4: Verify frontend loads**

Open `http://localhost:8080` in a browser. Confirm the drop zone renders correctly.

- [ ] **Step 5: End-to-end smoke test**

Using the UI or curl. You'll need a real .docx or .pdf file — any Word document or PDF will do.
```bash
curl -f -X POST http://localhost:8080/convert \
  -F "file=@/path/to/test.docx" \
  -o converted.pdf \
  -w "\nHTTP %{http_code}\n"
# Verify it's a real PDF:
head -c 4 converted.pdf
```
Expected: HTTP 200, first 4 bytes of `converted.pdf` are `%PDF`.

- [ ] **Step 6: Stop containers**

```bash
make docker-down
```

- [ ] **Step 7: Commit**

```bash
git add docker-compose.yml
git commit -m "feat: add docker-compose.yml with healthcheck and env config"
```

---

## Final Checklist

- [ ] `.env.example` committed with all three env vars documented
- [ ] `.gitignore` includes `.env` and `CLAUDE.md`
- [ ] `make test` — all Go tests pass
- [ ] `make build` — binary compiles cleanly
- [ ] `go vet ./...` — no issues
- [ ] `make docker-build` — Docker image builds successfully
- [ ] `docker compose up -d` + health check returns `ok`
- [ ] Open `http://localhost:8080` — UI renders with drop zone
- [ ] End-to-end: convert a real .docx → .pdf (first 4 bytes of output = `%PDF`)
- [ ] End-to-end: convert a real .pdf → .docx (output file opens in Word/LibreOffice)
- [ ] `make docker-down`
