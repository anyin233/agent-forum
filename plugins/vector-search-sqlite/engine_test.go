package sqlite_vector_search

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/apache/answer/plugin"
)

func init() {
	settle, minRetry, maxRetry = 5*time.Millisecond, 20*time.Millisecond, 40*time.Millisecond
}

// forum stands in for Answer's database.
type forum struct {
	mu    sync.Mutex
	items []*plugin.VectorSearchContent
	techs []*plugin.VectorSearchContent
}

func (f *forum) set(id, title, text string) *plugin.VectorSearchContent {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := &plugin.VectorSearchContent{ObjectID: id, ObjectType: "question", Title: title, Content: text, Metadata: `{"question_id":"` + id + `"}`}
	for i, x := range f.items {
		if x.ObjectID == id {
			f.items[i] = c
			return c
		}
	}
	f.items = append(f.items, c)
	return c
}

func (f *forum) drop(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, x := range f.items {
		if x.ObjectID == id {
			f.items = append(f.items[:i:i], f.items[i+1:]...)
			return
		}
	}
}

func (f *forum) GetQuestionsPage(_ context.Context, page, size int) ([]*plugin.VectorSearchContent, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	from := min((page-1)*size, len(f.items))
	return append([]*plugin.VectorSearchContent(nil), f.items[from:min(from+size, len(f.items))]...), nil
}

func (f *forum) GetTechsPage(_ context.Context, page, size int) ([]*plugin.VectorSearchContent, error) {
	from := min((page-1)*size, len(f.techs))
	return f.techs[from:min(from+size, len(f.techs))], nil
}

func (f *forum) GetAnswersPage(context.Context, int, int) ([]*plugin.VectorSearchContent, error) {
	return nil, nil
}

// embedder makes bag-of-words vectors. salt selects a different "model".
type embedder struct {
	mu    sync.Mutex
	calls int
	down  bool
	salt  string
	hook  func(text string)
}

func (m *embedder) embed(_ context.Context, _ Config, text string) ([]float32, error) {
	m.mu.Lock()
	m.calls++
	down, salt, hook := m.down, m.salt, m.hook
	m.mu.Unlock()
	if hook != nil {
		hook(text)
	}
	if down {
		return nil, errors.New("connection refused")
	}
	v := make([]float32, 256)
	for _, w := range strings.Fields(text) {
		h := fnv.New32a()
		_, _ = h.Write([]byte(salt + w))
		v[h.Sum32()%256]++
	}
	return v, nil
}

func (m *embedder) count() int   { m.mu.Lock(); defer m.mu.Unlock(); return m.calls }
func (m *embedder) set(f func()) { m.mu.Lock(); defer m.mu.Unlock(); f() }

func start(t *testing.T, path string, f *forum, m *embedder, config string) *Engine {
	t.Helper()
	t.Setenv(pathEnv, path)
	e := newEngine()
	e.embed = m.embed
	if err := e.ConfigReceiver([]byte(config)); err != nil {
		t.Fatal(err)
	}
	e.RegisterSyncer(context.Background(), f)
	idle(t, e)
	return e
}

