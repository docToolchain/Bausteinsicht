package workspace

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/docToolchain/Bausteinsicht/internal/model"
)

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLoadConfigAndSaveConfigErrors(t *testing.T) {
	dir := t.TempDir()
	if _, err := LoadConfig(filepath.Join(dir, "missing.json")); err == nil || !strings.Contains(err.Error(), "reading config") {
		t.Errorf("a missing file: %v", err)
	}
	bad := filepath.Join(dir, "bad.json")
	writeTestFile(t, bad, "{not json")
	if _, err := LoadConfig(bad); err == nil || !strings.Contains(err.Error(), "parsing config") {
		t.Errorf("invalid JSON: %v", err)
	}
	if err := SaveConfig(&Config{}, filepath.Join(dir, "no", "such", "dir", "w.json")); err == nil || !strings.Contains(err.Error(), "writing config") {
		t.Errorf("SaveConfig below a missing directory: %v", err)
	}
	good := filepath.Join(dir, "good.json")
	if err := SaveConfig(&Config{Workspace: WorkspaceMetadata{Name: "W"}}, good); err != nil {
		t.Fatal(err)
	}
	if cfg, err := LoadConfig(good); err != nil || cfg.Workspace.Name != "W" {
		t.Errorf("round trip: %v %v", cfg, err)
	}
}

func TestLoadModelsErrors(t *testing.T) {
	dir := t.TempDir()
	// A model that cannot be loaded, and a selection that cannot be applied.
	writeTestFile(t, filepath.Join(dir, "broken.jsonc"), "{not json")
	writeTestFile(t, filepath.Join(dir, "ok.jsonc"), remoteModel)
	cfg := &Config{Models: []ModelRef{{ID: "broken", Path: "broken.jsonc"}}}
	if _, err := LoadModels(cfg, dir); err == nil || !strings.Contains(err.Error(), "loading model broken") {
		t.Errorf("a broken model: %v", err)
	}
	cfg = &Config{Models: []ModelRef{{ID: "ok", Path: "ok.jsonc", Elements: []string{"ghost"}}}}
	if _, err := LoadModels(cfg, dir); err == nil || !strings.Contains(err.Error(), "model ok") {
		t.Errorf("a selection of an element that is not there: %v", err)
	}
	// A lock file that cannot be read stops the load of a remote model.
	writeTestFile(t, filepath.Join(dir, LockFileName), "{not json")
	cfg = remoteConfig("models.example.com")
	if _, err := LoadModels(cfg, dir); err == nil || !strings.Contains(err.Error(), "lock file") {
		t.Errorf("a broken lock file: %v", err)
	}
}

func TestResolveModelFile(t *testing.T) {
	dir := t.TempDir()
	abs := filepath.Join(dir, "abs.jsonc")
	if got, err := resolveModelFile(ModelRef{ID: "a", Path: abs}, "/elsewhere", &Lock{}); err != nil || got != abs {
		t.Errorf("an absolute path stays: %q %v", got, err)
	}
	// The cache of a remote model is a directory instead of a file.
	lock := &Lock{Sources: map[string]LockEntry{"r": {URL: "https://models.example.com/r.jsonc", SHA256: "x"}}}
	if err := os.MkdirAll(CachePath(dir, "r"), 0o755); err != nil {
		t.Fatal(err)
	}
	ref := ModelRef{ID: "r", Source: "https://models.example.com/r.jsonc"}
	if _, err := resolveModelFile(ref, dir, lock); err == nil || !strings.Contains(err.Error(), "reading cache") {
		t.Errorf("a cache that cannot be read: %v", err)
	}
}

func TestLockWritingAndFileErrors(t *testing.T) {
	dir := t.TempDir()
	blocker := filepath.Join(dir, "blocker")
	writeTestFile(t, blocker, "a file")
	// The directory of the file would have to be created below a file.
	if err := writeFileAtomic(filepath.Join(blocker, "sub", "x"), []byte("x")); err == nil {
		t.Error("a directory below a file cannot be created")
	}
	if runtime.GOOS != "windows" {
		loop := filepath.Join(dir, "loop")
		if err := os.Symlink(loop, loop); err == nil {
			if err := writeFileAtomic(loop, nil); err == nil {
				t.Error("a link loop is an error")
			}
		}
	}
	// A lock file that is a directory cannot be read.
	if _, err := LoadLock(dir); err == nil || !strings.Contains(err.Error(), "reading lock file") {
		t.Errorf("a lock file that is a directory: %v", err)
	}
}

