package jsoncfmt_test

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tailscale/hujson"

	"github.com/Boeing/config-file-validator/v3/pkg/formatter"
	"github.com/Boeing/config-file-validator/v3/pkg/formatter/jsoncfmt"
)

var update = flag.Bool("update", false, "update .expected.* golden files")

var f = jsoncfmt.Formatter{}
var defaultOpts = jsoncfmt.DefaultOptions()

// TestFixtures runs all .input.jsonc -> .expected.jsonc fixture pairs.
// Pass -update to regenerate golden files from current formatter output.
func TestFixtures(t *testing.T) {
	t.Parallel()
	inputs, err := filepath.Glob("testdata/*.input.jsonc")
	require.NoError(t, err)
	require.NotEmpty(t, inputs, "no fixture files found")

	for _, input := range inputs {
		name := strings.TrimSuffix(filepath.Base(input), ".input.jsonc")
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			expected := strings.Replace(input, ".input.", ".expected.", 1)

			src, err := os.ReadFile(input)
			require.NoError(t, err)

			optsFile := "testdata/" + name + ".opts.json"
			opts := formatter.LoadFixtureOptions(optsFile, defaultOpts)

			got, err := f.Format(src, opts)
			require.NoError(t, err, "Format(%s) should not error", name)

			_, parseErr := hujson.Parse(got)
			require.NoError(t, parseErr,
				"Format output is not valid JSONC for %s", name)

			if *update {
				require.NoError(t, os.WriteFile(expected, got, 0o600), //nolint:gosec // path derived from glob within testdata/
					"failed to update golden file %s", expected)
				return
			}

			want, err := os.ReadFile(expected)
			require.NoError(t, err)
			require.Equal(t, string(want), string(got), "unexpected output for %s", name)
		})
	}
}

// TestIdempotency verifies Format(Format(x)) == Format(x) for all fixtures.
func TestIdempotency(t *testing.T) {
	t.Parallel()
	expected, err := filepath.Glob("testdata/*.expected.jsonc")
	require.NoError(t, err)
	require.NotEmpty(t, expected)

	for _, file := range expected {
		name := filepath.Base(file)
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			src, err := os.ReadFile(file)
			require.NoError(t, err)

			baseName := strings.TrimSuffix(name, ".expected.jsonc")
			optsFile := "testdata/" + baseName + ".opts.json"
			opts := formatter.LoadFixtureOptions(optsFile, defaultOpts)

			first, err := f.Format(src, opts)
			require.NoError(t, err)

			_, parseErr := hujson.Parse(first)
			require.NoError(t, parseErr,
				"Format output is not valid JSONC for %s", name)

			second, err := f.Format(first, opts)
			require.NoError(t, err)

			require.Equal(t, string(first), string(second),
				"Format is not idempotent for %s", name)
		})
	}
}

