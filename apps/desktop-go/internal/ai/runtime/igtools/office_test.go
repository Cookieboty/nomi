package igtools

import (
	"encoding/json"
	dparse "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/desktop/parse"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/repotest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestOfficeRoundTrip(t *testing.T) {
	for _, ext := range []string{".docx", ".xlsx", ".pdf"} {
		t.Run(ext, func(t *testing.T) {
			data, err := officeBytes(ext, "周报\t数量\n进度\t=2+2\n<hello> & text")
			if err != nil {
				t.Fatal(err)
			}
			out := dparse.Extract(data, "result"+ext)
			if !strings.Contains(out.Text, "周报") || !strings.Contains(out.Text, "=2+2") {
				t.Fatalf("read back %q", out.Text)
			}
		})
	}
}

func TestOfficePDFCompatibility(t *testing.T) {
	dir := repotest.RepoPath("apps/desktop-go/internal/core/workspace/desktop/parse/testdata/pdf")
	raw, err := os.ReadFile(filepath.Join(dir, "expected.json"))
	if err != nil {
		t.Fatal(err)
	}
	var expected map[string][]string
	if err = json.Unmarshal(raw, &expected); err != nil {
		t.Fatal(err)
	}
	for file, want := range expected {
		data, err := os.ReadFile(filepath.Join(dir, file))
		if err != nil {
			t.Fatal(err)
		}
		if got := dparse.ExtractPdf(data).PageTexts; !reflect.DeepEqual(got, want) {
			t.Errorf("unexpected PDF output: %s", file)
		}
	}
}
