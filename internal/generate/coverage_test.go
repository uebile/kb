package generate

import (
	"github.com/compozy/kb/internal/models"
	"os"
	"path/filepath"
	"testing"
)

func TestCoverageKinds(t *testing.T) {
	t.Setenv("KB_FILE_COVERAGE", "1")
	f := filepath.Join(t.TempDir(), "x.js")
	if err := os.WriteFile(f, []byte("// test\nvar a=@@VALUE@@;"), 0600); err != nil {
		t.Fatal(err)
	}
	rows := fileCoverage([]models.ScannedSourceFile{{RelativePath: "a"}, {RelativePath: "b"}, {RelativePath: "c", AbsolutePath: f}, {RelativePath: "d"}}, models.GraphSnapshot{Files: []models.GraphFile{{FilePath: "a", SyntaxVerified: true}, {FilePath: "b"}}, Diagnostics: []models.StructuredDiagnostic{{FilePath: "b"}, {FilePath: "c"}}})
	if len(rows) != 4 || !rows[0].Verified || rows[0].Status != "complete" || rows[1].Status != "partial" || rows[2].Status != "template" || rows[2].Line != 2 || rows[3].Status != "excluded" {
		t.Fatal(rows)
	}
}
