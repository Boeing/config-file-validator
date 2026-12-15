package schemastore

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func setupTestBundle(t *testing.T, entries []catalogEntry) string {
	t.Helper()
	dir := t.TempDir()

	catalogDir := filepath.Join(dir, "src", "api", "json")
	require.NoError(t, os.MkdirAll(catalogDir, 0755))

	schemaDir := filepath.Join(dir, "src", "schemas", "json")
	require.NoError(t, os.MkdirAll(schemaDir, 0755))

	cat := catalog{Schemas: entries}
	data, err := json.Marshal(cat)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(catalogDir, "catalog.json"), data, 0600))

	return dir
}

func writeSchema(t *testing.T, bundlePath, filename, content string) string {
	t.Helper()
	p := filepath.Join(bundlePath, "src", "schemas", "json", filename)
	require.NoError(t, os.WriteFile(p, []byte(content), 0600))
	return p
}

func TestOpen(t *testing.T) {
	t.Parallel()
	entries := []catalogEntry{
		{FileMatch: []string{"package.json"}, URL: "https://www.schemastore.org/package.json"},
		{FileMatch: []string{"*.hcl"}, URL: "https://www.schemastore.org/hcl.json"},         // unsupported ext, not extensionless
		{FileMatch: []string{"tsconfig*.json"}, URL: "https://www.schemastore.org/ts.json"}, // supported
	}
	dir := setupTestBundle(t, entries)
	store, err := Open(dir)
	require.NoError(t, err)
	// hcl entry should be filtered out
	require.Len(t, store.entries, 2)
}

func TestOpenMissingCatalog(t *testing.T) {
	t.Parallel()
	_, err := Open(t.TempDir())
	require.Error(t, err)
}

func TestLookupExactMatch(t *testing.T) {
	t.Parallel()
	entries := []catalogEntry{
		{FileMatch: []string{"package.json"}, URL: "https://www.schemastore.org/package.json"},
	}
	dir := setupTestBundle(t, entries)
	writeSchema(t, dir, "package.json", `{"type":"object"}`)

	store, err := Open(dir)
	require.NoError(t, err)

	path, found := store.Resolve("/some/project/package.json")
	require.True(t, found)
	require.Contains(t, path, "package.json")
}

func TestLookupGlobMatch(t *testing.T) {
	t.Parallel()
	entries := []catalogEntry{
		{FileMatch: []string{"**/.github/workflows/*.yml"}, URL: "https://www.schemastore.org/github-workflow.json"},
	}
	dir := setupTestBundle(t, entries)
	writeSchema(t, dir, "github-workflow.json", `{"type":"object"}`)

	store, err := Open(dir)
	require.NoError(t, err)

	path, found := store.Resolve("/repo/.github/workflows/ci.yml")
	require.True(t, found)
	require.Contains(t, path, "github-workflow.json")
}

func TestLookupNoMatch(t *testing.T) {
	t.Parallel()
	entries := []catalogEntry{
		{FileMatch: []string{"package.json"}, URL: "https://www.schemastore.org/package.json"},
	}
	dir := setupTestBundle(t, entries)
	writeSchema(t, dir, "package.json", `{"type":"object"}`)

	store, err := Open(dir)
	require.NoError(t, err)

	_, found := store.Resolve("/some/project/tsconfig.json")
	require.False(t, found)
}

func TestLookupExternalURLSkipped(t *testing.T) {
	t.Parallel()
	entries := []catalogEntry{
		{FileMatch: []string{"foo.json"}, URL: "https://example.com/foo.json"},
	}
	dir := setupTestBundle(t, entries)

	store, err := Open(dir)
	require.NoError(t, err)

	// External URLs are now returned as remote fallback
	path, found := store.Resolve("/project/foo.json")
	require.True(t, found)
	require.Equal(t, "https://example.com/foo.json", path)
}