func TestSyncFailsWhereTheFilesystemRefuses(t *testing.T) {
	ctx := context.Background()
	body := remoteModel
	newCfg := func() *Config { return remoteConfig("models.example.com") }
	fetcher := func() *Fetcher { calls := 0; return stubFetcher(body, &calls) }

	// The lock file cannot be read.
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "workspace.json")
	if err := os.MkdirAll(LockPath(cfgPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Sync(ctx, newCfg(), cfgPath, fetcher(), false); err == nil {
		t.Error("a lock file that is a directory")
	}

	// The cache directory is a file: the model cannot be written there.
	dir = t.TempDir()
	cfgPath = filepath.Join(dir, "workspace.json")
	writeTestFile(t, filepath.Join(dir, filepath.Base(filepath.Dir(CachePath(dir, "team-b")))), "a file")
	if _, err := Sync(ctx, newCfg(), cfgPath, fetcher(), false); err == nil || !strings.Contains(err.Error(), "writing cache of remote model") {
		t.Errorf("a cache directory that is a file: %v", err)
	}

	// The .gitignore of the cache cannot be written: a directory has its name.
	dir = t.TempDir()
	cfgPath = filepath.Join(dir, "workspace.json")
	if err := os.MkdirAll(filepath.Join(filepath.Dir(CachePath(dir, "team-b")), ".gitignore"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Sync(ctx, newCfg(), cfgPath, fetcher(), false); err == nil || !strings.Contains(err.Error(), "writing cache .gitignore") {
		t.Errorf("a .gitignore that is a directory: %v", err)
	}

	// The lock file cannot be written: its name is taken by a directory that appears after it was read.
	if runtime.GOOS != "windows" && os.Geteuid() != 0 {
		dir = t.TempDir()
		cfgPath = filepath.Join(dir, "workspace.json")
		if err := os.Chmod(dir, 0o500); err != nil {
			t.Fatal(err)
		}
		defer func() { _ = os.Chmod(dir, 0o755) }()
		if _, err := Sync(ctx, newCfg(), cfgPath, fetcher(), false); err == nil {
			t.Error("a directory that cannot be written")
		}
	}
}

func TestFetcherGetErrors(t *testing.T) {
	// A URL that cannot make a request.
	f := &Fetcher{client: http.DefaultClient, maxBytes: 64, getenv: func(string) string { return "" }}
	if _, err := f.get(context.Background(), "http://[::1", "host"); err == nil {
		t.Error("an invalid URL")
	}

	// A body that is cut off after the headers.
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "100")
		_, _ = w.Write([]byte("short"))
		if h, ok := w.(http.Hijacker); ok {
			conn, _, _ := h.Hijack()
			_ = conn.Close()
		}
	}))
	defer srv.Close()
	f = tlsFetcher(srv, nil)
	f.maxBytes = 1000
	if _, err := f.get(context.Background(), srv.URL, "host"); err == nil || !strings.Contains(err.Error(), "fetching") {
		t.Errorf("a body that is cut off: %v", err)
	}

	// The real request: a model from the server, with the host checked first.
	canned := &Fetcher{
		client:   &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) { return cannedResponse("hello"), nil })},
		maxBytes: 64,
		getenv:   func(string) string { return "" },
	}
	if data, err := canned.Fetch(context.Background(), "https://models.example.com/a.jsonc"); err != nil || string(data) != "hello" {
		t.Errorf("Fetch: %q %v", data, err)
	}

	// The stub answers after the host has been checked.
	calls := 0
	if data, err := stubFetcher("x", &calls).Fetch(context.Background(), "https://models.example.com/a.jsonc"); err != nil || string(data) != "x" {
		t.Errorf("stub: %q %v", data, err)
	}
}

