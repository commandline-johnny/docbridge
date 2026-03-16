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
		var targetExt string
		for i, a := range args {
			if a == "--convert-to" && i+1 < len(args) {
				targetExt = args[i+1]
			}
		}
		inPath := args[len(args)-1]
		stem := strings.TrimSuffix(filepath.Base(inPath), filepath.Ext(inPath))
		outPath := filepath.Join(outDir, stem+"."+targetExt)
		return os.WriteFile(outPath, []byte("fake output"), 0600)
	}
}

func TestConvert_Success(t *testing.T) {
	tmp := t.TempDir()
	c := converter.NewWithRunner(time.Minute, fakeRun(tmp), tmp)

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
