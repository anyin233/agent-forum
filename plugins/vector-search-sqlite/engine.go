// Package sqlite_vector_search is an Apache Answer plugin that keeps its vector
// index in a SQLite file and gets embeddings from an OpenAI-compatible server.
package sqlite_vector_search

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/apache/answer/plugin"
	"github.com/segmentfault/pacman/log"
)

const (
	slugName      = "sqlite_vector_search"
	defaultPath   = "/data/vectors.db"
	pathEnv       = "VECTOR_SQLITE_PATH"
	pageSize      = 100
	embedTimeout  = 2 * time.Minute
	queryTimeout  = 30 * time.Second
	fingerprintOf = "agent-forum embedding fingerprint 向量指纹"
)

// settle is how long a burst of edits may collect before it is embedded.
var settle = 2 * time.Second

var (
	minRetry = 30 * time.Second
	maxRetry = 10 * time.Minute
)

type pendingDoc struct {
	content *plugin.VectorSearchContent
	at      int64
}

// Engine implements plugin.VectorSearch. One worker does all document
// embedding, so a single-core embedding server is never asked to index two
// things at once and queries only ever wait for one chunk.
type Engine struct {
	mu        sync.Mutex
	config    Config
	ready     bool // a config was received and the store is open
	store     *store
	syncer    plugin.VectorSearchSyncer
	pending   map[string]pendingDoc
	reconcile bool // a full comparison with the database is due
	indexing  bool // a full comparison is running
	cancel    context.CancelFunc
	wake      chan struct{}
	started   bool

	embed func(ctx context.Context, c Config, text string) ([]float32, error)
	now   func() int64
}

func newEngine() *Engine {
	return &Engine{
		config:  defaultConfig(),
		pending: map[string]pendingDoc{},
		wake:    make(chan struct{}, 1),
		embed: func(ctx context.Context, c Config, text string) ([]float32, error) {
			return plugin.GenerateEmbedding(ctx, c.APIHost, c.APIKey, c.EmbeddingModel, text)
		},
		now: func() int64 { return time.Now().UnixNano() },
	}
}

func init() { plugin.Register(newEngine()) }

func (e *Engine) Description() plugin.VectorSearchDesc { return plugin.VectorSearchDesc{} }

// configure applies c and schedules a comparison of the index with the database.
func (e *Engine) configure(c Config) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.store == nil {
		path := os.Getenv(pathEnv)
		if path == "" {
			path = defaultPath
		}
		st, err := openStore(path)
		if err != nil {
			return err
		}
		e.store = st
	}
	if err := e.store.use(c.modelKey()); err != nil {
		return err
	}
	e.config, e.ready = c, true
	e.scheduleLocked()
	return nil
}

// RegisterSyncer is called at startup and after every config save.
func (e *Engine) RegisterSyncer(_ context.Context, syncer plugin.VectorSearchSyncer) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.syncer = syncer
	e.scheduleLocked()
}

func (e *Engine) scheduleLocked() {
	if !e.ready || e.syncer == nil {
		return
	}
	if e.cancel != nil {
		e.cancel() // restart a running comparison with the new settings
	}
	e.reconcile = true
	if !e.started {
		e.started = true
		go e.work()
	}
	e.signal()
}

func (e *Engine) signal() {
	select {
	case e.wake <- struct{}{}:
	default:
	}
}

// UpdateContent queues a document. Several edits of one thread within the
// settle time are embedded once. Nothing is lost if the process stops first:
// the comparison at startup finds the difference.
func (e *Engine) UpdateContent(_ context.Context, content *plugin.VectorSearchContent) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.ready {
		return errors.New("sqlite vector search is not configured")
	}
	if !e.config.indexes(content.ObjectType) {
		return nil
	}
	e.pending[content.ObjectID] = pendingDoc{content, e.now()}
	e.signal()
	return nil
}

func (e *Engine) DeleteContent(_ context.Context, objectID string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.ready {
		return errors.New("sqlite vector search is not configured")
	}
	delete(e.pending, objectID)
	return e.store.remove(objectID, e.now())
}

