package projects

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/AnisShreyan/OppsAi/internal/database"
)

func TestPersistentHybridIndex(t *testing.T) {
	var passages atomic.Int32
	var offline atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if offline.Load() {
			w.WriteHeader(503)
			return
		}
		var body struct {
			Model string
			Input []string
		}
		if r.URL.Path != "/v1/embeddings" || json.NewDecoder(r.Body).Decode(&body) != nil || body.Model != "test" {
			t.Error("invalid embedding request")
			return
		}
		var data []map[string]any
		for i, s := range body.Input {
			if strings.Contains(s, "\n") {
				passages.Add(1)
			}
			v := []float32{0, 1}
			if strings.Contains(s, "automobile") || s == "car" {
				v = []float32{1, 0}
			}
			data = append(data, map[string]any{"index": i, "embedding": v})
		}
		json.NewEncoder(w).Encode(map[string]any{"data": data})
	}))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "index.db")
	db, err := database.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("INSERT INTO projects VALUES('p','Demo','demo','unknown',1)"); err != nil {
		t.Fatal(err)
	}
	h := Handler{DB: db, Workspace: t.TempDir(), EmbeddingAddress: strings.TrimPrefix(server.URL, "http://"), EmbeddingModel: "test"}
	defer func() { h.DB.Close() }()
	root := filepath.Join(h.Workspace, "demo")
	if err = os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	write := func(name, s string) {
		if err := os.WriteFile(filepath.Join(root, name), []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("a.txt", "recipes")
	write("b.txt", "automobile")
	write(".env", "private")
	search := func(q string) RAGResult {
		result, err := h.retrieveProjectContext(context.Background(), "demo", q, 12, maxBuildContext)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	if r := search("car"); r.SearchMode != "hybrid-model" || len(r.Chunks) != 1 || r.Chunks[0].Path != "b.txt" {
		t.Fatal(r)
	}
	db.Close()
	h.DB, err = database.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if r := search("car"); len(r.Chunks) != 1 || passages.Load() != 2 {
		t.Fatal(r, passages.Load())
	}
	write("a.txt", "dessert")
	if r := search("dessert"); len(r.Chunks) == 0 || r.Chunks[0].Path != "a.txt" || passages.Load() != 3 {
		t.Fatal(r)
	}
	if err = os.Remove(filepath.Join(root, "b.txt")); err != nil {
		t.Fatal(err)
	}
	if r := search("car"); len(r.Chunks) != 0 || r.IndexedFiles != 1 {
		t.Fatal(r)
	}
	offline.Store(true)
	if r := search("dessert"); r.SearchMode != "keyword-fallback" || len(r.Chunks) != 1 {
		t.Fatal(r)
	}
	h.EmbeddingAddress = ""
	write("b.txt", "automobile engine vehicle transport")
	write("c.txt", "engine vehicle transport")
	if r := search("automobile"); r.SearchMode != "hybrid-local" || len(r.Chunks) < 2 || r.Chunks[0].Path != "b.txt" || r.Chunks[1].Path != "c.txt" {
		t.Fatal(r)
	}
}