func TestLookupMissingSchemaFile(t *testing.T) {
	t.Parallel()
	entries := []catalogEntry{
		{FileMatch: []string{"package.json"}, URL: "https://www.schemastore.org/package.json"},
	}
	dir := setupTestBundle(t, entries)
	// Don't write the schema file — remote schemas retain their source URL.

	store, err := Open(dir)
	require.NoError(t, err)

	path, found := store.Resolve("/project/package.json")
	require.True(t, found)
	require.Equal(t, "https://www.schemastore.org/package.json", path)
}

func TestLookupGlobStarJson(t *testing.T) {
	t.Parallel()
	entries := []catalogEntry{
		{FileMatch: []string{"tsconfig*.json"}, URL: "https://www.schemastore.org/tsconfig.json"},
	}
	dir := setupTestBundle(t, entries)
	writeSchema(t, dir, "tsconfig.json", `{"type":"object"}`)

	store, err := Open(dir)
	require.NoError(t, err)

	path, found := store.Resolve("tsconfig.build.json")
	require.True(t, found)
	require.Contains(t, path, "tsconfig.json")
}

func TestOpenEmbedded(t *testing.T) {
	t.Parallel()
	store, err := OpenEmbedded()
	require.NoError(t, err)
	require.NotEmpty(t, store.entries)
	require.Empty(t, store.schemaDir)
}

func TestOpenEmbeddedLookupReturnsRemoteURL(t *testing.T) {
	t.Parallel()
	store, err := OpenEmbedded()
	require.NoError(t, err)

	// package.json is in the SchemaStore catalog
	path, found := store.Resolve("/project/package.json")
	require.True(t, found)
	require.Equal(t, "https://www.schemastore.org/package.json", path)
}

func TestLookupLocalPriorityOverRemote(t *testing.T) {
	t.Parallel()
	entries := []catalogEntry{
		{FileMatch: []string{"package.json"}, URL: "https://www.schemastore.org/package.json"},
	}
	dir := setupTestBundle(t, entries)
	localPath := writeSchema(t, dir, "package.json", `{"type":"object"}`)

	store, err := Open(dir)
	require.NoError(t, err)

	path, found := store.Resolve("/project/package.json")
	require.True(t, found)
	require.Equal(t, localPath, path)
}

func TestResolveRemoteURLWhenCached(t *testing.T) {
	t.Parallel()
	cacheDir := t.TempDir()

	store := &Store{
		entries: []catalogEntry{
			{FileMatch: []string{"config.json"}, URL: "https://example.com/schemas/config.json"},
		},
		cacheDir: cacheDir,
		cacheTTL: defaultCacheTTL,
	}

	// Pre-populate cache
	cachedPath := filepath.Join(cacheDir, "example.com", "schemas", "config.json")
	require.NoError(t, os.MkdirAll(filepath.Dir(cachedPath), 0755))
	require.NoError(t, os.WriteFile(cachedPath, []byte(`{"type":"object"}`), 0600))

	path, found := store.Resolve("/project/config.json")
	require.True(t, found)
	require.Equal(t, "https://example.com/schemas/config.json", path)
}

func TestLoadExpiredCacheFetchesRemote(t *testing.T) {
	t.Parallel()

	requestCount := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requestCount++
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	cacheDir := t.TempDir()

	store := &Store{
		cacheDir: cacheDir,
		cacheTTL: defaultCacheTTL,
		client:   srv.Client(),
	}

	// Pre-populate cache with old mtime
	cachedPath, err := store.cachePathForURL(srv.URL + "/nonexistent.json")
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Dir(cachedPath), 0755))
	require.NoError(t, os.WriteFile(cachedPath, []byte(`{"type":"object"}`), 0600))
	oldTime := time.Now().Add(-48 * time.Hour)
	require.NoError(t, os.Chtimes(cachedPath, oldTime, oldTime))

	// Expired cache entries are fetched again instead of being served.
	_, err = store.LoadBytes(srv.URL + "/nonexistent.json")
	require.ErrorContains(t, err, "HTTP 500")
	require.Equal(t, 1, requestCount)
}