func (e *Engine) SearchSimilar(ctx context.Context, query string, topK int) ([]plugin.VectorSearchResult, error) {
	e.mu.Lock()
	c, st, ready, indexing := e.config, e.store, e.ready, e.indexing || e.reconcile
	e.mu.Unlock()
	if !ready {
		return nil, errors.New("sqlite vector search is not configured")
	}
	if st.size() == 0 && indexing {
		return nil, errors.New("sqlite vector search is building its index, try again shortly")
	}
	if topK <= 0 {
		topK = 10
	}
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	vec, err := e.vector(ctx, c, c.queryText(query))
	if err != nil {
		return nil, fmt.Errorf("embed query: %w", err)
	}
	if indexing {
		log.Warnf("sqlite vector search: answering from a partial index of %d documents", st.size())
	}
	hits := st.search(vec, topK, c.SimilarityThreshold)
	results := make([]plugin.VectorSearchResult, 0, len(hits))
	for _, h := range hits {
		results = append(results, plugin.VectorSearchResult{
			ObjectID: h.id, ObjectType: h.doc.objectType, Metadata: h.doc.metadata, Score: h.score,
		})
	}
	return results, nil
}

func (e *Engine) vector(ctx context.Context, c Config, text string) ([]float32, error) {
	v, err := e.embed(ctx, c, text)
	if err != nil {
		return nil, err
	}
	return normalize(v)
}

func (e *Engine) work() {
	retry := minRetry
	var again <-chan time.Time
	for {
		select {
		case <-e.wake:
			time.Sleep(settle)
		case <-again:
			e.mu.Lock()
			e.reconcile = true
			e.mu.Unlock()
		}
		again = nil
		err := e.drain(context.Background())
		if err2 := e.runReconcile(); err == nil {
			err = err2
		}
		if err != nil {
			log.Errorf("sqlite vector search: indexing incomplete, retrying in %s: %v", retry, err)
			again = time.After(retry)
			retry = min(retry*2, maxRetry)
			continue
		}
		retry = minRetry
	}
}

