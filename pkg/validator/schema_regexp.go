package validator

import (
	"fmt"
	"regexp"
	"sync"
	"time"

	"github.com/dlclark/regexp2"
	jsonschema "github.com/santhosh-tekuri/jsonschema/v6"
)

// ecmaMatchTimeout bounds a single match by the ECMA-262 fallback engine,
// which can backtrack. It is a variable so tests can shorten it.
var ecmaMatchTimeout = 100 * time.Millisecond

// regexpEngine compiles the patterns of a JSON Schema. JSON Schema defines
// them as ECMA-262 regular expressions, but Go's regexp (RE2) rejects some
// valid ones, such as lookahead. A pattern is compiled with RE2 first, so
// schemas that compile today keep the same engine and results. Only when RE2
// cannot compile it is it compiled with regexp2 in ECMAScript mode.
type regexpEngine struct {
	mu      sync.Mutex
	timeout error
}

// compile implements jsonschema.RegexpEngine.
func (e *regexpEngine) compile(pattern string) (jsonschema.Regexp, error) {
	re, err := regexp.Compile(pattern)
	if err == nil {
		return re, nil
	}
	re2, err2 := regexp2.Compile(pattern, regexp2.ECMAScript|regexp2.Unicode)
	if err2 != nil {
		// Report the RE2 error, which is what callers saw before the fallback.
		return nil, err
	}
	re2.MatchTimeout = ecmaMatchTimeout
	return &ecmaRegexp{re: re2, engine: e}, nil
}

// timeoutErr returns the first match timeout seen, or nil.
func (e *regexpEngine) timeoutErr() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.timeout
}

func (e *regexpEngine) recordTimeout(pattern string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.timeout == nil {
		e.timeout = fmt.Errorf("schema validation error: matching pattern %q timed out after %s", pattern, ecmaMatchTimeout)
	}
}

// ecmaRegexp adapts a regexp2 expression to jsonschema.Regexp.
type ecmaRegexp struct {
	re     *regexp2.Regexp
	engine *regexpEngine
}

// MatchString reports whether s matches. jsonschema.Regexp cannot return an
// error, so a timeout is recorded on the engine and validateJSONSchema turns
// it into an error. Treating it as a plain non-match could let a document
// bypass a patternProperties constraint.
//
// After the first timeout the validation is going to fail anyway, so later
// calls return at once: patternProperties runs a pattern on every property
// name, and each one could otherwise take the full timeout again.
func (r *ecmaRegexp) MatchString(s string) bool {
	if r.engine.timeoutErr() != nil {
		return false
	}
	matched, err := r.re.MatchString(s)
	if err != nil {
		r.engine.recordTimeout(r.re.String())
		return false
	}
	return matched
}

func (r *ecmaRegexp) String() string {
	return r.re.String()
}
