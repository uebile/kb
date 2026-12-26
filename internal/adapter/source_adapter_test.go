package adapter

import (
	"github.com/compozy/kb/internal/models"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fixtureUnit(t *testing.T, root, file, src string, l models.SupportedLanguage) models.ScannedSourceFile {
	t.Helper()
	p := filepath.Join(root, file)
	if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(src), 0600); err != nil {
		t.Fatal(err)
	}
	return models.ScannedSourceFile{AbsolutePath: p, RelativePath: file, Language: l}
}
func TestSyntacticAdapters(t *testing.T) {
	root := t.TempDir()
	set := []models.ScannedSourceFile{
		fixtureUnit(t, root, "pkg/main.py", "from .lib import work as run\n@route\nasync def main(n):\n if n: return run()\n", models.LangPython),
		fixtureUnit(t, root, "pkg/lib.py", "def work(): pass\n", models.LangPython),
		fixtureUnit(t, root, "Ui.kt", "package ui\nimport utils.render as draw\nimport old.Legacy\nclass Screen: ViewModel() {\n @Composable suspend fun show() { if (ready) draw() }\n}\n", models.LangKotlin),
		fixtureUnit(t, root, "Utils.kt", "package utils\nfun render() {}\n", models.LangKotlin),
		fixtureUnit(t, root, "build.gradle.kts", "plugins { kotlin(\"jvm\") }\nval count = 1\n", models.LangKotlin),
		fixtureUnit(t, root, "bad.py", "def broken(:\n", models.LangPython)}
	out, err := (SourceAdapter{}).ParseFiles(set, root)
	if err != nil {
		t.Fatal(err)
	}
	j, err := (JavaAdapter{}).ParseFiles([]models.ScannedSourceFile{fixtureUnit(t, root, "Legacy.java", "package old;\nimport ui.Screen;\npublic class Legacy {}\n", models.LangJava)}, root)
	if err != nil {
		t.Fatal(err)
	}
	out = append(out, j...)
	LinkJVMImports(out)
	calls, imports, funcs, diagnostics := 0, 0, 0, 0
	for _, u := range out {
		for _, d := range u.Diagnostics {
			if d.Code == "PYTHON_PARSE_ERROR" {
				diagnostics++
			} else if u.File.Language != models.LangJava {
				t.Error(d)
			}
		}
		for _, e := range u.Relations {
			if e.Type == models.RelCalls && strings.HasPrefix(e.ToID, "symbol:") {
				calls++
			}
			if e.Type == models.RelImports && strings.HasPrefix(e.ToID, "file:") {
				imports++
			}
		}
		for _, s := range u.Symbols {
			if s.Name == "main" || s.Name == "show" {
				if s.CyclomaticComplexity != 2 || !strings.HasPrefix(s.Signature, "@") {
					t.Fatal(s)
				}
				funcs++
			}
		}
	}
	if calls != 2 || imports != 4 || funcs != 2 || diagnostics != 1 {
		t.Fatalf("calls %d imports %d functions %d diagnostics %d", calls, imports, funcs, diagnostics)
	}
}
func TestConfigAlias(t *testing.T) {
	root := t.TempDir()
	f := fixtureUnit(t, root, "app/main.ts", "", models.LangTS)
	target := fixtureUnit(t, root, "src/lib/index.ts", "", models.LangTS)
	fixtureUnit(t, root, "tsconfig.json", `{// jsonc
 "compilerOptions":{"baseUrl":"src","paths":{"@/*":["missing/*","*"],},},}`, models.LangTS)
	for _, s := range []string{"@/lib", "@/missing", "external"} {
		got, ok := resolveRelativeImportFile(f, s, map[string]models.ScannedSourceFile{target.AbsolutePath: target})
		if (ok != (s == "@/lib")) || (ok && got != target) {
			t.Error(s, got, ok)
		}
	}
}
