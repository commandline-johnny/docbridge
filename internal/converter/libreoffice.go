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
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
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