func TestLoadWithoutCacheDir(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"type":"object"}`))
	}))
	defer srv.Close()

	store := &Store{
		cacheDir: "",
		cacheTTL: defaultCacheTTL,
		client:   srv.Client(),
	}

	data, err := store.LoadBytes(srv.URL + "/schema.json")
	require.NoError(t, err)
	require.JSONEq(t, `{"type":"object"}`, string(data))
}

func TestLoadFetchesAndCaches(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"type":"object"}`))
	}))
	defer srv.Close()

	cacheDir := t.TempDir()
	store := &Store{
		cacheDir: cacheDir,
		cacheTTL: defaultCacheTTL,
		client:   srv.Client(),
	}

	schemaURL := srv.URL + "/schema.json"
	data, err := store.LoadBytes(schemaURL)
	require.NoError(t, err)
	require.JSONEq(t, `{"type":"object"}`, string(data))

	cachedPath, ok := store.lookupCache(schemaURL)
	require.True(t, ok)
	cachedData, err := os.ReadFile(cachedPath)
	require.NoError(t, err)
	require.JSONEq(t, string(data), string(cachedData))
}

func TestCachePathForURLKeepsQueryStringsSeparate(t *testing.T) {
	t.Parallel()
	store := &Store{cacheDir: t.TempDir()}

	plain, err := store.cachePathForURL("https://example.com/schema.json")
	require.NoError(t, err)
	first, err := store.cachePathForURL("https://example.com/schema.json?t=1")
	require.NoError(t, err)
	second, err := store.cachePathForURL("https://example.com/schema.json?t=2")
	require.NoError(t, err)

	require.NotEqual(t, plain, first)
	require.NotEqual(t, plain, second)
	require.NotEqual(t, first, second)
	require.Equal(t, filepath.Join(store.cacheDir, "example.com"), filepath.Dir(first))
}

func TestLoadUsesDistinctCacheEntriesForDifferentQueryStrings(t *testing.T) {
	t.Parallel()
	requestCount := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestCount++
		w.WriteHeader(http.StatusOK)
		if r.URL.RawQuery == "v=1" {
			_, _ = w.Write([]byte(`{"type":"object","title":"v1"}`))
			return
		}
		_, _ = w.Write([]byte(`{"type":"object","title":"v2"}`))
	}))
	defer srv.Close()

	store := &Store{
		cacheDir: t.TempDir(),
		cacheTTL: defaultCacheTTL,
		client:   srv.Client(),
	}

	first, err := store.Load(srv.URL + "/schema.json?v=1")
	require.NoError(t, err)
	second, err := store.Load(srv.URL + "/schema.json?v=2")
	require.NoError(t, err)
	require.NotEqual(t, first, second)
	require.Equal(t, 2, requestCount)

	// Each query string keeps its own cached content on subsequent loads.
	firstAgain, err := store.Load(srv.URL + "/schema.json?v=1")
	require.NoError(t, err)
	require.Equal(t, first, firstAgain)
	require.Equal(t, 2, requestCount)
}

func TestLoadNotFound(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	cacheDir := t.TempDir()
	store := &Store{
		cacheDir: cacheDir,
		cacheTTL: defaultCacheTTL,
		client:   srv.Client(),
	}

	_, err := store.LoadBytes(srv.URL + "/missing.json")
	require.ErrorContains(t, err, "HTTP 404")
}

func TestLoadServerError(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	cacheDir := t.TempDir()
	store := &Store{
		cacheDir: cacheDir,
		cacheTTL: defaultCacheTTL,
		client:   srv.Client(),
	}

	_, err := store.LoadBytes(srv.URL + "/error.json")
	require.ErrorContains(t, err, "HTTP 500")
}

func TestLoadNetworkError(t *testing.T) {
	t.Parallel()
	cacheDir := t.TempDir()
	store := &Store{
		cacheDir: cacheDir,
		cacheTTL: defaultCacheTTL,
		client:   &http.Client{},
	}

	_, err := store.LoadBytes("http://127.0.0.1:1/unreachable.json") // DevSkim: ignore DS162092 - test server address, not debug code
	require.Error(t, err)
}