func idle(t *testing.T, e *Engine) {
	t.Helper()
	eventually(t, "worker to become idle", func() bool {
		e.mu.Lock()
		defer e.mu.Unlock()
		return !e.reconcile && !e.indexing && len(e.pending) == 0
	})
	time.Sleep(3 * settle)
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(2 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

func top(t *testing.T, e *Engine, query string) string {
	t.Helper()
	r, err := e.SearchSimilar(context.Background(), query, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(r) == 0 {
		return ""
	}
	return r[0].ObjectID
}

func seed() *forum {
	f := &forum{}
	f.set("1", "sqlite", "database locked by writers")
	f.set("2", "nginx", "proxy buffering breaks streaming")
	return f
}

func TestIndexSurvivesRestartWithoutEmbeddingAgain(t *testing.T) {
	path, f, m := filepath.Join(t.TempDir(), "a b#?.db"), seed(), &embedder{}
	e := start(t, path, f, m, `{}`)
	if got := top(t, e, "proxy streaming"); got != "2" {
		t.Fatalf("got %q", got)
	}
	_ = e.store.db.Close()
	before := m.count()
	f.set("3", "redis", "keys never expire")
	e = start(t, path, f, m, `{}`)
	if n := m.count() - before; n != 2 { // fingerprint and the new thread
		t.Fatalf("restart made %d embedding calls, want 2", n)
	}
	if top(t, e, "proxy streaming") != "2" || top(t, e, "keys expire") != "3" {
		t.Fatal("wrong results after restart")
	}
}

func TestEditsReuseUnchangedChunksAndCoalesce(t *testing.T) {
	f, m := &forum{}, &embedder{}
	text := strings.Repeat("alpha beta gamma delta\n", 60)
	f.set("1", "long", text)
	e := start(t, filepath.Join(t.TempDir(), "v.db"), f, m, `{"chunk_size":"300","chunk_overlap":"30"}`)
	chunks := len(e.store.get("1").chunks)
	if chunks < 4 {
		t.Fatalf("only %d chunks", chunks)
	}
	before := m.count()
	for i := range 5 {
		_ = e.UpdateContent(context.Background(), f.set("1", "long", text+fmt.Sprintf("zeta%d", i)))
	}
	idle(t, e)
	if n := m.count() - before; n > 2 {
		t.Fatalf("five appends embedded %d chunks, want at most 2", n)
	}
	if e.store.get("1").hash != digest("long", text+"zeta4") {
		t.Fatal("the last edit is not indexed")
	}
}

func TestDeleteWinsOverEmbeddingInFlight(t *testing.T) {
	f, m := seed(), &embedder{}
	e := start(t, filepath.Join(t.TempDir(), "v.db"), f, m, `{}`)
	entered, release := make(chan struct{}), make(chan struct{})
	m.set(func() {
		m.hook = func(text string) {
			if strings.Contains(text, "ghost") {
				close(entered)
				<-release
			}
		}
	})
	_ = e.UpdateContent(context.Background(), f.set("9", "ghost", "ghost"))
	<-entered
	f.drop("9")
	if err := e.DeleteContent(context.Background(), "9"); err != nil {
		t.Fatal(err)
	}
	close(release)
	idle(t, e)
	if e.store.get("9") != nil {
		t.Fatal("a deleted thread came back")
	}
	m.set(func() { m.hook = nil })
	_ = e.UpdateContent(context.Background(), f.set("9", "ghost", "restored"))
	idle(t, e)
	if e.store.get("9") == nil {
		t.Fatal("a restored thread is not indexed")
	}
}

func TestOfflineDeletionIsNoticedAtStartup(t *testing.T) {
	path, f, m := filepath.Join(t.TempDir(), "v.db"), seed(), &embedder{}
	e := start(t, path, f, m, `{}`)
	_ = e.store.db.Close()
	f.drop("1")
	if e = start(t, path, f, m, `{}`); e.store.get("1") != nil || e.store.size() != 1 {
		t.Fatal("stale thread still indexed")
	}
}

func TestChangingTheModelNeverMixesVectors(t *testing.T) {
	path, f, m := filepath.Join(t.TempDir(), "v.db"), seed(), &embedder{}
	e := start(t, path, f, m, `{"embedding_model":"one"}`)
	m.set(func() { m.down, m.salt = true, "two" })
	if err := e.ConfigReceiver([]byte(`{"embedding_model":"two"}`)); err != nil {
		t.Fatal(err)
	}
	if e.store.size() != 0 {
		t.Fatal("vectors of the old model are still searchable")
	}
	if _, err := e.SearchSimilar(context.Background(), "x", 1); err == nil {
		t.Fatal("an empty index under construction must not look like no match")
	}
	m.set(func() { m.down = false })
	eventually(t, "the index to be rebuilt after the server returned", func() bool { return e.store.size() == 2 })
	idle(t, e)
	if top(t, e, "proxy streaming") != "2" {
		t.Fatal("wrong result from the new model")
	}
}

func TestSilentModelSwapIsDetected(t *testing.T) {
	path, f, m := filepath.Join(t.TempDir(), "v.db"), seed(), &embedder{}
	e := start(t, path, f, m, `{}`)
	_ = e.store.db.Close()
	m.set(func() { m.salt = "swapped" })
	before := m.count()
	e = start(t, path, f, m, `{}`)
	if n := m.count() - before; n != 3 {
		t.Fatalf("%d embedding calls, want a full rebuild (3)", n)
	}
	if top(t, e, "proxy streaming") != "2" {
		t.Fatal("wrong result after the swap")
	}
}

func TestServerDownAtStartupRecovers(t *testing.T) {
	f, m := seed(), &embedder{down: true}
	t.Setenv(pathEnv, filepath.Join(t.TempDir(), "v.db"))
	e := newEngine()
	e.embed = m.embed
	if err := e.ConfigReceiver([]byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	e.RegisterSyncer(context.Background(), f)
	time.Sleep(50 * time.Millisecond)
	m.set(func() { m.down = false })
	eventually(t, "recovery", func() bool { return e.store.size() == 2 })
}

func TestChunksCoverTheText(t *testing.T) {
	text := strings.Repeat("第一行文字内容\n第二行 more text\n", 200)
	chunks := splitChunks(text, 300, 40)
	rest := strings.TrimSpace(text)
	for i, c := range chunks {
		if n := len([]rune(c)); n > 300 {
			t.Fatalf("chunk %d has %d runes", i, n)
		}
		if i > 0 {
			c = string([]rune(c)[40:])
		}
		if !strings.HasPrefix(rest, c) {
			t.Fatalf("chunk %d does not continue the text", i)
		}
		rest = rest[len(c):]
	}
	if rest != "" {
		t.Fatal("text lost at the end")
	}
}

func TestConfig(t *testing.T) {
	for _, bad := range []string{`{"chunk_size":"ten"}`, `{"chunk_overlap":"900"}`, `{"query_template":"x"}`, `{"document_template":"x"}`, `{"embedding_level":"x"}`, `[`} {
		if _, err := parseConfig([]byte(bad)); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	e := newEngine()
	values := map[string]any{}
	for _, f := range e.ConfigFields() {
		values[f.Name] = f.Value
	}
	data, _ := json.Marshal(values)
	if c, err := parseConfig(data); err != nil || c != defaultConfig() {
		t.Fatalf("form values do not round-trip: %+v %v", c, err)
	}
	if got := defaultConfig().documentText("a {text} title", "body"); got != "title: a {text} title | text: body" {
		t.Fatal(got)
	}
}

func TestTechnologiesAreIndexedAtEveryLevel(t *testing.T) {
	for _, level := range []string{"question", "answer"} {
		f := seed()
		f.techs = []*plugin.VectorSearchContent{{ObjectID: "tech-1", ObjectType: "tech", Title: "sse", Content: "resume a dropped stream", Metadata: `{"tech":"sse-resume"}`}}
		e := start(t, filepath.Join(t.TempDir(), "v.db"), f, &embedder{}, `{"embedding_level":"`+level+`"}`)
		if got := top(t, e, "resume dropped stream"); got != "tech-1" {
			t.Fatalf("level %s: got %q", level, got)
		}
	}
}
