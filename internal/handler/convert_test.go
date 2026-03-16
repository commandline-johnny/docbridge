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

func TestConvert_TooLarge(t *testing.T) {
	h := handler.NewConvertHandler(&mockConverter{}, 1) // 1 MB limit
	big := strings.Repeat("x", 1<<20+1)
	req := buildUpload(t, "doc.pdf", big)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("want 413, got %d", w.Code)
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
		os.Remove(outPath)
	}
}