func TestLoadFetchesOnceThenHitsCache(t *testing.T) {
	t.Parallel()
	callCount := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		callCount++
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"type":"object"}`))
	}))
	defer srv.Close()

	cacheDir := t.TempDir()
	store := &Store{
		cacheDir: cacheDir,
		cacheTTL: defaultCacheTTL,
		client:   srv.Client(),
	}

	schemaURL := srv.URL + "/schema.json"

	// First call fetches and caches.
	data1, err := store.LoadBytes(schemaURL)
	require.NoError(t, err)
	require.Equal(t, 1, callCount)

	// Second call hits cache
	data2, err := store.LoadBytes(schemaURL)
	require.NoError(t, err)
	require.Equal(t, 1, callCount) // no additional fetch
	require.Equal(t, data1, data2)
}

func TestLoadWithUnwritableCacheDir(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"type":"object"}`))
	}))
	defer srv.Close()

	// Use a regular file as cacheDir so directory creation fails reliably across all OSes.
	cacheFile := filepath.Join(t.TempDir(), "not-a-dir")
	require.NoError(t, os.WriteFile(cacheFile, []byte("x"), 0600))

	store := &Store{
		entries: []catalogEntry{
			{FileMatch: []string{"config.json"}, URL: srv.URL + "/schema.json"},
		},
		cacheDir: cacheFile,
		cacheTTL: defaultCacheTTL,
		client:   srv.Client(),
	}

	// Cache write failure does not prevent loading a remote schema.
	schema, err := store.Load(srv.URL + "/schema.json")
	require.NoError(t, err)
	require.NotNil(t, schema)
}

func TestOpenKeepsExtensionlessFileMatch(t *testing.T) {
	t.Parallel()
	entries := []catalogEntry{
		{FileMatch: []string{".babelrc"}, URL: "https://www.schemastore.org/babelrc.json"},
		{FileMatch: []string{"Pipfile"}, URL: "https://example.com/pipfile.json"},
		{FileMatch: []string{".clangd"}, URL: "https://www.schemastore.org/clangd.json"},
		{FileMatch: []string{"*.css"}, URL: "https://example.com/css.json"}, // unsupported, not extensionless
	}
	dir := setupTestBundle(t, entries)
	store, err := Open(dir)
	require.NoError(t, err)
	// .babelrc, Pipfile, .clangd should be kept; *.css should be filtered
	require.Len(t, store.entries, 3)
}

func TestResolveExtensionlessFile(t *testing.T) {
	t.Parallel()
	entries := []catalogEntry{
		{FileMatch: []string{".babelrc"}, URL: "https://www.schemastore.org/babelrc.json"},
	}
	dir := setupTestBundle(t, entries)
	writeSchema(t, dir, "babelrc.json", `{"type":"object"}`)

	store, err := Open(dir)
	require.NoError(t, err)

	path, found := store.Resolve("/project/.babelrc")
	require.True(t, found)
	require.Contains(t, path, "babelrc.json")
}

func TestResolveExtensionlessDotfileNoMatch(t *testing.T) {
	t.Parallel()
	entries := []catalogEntry{
		{FileMatch: []string{".babelrc"}, URL: "https://www.schemastore.org/babelrc.json"},
	}
	dir := setupTestBundle(t, entries)

	store, err := Open(dir)
	require.NoError(t, err)

	// Different dotfile should not match
	_, found := store.Resolve("/project/.eslintrc")
	require.False(t, found)
}

func TestDefaultCacheDirXDG(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", "/custom/cache")
	dir, err := defaultCacheDir()
	require.NoError(t, err)
	require.Equal(t, filepath.Join("/custom/cache", "cfv", "schemas"), dir)
}

func TestDefaultCacheDirFallbackToHome(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", "")
	dir, err := defaultCacheDir()
	require.NoError(t, err)
	require.Contains(t, dir, filepath.Join(".cache", "cfv", "schemas"))
}

func TestLoadNilClient(t *testing.T) {
	t.Parallel()
	store := &Store{
		cacheDir: t.TempDir(),
		cacheTTL: defaultCacheTTL,
		// client intentionally nil — tests the defensive guard
	}

	_, err := store.LoadBytes("https://example.com/schema.json")
	require.ErrorContains(t, err, "no HTTP client configured")
}
