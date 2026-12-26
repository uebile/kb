package adapter

import (
	"fmt"
	"github.com/compozy/kb/internal/models"
	kt "github.com/tree-sitter-grammars/tree-sitter-kotlin/bindings/go"
	ts "github.com/tree-sitter/go-tree-sitter"
	py "github.com/tree-sitter/tree-sitter-python/bindings/go"
	"maps"
	"os"
	"path"
	"sort"
	"strings"
)

// SourceAdapter extracts syntactic Python and Kotlin graphs without running user code.
type SourceAdapter struct{}

func (SourceAdapter) Supports(lang models.SupportedLanguage) bool {
	return lang == models.LangPython || lang == models.LangKotlin
}

type sourceUnit struct {
	lines []int
	models.ParsedFile
	module   string
	bindings []sourceBinding
	calls    []sourceCall
	globals  map[string]string
}
type sourceBinding struct{ module, member, alias string }
type sourceCall struct{ from, name string }

func (a SourceAdapter) ParseFiles(files []models.ScannedSourceFile, root string) ([]models.ParsedFile, error) {
	return a.ParseFilesWithProgress(files, root, nil)
}

func (a SourceAdapter) ParseFilesWithProgress(files []models.ScannedSourceFile, _ string, report func(models.ScannedSourceFile)) ([]models.ParsedFile, error) {
	parsers := map[models.SupportedLanguage]*ts.Parser{}
	defer func() {
		for _, p := range parsers {
			p.Close()
		}
	}()
	var fallback secondPass
	defer fallback.close()
	units := make([]sourceUnit, 0, len(files))
	for _, f := range files {
		if !a.Supports(f.Language) {
			return nil, fmt.Errorf("unsupported language %s", f.Language)
		}
		if parsers[f.Language] == nil {
			lang := py.Language()
			if f.Language == models.LangKotlin {
				lang = kt.Language()
			}
			p, err := newParser(ts.NewLanguage(lang))
			if err != nil {
				return nil, err
			}
			parsers[f.Language] = p
		}
		u, err := parseSourceUnit(f, parsers[f.Language], &fallback)
		if err != nil {
			return nil, err
		}
		units = append(units, u)
		if report != nil {
			report(f)
		}
	}
	return resolveUnits(units), nil
}

func parseSourceUnit(f models.ScannedSourceFile, p *ts.Parser, fallback *secondPass) (sourceUnit, error) {
	u := sourceUnit{globals: make(map[string]string)}
	u.File = models.GraphFile{ID: createFileID(f.RelativePath), NodeType: "file", FilePath: f.RelativePath, Language: f.Language}
	src, err := os.ReadFile(f.AbsolutePath)
	if err != nil {
		return u, err
	}
	tree := p.Parse(src, nil)
	if tree == nil {
		return u, fmt.Errorf("parse %s: missing tree", f.RelativePath)
	}
	defer tree.Close()
	root := tree.RootNode()
	if root.HasError() && f.Language == models.LangKotlin && strings.HasSuffix(f.RelativePath, ".kt") {
		t, original, lines, e := fallback.retry(f.Language, src, p)
		if e != nil {
			return u, e
		}
		if t != nil {
			defer t.Close()
			root = t.RootNode()
			src = original
			u.lines = lines
			u.File.SyntaxVerified = true
		}
	}
	if root.HasError() {
		u.Diagnostics = append(u.Diagnostics, models.StructuredDiagnostic{Code: strings.ToUpper(string(f.Language)) + "_PARSE_ERROR", Severity: models.SeverityWarning, Stage: models.StageParse, FilePath: f.RelativePath, Language: f.Language, Message: "Partial syntax tree. Verify declarations in source."})
	}
	if f.Language == models.LangPython {
		u.module = strings.ReplaceAll(strings.TrimSuffix(strings.TrimSuffix(f.RelativePath, ".py"), "/__init__"), "/", ".")
	}
	u.visit(root, src, -1)
	return u, nil
}

func (u *sourceUnit) edge(from, to string, t models.RelationType) {
	if from == "" || to == "" {
		return
	}
	u.Relations = append(u.Relations, models.RelationEdge{FromID: from, ToID: to, Type: t, Confidence: models.ConfidenceSyntactic})
}

func rememberUnique(m map[string]string, name, id string) {
	if prior, exists := m[name]; exists && prior != id {
		id = ""
	}
	m[name] = id
}

