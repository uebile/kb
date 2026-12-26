package generate

import (
	"bytes"
	"github.com/compozy/kb/internal/models"
	"os"
	"regexp"
	"sort"
)

var placeholder = regexp.MustCompile(`(?m)(^|[=(:,<>][ \t]*)@@[A-Z][a-zA-Z0-9_]{1,80}@@`)

func fileCoverage(scan []models.ScannedSourceFile, g models.GraphSnapshot) []models.FileCoverage {
	if os.Getenv("KB_FILE_COVERAGE") != "1" {
		return nil
	}
	index := map[string]bool{}
	for _, f := range g.Files {
		index[f.FilePath] = f.SyntaxVerified
	}
	issues := map[string]bool{}
	for _, d := range g.Diagnostics {
		issues[d.FilePath] = true
	}
	rows := make([]models.FileCoverage, 0, len(scan))
	for _, f := range scan {
		verified, indexed := index[f.RelativePath]
		row := models.FileCoverage{Path: f.RelativePath, Status: "complete", Verified: verified, Indexed: indexed}
		if !indexed {
			row.Status = "excluded"
		} else if issues[f.RelativePath] {
			row.Status = "partial"
		}
		if issues[f.RelativePath] {
			if src, err := os.ReadFile(f.AbsolutePath); err == nil {
				if loc := placeholder.FindIndex(src); loc != nil {
					row.Status = "template"
					row.Line = 1 + bytes.Count(src[:loc[0]], []byte("\n"))
				}
			}
		}
		rows = append(rows, row)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Path < rows[j].Path })
	return rows
}
