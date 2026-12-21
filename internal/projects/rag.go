package projects

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"net/http"
	"os"
	"path"
	"slices"
	"strings"
	"unicode"

	"github.com/AnisShreyan/OppsAi/internal/api"
	"github.com/go-chi/chi/v5"
)

const (
	maxRAGFiles      = 400
	maxRAGFileBytes  = 128 << 10
	maxRAGTotalBytes = 2 << 20
	maxRAGChunks     = 2000
	ragChunkLines    = 60
	ragChunkOverlap  = 10
	ragReturnLimit   = 12
)

type RAGChunk struct {
	Path      string  `json:"path"`
	StartLine int     `json:"startLine"`
	EndLine   int     `json:"endLine"`
	Score     float64 `json:"score"`
	Snippet   string  `json:"snippet"`
}

type RAGResult struct {
	SearchMode   string     `json:"searchMode"`
	IndexedFiles int        `json:"indexedFiles"`
	TotalBytes   int64      `json:"totalBytes"`
	TotalChunks  int        `json:"totalChunks"`
	Truncated    bool       `json:"truncated"`
	Query        string     `json:"query"`
	Chunks       []RAGChunk `json:"chunks"`
	filePaths    []string
}

type indexedChunk struct {
	Vector []float32

	Chunk  RAGChunk
	Tokens map[string]int
	Length int
}

var skipRAGDirs = map[string]bool{
	".git": true, ".oppsai": true, "node_modules": true, ".svelte-kit": true,
	"dist": true, "build": true, "target": true, ".venv": true, "venv": true,
	"__pycache__": true, ".next": true,
}

var manifestBoost = map[string]float64{
	"oppsai-stack.json": 2.4, "dockerfile": 2.2, "compose.yaml": 2.1, "compose.yml": 2.1,
	"package.json": 2.0, "go.mod": 2.0, "pyproject.toml": 1.9, "requirements.txt": 1.8,
	"readme.md": 1.8, "index.html": 1.8, "app.py": 1.7, "main.go": 1.7,
}

func (h Handler) lookupProject(ctx context.Context, id string) (Project, error) {
	return scan(h.DB.QueryRowContext(ctx, "SELECT id,name,path,runtime,created_at FROM projects WHERE id=?", id))
}

func (h Handler) openProjectRoot(folder string) (*os.Root, *os.Root, error) {
	ws, err := os.OpenRoot(h.Workspace)
	if err != nil {
		return nil, nil, err
	}
	projectRoot, err := ws.OpenRoot(folder)
	if err != nil {
		_ = ws.Close()
		return nil, nil, err
	}
	return ws, projectRoot, nil
}

func (h Handler) rag(w http.ResponseWriter, r *http.Request) {
	project, err := h.lookupProject(r.Context(), chi.URLParam(r, "id"))
	if errors.Is(err, sql.ErrNoRows) {
		api.Error(w, http.StatusNotFound, "project not found")
		return
	}
	if err != nil {
		api.Error(w, http.StatusInternalServerError, "could not read project")
		return
	}
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if len(query) > 512 {
		api.Error(w, http.StatusBadRequest, "search query must be at most 512 bytes")
		return
	}
	result, err := h.retrieveProjectContext(r.Context(), project.Path, query, ragReturnLimit, maxBuildContext)
	if errors.Is(err, os.ErrNotExist) {
		api.Error(w, http.StatusNotFound, "project workspace directory not found")
		return
	}
	if err != nil {
		api.Error(w, http.StatusServiceUnavailable, "could not index project workspace")
		return
	}
	api.JSON(w, http.StatusOK, result)
}

// RetrieveContext runs hybrid RAG retrieval for a workspace folder.
func (h Handler) RetrieveContext(ctx context.Context, folder, query string) (RAGResult, error) {
	return h.retrieveProjectContext(ctx, folder, query, ragReturnLimit, maxBuildContext)
}

