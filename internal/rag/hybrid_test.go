package rag

import (
	"context"
	"strings"
	"testing"
)

func TestRetrieveHybridBM25AndVectorRanking(t *testing.T) {
	docs := []Document{
		{Path: "startup.log", Content: "INFO booting server\nINFO listening on 8080\n"},
		{Path: "journal.log", Content: "ERROR database connection refused on port 5432\npanic: dial tcp 127.0.0.1:5432\n"},
		{Path: "project:Dockerfile", Content: "FROM node:24-slim\nCMD [\"node\", \"server.js\"]\n"},
	}
	res := Retrieve(context.Background(), docs, "database connection refused 5432", RetrieveOptions{
		Limit:         4,
		MaxBytes:      8192,
		PriorityBoost: map[string]float64{"journal.log": 2.0},
	})
	if res.SearchMode != "hybrid-local" || res.IndexedDocs != 3 || len(res.Chunks) == 0 {
		t.Fatalf("unexpected retrieval result: %+v", res)
	}
	if res.Chunks[0].Path != "journal.log" || !strings.Contains(res.Chunks[0].Snippet, "5432") {
		t.Fatalf("expected journal.log with 5432 error ranked first, got %+v", res.Chunks)
	}
}