func (u *sourceUnit) declare(n *ts.Node, src []byte, kind string, parent int) int {
	name := n.ChildByFieldName("name")
	if kind == "package" {
		name = n.NamedChild(0)
	}
	if kind == "property" {
		for i := uint(0); i < n.NamedChildCount(); i++ {
			c := n.NamedChild(i)
			if c.Kind() == "variable_declaration" {
				name = c.NamedChild(0)
				break
			}
		}
	}
	if name == nil {
		return parent
	}
	text := name.Utf8Text(src)
	if kind == "package" {
		u.module = text
	}
	start := n
	if n.Parent() != nil && n.Parent().Kind() == "decorated_definition" {
		start = n.Parent()
	}
	end := n.EndByte()
	for i := uint(0); i < n.NamedChildCount(); i++ {
		c := n.NamedChild(i)
		switch c.Kind() {
		case "block", "function_body", "class_body":
			end = c.StartByte()
		}
	}
	if kind == "property" {
		end = name.EndByte()
	}
	sig := strings.TrimSpace(string(src[start.StartByte():end]))
	exported := parent < 0 && !strings.HasPrefix(text, "_")
	if u.File.Language == models.LangKotlin {
		exported = parent < 0 && !strings.Contains(sig, "private ")
	}
	s := models.SymbolNode{NodeType: "symbol", FilePath: u.File.FilePath, Name: text, Language: u.File.Language, SymbolKind: kind, StartLine: u.sourceLine(start.StartByte(), start.StartPosition().Row), EndLine: u.sourceLine(n.EndByte(), n.EndPosition().Row), Signature: sig, Exported: exported}
	if kind == "function" {
		s.CyclomaticComplexity = 1
		if parent >= 0 && u.Symbols[parent].SymbolKind == "class" {
			s.SymbolKind = "method"
		}
	}
	s.ID = createSymbolID(s) + fmt.Sprintf(":%d", n.StartPosition().Column)
	u.File.SymbolIDs = append(u.File.SymbolIDs, s.ID)
	u.Symbols = append(u.Symbols, s)
	u.edge(u.File.ID, s.ID, models.RelContains)
	if parent >= 0 {
		u.edge(u.Symbols[parent].ID, s.ID, models.RelDeclares)
	} else if kind != "package" {
		rememberUnique(u.globals, text, s.ID)
	}
	if exported {
		u.edge(u.File.ID, s.ID, models.RelExports)
	}
	return len(u.Symbols) - 1
}

func (u *sourceUnit) visit(n *ts.Node, src []byte, parent int) {
	if n.IsError() || n.IsMissing() {
		return
	}
	switch n.Kind() {
	case "class_declaration", "class_definition", "object_declaration":
		parent = u.declare(n, src, "class", parent)
	case "function_declaration", "function_definition":
		parent = u.declare(n, src, "function", parent)
	case "property_declaration":
		if parent < 0 {
			parent = u.declare(n, src, "property", parent)
		}
	case "package_header":
		u.declare(n, src, "package", -1)
		return
	case "import_statement", "import_from_statement", "import":
		u.readImports(n, src)
		return
	case "if_statement", "elif_clause", "for_statement", "while_statement", "except_clause", "boolean_operator", "conditional_expression", "case_clause", "if_expression", "when_entry", "catch_block", "do_while_statement", "for_in_clause":
		if parent >= 0 && u.Symbols[parent].CyclomaticComplexity > 0 {
			u.Symbols[parent].CyclomaticComplexity++
		}
	case "call", "call_expression":
		if c := n.NamedChild(0); c != nil {
			from := u.File.ID
			if parent >= 0 {
				from = u.Symbols[parent].ID
			}
			u.calls = append(u.calls, sourceCall{from, c.Utf8Text(src)})
		}
	}
	for i := uint(0); i < n.NamedChildCount(); i++ {
		u.visit(n.NamedChild(i), src, parent)
	}
}

func (u *sourceUnit) readImports(n *ts.Node, src []byte) {
	if n.Kind() == "import" {
		if n.NamedChildCount() == 0 {
			return
		}
		b := sourceBinding{module: n.NamedChild(0).Utf8Text(src)}
		if n.NamedChildCount() > 1 {
			b.alias = n.NamedChild(1).Utf8Text(src)
		}
		if strings.HasSuffix(n.Utf8Text(src), ".*") {
			b.module += ".*"
		}
		u.bindings = append(u.bindings, b)
		return
	}
	prefix := ""
	if mod := n.ChildByFieldName("module_name"); mod != nil {
		prefix = mod.Utf8Text(src)
		if strings.HasPrefix(prefix, ".") {
			tail := strings.TrimLeft(prefix, ".")
			levels := len(prefix) - len(tail)
			parts := strings.Split(strings.ReplaceAll(strings.TrimSuffix(u.File.FilePath, ".py"), "/", "."), ".")
			if levels >= len(parts) {
				return
			}
			prefix = strings.TrimSuffix(strings.Join(parts[:len(parts)-levels], ".")+"."+tail, ".")
		}
	}
	for i := uint(0); i < n.ChildCount(); i++ {
		if n.FieldNameForChild(uint32(i)) != "name" {
			continue
		}
		c := n.Child(i)
		b := sourceBinding{module: prefix}
		if c.Kind() == "aliased_import" {
			b.alias = c.ChildByFieldName("alias").Utf8Text(src)
			c = c.ChildByFieldName("name")
		}
		if prefix == "" {
			b.module = c.Utf8Text(src)
		} else {
			b.member = c.Utf8Text(src)
		}
		u.bindings = append(u.bindings, b)
	}
}

