package rag

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"
)

const (
	chunkLines     = 60
	chunkOverlap   = 10
	dimensions     = 256
	maxEmbedInputs = 256
)

var (
	embeddingClient = &http.Client{
		Timeout:       20 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	errEmbedding = errors.New("embedding service unavailable or invalid response")
)

// Document is a single textual source eligible for retrieval.
type Document struct {
	Path    string
	Content string
}

// Chunk is a scored slice of a Document returned by retrieval.
type Chunk struct {
	Path      string  `json:"path"`
	StartLine int     `json:"startLine"`
	EndLine   int     `json:"endLine"`
	Score     float64 `json:"score"`
	Snippet   string  `json:"snippet"`
}

// Result holds ranked chunks and retrieval metadata.
type Result struct {
	SearchMode   string  `json:"searchMode"`
	IndexedDocs  int     `json:"indexedDocs"`
	TotalBytes   int64   `json:"totalBytes"`
	TotalChunks  int     `json:"totalChunks"`
	Truncated    bool    `json:"truncated"`
	Query        string  `json:"query"`
	Chunks       []Chunk `json:"chunks"`
}

// RetrieveOptions tunes hybrid retrieval limits and optional neural embeddings.
type RetrieveOptions struct {
	Limit            int
	MaxBytes         int
	PriorityBoost    map[string]float64
	EmbeddingAddress string
	EmbeddingModel   string
}

type indexedChunk struct {
	chunk  Chunk
	tokens map[string]int
	length int
	vector []float32
}

// Retrieve chunks documents and ranks passages with BM25 plus cosine similarity.
func Retrieve(ctx context.Context, docs []Document, query string, opts RetrieveOptions) Result {
	limit := opts.Limit
	if limit <= 0 {
		limit = 12
	}
	maxBytes := opts.MaxBytes
	if maxBytes <= 0 {
		maxBytes = 40 << 10
	}
	result := Result{
		SearchMode: "hybrid-local",
		Query:      strings.TrimSpace(query),
		Chunks:     []Chunk{},
	}
	docFreq := make(map[string]int)
	var chunks []indexedChunk
	totalLen := 0

	for _, doc := range docs {
		if ctx.Err() != nil {
			break
		}
		if strings.TrimSpace(doc.Content) == "" {
			continue
		}
		result.IndexedDocs++
		result.TotalBytes += int64(len(doc.Content))
		for _, ch := range ChunkText(doc.Path, doc.Content) {
			tokens := Tokenize(doc.Path + "\n" + ch.Snippet)
			length := 0
			for term, n := range tokens {
				length += n
				docFreq[term]++
			}
			totalLen += length
			chunks = append(chunks, indexedChunk{chunk: ch, tokens: tokens, length: max(1, length)})
			if len(chunks) >= 2000 {
				result.Truncated = true
				break
			}
		}
		if result.Truncated {
			break
		}
	}
	result.TotalChunks = len(chunks)
	if len(chunks) == 0 {
		return result
	}

	var queryVec []float32
	if result.Query != "" {
		if vecs, qv, err := neuralVectors(ctx, chunks, result.Query, opts.EmbeddingAddress, opts.EmbeddingModel); err == nil {
			for i := range chunks {
				chunks[i].vector = vecs[i]
			}
			queryVec = qv
			result.SearchMode = "hybrid-model"
		} else {
			queryVec = localVectors(chunks, result.Query)
		}
	}

	terms := uniqueTerms(result.Query)
	avgLen := max(1.0, float64(totalLen)/float64(len(chunks)))
	nDocs := float64(len(chunks))

	for i := range chunks {
		item := &chunks[i]
		lowerPath := strings.ToLower(item.chunk.Path)
		boost := opts.PriorityBoost[lowerPath]
		if len(terms) == 0 {
			item.chunk.Score = math.Round((1.0+boost)*100) / 100
			continue
		}
		var bm25 float64
		for _, term := range terms {
			tf := float64(item.tokens[term])
			if tf == 0 {
				continue
			}
			df := float64(docFreq[term])
			idf := math.Log(1.0 + (nDocs-df+0.5)/(df+0.5))
			bm25 += idf * ((tf * 2.2) / (tf + 1.2*(0.25+0.75*(float64(item.length)/avgLen))))
		}
		for _, term := range terms {
			if strings.Contains(lowerPath, term) {
				bm25 += 0.65
			}
		}
		bm25 += boost * 0.25
		lexical := bm25 / (bm25 + 2.0)
		semantic := 0.0
		if len(queryVec) > 0 && len(item.vector) == len(queryVec) {
			semantic = max(0, Dot(item.vector, queryVec))
		}
		item.chunk.Score = math.Round((0.55*lexical+0.45*semantic)*100) / 100
	}

	slices.SortStableFunc(chunks, func(a, b indexedChunk) int {
		if a.chunk.Score != b.chunk.Score {
			if a.chunk.Score > b.chunk.Score {
				return -1
			}
			return 1
		}
		if a.chunk.Path != b.chunk.Path {
			return strings.Compare(a.chunk.Path, b.chunk.Path)
		}
		return a.chunk.StartLine - b.chunk.StartLine
	})

	usedBytes := 0
	for _, item := range chunks {
		if len(result.Chunks) >= limit {
			break
		}
		if len(result.Chunks) > 0 && usedBytes+len(item.chunk.Snippet) > maxBytes {
			break
		}
		usedBytes += len(item.chunk.Snippet)
		result.Chunks = append(result.Chunks, item.chunk)
	}
	return result
}

// ChunkText splits source text into overlapping line windows.
func ChunkText(rel, content string) []Chunk {
	lines := strings.Split(content, "\n")
	if len(lines) == 0 {
		return nil
	}
	var result []Chunk
	step := chunkLines - chunkOverlap
	for start := 0; start < len(lines); start += step {
		end := min(len(lines), start+chunkLines)
		snippet := strings.Join(lines[start:end], "\n")
		if len(snippet) > 6144 {
			snippet = snippet[:6144]
		}
		result = append(result, Chunk{
			Path: rel, StartLine: start + 1, EndLine: end, Snippet: snippet,
		})
		if end == len(lines) {
			break
		}
	}
	return result
}

// Tokenize extracts lowercase alphanumeric tokens of length >= 2.
func Tokenize(text string) map[string]int {
	counts := make(map[string]int)
	var token strings.Builder
	flush := func() {
		if token.Len() >= 2 {
			counts[token.String()]++
		}
		token.Reset()
	}
	for _, r := range strings.ToLower(text) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			token.WriteRune(r)
		} else {
			flush()
		}
	}
	flush()
	return counts
}