func (h Handler) retrieveProjectContext(ctx context.Context, folder, query string, limit, maxBytes int) (RAGResult, error) {
	ws, root, err := h.openProjectRoot(folder)
	if err != nil {
		return RAGResult{}, err
	}
	defer ws.Close()
	defer root.Close()

	result := RAGResult{Query: query, Chunks: []RAGChunk{}}
	var files []sourceFile
	digest := sha256.New()
	chunkCount := 0
	docFreq := make(map[string]int)
	totalChunkLen := 0

	var walk func(rel string, depth int) error
	walk = func(rel string, depth int) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if depth > 12 || result.Truncated {
			return nil
		}
		dir, err := root.Open(rel)
		if err != nil {
			return err
		}
		entries, readErr := dir.ReadDir(512)
		_ = dir.Close()
		if readErr != nil && !errors.Is(readErr, io.EOF) {
			return readErr
		}
		slices.SortFunc(entries, func(a, b fs.DirEntry) int {
			return strings.Compare(a.Name(), b.Name())
		})
		for _, entry := range entries {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			name := entry.Name()
			if entry.Type()&fs.ModeSymlink != 0 {
				continue
			}
			child := name
			if rel != "." {
				child = rel + "/" + name
			}
			if entry.IsDir() {
				if skipRAGDirs[strings.ToLower(name)] || strings.HasPrefix(name, ".") {
					continue
				}
				if err := walk(child, depth+1); err != nil {
					return err
				}
				continue
			}
			if !entry.Type().IsRegular() || !ragAllowedFile(name) {
				continue
			}
			if result.IndexedFiles >= maxRAGFiles || chunkCount >= maxRAGChunks {
				result.Truncated = true
				return nil
			}
			info, err := entry.Info()
			if err != nil || info.Size() > maxRAGFileBytes || result.TotalBytes+info.Size() > maxRAGTotalBytes {
				result.Truncated = true
				continue
			}
			data, ok := readTextFile(root, child, info.Size())
			if !ok {
				continue
			}
			result.IndexedFiles++
			result.TotalBytes += int64(len(data))
			result.filePaths = append(result.filePaths, child)
			fmt.Fprintf(digest, "%d:%s%d:", len(child), child, len(data))
			digest.Write(data)
			files = append(files, sourceFile{child, string(data)})
			lines := bytes.Count(data, []byte("\n")) + 1
			const stride = ragChunkLines - ragChunkOverlap
			chunkCount += 1 + (max(0, lines-ragChunkLines)+stride-1)/stride
			if chunkCount > maxRAGChunks {
				result.Truncated = true
				return nil
			}
		}
		return nil
	}

	if err := walk(".", 0); err != nil {
		return RAGResult{}, err
	}
	chunks, similarities, mode, err := h.searchIndex(ctx, folder, fmt.Sprintf("%x", digest.Sum(nil)), files, query)
	if err != nil {
		return RAGResult{}, err
	}
	result.SearchMode = mode
	for _, item := range chunks {
		totalChunkLen += item.Length
		for term := range item.Tokens {
			docFreq[term]++
		}
	}
	result.TotalChunks = len(chunks)
	if len(chunks) == 0 {
		return result, nil
	}

	terms := uniqueTerms(query)
	avgLen := float64(totalChunkLen) / float64(len(chunks))
	if avgLen < 1 {
		avgLen = 1
	}
	nDocs := float64(len(chunks))
	for index := range chunks {
		item := &chunks[index]
		boost := manifestBoost[strings.ToLower(path.Base(item.Chunk.Path))]
		var score float64
		if len(terms) > 0 {
			lowerPath := strings.ToLower(item.Chunk.Path)
			matched := false
			for _, term := range terms {
				if strings.Contains(lowerPath, term) {
					score += 2.5
					matched = true
				}
				tf := float64(item.Tokens[term])
				if tf == 0 {
					continue
				}
				matched = true
				df := float64(docFreq[term])
				idf := math.Log(1 + (nDocs-df+0.5)/(df+0.5))
				norm := tf * 2.2 / (tf + 1.2*(0.25+0.75*(float64(item.Length)/avgLen)))
				score += idf * norm
			}
			if matched {
				score += boost * 0.15
			}
		} else {
			score = boost
			if item.Chunk.StartLine == 1 {
				score += 1.0
			}
		}
		if query != "" && len(similarities) > 0 {
			// Saturate BM25 so a long query cannot overwhelm cosine similarity.
			score = 0.55*score/(score+2) + 0.45*max(0, similarities[index])
		}
		item.Chunk.Score = math.Round(score*10000) / 10000
	}

	slices.SortStableFunc(chunks, func(a, b indexedChunk) int {
		if a.Chunk.Score != b.Chunk.Score {
			if a.Chunk.Score > b.Chunk.Score {
				return -1
			}
			return 1
		}
		if a.Chunk.Path != b.Chunk.Path {
			return strings.Compare(a.Chunk.Path, b.Chunk.Path)
		}
		return a.Chunk.StartLine - b.Chunk.StartLine
	})

	usedBytes := 0
	for _, item := range chunks {
		if query != "" && item.Chunk.Score == 0 {
			break
		}
		if limit > 0 && len(result.Chunks) >= limit {
			break
		}
		if maxBytes > 0 && len(result.Chunks) > 0 && usedBytes+len(item.Chunk.Snippet) > maxBytes {
			break
		}
		usedBytes += len(item.Chunk.Snippet)
		result.Chunks = append(result.Chunks, item.Chunk)
	}
	return result, nil
}