func resolveUnits(units []sourceUnit) []models.ParsedFile {
	sort.Slice(units, func(i, j int) bool { return units[i].File.FilePath < units[j].File.FilePath })
	modules, owners, defs := map[string]string{}, map[string]string{}, map[string]string{}
	byID := map[string]*sourceUnit{}
	for i := range units {
		u := &units[i]
		byID[u.File.ID] = u
		if u.File.Language == models.LangPython {
			rememberUnique(modules, u.module, u.File.ID)
			if tail, ok := strings.CutPrefix(u.module, "src."); ok {
				rememberUnique(modules, tail, u.File.ID)
			}
			continue
		}
		for name, id := range u.globals {
			key := strings.TrimPrefix(u.module+"."+name, ".")
			rememberUnique(owners, key, u.File.ID)
			rememberUnique(defs, key, id)
		}
	}
	result := make([]models.ParsedFile, 0, len(units))
	for _, u := range units {
		accessible := maps.Clone(u.globals)
		for _, b := range u.bindings {
			key := b.module
			alias := b.alias
			target := owners[key]
			if u.File.Language == models.LangKotlin {
				if alias == "" {
					alias = path.Base(strings.ReplaceAll(key, ".", "/"))
				}
				rememberUnique(accessible, alias, defs[key])
			} else {
				target = modules[key]
				if b.member != "" && modules[key+"."+b.member] != "" {
					key += "." + b.member
					target = modules[key]
					if alias == "" {
						alias = b.member
					}
					b.member = ""
				}
				if other := byID[target]; other != nil {
					if b.member != "" {
						if alias == "" {
							alias = b.member
						}
						rememberUnique(accessible, alias, other.globals[b.member])
					} else {
						if alias == "" {
							alias = key
						}
						for name, id := range other.globals {
							rememberUnique(accessible, alias+"."+name, id)
						}
					}
				}
			}
			if target == "" {
				target = createExternalID(key)
				u.ExternalNodes = append(u.ExternalNodes, models.ExternalNode{ID: target, NodeType: "external", Source: key, Label: key})
			}
			u.edge(u.File.ID, target, models.RelImports)
		}
		for _, call := range u.calls {
			to, seen := accessible[call.name]
			if !seen && u.File.Language == models.LangKotlin {
				to = defs[strings.TrimPrefix(u.module+"."+call.name, ".")]
			}
			u.edge(call.from, to, models.RelCalls)
		}
		result = append(result, u.ParsedFile)
	}
	return result
}

// LinkJVMImports maps explicit cross-language imports with a unique declared target.
func LinkJVMImports(files []models.ParsedFile) {
	idx := map[string]string{}
	langs := map[string]models.SupportedLanguage{}
	for _, f := range files {
		if f.File.Language != models.LangKotlin && f.File.Language != models.LangJava {
			continue
		}
		langs[f.File.ID] = f.File.Language
		pkg := ""
		for _, s := range f.Symbols {
			if s.SymbolKind == "package" {
				pkg = s.Name + "."
			}
		}
		for _, s := range f.Symbols {
			switch s.SymbolKind {
			case "class", "interface", "enum", "record":
				rememberUnique(idx, pkg+s.Name, f.File.ID)
			}
		}
	}
	for i := range files {
		f := &files[i]
		if langs[f.File.ID] == "" {
			continue
		}
		targets := map[string]string{}
		for _, e := range f.ExternalNodes {
			if id := idx[e.Source]; id != "" && langs[id] != f.File.Language {
				targets[e.ID] = id
			}
		}
		for j := range f.Relations {
			r := &f.Relations[j]
			if id := targets[r.ToID]; id != "" && r.Type == models.RelImports {
				r.ToID = id
				r.Confidence = models.ConfidenceSyntactic
			}
		}
	}
}