func TestMergeErrorsAndWorkspaceViews(t *testing.T) {
	if _, err := MergeModels(nil); err == nil || !strings.Contains(err.Error(), "no models to merge") {
		t.Errorf("no models: %v", err)
	}
	if _, err := MergeWorkspace(&Config{}, nil); err == nil {
		t.Error("a workspace without models")
	}
	mk := func(views map[string]model.View) *model.BausteinsichtModel {
		return &model.BausteinsichtModel{
			Specification: model.Specification{Elements: map[string]model.ElementKind{"system": {Notation: "S"}}},
			Model:         map[string]model.Element{"a": {Kind: "system", Title: "A"}},
			Views:         views,
		}
	}
	// A scope of a view gets the prefix; two models with the same prefix and view key collide.
	scoped := []LoadedModel{{Ref: ModelRef{ID: "m", Prefix: "p"}, Model: mk(map[string]model.View{"v": {Title: "V", Scope: "a", Include: []string{"a"}}})}}
	merged, err := MergeModels(scoped)
	if err != nil || merged.Views["p_v"].Scope != "p_a" {
		t.Errorf("scope with prefix: %+v %v", merged, err)
	}
	other := mk(map[string]model.View{"v": {Title: "V", Include: []string{"b"}}})
	other.Model = map[string]model.Element{"b": {Kind: "system", Title: "B"}}
	collide := []LoadedModel{
		{Ref: ModelRef{ID: "m1", Prefix: "p"}, Model: mk(map[string]model.View{"v": {Title: "V", Include: []string{"a"}}})},
		{Ref: ModelRef{ID: "m2", Prefix: "p"}, Model: other},
	}
	if _, err := MergeModels(collide); err == nil || !strings.Contains(err.Error(), "p_v") {
		t.Errorf("the same prefix and view key twice must collide: %v", err)
	}

	// A workspace view that names a model that is not there.
	if got := unknownViewModels(&Config{Views: map[string]WorkspaceView{"b": {IncludeFrom: []string{"ghost"}}, "a": {IncludeFrom: []string{"m", "ghost2"}}}}, map[string]bool{"m": true}); len(got) != 2 || !strings.Contains(got[0].Error(), `"a"`) {
		t.Errorf("unknown models, in the order of the view keys: %v", got)
	}

	// A model that is too deep cannot give the elements of a view.
	deep := model.Element{Kind: "system"}
	for i := 0; i <= model.MaxElementDepth; i++ {
		deep = model.Element{Kind: "system", Children: map[string]model.Element{"c": deep}}
	}
	lm := LoadedModel{Ref: ModelRef{ID: "m"}, Model: &model.BausteinsichtModel{Model: map[string]model.Element{"root": deep}}}
	if _, problems := selectViewElements("v", WorkspaceView{Title: "V"}, []LoadedModel{lm}, &model.BausteinsichtModel{}); len(problems) != 1 {
		t.Errorf("a model that is too deep: %v", problems)
	}
}

func TestSyncCannotWriteThePrunedLock(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("directory permissions do not stop this user")
	}
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "workspace.json")
	// The lock still lists a model that is no longer remote: it is pruned and the lock is written again.
	if err := SaveLock(LockPath(cfgPath), &Lock{Sources: map[string]LockEntry{"gone": {URL: "https://models.example.com/g.jsonc", SHA256: "x"}}}); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(dir, 0o755) }()
	cfg := &Config{Models: []ModelRef{{ID: "local", Path: "local.jsonc"}}}
	if _, err := Sync(context.Background(), cfg, cfgPath, &Fetcher{}, false); err == nil || !strings.Contains(err.Error(), "writing lock file") {
		t.Errorf("a lock file that cannot be written: %v", err)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func cannedResponse(body string) *http.Response {
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}
}

func TestWriteFileAtomicMakesAnExistingFile0600(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX permission bits only")
	}
	path := filepath.Join(t.TempDir(), "cache.jsonc")
	if err := os.WriteFile(path, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writeFileAtomic(path, []byte("new")); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v, err %v", info.Mode().Perm(), err)
	}
}
