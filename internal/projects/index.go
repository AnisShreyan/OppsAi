package projects

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"time"
)

type sourceFile struct{ path, content string }

func normalize(v []float32) bool {
	var sum float64
	for _, x := range v {
		sum += float64(x) * float64(x)
	}
	if sum == 0 || math.IsInf(sum, 0) || math.IsNaN(sum) {
		return false
	}
	for i := range v {
		v[i] = float32(float64(v[i]) / math.Sqrt(sum))
	}
	return true
}

func dot(a, b []float32) float64 {
	var sum float64
	for i, x := range a {
		sum += float64(x) * float64(b[i])
	}
	return min(1, sum)
}

// Random indexing gives each passage a sparse signed basis vector. A term's
// embedding is the sum of the bases of the passages in which it occurs.
// Related terms therefore share coordinates even without a literal match.
func localVectors(chunks []indexedChunk, query string) []float32 {
	const dimensions = 256
	type occurrence struct {
		basis  [32]byte
		weight float32
	}
	terms := make(map[string][]occurrence)
	for _, c := range chunks {
		basis := sha256.Sum256([]byte(c.Chunk.Path + "\x00" + c.Chunk.Snippet))
		for term, n := range c.Tokens {
			terms[term] = append(terms[term], occurrence{basis, float32(1 + math.Log(float64(n)))})
		}
	}
	embed := func(tokens map[string]int) []float32 {
		v := make([]float32, dimensions)
		for term, n := range tokens {
			postings := terms[term]
			if len(postings) == 0 || len(postings) > 64 {
				continue
			}
			weight := float32((1 + math.Log(float64(n))) * math.Log(1+float64(len(chunks))/float64(len(postings))) / math.Sqrt(float64(len(postings))))
			for _, p := range postings {
				for i := 0; i < 16; i += 2 {
					v[p.basis[i]] += weight * p.weight
					v[p.basis[i+1]] -= weight * p.weight
				}
			}
		}
		normalize(v)
		return v
	}
	for i := range chunks {
		if len(chunks[i].Vector) == 0 {
			chunks[i].Vector = embed(chunks[i].Tokens)
		}
	}
	return embed(tokenize(query))
}

var embeddingClient = &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
var errEmbedding = errors.New("embedding service unavailable or invalid response")

func (h Handler) embed(ctx context.Context, inputs []string) ([][]float32, error) {
	body, err := json.Marshal(map[string]any{"model": h.EmbeddingModel, "input": inputs})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+h.EmbeddingAddress+"/v1/embeddings", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := embeddingClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var result struct {
		Data []struct {
			Index     int
			Embedding []float32
		}
	}
	if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&result) != nil || len(result.Data) != len(inputs) {
		return nil, errEmbedding
	}
	vectors := make([][]float32, len(inputs))
	for _, item := range result.Data {
		if item.Index < 0 || item.Index >= len(inputs) || vectors[item.Index] != nil || len(item.Embedding) > 4096 || !normalize(item.Embedding) {
			return nil, errEmbedding
		}
		vectors[item.Index] = item.Embedding
	}
	return vectors, nil
}

func (h Handler) neuralVectors(ctx context.Context, chunks, old []indexedChunk, query string) ([]float32, error) {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	cached := make(map[string][]float32)
	for _, c := range old {
		cached[c.Chunk.Path+"\n"+c.Chunk.Snippet] = c.Vector
	}
	var missing []int
	for i, c := range chunks {
		if len(c.Vector) == 0 {
			chunks[i].Vector = cached[c.Chunk.Path+"\n"+c.Chunk.Snippet]
		}
		if len(chunks[i].Vector) == 0 {
			missing = append(missing, i)
		}
	}
	for len(missing) > 0 {
		batch := missing[:min(16, len(missing))]
		inputs := make([]string, len(batch))
		for i, j := range batch {
			inputs[i] = chunks[j].Chunk.Path + "\n" + chunks[j].Chunk.Snippet
		}
		vectors, err := h.embed(ctx, inputs)
		if err != nil {
			return nil, err
		}
		for i, j := range batch {
			chunks[j].Vector = vectors[i]
		}
		missing = missing[len(batch):]
	}
	if query == "" {
		return nil, nil
	}
	vectors, err := h.embed(ctx, []string{query})
	if err != nil {
		return nil, err
	}
	return vectors[0], nil
}

func (h Handler) searchIndex(ctx context.Context, folder, fingerprint string, files []sourceFile, query string) ([]indexedChunk, []float64, string, error) {
	model := "local-v1"
	if h.EmbeddingAddress != "" {
		model = "service-v1/" + h.EmbeddingAddress + "/" + h.EmbeddingModel
	}
	var previous, provider string
	var data []byte
	err := h.DB.QueryRowContext(ctx, "SELECT fingerprint,model,chunks FROM project_rag WHERE folder=?", folder).Scan(&previous, &provider, &data)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, nil, "", err
	}
	var chunks, old []indexedChunk
	// Partial snapshots can supply completed batches after a provider outage.
	if provider == model || provider == "pending/"+model {
		if err := json.Unmarshal(data, &old); err != nil {
			old = nil
		} else if provider == model && previous == fingerprint {
			chunks = old
		}
	}
	rebuild := chunks == nil
	if rebuild {
		chunks = make([]indexedChunk, 0)
		for _, file := range files {
			for _, chunk := range chunkTextFile(file.path, file.content) {
				if len(chunks) >= maxRAGChunks {
					break
				}
				tokens := tokenize(chunk.Path + " " + chunk.Snippet)
				length := 0
				for _, n := range tokens {
					length += n
				}
				chunks = append(chunks, indexedChunk{Chunk: chunk, Tokens: tokens, Length: length})
			}
		}
	}
	var vector []float32
	mode := "hybrid-local"
	if h.EmbeddingAddress != "" && len(chunks) > 0 {
		mode = "hybrid-model"
		vector, err = h.neuralVectors(ctx, chunks, old, query)
		if err == nil {
			for _, c := range chunks {
				if len(c.Vector) != len(chunks[0].Vector) || query != "" && len(vector) != len(c.Vector) {
					for i := range chunks {
						chunks[i].Vector = nil
					}
					rebuild = true
					err = errEmbedding
					break
				}
			}
		}
		if err != nil {
			if ctx.Err() != nil {
				return nil, nil, "", ctx.Err()
			}
			mode = "keyword-fallback"
			model = "pending/" + model
		}
	} else {
		vector = localVectors(chunks, query)
	}
	if rebuild {
		encoded, err := json.Marshal(chunks)
		if err != nil {
			return nil, nil, "", err
		}
		// Only replace the snapshot read above. Concurrent refreshes can race
		// without allowing a slow request to overwrite a newer snapshot.
		_, err = h.DB.ExecContext(ctx, `INSERT INTO project_rag(folder,fingerprint,model,chunks) VALUES(?,?,?,?)
 ON CONFLICT(folder) DO UPDATE SET fingerprint=excluded.fingerprint,model=excluded.model,chunks=excluded.chunks
 WHERE project_rag.fingerprint=? AND project_rag.model=?`, folder, fingerprint, model, encoded, previous, provider)
		if err != nil {
			return nil, nil, "", err
		}
	}
	if mode == "keyword-fallback" {
		return chunks, nil, mode, nil
	}
	scores := make([]float64, len(chunks))
	if query != "" {
		for i, c := range chunks {
			similarity := dot(vector, c.Vector)
			if mode == "hybrid-local" && similarity < 0.2 {
				continue
			}
			scores[i] = similarity
		}
	}
	return chunks, scores, mode, nil
}
