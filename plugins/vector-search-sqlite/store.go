package sqlite_vector_search

import (
	"database/sql"
	"encoding/binary"
	"fmt"
	"math"
	"net/url"
	"sort"
	"sync"

	_ "modernc.org/sqlite" // the driver Answer itself uses, registered as "sqlite"
)

const schema = `
CREATE TABLE IF NOT EXISTS doc (
	object_id TEXT PRIMARY KEY, object_type TEXT NOT NULL, metadata TEXT NOT NULL,
	hash TEXT NOT NULL, model_key TEXT NOT NULL, version INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS chunk (
	object_id TEXT NOT NULL REFERENCES doc(object_id) ON DELETE CASCADE,
	seq INTEGER NOT NULL, hash TEXT NOT NULL, vec BLOB NOT NULL,
	PRIMARY KEY (object_id, seq)) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS fingerprint (model_key TEXT PRIMARY KEY, vec BLOB NOT NULL);`

type chunk struct {
	hash string
	vec  []float32 // unit length
}

type doc struct {
	objectType, metadata, hash string
	version                    int64 // unix nanoseconds at which the content was read
	chunks                     []chunk
}

type hit struct {
	id    string
	doc   *doc
	score float64
}

// store keeps every vector on disk and those of the current model in memory.
type store struct {
	db       *sql.DB
	mu       sync.RWMutex
	modelKey string
	docs     map[string]*doc
	deleted  map[string]int64 // when an object was deleted, to stop late writes
}

func openStore(path string) (*store, error) {
	dsn := (&url.URL{Scheme: "file", Opaque: (&url.URL{Path: path}).EscapedPath()}).String() +
		"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=foreign_keys(1)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err = db.Exec(schema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("open vector store %s: %w", path, err)
	}
	return &store{db: db, docs: map[string]*doc{}, deleted: map[string]int64{}}, nil
}

// use switches to the vectors made with modelKey. Vectors of other models stay
// on disk until their object is indexed again, but are never searched.
func (s *store) use(modelKey string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.modelKey == modelKey {
		return nil
	}
	docs := map[string]*doc{}
	rows, err := s.db.Query(`SELECT object_id, object_type, metadata, hash, version FROM doc WHERE model_key = ?`, modelKey)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id string
		d := &doc{}
		if err = rows.Scan(&id, &d.objectType, &d.metadata, &d.hash, &d.version); err != nil {
			_ = rows.Close()
			return err
		}
		docs[id] = d
	}
	if err = rows.Err(); err != nil {
		return err
	}
	_ = rows.Close()
	rows, err = s.db.Query(`SELECT c.object_id, c.hash, c.vec FROM chunk c JOIN doc d USING (object_id)
		WHERE d.model_key = ? ORDER BY c.object_id, c.seq`, modelKey)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id, hash string
		var blob []byte
		if err = rows.Scan(&id, &hash, &blob); err != nil {
			return err
		}
		docs[id].chunks = append(docs[id].chunks, chunk{hash, decodeVec(blob)})
	}
	if err = rows.Err(); err != nil {
		return err
	}
	s.docs, s.modelKey = docs, modelKey
	return nil
}

func (s *store) get(id string) *doc {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.docs[id]
}

func (s *store) size() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.docs)
}

// put stores d unless the model changed, or a newer version or a deletion
// arrived while d was being embedded.
func (s *store) put(modelKey, id string, d *doc) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.modelKey != modelKey || s.deleted[id] >= d.version {
		return nil
	}
	if old := s.docs[id]; old != nil && old.version > d.version {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err = tx.Exec(`DELETE FROM doc WHERE object_id = ?`, id); err != nil {
		return err
	}
	if _, err = tx.Exec(`INSERT INTO doc VALUES (?, ?, ?, ?, ?, ?)`,
		id, d.objectType, d.metadata, d.hash, modelKey, d.version); err != nil {
		return err
	}
	for i, c := range d.chunks {
		if _, err = tx.Exec(`INSERT INTO chunk VALUES (?, ?, ?, ?)`, id, i, c.hash, encodeVec(c.vec)); err != nil {
			return err
		}
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	delete(s.deleted, id)
	s.docs[id] = d
	return nil
}

func (s *store) remove(id string, at int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.db.Exec(`DELETE FROM doc WHERE object_id = ?`, id); err != nil {
		return err
	}
	delete(s.docs, id)
	s.deleted[id] = at
	return nil
}

// idsBefore lists every stored object, of any model, older than version.
func (s *store) idsBefore(version int64) ([]string, error) {
	rows, err := s.db.Query(`SELECT object_id FROM doc WHERE version < ?`, version)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var ids []string
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// checkFingerprint compares the vector of a fixed text with the one seen
// earlier for this model key. A mismatch means the server now runs another
// model under the same name, so all vectors of that key are dropped.
func (s *store) checkFingerprint(modelKey string, vec []float32) (changed bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.modelKey != modelKey {
		return false, nil
	}
	var blob []byte
	err = s.db.QueryRow(`SELECT vec FROM fingerprint WHERE model_key = ?`, modelKey).Scan(&blob)
	if err != nil && err != sql.ErrNoRows {
		return false, err
	}
	if err == nil {
		if dot(decodeVec(blob), vec) > 0.98 {
			return false, nil
		}
		changed = true
		if _, err = s.db.Exec(`DELETE FROM doc WHERE model_key = ?`, modelKey); err != nil {
			return false, err
		}
		s.docs = map[string]*doc{}
	}
	_, err = s.db.Exec(`INSERT OR REPLACE INTO fingerprint VALUES (?, ?)`, modelKey, encodeVec(vec))
	return changed, err
}

// search ranks objects by their best matching chunk.
func (s *store) search(q []float32, topK int, threshold float64) []hit {
	s.mu.RLock()
	hits := make([]hit, 0, len(s.docs))
	for id, d := range s.docs {
		best := -1.0
		for _, c := range d.chunks {
			best = max(best, dot(q, c.vec))
		}
		if best >= threshold && len(d.chunks) > 0 {
			hits = append(hits, hit{id, d, best})
		}
	}
	s.mu.RUnlock()
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].score != hits[j].score {
			return hits[i].score > hits[j].score
		}
		return hits[i].id < hits[j].id
	})
	return hits[:min(topK, len(hits))]
}

// dot returns -1 for vectors of different dimensions so they never rank.
func dot(a, b []float32) float64 {
	if len(a) != len(b) {
		return -1
	}
	var sum float32
	for i, x := range a {
		sum += x * b[i]
	}
	return float64(sum)
}

func normalize(v []float32) ([]float32, error) {
	var sum float64
	for _, x := range v {
		sum += float64(x) * float64(x)
	}
	if sum == 0 || math.IsNaN(sum) || math.IsInf(sum, 0) {
		return nil, fmt.Errorf("embedding server returned an unusable vector (%d dimensions)", len(v))
	}
	out := make([]float32, len(v))
	for i, x := range v {
		out[i] = float32(float64(x) / math.Sqrt(sum))
	}
	return out, nil
}

func encodeVec(v []float32) []byte {
	b := make([]byte, 4*len(v))
	for i, x := range v {
		binary.LittleEndian.PutUint32(b[4*i:], math.Float32bits(x))
	}
	return b
}

func decodeVec(b []byte) []float32 {
	v := make([]float32, len(b)/4)
	for i := range v {
		v[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[4*i:]))
	}
	return v
}
