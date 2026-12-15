package validator

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	jsonschema "github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/Boeing/config-file-validator/v3/pkg/tools"
)

// SourcePosition holds a 1-based line and column in the original source file.
type SourcePosition struct {
	Line   int
	Column int
}

// JSONSchemaURLLoader loads a JSON schema resource from an absolute URL.
type JSONSchemaURLLoader interface {
	Load(schemaURL string) (any, error)
}

// JSONSchemaValidate validates docJSON against the schema at schemaURL.
func JSONSchemaValidate(schemaURL string, docJSON []byte) (bool, error) {
	return validateJSONSchema(schemaURL, docJSON, nil, nil)
}

// JSONSchemaValidateWithLoader validates docJSON using loader for HTTP and HTTPS schemas.
func JSONSchemaValidateWithLoader(schemaURL string, docJSON []byte, loader JSONSchemaURLLoader) (bool, error) {
	return validateJSONSchema(schemaURL, docJSON, nil, loader)
}

// JSONSchemaValidateWithPositions validates docJSON against schemaURL and
// annotates errors with source positions from posMap. The map keys are
// context strings like "(root).name".
func JSONSchemaValidateWithPositions(schemaURL string, docJSON []byte, posMap map[string]SourcePosition) (bool, error) {
	return validateJSONSchema(schemaURL, docJSON, posMap, nil)
}

// schemaHTTPTimeout is the timeout for fetching remote schemas over HTTP.
const schemaHTTPTimeout = 10 * time.Second

func validateJSONSchema(schemaURL string, docJSON []byte, posMap map[string]SourcePosition, loader JSONSchemaURLLoader) (bool, error) {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(docJSON))
	if err != nil {
		return false, fmt.Errorf("schema validation error: %w", err)
	}

	c := jsonschema.NewCompiler()
	c.DefaultDraft(jsonschema.Draft7)
	c.AssertFormat()
	engine := &regexpEngine{}
	c.UseRegexpEngine(engine.compile)
	httpLoader := loader
	if httpLoader == nil {
		httpLoader = &schemaHTTPLoader{client: &http.Client{Timeout: schemaHTTPTimeout}}
	}
	dispatchLoader := &schemeLoader{loaders: map[string]jsonschema.URLLoader{
		"file":  jsonschema.FileLoader{},
		"http":  httpLoader,
		"https": httpLoader,
	}}
	c.UseLoader(dispatchLoader)

	sch, err := c.Compile(schemaURL)
	if err != nil {
		// The compiler wraps loader errors as text, so the loader keeps the first one.
		if dispatchLoader.unsupported != nil {
			return false, dispatchLoader.unsupported
		}
		return false, fmt.Errorf("schema validation error: %w", err)
	}

	err = sch.Validate(doc)
	if terr := engine.timeoutErr(); terr != nil {
		return false, terr
	}
	if err == nil {
		return true, nil
	}

	var verr *jsonschema.ValidationError
	if !errors.As(err, &verr) {
		return false, fmt.Errorf("schema validation error: %w", err)
	}

	basic := verr.BasicOutput()
	var errs []string
	var positions []SchemaErrorPosition
	for _, unit := range basic.Errors {
		if unit.Error == nil {
			continue
		}
		errs = append(errs, instanceLocationToContext(unit.InstanceLocation)+": "+unit.Error.String())
		var pos SchemaErrorPosition
		if posMap != nil {
			key := instanceLocationToContext(unit.InstanceLocation)
			if sp, found := posMap[key]; found {
				pos = SchemaErrorPosition(sp)
			}
		}
		positions = append(positions, pos)
	}
	if len(errs) == 0 {
		return false, fmt.Errorf("schema validation error: %w", err)
	}
	return false, &SchemaErrors{Prefix: "schema validation failed: ", Items: errs, Positions: positions}
}

// instanceLocationToContext converts a JSON pointer instance location string
// (e.g. "/servers/0/port") to the position map key format "(root).servers.0.port"
// used by buildYAMLPositionMap in yaml.go.
func instanceLocationToContext(loc string) string {
	if loc == "" {
		return "(root)"
	}
	return "(root)." + strings.ReplaceAll(strings.TrimPrefix(loc, "/"), "/", ".")
}

// schemaHTTPLoader implements jsonschema.URLLoader for HTTP/HTTPS schema URLs.
type schemaHTTPLoader struct {
	client *http.Client
}

func (l *schemaHTTPLoader) Load(schemaURL string) (any, error) {
	resp, err := l.client.Get(schemaURL) //nolint:noctx // jsonschema URLLoader interface does not accept context
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	return jsonschema.UnmarshalJSON(bytes.NewReader(body))
}

// unsupportedSchemeError reports a schema reference whose URL scheme has no
// loader, such as vscode://schemas/settings/machine, which only exists inside
// Visual Studio Code.
type unsupportedSchemeError struct {
	scheme string
	url    string
}

func (e *unsupportedSchemeError) Error() string {
	return fmt.Sprintf(
		"schema validation failed: schema references unsupported URL scheme %q at %q. "+
			"Use an alternative schema with --schema-map or exclude this file.",
		e.scheme, e.url,
	)
}

// schemeLoader dispatches to a loader by URL scheme like
// jsonschema.SchemeURLLoader, but remembers a scheme without a loader so that
// the error can name the scheme and the URL.
type schemeLoader struct {
	loaders     map[string]jsonschema.URLLoader
	unsupported *unsupportedSchemeError
}

func (l *schemeLoader) Load(schemaURL string) (any, error) {
	u, err := url.Parse(schemaURL)
	if err != nil {
		return nil, err
	}
	loader, ok := l.loaders[u.Scheme]
	if !ok {
		err := &unsupportedSchemeError{scheme: u.Scheme, url: schemaURL}
		if l.unsupported == nil {
			l.unsupported = err
		}
		return nil, err
	}
	return loader.Load(schemaURL)
}

func resolveSchemaURL(schemaURL, filePath string) string {
	if filepath.IsAbs(schemaURL) {
		return tools.FileURL(schemaURL)
	}

	parsed, err := url.Parse(schemaURL)
	if err == nil && parsed.Scheme != "" {
		return schemaURL
	}

	dir := filepath.Dir(filePath)
	absSchema, err := filepath.Abs(filepath.Join(dir, schemaURL))
	if err != nil {
		return schemaURL
	}
	return tools.FileURL(absSchema)
}
