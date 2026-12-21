package frontmatter

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The corpus lives in testdata/markdown/frontmatter at the repository root
// (specs/markdown.md §2.2): one .md input per case plus .expected.* files.
//
//	split-*.md           a whole page file; split-*.expected.json
//	                     {"fm": ..., "body": ...} for Split, and Join must
//	                     rebuild the original file byte-for-byte.
//	parse-*.md            front-matter text; parse-*.expected.json
//	                     {"result": ...} or parse-*.expected.err with the
//	                     expected error substring.
//	patch-*.md            front-matter text; patch-*.json holds
//	                     {"set": {...}, "unset": [...]}; the patched output
//	                     must equal patch-*.expected.txt byte-for-byte.
func corpusDir(t *testing.T) string {
	t.Helper()
	dir := filepath.Join("..", "..", "..", "..", "testdata", "markdown", "frontmatter")
	abs, err := filepath.Abs(dir)
	require.NoError(t, err)
	if _, err := os.ReadDir(abs); err != nil {
		require.DirExists(t, abs)
	}
	return abs
}

func readCorpus(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(corpusDir(t), name))
	require.NoError(t, err, "read corpus file %s", name)
	return string(b)
}

func TestSplitJoin(t *testing.T) {
	entries, err := os.ReadDir(corpusDir(t))
	require.NoError(t, err)
	for _, e := range entries {
		name := e.Name()
		if !strings.HasPrefix(name, "split-") || !strings.HasSuffix(name, ".md") {
			continue
		}
		base := strings.TrimSuffix(name, ".md")
		t.Run(base, func(t *testing.T) {
			file := readCorpus(t, name)
			fm, body := Split(file)

			var expected struct {
				FM          string `json:"fm"`
				Body        string `json:"body"`
				NoRoundTrip bool   `json:"noRoundTrip"`
			}
			require.NoError(t, json.Unmarshal([]byte(readCorpus(t, base+".expected.json")), &expected))
			assert.Equal(t, expected.FM, fm, "Split front-matter")
			assert.Equal(t, expected.Body, body, "Split body")

			// Join must rebuild the file byte-for-byte (unless the file
			// carries fences that carry no information, like an empty
			// front-matter block).
			if !expected.NoRoundTrip {
				assert.Equal(t, file, Join(fm, body), "Join round-trip")
			}
		})
	}
}

func TestParse(t *testing.T) {
	entries, err := os.ReadDir(corpusDir(t))
	require.NoError(t, err)
	for _, e := range entries {
		name := e.Name()
		if !strings.HasPrefix(name, "parse-") || !strings.HasSuffix(name, ".md") {
			continue
		}
		base := strings.TrimSuffix(name, ".md")
		t.Run(base, func(t *testing.T) {
			fm := readCorpus(t, name)
			got, err := Parse(fm)

			errPath := filepath.Join(corpusDir(t), base+".expected.err")
			if _, statErr := os.Stat(errPath); statErr == nil {
				require.Error(t, err, "expected an error")
				assert.Contains(t, err.Error(), strings.TrimSpace(readCorpus(t, base+".expected.err")))
				return
			}

			require.NoError(t, err)
			var expected struct {
				Result any `json:"result"`
			}
			require.NoError(t, json.Unmarshal([]byte(readCorpus(t, base+".expected.json")), &expected))
			assert.Equal(t, expected.Result, normalizeJSON(got), "parsed properties")
		})
	}
}

// normalizeJSON round-trips a parsed map through JSON so int64 values
// compare as float64, matching what the corpus JSON decodes to.
func normalizeJSON(v any) any {
	b, err := json.Marshal(v)
	if err != nil {
		return v
	}
	var out any
	if err := json.Unmarshal(b, &out); err != nil {
		return v
	}
	return out
}

func TestPatch(t *testing.T) {
	entries, err := os.ReadDir(corpusDir(t))
	require.NoError(t, err)
	for _, e := range entries {
		name := e.Name()
		if !strings.HasPrefix(name, "patch-") || !strings.HasSuffix(name, ".md") {
			continue
		}
		base := strings.TrimSuffix(name, ".md")
		t.Run(base, func(t *testing.T) {
			fm := readCorpus(t, name)
			instructions := readCorpus(t, base+".json")

			var instr struct {
				Set   map[string]json.RawMessage `json:"set"`
				Unset []string                   `json:"unset"`
			}
			require.NoError(t, json.Unmarshal([]byte(instructions), &instr))
			set := map[string]any{}
			for k, v := range instr.Set {
				set[k] = decodeJSONNumber(t, v)
			}

			got, err := Patch(fm, set, instr.Unset)
			require.NoError(t, err)
			assert.Equal(t, readCorpus(t, base+".expected.txt"), got, "patched front-matter")
		})
	}
}

// decodeJSONNumber converts JSON values, keeping whole numbers as int64.
func decodeJSONNumber(t *testing.T, raw json.RawMessage) any {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.UseNumber()
	var v any
	require.NoError(t, dec.Decode(&v))
	switch n := v.(type) {
	case json.Number:
		if i, err := n.Int64(); err == nil {
			return i
		}
		f, err := n.Float64()
		require.NoError(t, err)
		return f
	case map[string]any:
		out := make(map[string]any, len(n))
		for k, item := range n {
			out[k] = decodeJSONNumber(t, mustRaw(item))
		}
		return out
	case []any:
		out := make([]any, 0, len(n))
		for _, item := range n {
			out = append(out, decodeJSONNumber(t, mustRaw(item)))
		}
		return out
	default:
		return v
	}
}

func mustRaw(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}