// drain embeds queued documents.
func (e *Engine) drain(ctx context.Context) (firstErr error) {
	for ctx.Err() == nil {
		e.mu.Lock()
		c, st := e.config, e.store
		var p pendingDoc
		for id, x := range e.pending {
			p = x
			delete(e.pending, id)
			break
		}
		e.mu.Unlock()
		if p.content == nil {
			return firstErr
		}
		if _, err := e.index(ctx, c, st, p.content, p.at); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// index brings one document up to date, embedding only chunks whose text changed.
func (e *Engine) index(ctx context.Context, c Config, st *store, content *plugin.VectorSearchContent, at int64) (embedded int, err error) {
	hash := digest(content.Title, content.Content)
	old := st.get(content.ObjectID)
	if old != nil && old.hash == hash && old.metadata == content.Metadata {
		return 0, nil
	}
	d := &doc{objectType: content.ObjectType, metadata: content.Metadata, hash: hash, version: at}
	known := map[string][]float32{}
	if old != nil {
		for _, x := range old.chunks {
			known[x.hash] = x.vec
		}
	}
	for _, text := range splitChunks(content.Content, c.ChunkSize, c.ChunkOverlap) {
		input := c.documentText(content.Title, text)
		x := chunk{hash: digest(input)}
		if x.vec = known[x.hash]; x.vec == nil {
			callCtx, cancel := context.WithTimeout(ctx, embedTimeout)
			x.vec, err = e.vector(callCtx, c, input)
			cancel()
			if err != nil {
				return embedded, fmt.Errorf("embed %s %s: %w", content.ObjectType, content.ObjectID, err)
			}
			embedded++
		}
		d.chunks = append(d.chunks, x)
	}
	return embedded, st.put(c.modelKey(), content.ObjectID, d)
}

func (e *Engine) runReconcile() error {
	e.mu.Lock()
	if !e.reconcile {
		e.mu.Unlock()
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	e.reconcile, e.indexing, e.cancel = false, true, cancel
	c, st, syncer := e.config, e.store, e.syncer
	e.mu.Unlock()

	err := e.compare(ctx, c, st, syncer)

	e.mu.Lock()
	defer e.mu.Unlock()
	restarted := ctx.Err() != nil
	cancel()
	e.indexing, e.cancel = false, nil
	if restarted {
		return nil // newer settings are already scheduled
	}
	return err
}

// compare walks all public content, indexes what differs and removes what is gone.
func (e *Engine) compare(ctx context.Context, c Config, st *store, syncer plugin.VectorSearchSyncer) error {
	started, begin := e.now(), time.Now()
	fp, err := e.vector(ctx, c, fingerprintOf)
	if err != nil {
		return fmt.Errorf("embedding server is not usable: %w", err)
	}
	if changed, err := st.checkFingerprint(c.modelKey(), fp); err != nil {
		return err
	} else if changed {
		log.Warnf("sqlite vector search: the server returns different vectors for model %q, rebuilding the index", c.EmbeddingModel)
	}
	var docs, embedded, failed int
	var firstErr error
	seen := map[string]bool{}
	err = e.walk(ctx, c, syncer, func(content *plugin.VectorSearchContent, at int64) {
		if err := e.drain(ctx); err != nil && firstErr == nil {
			firstErr = err
		}
		seen[content.ObjectID] = true
		docs++
		n, err := e.index(ctx, c, st, content, at)
		embedded += n
		if err != nil {
			failed++
			if firstErr == nil {
				firstErr = err
			}
		}
	})
	if err != nil {
		return err
	}
	removed, err := e.removeMissing(ctx, c, st, syncer, seen, started)
	if err != nil {
		return err
	}
	log.Infof("sqlite vector search: index checked in %s: %d documents, %d chunks embedded, %d removed, %d failed",
		time.Since(begin).Round(time.Millisecond), docs, embedded, removed, failed)
	return firstErr
}

func (e *Engine) walk(ctx context.Context, c Config, syncer plugin.VectorSearchSyncer,
	visit func(*plugin.VectorSearchContent, int64)) error {
	pages := map[string]func(context.Context, int, int) ([]*plugin.VectorSearchContent, error){
		"question": syncer.GetQuestionsPage, "answer": syncer.GetAnswersPage, "tech": syncer.GetTechsPage,
	}
	for _, kind := range []string{"question", "answer", "tech"} {
		if !c.indexes(kind) {
			continue
		}
		for page := 1; ; page++ {
			at := e.now()
			contents, err := pages[kind](ctx, page, pageSize)
			if err != nil {
				return fmt.Errorf("read %s page %d: %w", kind, page, err)
			}
			if len(contents) == 0 {
				break
			}
			for _, content := range contents {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				visit(content, at)
			}
		}
	}
	return nil
}

// removeMissing drops objects that two walks in a row did not return. A single
// walk can skip one when rows are deleted between two pages.
func (e *Engine) removeMissing(ctx context.Context, c Config, st *store, syncer plugin.VectorSearchSyncer,
	seen map[string]bool, started int64) (int, error) {
	ids, err := st.idsBefore(started)
	if err != nil {
		return 0, err
	}
	var missing []string
	for _, id := range ids {
		if !seen[id] {
			missing = append(missing, id)
		}
	}
	if len(missing) == 0 {
		return 0, nil
	}
	if err = e.walk(ctx, c, syncer, func(content *plugin.VectorSearchContent, _ int64) { seen[content.ObjectID] = true }); err != nil {
		return 0, err
	}
	removed := 0
	for _, id := range missing {
		if !seen[id] {
			if err = st.remove(id, started); err != nil {
				return removed, err
			}
			removed++
		}
	}
	return removed, nil
}

func fill(template string, pairs ...string) string {
	return strings.NewReplacer(pairs...).Replace(template)
}