// TestInvalidJSONC verifies parse errors on malformed input.
func TestInvalidJSONC(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		src  string
	}{
		{"unclosed object", `{"key": "value"`},
		{"unclosed array", `[1, 2, 3`},
		{"trailing garbage", `{"a": 1} garbage`},
		{"unclosed string", `{"key": "unterminated`},
		{"invalid literal", `{"key": undefined}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := f.Format([]byte(tc.src), defaultOpts)
			require.Error(t, err, "expected error for invalid JSONC: %s", tc.src)
		})
	}
}

// TestDefaultTrailingCommas verifies the JSONC default adds trailing commas to
// expanded objects and arrays while leaving collapsed collections unchanged.
func TestDefaultTrailingCommas(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		src  string
		want string
	}{
		{
			"expanded object",
			`{"alpha_setting": "value long enough to prevent this object from collapsing", "beta_setting": 2}`,
			"{\n  \"alpha_setting\": \"value long enough to prevent this object from collapsing\",\n  \"beta_setting\": 2,\n}\n",
		},
		{
			"expanded array",
			`{"list": [{"identifier": "first-item-with-a-sufficiently-long-name-to-exceed-eighty"}, {"identifier": "second-item-with-a-sufficiently-long-name-to-exceed-eighty"}]}`,
			"{\n  \"list\": [\n    {\n      \"identifier\": \"first-item-with-a-sufficiently-long-name-to-exceed-eighty\",\n    },\n    {\n      \"identifier\": \"second-item-with-a-sufficiently-long-name-to-exceed-eighty\",\n    },\n  ],\n}\n",
		},
		{
			"collapsed array",
			`[1, 2, 3]`,
			"[1, 2, 3]\n",
		},
		{
			"collapsed object",
			`{"a": 1, "b": 2}`,
			"{ \"a\": 1, \"b\": 2 }\n",
		},
		{
			"empty collections",
			`{"object_key": {}, "array_key": [], "description": "long enough to prevent root from collapsing"}`,
			"{\n  \"object_key\": {},\n  \"array_key\": [],\n  \"description\": \"long enough to prevent root from collapsing\",\n}\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := f.Format([]byte(tc.src), defaultOpts)
			require.NoError(t, err)
			require.Equal(t, tc.want, string(got))
		})
	}
}

// TestTrailingCommasNoneWithFinalComment verifies that removing a trailing
// comma does not discard a comment attached to the final value.
func TestTrailingCommasNoneWithFinalComment(t *testing.T) {
	t.Parallel()
	opts := defaultOpts
	opts.TrailingCommas = formatter.TrailingCommasNone

	cases := []struct {
		name string
		src  string
		want string
	}{
		{
			"object",
			`{"alpha_setting_name": "value is long enough to prevent collapsing even without comment" /* final comment */,}`,
			"{\n  \"alpha_setting_name\": \"value is long enough to prevent collapsing even without comment\" /* final comment */\n}\n",
		},
		{
			"array",
			`[{"identifier": "first-item-with-enough-length-to-prevent-collapsing-this-obj"} /* final comment */,]`,
			"[\n  {\n    \"identifier\": \"first-item-with-enough-length-to-prevent-collapsing-this-obj\"\n  } /* final comment */\n]\n",
		},
		{
			"inline array",
			`[1, 2, 3 /* last */,]`,
			"[\n  1,\n  2,\n  3 /* last */\n]\n",
		},
		{
			"nested object",
			`{"outer_container": {"alpha_setting_name": "value is long enough to prevent collapsing even without the comment" /* final comment */,},}`,
			"{\n  \"outer_container\": {\n    \"alpha_setting_name\": \"value is long enough to prevent collapsing even without the comment\" /* final comment */\n  }\n}\n",
		},
		{
			"line comment",
			`{"alpha_setting_name": "value is long enough to prevent collapsing even without comment" // final comment
,}`,
			"{\n  \"alpha_setting_name\": \"value is long enough to prevent collapsing even without comment\" // final comment\n}\n",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := f.Format([]byte(tc.src), opts)
			require.NoError(t, err)
			require.Equal(t, tc.want, string(got))

			second, err := f.Format(got, opts)
			require.NoError(t, err)
			require.Equal(t, got, second, "formatting must be idempotent")
		})
	}
}

// TestSortKeys verifies sorting works correctly with comments attached.
func TestSortKeys(t *testing.T) {
	t.Parallel()
	src := []byte(`{
  // Z comment
  "z_key": 1,
  // A comment
  "a_key": 2,
  "m_key": {
    "z_inner": true,
    "a_inner": false,
  },
}`)
	opts := defaultOpts
	opts.SortKeys = true

	got, err := f.Format(src, opts)
	require.NoError(t, err)

	output := string(got)
	// "a_key" should appear before "m_key" and "z_key"
	aIdx := strings.Index(output, `"a_key"`)
	mIdx := strings.Index(output, `"m_key"`)
	zIdx := strings.Index(output, `"z_key"`)
	require.Less(t, aIdx, mIdx, "a_key should appear before m_key")
	require.Less(t, mIdx, zIdx, "m_key should appear before z_key")

	// Inner keys should also be sorted
	aInnerIdx := strings.Index(output, `"a_inner"`)
	zInnerIdx := strings.Index(output, `"z_inner"`)
	require.Less(t, aInnerIdx, zInnerIdx, "a_inner should appear before z_inner")

	// Comment should travel with its key
	aCommentIdx := strings.Index(output, "// A comment")
	require.Less(t, aCommentIdx, aIdx, "A comment should appear before a_key")
}

// TestCRLF verifies CRLF line ending normalization.
func TestCRLF(t *testing.T) {
	t.Parallel()
	src := []byte("{\"a\": 1, \"b\": 2}")
	opts := defaultOpts
	opts.LineEnding = formatter.LineEndingCRLF

	got, err := f.Format(src, opts)
	require.NoError(t, err)
	require.Contains(t, string(got), "\r\n", "expected CRLF line endings")
	// Should not have bare LF (all \n should be preceded by \r).
	for i, b := range got {
		if b == '\n' && (i == 0 || got[i-1] != '\r') {
			t.Fatalf("found bare LF at position %d", i)
		}
	}
}

func TestCRLFPreservesBlankLines(t *testing.T) {
	t.Parallel()
	src := []byte("{\r\n  // Group A\r\n  \"a\": 1,\r\n\r\n  \"b\": 2\r\n}\r\n")
	opts := jsoncfmt.DefaultOptions()
	opts.LineEnding = formatter.LineEndingCRLF

	got, err := f.Format(src, opts)
	require.NoError(t, err)
	require.Equal(t, "{\r\n  // Group A\r\n  \"a\": 1,\r\n\r\n  \"b\": 2,\r\n}\r\n", string(got))
}

// FuzzFormat feeds arbitrary bytes to Format and checks:
// - No panics on any input
// - If Format succeeds, output re-parses without error
// - If Format succeeds, formatting is idempotent
func FuzzFormat(f *testing.F) {
	// Seed corpus with valid and invalid JSONC
	f.Add([]byte(`{"key": "value"}`))
	f.Add([]byte(`{"a": 1, "b": [1, 2, 3]}`))
	f.Add([]byte("{\n  // comment\n  \"key\": true,\n}\n"))
	f.Add([]byte(`{"nested": {"inner": {"deep": 42}}}`))
	f.Add([]byte(`[1, 2, 3]`))
	f.Add([]byte(`/* block */ {"a": 1}`))
	f.Add([]byte(`{}`))
	f.Add([]byte(`[]`))
	f.Add([]byte(""))
	f.Add([]byte("{invalid"))
	f.Add([]byte{0x00, 0xFF, 0xFE})
	f.Add([]byte(`{"trailing": true,}`))

	fmtr := jsoncfmt.Formatter{}
	opts := jsoncfmt.DefaultOptions()

	f.Fuzz(func(t *testing.T, data []byte) {
		result, err := fmtr.Format(data, opts)
		if err != nil {
			return
		}

		// If Format succeeded, the output must also parse successfully
		result2, err2 := fmtr.Format(result, opts)
		if err2 != nil {
			t.Fatalf("Format succeeded on input but failed on its own output.\nInput: %q\nOutput: %q\nError: %v",
				data, result, err2)
		}

		// Idempotency: Format(Format(x)) == Format(x)
		if string(result) != string(result2) {
			t.Fatalf("Format is not idempotent.\nFirst:  %q\nSecond: %q", result, result2)
		}
	})
}

func FuzzFormatWithOptions(f *testing.F) {
	f.Add([]byte("{\"a\": 1}\n"), byte(0))
	f.Add([]byte("{\n  // comment\n  \"b\": 2,\n}\n"), byte(1))
	f.Add([]byte("{\"arr\": [1, 2, 3]}\n"), byte(2))

	fmtr := jsoncfmt.Formatter{}
	f.Fuzz(func(t *testing.T, data []byte, optByte byte) {
		opts := jsoncfmt.DefaultOptions()
		if optByte&0x01 != 0 {
			opts.IndentWidth = 4
		}
		if optByte&0x02 != 0 {
			opts.FinalNewline = false
		}

		result, err := fmtr.Format(data, opts)
		if err != nil {
			return
		}

		result2, err := fmtr.Format(result, opts)
		if err != nil {
			t.Fatalf("second format failed: %v\nfirst: %q", err, result)
		}
		if string(result) != string(result2) {
			t.Fatalf("not idempotent with opts=%08b:\ninput:  %q\nfirst:  %q\nsecond: %q", optByte, data, result, result2)
		}

		// Semantic equivalence via hujson parse.
		origVal, origErr := hujson.Parse(data)
		fmtVal, fmtErr := hujson.Parse(result)
		if origErr == nil && fmtErr != nil {
			t.Fatalf("formatted output is invalid JSONC: %v\ninput: %q\noutput: %q", fmtErr, data, result)
		}
		if origErr == nil && fmtErr == nil {
			origVal.Standardize()
			origVal.Minimize()
			fmtVal.Standardize()
			fmtVal.Minimize()
			if string(origVal.Pack()) != string(fmtVal.Pack()) {
				t.Fatalf("semantics changed:\n  orig: %s\n  fmt:  %s", origVal.Pack(), fmtVal.Pack())
			}
		}
	})
}

// TestTabsNormalizedToSpacesByDefault locks issue #584 for JSONC: default
// indent style is spaces, so tab-indented input is reformatted with spaces.
func TestTabsNormalizedToSpacesByDefault(t *testing.T) {
	t.Parallel()
	src := []byte("{\n\t\"name\": \"my-application-service\",\n\t\"description\": \"a value long enough to prevent collapsing\"\n}\n")
	got, err := f.Format(src, defaultOpts)
	require.NoError(t, err)
	require.NotContains(t, string(got), "\t", "default format must not preserve tabs")
	require.Contains(t, string(got), "  \"name\"")
}

// TestInlineArrayDepthAware verifies that isInlineArray accounts for
// indentation depth when deciding whether to collapse an array.
func TestInlineArrayDepthAware(t *testing.T) {
	t.Parallel()

	// depth=3: 6 spaces of indent + ~87 chars content = ~93 > 80 → must stay expanded.
	deepSrc := []byte(`{"a":{"b":{"dependsOn":["rust-check-clippy","rust-check-doc","rust-check-fmt","rust-check-napi"]}}}`)
	got, err := f.Format(deepSrc, defaultOpts)
	require.NoError(t, err)
	// Each element must be on its own line.
	require.Contains(t, string(got), "\"rust-check-clippy\",\n", "deep array must stay expanded")
	// No line must exceed 80 chars.
	for _, line := range strings.Split(string(got), "\n") {
		require.LessOrEqual(t, len(line), 80, "line exceeds 80 chars: %q", line)
	}
	// Idempotent.
	got2, err := f.Format(got, defaultOpts)
	require.NoError(t, err)
	require.Equal(t, string(got), string(got2), "deep expanded must be idempotent")

	// depth=1: short array fits even including indent → must collapse.
	shallowSrc := []byte(`{"items":["a","b","c"]}`)
	gotShallow, err := f.Format(shallowSrc, defaultOpts)
	require.NoError(t, err)
	require.Contains(t, string(gotShallow), `["a", "b", "c"]`, "shallow array must collapse")

	// depth=3: very short array still fits even with indent → must collapse.
	deepShortSrc := []byte(`{"a":{"b":{"c":["x","y"]}}}`)
	gotDeepShort, err := f.Format(deepShortSrc, defaultOpts)
	require.NoError(t, err)
	require.Contains(t, string(gotDeepShort), `["x", "y"]`, "deep but short array must collapse")
}

// TestShouldBreakArray verifies that arrays of homogeneous multi-element
// arrays/objects always expand, matching prettier v3.9.6's shouldBreak rule.
func TestShouldBreakArray(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name         string
		input        string
		shouldExpand bool
	}{
		{"arrays_multi_element_expand",
			`[["{", "}"], ["[", "]"], ["(", ")"]]`,
			true},
		{"arrays_single_element_inline",
			`[[1], [2], [3]]`,
			false},
		{"single_outer_element_inline",
			`[[1, 2, 3]]`,
			false},
		{"mixed_types_inline",
			`[[1, 2], "a"]`,
			false},
		{"primitives_inline",
			`[1, 2, 3]`,
			false},
		{"objects_multi_prop_expand",
			`[{"a": 1, "b": 2}, {"c": 3, "d": 4}]`,
			true},
		{"objects_single_prop_inline",
			`[{"a": 1}, {"b": 2}]`,
			false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := f.Format([]byte(tc.input), defaultOpts)
			require.NoError(t, err)
			output := string(got)
			if tc.shouldExpand {
				require.Contains(t, output, "\n  ", "expected expanded (multiline) output")
			} else {
				// Should be single line (plus trailing newline).
				lines := strings.Split(strings.TrimSpace(output), "\n")
				require.Len(t, lines, 1, "expected single-line output, got:\n%s", output)
			}

			// Idempotency.
			got2, err := f.Format(got, defaultOpts)
			require.NoError(t, err)
			require.Equal(t, got, got2, "must be idempotent")

			// Semantic preservation.
			var before, after any
			require.NoError(t, json.Unmarshal([]byte(tc.input), &before))
			std, err := hujson.Standardize(got)
			require.NoError(t, err)
			require.NoError(t, json.Unmarshal(std, &after))
			require.Equal(t, before, after, "formatting must not change parsed value")
		})
	}
}

// TestInlineCommentPreservation verifies that comments in JSONC objects are
// never deleted during formatting. Covers both inline and multiline paths.
func TestInlineCommentPreservation(t *testing.T) {
	t.Parallel()
	opts := defaultOpts

	tests := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "block_comment_after_last_value_inline",
			input: `{"key": "value" /* comment */}`,
			want:  "{ \"key\": \"value\" /* comment */ }\n",
		},
		{
			name:  "block_comment_between_colon_and_value_inline",
			input: `{"key": /* inline */ "value"}`,
			want:  "{ \"key\": /* inline */ \"value\" }\n",
		},
		{
			name:  "line_comment_on_own_line_preserved",
			input: "{\n  // comment\n  \"key\": \"value\"\n}",
			want:  "{\n  // comment\n  \"key\": \"value\",\n}\n",
		},
		{
			name:  "comment_after_value_in_multiline_not_deleted",
			input: "{\n  \"key\": \"value\" /* note */\n}",
			want:  "{\n  \"key\": \"value\",\n/* note */\n}\n",
		},
		{
			name:  "comment_between_colon_and_value_multiline",
			input: "{\n  \"key\": /* note */ \"value\"\n}",
			want:  "{\n  \"key\": /* note */ \"value\",\n}\n",
		},
		{
			name:  "long_comment_forces_expansion",
			input: `{"k": "v" /* this comment is long enough to push the line past 80 characters total width easily */}`,
			want:  "{\n  \"k\": \"v\",\n/* this comment is long enough to push the line past 80 characters total width easily */\n}\n",
		},
		{
			name:  "no_comment_object_stays_inline",
			input: `{"key": "value"}`,
			want:  "{ \"key\": \"value\" }\n",
		},
		{
			name:  "no_comment_object_no_regression",
			input: "{\n  \"a\": 1,\n  \"b\": 2\n}",
			want:  "{\n  \"a\": 1,\n  \"b\": 2,\n}\n",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := f.Format([]byte(tc.input), opts)
			require.NoError(t, err)
			require.Equal(t, tc.want, string(got))

			// Idempotency.
			got2, err := f.Format(got, opts)
			require.NoError(t, err)
			require.Equal(t, string(got), string(got2), "format must be idempotent")
		})
	}
}

// TestLineCommentBeforeValue verifies that a // comment between a colon and a
// value keeps the value on the next line and the surrounding collection
// expanded. Block comments keep their inline behavior.
func TestLineCommentBeforeValue(t *testing.T) {
	t.Parallel()
	opts := defaultOpts

	tests := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "line_comment_before_value",
			input: "{\n  \"editor.tabSize\": // Match the formatter.\n    2,\n  \"editor.insertSpaces\": true\n}\n",
			want:  "{\n  \"editor.tabSize\": // Match the formatter.\n  2,\n  \"editor.insertSpaces\": true,\n}\n",
		},
		{
			name:  "line_comment_before_value_inline_object",
			input: "{\"key\": // comment\n \"value\"}\n",
			want:  "{\n  \"key\": // comment\n  \"value\",\n}\n",
		},
		{
			name:  "line_comment_before_nested_object",
			input: "{\n  \"outer\": // object\n  {\"inner\": 1},\n  \"next\": 2\n}\n",
			want:  "{\n  \"outer\": // object\n  { \"inner\": 1 },\n  \"next\": 2,\n}\n",
		},
		{
			name:  "line_comment_before_nested_array",
			input: "{\n  \"outer\": // array\n  [1, 2],\n  \"next\": 2\n}\n",
			want:  "{\n  \"outer\": // array\n  [1, 2],\n  \"next\": 2,\n}\n",
		},
		{
			name:  "line_comment_before_array_element",
			input: "[\n  1,\n  // second\n  2\n]\n",
			want:  "[\n  1,\n  // second\n  2,\n]\n",
		},
		{
			name:  "line_comment_before_closing_brace",
			input: "{\"key\": \"value\" // note\n}\n",
			want:  "{\n  \"key\": \"value\",\n// note\n}\n",
		},
		{
			name:  "line_comment_before_comma",
			input: "{\n  \"a\": 1 // note\n  ,\n  \"b\": 2\n}\n",
			want:  "{\n  \"a\": 1 // note\n  ,\n  \"b\": 2,\n}\n",
		},
		{
			name:  "block_comment_before_value_stays_inline",
			input: "{\n  \"key\": /* note */ 1,\n}\n",
			want:  "{\n  \"key\": /* note */ 1,\n}\n",
		},
		{
			name:  "block_comment_with_slashes_stays_inline",
			input: "{\"key\": /* http://example.com */ \"value\"}\n",
			want:  "{ \"key\": /* http://example.com */ \"value\" }\n",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := f.Format([]byte(tc.input), opts)
			require.NoError(t, err)
			require.Equal(t, tc.want, string(got))

			_, parseErr := hujson.Parse(got)
			require.NoError(t, parseErr, "formatted output must be valid JSONC")

			got2, err := f.Format(got, opts)
			require.NoError(t, err)
			require.Equal(t, string(got), string(got2), "format must be idempotent")
		})
	}
}

// TestConciseArrayFillFormat verifies the fill layout for all-numeric arrays.
// Matches prettier's isConciselyPrintedArray + printArrayElementsConcisely behavior.
func TestConciseArrayFillFormat(t *testing.T) {
	t.Parallel()

	t.Run("short concise inline", func(t *testing.T) {
		t.Parallel()
		// Short numeric array fits on one line → stays inline.
		src := []byte(`[1, 2, 3, 4, 5]`)
		got, err := f.Format(src, defaultOpts)
		require.NoError(t, err)
		require.Equal(t, "[1, 2, 3, 4, 5]\n", string(got))
	})

	t.Run("long concise fill wrap", func(t *testing.T) {
		t.Parallel()
		// Long numeric array exceeds 80 → fill layout packs per line.
		// JSONC default adds trailing comma on last element.
		src := []byte(`[1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23, 24, 25]`)
		got, err := f.Format(src, defaultOpts)
		require.NoError(t, err)
		want := "[\n  1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22,\n  23, 24, 25,\n]\n"
		require.Equal(t, want, string(got))
	})

	t.Run("blank line preservation forces expand", func(t *testing.T) {
		t.Parallel()
		// Even a short concise array with blank lines must expand.
		// JSONC default adds trailing comma.
		src := []byte("[1, 2, 3,\n\n4, 5, 6, 7]")
		got, err := f.Format(src, defaultOpts)
		require.NoError(t, err)
		want := "[\n  1, 2, 3,\n\n  4, 5, 6, 7,\n]\n"
		require.Equal(t, want, string(got))
	})

	t.Run("nested concise respects depth", func(t *testing.T) {
		t.Parallel()
		// Concise array nested in object: fill width accounts for deeper indent.
		src := []byte(`{"data": [1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23, 24, 25]}`)
		got, err := f.Format(src, defaultOpts)
		require.NoError(t, err)
		// depth=2 (obj indent + arr indent) → 4 chars → 76 available
		require.Contains(t, string(got), "    1, 2, 3, 4,")
		// Verify no line exceeds 80 chars.
		for _, line := range strings.Split(string(got), "\n") {
			require.LessOrEqual(t, len(line), 80, "line exceeds 80: %q", line)
		}
	})

	t.Run("negative numbers are concise", func(t *testing.T) {
		t.Parallel()
		// Signed numbers are included in concise detection.
		src := []byte(`[-1, -2, -3, -4, -5, -6, -7, -8, -9, -10, -11, -12, -13, -14, -15, -16, -17, -18, -19, -20]`)
		got, err := f.Format(src, defaultOpts)
		require.NoError(t, err)
		// Should use fill format (multiple per line), not one-per-line.
		lines := strings.Split(strings.TrimSuffix(string(got), "\n"), "\n")
		require.Less(t, len(lines), 20, "fill format should use fewer lines than one-per-line")
	})

	t.Run("mixed types NOT concise", func(t *testing.T) {
		t.Parallel()
		// Array with strings: NOT concise, uses one-per-line when expanded.
		src := []byte(`[1, "two", 3, "four", 5, "six", 7, "eight", 9, "ten", 11, "twelve", 13, "fourteen"]`)
		got, err := f.Format(src, defaultOpts)
		require.NoError(t, err)
		// Should be one-per-line (not fill).
		require.Contains(t, string(got), "  1,\n  \"two\"")
	})

	t.Run("concise with comment NOT fill", func(t *testing.T) {
		t.Parallel()
		// Comments prevent concise treatment → one-per-line.
		// The comment in AfterExtra of the array goes before closing bracket.
		src := []byte("[1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20 /* comment */]")
		got, err := f.Format(src, defaultOpts)
		require.NoError(t, err)
		// Must be one-per-line (not fill) because of the comment.
		require.Contains(t, string(got), "  1,\n  2,\n")
		// Comment preserved before closing bracket.
		require.Contains(t, string(got), "/* comment */\n]")
	})

	t.Run("fill format is idempotent", func(t *testing.T) {
		t.Parallel()
		src := []byte("[1, 2, 3,\n\n4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23, 24, 25]")
		first, err := f.Format(src, defaultOpts)
		require.NoError(t, err)
		second, err := f.Format(first, defaultOpts)
		require.NoError(t, err)
		require.Equal(t, string(first), string(second), "fill format must be idempotent")
	})

	t.Run("single element concise stays inline", func(t *testing.T) {
		t.Parallel()
		src := []byte(`[42]`)
		got, err := f.Format(src, defaultOpts)
		require.NoError(t, err)
		require.Equal(t, "[42]\n", string(got))
	})
}

// FuzzJSONCFormatter seeds from fixtures and verifies no panics + idempotency.
func FuzzJSONCFormatter(f *testing.F) {
	inputs, _ := filepath.Glob("testdata/*.input.jsonc")
	for _, path := range inputs {
		data, _ := os.ReadFile(path)
		f.Add(data)
	}

	fmter := jsoncfmt.Formatter{}
	opts := jsoncfmt.DefaultOptions()

	f.Fuzz(func(t *testing.T, data []byte) {
		result, err := fmter.Format(data, opts)
		if err != nil {
			return // rejected input
		}

		// Idempotency
		result2, err := fmter.Format(result, opts)
		if err != nil {
			t.Fatalf("second format pass failed: %v\nfirst output: %q", err, result)
		}
		if string(result) != string(result2) {
			t.Fatalf("not idempotent:\ninput:  %q\nfirst:  %q\nsecond: %q", data, result, result2)
		}
	})
}

// TestHujsonCSTCanary verifies that comments survive a format round-trip.
// This is a canary test for hujson CST compatibility — if hujson changes its
// BeforeExtra/AfterExtra representation, this test will fail.
func TestHujsonCSTCanary(t *testing.T) {
	t.Parallel()
	input := `{
  // line comment
  "key": "value", /* block comment */
  "nested": {
    // nested comment
    "inner": true,
  },
}
`
	f := jsoncfmt.Formatter{}
	opts := jsoncfmt.DefaultOptions()
	out, err := f.Format([]byte(input), opts)
	require.NoError(t, err)
	output := string(out)
	require.Contains(t, output, "// line comment", "line comment must survive formatting")
	require.Contains(t, output, "/* block comment */", "block comment must survive formatting")
	require.Contains(t, output, "// nested comment", "nested comment must survive formatting")
}
