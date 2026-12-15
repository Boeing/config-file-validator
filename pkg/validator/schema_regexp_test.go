package validator

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Boeing/config-file-validator/v3/pkg/tools"
)

func writeSchema(t *testing.T, schema string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "schema.json")
	require.NoError(t, os.WriteFile(path, []byte(schema), 0o600))
	return tools.FileURL(path)
}

func Test_JSONSchemaValidateECMA262Patterns(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		schema  string
		doc     string
		valid   bool
		errPart string
	}{
		{
			name:   "negative lookahead in pattern accepts matching value",
			schema: `{"type":"string","pattern":"^(?![0-9]+$)[^.][\\s\\S]*$"}`,
			doc:    `"abc"`,
			valid:  true,
		},
		{
			name:    "negative lookahead in pattern rejects non-matching value",
			schema:  `{"type":"string","pattern":"^(?![0-9]+$)[^.][\\s\\S]*$"}`,
			doc:     `"123"`,
			valid:   false,
			errPart: "does not match pattern",
		},
		{
			name:   "lookahead in patternProperties accepts matching key",
			schema: `{"type":"object","patternProperties":{"^(?![0-9]+$)[a-z]+$":{"type":"string"}},"additionalProperties":false}`,
			doc:    `{"name":"x"}`,
			valid:  true,
		},
		{
			name:    "lookahead in patternProperties still constrains the value",
			schema:  `{"type":"object","patternProperties":{"^(?![0-9]+$)[a-z]+$":{"type":"string"}},"additionalProperties":false}`,
			doc:     `{"name":1}`,
			valid:   false,
			errPart: "got number, want string",
		},
		{
			name:   "positive lookahead",
			schema: `{"type":"string","pattern":"^(?=.*\\d)[a-z0-9]+$"}`,
			doc:    `"abc1"`,
			valid:  true,
		},
		{
			name:    "pattern RE2 accepts keeps working",
			schema:  `{"type":"string","pattern":"^[a-z]+$"}`,
			doc:     `"ABC"`,
			valid:   false,
			errPart: "does not match pattern",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			valid, err := JSONSchemaValidate(writeSchema(t, tc.schema), []byte(tc.doc))
			require.Equal(t, tc.valid, valid)
			if tc.valid {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			require.Contains(t, err.Error(), tc.errPart)
		})
	}
}

func Test_JSONSchemaValidateInvalidPatternStillRejected(t *testing.T) {
	t.Parallel()

	valid, err := JSONSchemaValidate(writeSchema(t, `{"type":"string","pattern":"^(unclosed"}`), []byte(`"x"`))
	require.False(t, valid)
	require.Error(t, err)
	require.Contains(t, err.Error(), "not valid regex")
}

func Test_JSONSchemaValidateECMA262PatternTimeoutIsError(t *testing.T) {
	// Not parallel: it changes the package-level match timeout.
	old := ecmaMatchTimeout
	ecmaMatchTimeout = 20 * time.Millisecond
	t.Cleanup(func() { ecmaMatchTimeout = old })

	// The lookahead makes RE2 reject the pattern; the nested quantifier
	// backtracks catastrophically on this input.
	schema := writeSchema(t, `{"type":"string","pattern":"^(?!x)(a+)+$"}`)
	doc := `"` + strings.Repeat("a", 64) + `b"`

	valid, err := JSONSchemaValidate(schema, []byte(doc))
	require.False(t, valid)
	require.Error(t, err)
	require.Contains(t, err.Error(), "timed out")
}

func Test_JSONSchemaValidateECMA262PatternStopsAfterFirstTimeout(t *testing.T) {
	// Not parallel: it changes the package-level match timeout.
	old := ecmaMatchTimeout
	ecmaMatchTimeout = 200 * time.Millisecond
	t.Cleanup(func() { ecmaMatchTimeout = old })

	// patternProperties runs the pattern on every property name. Without the
	// short-circuit these 30 names would take at least 30 timeouts (6s).
	schema := writeSchema(t, `{"type":"object","patternProperties":{"^(?!x)(a+)+$":{"type":"string"}}}`)
	props := make([]string, 0, 30)
	for i := 0; i < 30; i++ {
		props = append(props, `"`+strings.Repeat("a", 64)+strconv.Itoa(i)+`b":1`)
	}
	doc := "{" + strings.Join(props, ",") + "}"

	start := time.Now()
	valid, err := JSONSchemaValidate(schema, []byte(doc))
	require.False(t, valid)
	require.Error(t, err)
	require.Contains(t, err.Error(), "timed out")
	require.Less(t, time.Since(start), 3*time.Second)
}