func uniqueTerms(query string) []string {
	tokens := Tokenize(query)
	terms := make([]string, 0, len(tokens))
	for term := range tokens {
		terms = append(terms, term)
	}
	slices.Sort(terms)
	return terms
}

// Normalize scales a vector to unit L2 length and reports validity.
func Normalize(v []float32) bool {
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

// Dot returns the cosine dot product of two normalized vectors.
func Dot(a, b []float32) float64 {
	var sum float64
	for i, x := range a {
		sum += float64(x) * float64(b[i])
	}
	return min(1, sum)
}

func localVectors(chunks []indexedChunk, query string) []float32 {
	type occurrence struct {
		basis  [32]byte
		weight float32
	}
	terms := make(map[string][]occurrence)
	for _, c := range chunks {
		basis := sha256.Sum256([]byte(c.chunk.Path + "\x00" + c.chunk.Snippet))
		for term, n := range c.tokens {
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
		Normalize(v)
		return v
	}
	for i := range chunks {
		chunks[i].vector = embed(chunks[i].tokens)
	}
	return embed(Tokenize(query))
}

func neuralVectors(ctx context.Context, chunks []indexedChunk, query, addr, model string) ([][]float32, []float32, error) {
	if addr == "" || model == "" || len(chunks)+1 > maxEmbedInputs {
		return nil, nil, errEmbedding
	}
	inputs := make([]string, 0, len(chunks)+1)
	for _, ch := range chunks {
		inputs = append(inputs, ch.chunk.Path+"\n"+ch.chunk.Snippet)
	}
	inputs = append(inputs, query)
	body, err := json.Marshal(map[string]any{"model": model, "input": inputs})
	if err != nil {
		return nil, nil, err
	}
	reqCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, "http://"+addr+"/v1/embeddings", bytes.NewReader(body))
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := embeddingClient.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	var parsed struct {
		Data []struct {
			Index     int
			Embedding []float32
		}
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&parsed) != nil || len(parsed.Data) != len(inputs) {
		return nil, nil, errEmbedding
	}
	vectors := make([][]float32, len(inputs))
	for _, item := range parsed.Data {
		if item.Index < 0 || item.Index >= len(inputs) || vectors[item.Index] != nil || len(item.Embedding) > 4096 || !Normalize(item.Embedding) {
			return nil, nil, errEmbedding
		}
		vectors[item.Index] = item.Embedding
	}
	return vectors[:len(chunks)], vectors[len(chunks)], nil
}
