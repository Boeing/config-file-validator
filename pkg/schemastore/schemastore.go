package schemastore

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/bmatcuk/doublestar/v4"
	jsonschema "github.com/santhosh-tekuri/jsonschema/v6"
)

const defaultCacheTTL = 24 * time.Hour
const fetchTimeout = 30 * time.Second

//go:embed catalog.json
var embeddedCatalog []byte

var supportedExts = map[string]struct{}{
	"json": {},
	"yaml": {},
	"yml":  {},
	"toml": {},
	"toon": {},
}

type catalogEntry struct {
	FileMatch []string `json:"fileMatch"`
	URL       string   `json:"url"`
}

type catalog struct {
	Schemas []catalogEntry `json:"schemas"`
}

// Store holds a parsed SchemaStore catalog and resolves file paths to schema locations.
// When backed by a local clone, schemas resolve to local files first.
// Otherwise, schemas are loaded from the cache or fetched remotely and cached locally.
type Store struct {
	entries   []catalogEntry
	basePath  string
	schemaDir string
	cacheDir  string
	cacheTTL  time.Duration
	client    *http.Client
}

var _ jsonschema.URLLoader = (*Store)(nil)

// Open reads the SchemaStore catalog from bundlePath and returns a Store.
// The bundlePath should be the root of a SchemaStore clone or download
// containing src/api/json/catalog.json and src/schemas/json/*.json.
func Open(bundlePath string) (*Store, error) {
	catalogPath := filepath.Join(bundlePath, "src", "api", "json", "catalog.json")
	data, err := os.ReadFile(catalogPath)
	if err != nil {
		return nil, fmt.Errorf("reading schemastore catalog: %w", err)
	}

	return newStore(data, bundlePath)
}

// OpenEmbedded creates a Store from the embedded SchemaStore catalog.
// Schemas resolve to remote URLs since no local clone is available.
func OpenEmbedded() (*Store, error) {
	return newStore(embeddedCatalog, "")
}

func newStore(data []byte, bundlePath string) (*Store, error) {
	var cat catalog
	if err := json.Unmarshal(data, &cat); err != nil {
		return nil, fmt.Errorf("parsing schemastore catalog: %w", err)
	}

	filtered := make([]catalogEntry, 0, len(cat.Schemas))
	for _, entry := range cat.Schemas {
		if hasSupported(entry.FileMatch) {
			filtered = append(filtered, entry)
		}
	}

	s := &Store{
		entries:  filtered,
		cacheTTL: defaultCacheTTL,
		client:   &http.Client{},
	}
	if bundlePath != "" {
		s.basePath = bundlePath
		s.schemaDir = filepath.Join(bundlePath, "src", "schemas", "json")
	}

	cacheDir, err := defaultCacheDir()
	if err == nil {
		s.cacheDir = cacheDir
	}

	return s, nil
}

// Resolve matches a file path against the catalog and returns a schema location.
// Resolution order: local clone → remote URL.
// Remote schemas are fetched and cached by Load, retaining their source URL.
func (s *Store) Resolve(filePath string) (string, bool) {
	name := filepath.Base(filePath)
	for _, entry := range s.entries {
		for _, pattern := range entry.FileMatch {
			matched, err := matchPattern(pattern, filePath, name)
			if err != nil || !matched {
				continue
			}
			// Try local clone first
			if s.schemaDir != "" {
				if localPath := s.resolveLocal(entry.URL); localPath != "" {
					if _, err := os.Stat(localPath); err == nil {
						return localPath, true
					}
				}
			}
			if entry.URL == "" {
				continue
			}
			return entry.URL, true
		}
	}
	return "", false
}

// Load loads a remote schema through the cache and parses it for the JSON Schema compiler.
func (s *Store) Load(schemaURL string) (any, error) {
	_, schema, err := s.loadSchema(schemaURL)
	return schema, err
}

// LoadBytes loads a schema from a local path or remote URL and returns its JSON bytes.
func (s *Store) LoadBytes(schemaLocation string) ([]byte, error) {
	if !strings.HasPrefix(schemaLocation, "http://") && !strings.HasPrefix(schemaLocation, "https://") {
		return os.ReadFile(schemaLocation)
	}
	data, _, err := s.loadSchema(schemaLocation)
	return data, err
}

func (s *Store) loadSchema(schemaURL string) ([]byte, any, error) {
	if data, schema, ok := s.loadFromCache(schemaURL); ok {
		return data, schema, nil
	}

	data, err := s.fetch(schemaURL)
	if err != nil {
		return nil, nil, err
	}
	schema, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
	if err != nil {
		return nil, nil, fmt.Errorf("parsing schema %q: %w", schemaURL, err)
	}
	s.cacheSchema(schemaURL, data) //nolint:errcheck,revive // cache writes are best-effort
	return data, schema, nil
}

