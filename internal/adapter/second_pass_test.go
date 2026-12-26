package adapter

import (
	"github.com/compozy/kb/internal/models"
	"os"
	"path/filepath"
	"testing"
)

func TestProjectionBounds(t *testing.T) {
	for _, r := range [][][2]int{{{-1, 1}}, {{2, 1}}, {{0, 5}}, {{0, 2}, {1, 2}}, {{0, 0}}} {
		if _, _, _, err := projectSyntax([]byte("abc"), r, false); err == nil {
			t.Fatal(r)
		}
	}
	buf, src, _, err := projectSyntax([]byte("aéz"), [][2]int{{1, 3}}, false)
	if err != nil || string(buf) != "aX z" || string(src) != "aéz" {
		t.Fatal(err)
	}
}
func TestOfficialSyntax(t *testing.T) {
	if os.Getenv("KB_SYNTAX_HOME") == "" {
		t.Skip("standalone syntax helpers not installed")
	}
	for _, tc := range []struct {
		name   string
		lang   models.SupportedLanguage
		source string
		ok     bool
	}{
		{"a.ts", models.LangTS, "// ç\nconst value = mock<typeof import('./other')>();", true},
		{"b.tsx", models.LangTSX, "const card = <a href=\"x?one=a&two=b\"/>", true},
		{"c.tsx", models.LangTSX, "interface X {items?: readonly import('pkg').Item[];}", true},
		{"d.kt", models.LangKotlin, "package demo\nclass A { companion object { val item = 3 }\n fun test() { try { work() }\n catch (e: Exception) { retry() } }\n}", true},
		{"e.ts", models.LangTS, "const broken = mock<typeof import('x')>(); const oops = ;", false},
		{"f.kt", models.LangKotlin, "class X { fun broken( {", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), tc.name)
			if err := os.WriteFile(path, []byte(tc.source), 0600); err != nil {
				t.Fatal(err)
			}
			var a models.LanguageAdapter = TSAdapter{}
			if tc.lang == models.LangKotlin {
				a = SourceAdapter{}
			}
			rows, err := a.ParseFiles([]models.ScannedSourceFile{{RelativePath: tc.name, AbsolutePath: path, Language: tc.lang}}, filepath.Dir(path))
			if err != nil || len(rows) != 1 {
				t.Fatal(err)
			}
			r := rows[0]
			if (len(r.Diagnostics) == 0) != tc.ok || (tc.ok && len(r.Symbols) == 0) || !tc.ok && r.File.SyntaxVerified {
				t.Fatal(r.Diagnostics)
			}
			if tc.name == "a.ts" && (!r.File.SyntaxVerified || r.Symbols[0].StartLine != 2) {
				t.Fatal("missing original position or fallback")
			}
			if tc.name == "d.kt" {
				for _, s := range r.Symbols {
					if s.Name == "test" && s.StartLine != 3 {
						t.Fatal("line drift")
					}
				}
			}
		})
	}
}
