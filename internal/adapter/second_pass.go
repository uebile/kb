package adapter

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"time"
	"unicode/utf8"

	"github.com/compozy/kb/internal/models"
	ts "github.com/tree-sitter/go-tree-sitter"
)

// The tools directory is operator-supplied, never read from repository config.
// Only failed parses are sent through stdin. Helpers return UTF-8 byte ranges,
// never code to execute. Invalid syntax and unhandled constructs stay partial.
type secondPass struct {
	cmd    *exec.Cmd
	cancel context.CancelFunc
	stdin  io.WriteCloser
	out    *json.Decoder
}

func (s *secondPass) close() {
	if s.cmd != nil {
		_ = s.stdin.Close()
		_ = s.cmd.Wait()
		s.cancel()
	}
}

func (s *secondPass) start(home string, kotlin bool) error {
	if !filepath.IsAbs(home) {
		return fmt.Errorf("syntax tools path must be absolute")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	s.cancel = cancel
	cmd := exec.CommandContext(ctx, "node", "--max-old-space-size=256", filepath.Join(home, "typescript.cjs"))
	if kotlin {
		cmd = exec.CommandContext(ctx, "java", "-XX:ActiveProcessorCount=2", "-Xmx320m", "-XX:-UsePerfData", "-XX:-CreateCoredumpOnCrash", "-cp", home+string(filepath.ListSeparator)+filepath.Join(home, "*"), "Syntax")
	}
	cmd.Dir = home
	cmd.Env = []string{"HOME=/tmp", "LANG=C.UTF-8"}
	in, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		return err
	}
	if err = cmd.Start(); err != nil {
		cancel()
		return err
	}
	s.cmd = cmd
	s.stdin = in
	s.out = json.NewDecoder(out)
	return nil
}

func (s *secondPass) retry(lang models.SupportedLanguage, src []byte, p *ts.Parser) (*ts.Tree, []byte, []int, error) {
	home := os.Getenv("KB_SYNTAX_HOME")
	kt := lang == models.LangKotlin
	if home == "" || len(src) > 2<<20 || !utf8.Valid(src) {
		return nil, nil, nil, nil
	}
	if s.cmd == nil {
		if err := s.start(home, kt); err != nil {
			return nil, nil, nil, err
		}
	}
	if _, err := fmt.Fprintf(s.stdin, "%s %s\n", lang, base64.StdEncoding.EncodeToString(src)); err != nil {
		return nil, nil, nil, err
	}
	var edits [][2]int
	if err := s.out.Decode(&edits); err != nil {
		return nil, nil, nil, fmt.Errorf("syntax reader unavailable: %w", err)
	}
	if len(edits) == 0 {
		return nil, nil, nil, nil
	}
	buf, orig, lines, err := projectSyntax(src, edits, kt)
	if err != nil {
		return nil, nil, nil, err
	}
	tree := p.Parse(buf, nil)
	if tree == nil {
		return nil, nil, nil, nil
	}
	if tree.RootNode().HasError() {
		tree.Close()
		return nil, nil, nil, nil
	}
	return tree, orig, lines, nil
}

// TS ranges are type-only or JSX string punctuation. Extract signatures from
// original bytes. For Kotlin keep source line offsets even across joined clauses.
func projectSyntax(src []byte, edits [][2]int, kt bool) ([]byte, []byte, []int, error) {
	var buf, orig bytes.Buffer
	pos := 0
	for _, e := range edits {
		a, b := e[0], e[1]
		if a < pos || b < a || b > len(src) || a == b && (!kt || a == len(src) || src[a] != '}') {
			return nil, nil, nil, fmt.Errorf("invalid syntax range")
		}
		buf.Write(src[pos:a])
		orig.Write(src[pos:b])
		if a == b {
			buf.WriteByte(';')
			orig.WriteByte(' ')
		} else {
			if kt && len(bytes.TrimSpace(src[a:b])) > 0 {
				return nil, nil, nil, fmt.Errorf("invalid Kotlin whitespace")
			}
			for i, c := range src[a:b] {
				switch {
				case !kt && i == 0:
					buf.WriteByte('X')
				case !kt && (c == '\n' || c == '\r'):
					buf.WriteByte(c)
				default:
					buf.WriteByte(' ')
				}
			}
		}
		pos = b
	}
	buf.Write(src[pos:])
	orig.Write(src[pos:])
	var lines []int
	if kt {
		for i, c := range orig.Bytes() {
			if c == '\n' {
				lines = append(lines, i)
			}
		}
	}
	return buf.Bytes(), orig.Bytes(), lines, nil
}

func (u *sourceUnit) sourceLine(offset uint, row uint) int {
	if u.lines == nil {
		return int(row) + 1
	}
	return sort.SearchInts(u.lines, int(offset)) + 1
}