func (s *Store) loadFromCache(schemaURL string) ([]byte, any, bool) {
	cachedPath, ok := s.lookupCache(schemaURL)
	if !ok {
		return nil, nil, false
	}

	data, err := os.ReadFile(cachedPath)
	if err != nil {
		return nil, nil, false
	}

	schema, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
	if err != nil {
		return nil, nil, false
	}
	return data, schema, true
}

func (s *Store) resolveLocal(schemaURL string) string {
	const host = "www.schemastore.org"
	if !strings.Contains(schemaURL, host) {
		return ""
	}
	// URL format: https://www.schemastore.org/foo.json -> src/schemas/json/foo.json
	idx := strings.LastIndex(schemaURL, "/")
	if idx < 0 {
		return ""
	}
	filename := schemaURL[idx+1:]
	return filepath.Join(s.schemaDir, filename)
}

func matchPattern(pattern, filePath, baseName string) (bool, error) {
	// Patterns like "package.json" (no glob) match against the base name
	if !strings.ContainsAny(pattern, "*?[") {
		if pattern == baseName {
			return true, nil
		}
		return false, nil
	}
	// Glob patterns match against the full path
	return doublestar.PathMatch(pattern, filePath)
}

func defaultCacheDir() (string, error) {
	if xdg := os.Getenv("XDG_CACHE_HOME"); xdg != "" {
		return filepath.Join(xdg, "cfv", "schemas"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".cache", "cfv", "schemas"), nil
}

// cachePathForURL converts a schema URL to a local cache file path.
// e.g. https://www.schemastore.org/package.json → <cacheDir>/www.schemastore.org/package.json
func (s *Store) cachePathForURL(schemaURL string) (string, error) {
	if s.cacheDir == "" {
		return "", errors.New("no cache directory")
	}
	parsed, err := url.Parse(schemaURL)
	if err != nil {
		return "", err
	}
	if (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", fmt.Errorf("unsupported schema URL %q", schemaURL)
	}

	host := parsed.Host
	if !filepath.IsLocal(host) {
		// Hash host strings that cannot be part of a filepath, such as host:port on Windows.
		hash := sha256.Sum256([]byte(host))
		host = hex.EncodeToString(hash[:])
	}
	relativePath := strings.TrimLeft(parsed.Path, "/")
	if !filepath.IsLocal(filepath.FromSlash(relativePath)) {
		return "", fmt.Errorf("schema URL path escapes cache directory: %q", schemaURL)
	}
	if parsed.RawQuery != "" {
		// Different query strings can return different schema content, so keep
		// them in separate cache entries rather than colliding on the path alone.
		sum := sha256.Sum256([]byte(parsed.RawQuery))
		if relativePath == "" {
			relativePath = "__root__"
		}
		relativePath += "." + hex.EncodeToString(sum[:8])
	}
	return filepath.Join(s.cacheDir, host, filepath.FromSlash(relativePath)), nil
}

func (s *Store) lookupCache(schemaURL string) (string, bool) {
	cachePath, err := s.cachePathForURL(schemaURL)
	if err != nil {
		return "", false
	}
	info, err := os.Stat(cachePath)
	if err != nil {
		return "", false
	}
	if time.Since(info.ModTime()) > s.cacheTTL {
		return "", false
	}
	return cachePath, true
}

func (s *Store) fetch(schemaURL string) ([]byte, error) {
	if s.client == nil {
		return nil, errors.New("no HTTP client configured")
	}

	ctx, cancel := context.WithTimeout(context.Background(), fetchTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, schemaURL, nil)
	if err != nil {
		return nil, fmt.Errorf("fetching schema: %w", err)
	}

	resp, err := s.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetching schema: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetching schema: HTTP %d", resp.StatusCode)
	}

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("reading schema response: %w", err)
	}
	return data, nil
}

func (s *Store) cacheSchema(schemaURL string, data []byte) error {
	cachePath, err := s.cachePathForURL(schemaURL)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(cachePath), 0755); err != nil {
		return fmt.Errorf("creating cache directory: %w", err)
	}
	if err := os.WriteFile(cachePath, data, 0600); err != nil {
		return fmt.Errorf("writing cache file: %w", err)
	}
	return nil
}

func hasSupported(fileMatch []string) bool {
	for _, fm := range fileMatch {
		base := fm
		if idx := strings.LastIndex(fm, "/"); idx >= 0 {
			base = fm[idx+1:]
		}
		ext := ""
		if idx := strings.LastIndex(base, "."); idx >= 0 {
			ext = base[idx+1:]
		}
		if _, ok := supportedExts[ext]; ok {
			return true
		}
		// Keep entries for extensionless files (e.g. ".babelrc", "Pipfile").
		// These are exact filename matches that SchemaStore explicitly provides
		// schemas for. An extensionless file is one with no extension after
		// stripping a leading dot (dotfiles like ".babelrc" have no extension).
		if ext == "" || ext == base || "."+ext == base {
			return true
		}
	}
	return false
}
