package files

import (
	"context"
	"encoding/base64"
	"encoding/json"

	"github.com/OrdalieTech/orb/internal/document"
)

type docEntry struct {
	Text    string `json:"text,omitempty"`
	Data    string `json:"data,omitempty"`
	ModTime int64  `json:"mod_ms,omitempty"`
}

type docPayload struct {
	Version    int                 `json:"v"`
	Files      map[string]docEntry `json:"files,omitempty"`
	Tombstones map[string]string   `json:"tombstones,omitempty"`
	Synced     map[string]string   `json:"synced,omitempty"`
}

// DocumentStore is a portable Store backed by a document.Document
// (memory, SQLite, Cloudflare Durable Objects, Browser IndexedDB).
type DocumentStore struct {
	doc document.Document
}

// NewDocumentStore wraps doc as a files.Store.
func NewDocumentStore(doc document.Document) *DocumentStore {
	return &DocumentStore{doc: doc}
}

func (s *DocumentStore) load(raw []byte) docPayload {
	var p docPayload
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &p)
	}
	if p.Version == 0 {
		p.Version = 1
	}
	if p.Files == nil {
		p.Files = map[string]docEntry{}
	}
	if p.Tombstones == nil {
		p.Tombstones = map[string]string{}
	}
	if p.Synced == nil {
		p.Synced = map[string]string{}
	}
	return p
}

func decodeDocEntry(relPath string, de docEntry) (Entry, error) {
	var data []byte
	if de.Data != "" {
		var err error
		data, err = base64.StdEncoding.DecodeString(de.Data)
		if err != nil {
			return Entry{}, err
		}
	} else {
		data = []byte(de.Text)
	}
	return Entry{Path: relPath, Data: data, ModTime: de.ModTime}, nil
}

func encodeDocEntry(e Entry) docEntry {
	de := docEntry{ModTime: e.ModTime}
	if IsBinary(e.Data) {
		de.Data = base64.StdEncoding.EncodeToString(e.Data)
	} else {
		de.Text = string(e.Data)
	}
	return de
}

func (s *DocumentStore) Get(ctx context.Context, relPath string) (Entry, bool, error) {
	raw, err := s.doc.Read(ctx)
	if err != nil {
		return Entry{}, false, err
	}
	p := s.load(raw)
	de, ok := p.Files[relPath]
	if !ok {
		return Entry{}, false, nil
	}
	e, err := decodeDocEntry(relPath, de)
	if err != nil {
		return Entry{}, false, err
	}
	return e, true, nil
}

func (s *DocumentStore) Put(ctx context.Context, entry Entry) error {
	return s.doc.Update(ctx, func(raw []byte) ([]byte, error) {
		p := s.load(raw)
		p.Files[entry.Path] = encodeDocEntry(entry)
		return json.Marshal(p)
	})
}

func (s *DocumentStore) Delete(ctx context.Context, relPath string) error {
	return s.doc.Update(ctx, func(raw []byte) ([]byte, error) {
		p := s.load(raw)
		delete(p.Files, relPath)
		return json.Marshal(p)
	})
}

func (s *DocumentStore) List(ctx context.Context) ([]Entry, error) {
	raw, err := s.doc.Read(ctx)
	if err != nil {
		return nil, err
	}
	p := s.load(raw)
	out := make([]Entry, 0, len(p.Files))
	for k, de := range p.Files {
		e, err := decodeDocEntry(k, de)
		if err != nil {
			continue
		}
		out = append(out, e)
	}
	return out, nil
}

func (s *DocumentStore) GetTombstones(ctx context.Context) (map[string]string, error) {
	raw, err := s.doc.Read(ctx)
	if err != nil {
		return nil, err
	}
	p := s.load(raw)
	out := make(map[string]string, len(p.Tombstones))
	for k, v := range p.Tombstones {
		out[k] = v
	}
	return out, nil
}

func (s *DocumentStore) PutTombstones(ctx context.Context, tombstones map[string]string) error {
	return s.doc.Update(ctx, func(raw []byte) ([]byte, error) {
		p := s.load(raw)
		p.Tombstones = make(map[string]string, len(tombstones))
		for k, v := range tombstones {
			p.Tombstones[k] = v
		}
		return json.Marshal(p)
	})
}

func (s *DocumentStore) GetSynced(ctx context.Context) (map[string]string, error) {
	raw, err := s.doc.Read(ctx)
	if err != nil {
		return nil, err
	}
	p := s.load(raw)
	out := make(map[string]string, len(p.Synced))
	for k, v := range p.Synced {
		out[k] = v
	}
	return out, nil
}

func (s *DocumentStore) PutSynced(ctx context.Context, synced map[string]string) error {
	return s.doc.Update(ctx, func(raw []byte) ([]byte, error) {
		p := s.load(raw)
		p.Synced = make(map[string]string, len(synced))
		for k, v := range synced {
			p.Synced[k] = v
		}
		return json.Marshal(p)
	})
}