func ragAllowedFile(name string) bool {
	lower := strings.ToLower(name)
	if lower == ".env" || strings.HasPrefix(lower, ".env.") && lower != ".env.example" {
		return false
	}
	for _, ext := range []string{".pem", ".key", ".p12", ".pfx", ".crt", ".db", ".db-wal", ".db-shm"} {
		if strings.HasSuffix(lower, ext) {
			return false
		}
	}
	if strings.HasPrefix(lower, "id_rsa") || strings.HasPrefix(lower, "id_ed25519") ||
		lower == ".npmrc" || lower == ".netrc" || lower == ".git-credentials" {
		return false
	}
	if strings.HasPrefix(lower, ".") {
		switch lower {
		case ".dockerignore", ".gitignore", ".editorconfig", ".env.example":
			return true
		default:
			return strings.HasPrefix(lower, ".prettier") || strings.HasPrefix(lower, ".eslint")
		}
	}
	return true
}

func readTextFile(root *os.Root, rel string, size int64) ([]byte, bool) {
	file, err := root.Open(rel)
	if err != nil {
		return nil, false
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxRAGFileBytes+1))
	if err != nil || int64(len(data)) > maxRAGFileBytes || bytes.IndexByte(data[:min(len(data), 4096)], 0) >= 0 {
		return nil, false
	}
	if size == 0 && len(data) == 0 {
		return data, true
	}
	return data, true
}

func chunkTextFile(rel, content string) []RAGChunk {
	lines := strings.Split(content, "\n")
	if len(lines) == 0 {
		return nil
	}
	var result []RAGChunk
	step := ragChunkLines - ragChunkOverlap
	for start := 0; start < len(lines); start += step {
		end := min(len(lines), start+ragChunkLines)
		snippet := strings.Join(lines[start:end], "\n")
		if len(snippet) > 6144 {
			snippet = snippet[:6144]
		}
		result = append(result, RAGChunk{
			Path: rel, StartLine: start + 1, EndLine: end, Snippet: snippet,
		})
		if end == len(lines) {
			break
		}
	}
	return result
}

func tokenize(text string) map[string]int {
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
	tokens := tokenize(query)
	terms := make([]string, 0, len(tokens))
	for term := range tokens {
		terms = append(terms, term)
	}
	slices.Sort(terms)
	return terms
}
