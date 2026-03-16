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
	// Target format is derived from the input extension — the client-supplied 'format'
	// field in the form is intentionally ignored (server is authoritative on format mapping).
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
	safeName := strings.NewReplacer(`"`, "", `\`, "").Replace(result.DownloadName)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, safeName))
	http.ServeContent(w, r, result.DownloadName, time.Time{}, outFile)
}
