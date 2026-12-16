package rag

import (
	"math"
	"strings"
	"testing"
	"time"
)

func TestChunkRecursiveKeepsParagraphsAndSize(t *testing.T) {
	chunks := ChunkRecursive("Premier paragraphe.\n\nDeuxième paragraphe.", 40, 0)
	if len(chunks) != 2 {
		t.Fatalf("paragraphs glued together: %#v", chunks)
	}
	long := strings.Repeat("alpha beta gamma. ", 40)
	for _, chunk := range ChunkRecursive(long, 80, 10) {
		if strings.TrimSpace(chunk) == "" {
			t.Fatal("empty chunk")
		}
	}
}

func TestChunkStructuralCarriesHeadingPath(t *testing.T) {
	text := "# Guide\n\n## Install\n\nalpha beta.\n\n## Usage\n\ngamma delta."
	chunks := ChunkStructural(text, 100, 0)
	if len(chunks) != 2 {
		t.Fatalf("chunks = %#v", chunks)
	}
	if !strings.Contains(chunks[0], "Guide › Install") || !strings.Contains(chunks[0], "alpha beta.") {
		t.Fatalf("install path missing: %#v", chunks[0])
	}
	if !strings.Contains(chunks[1], "Guide › Usage") || !strings.Contains(chunks[1], "gamma delta.") {
		t.Fatalf("usage path missing: %#v", chunks[1])
	}
}

func TestChunkStructuralReadsHTMLHeadings(t *testing.T) {
	chunks := ChunkStructural("<h1>Guide</h1><p>alpha</p><h2>Détails</h2><p>beta</p>", 200, 0)
	if len(chunks) == 0 || !strings.Contains(strings.Join(chunks, "\n"), "Guide › Détails") {
		t.Fatalf("html heading path missing: %#v", chunks)
	}
}

func TestChunkParentChildStoresParentContext(t *testing.T) {
	text := strings.Repeat("alpha beta gamma delta. ", 20)
	passages := ChunkParentChild(text, 200, 0)
	if len(passages) < 2 {
		t.Fatalf("expected several children: %#v", passages)
	}
	for _, passage := range passages {
		if passage.ParentText == "" || len(passage.Text) > len(passage.ParentText) {
			t.Fatalf("parent context missing or too small: %#v", passage)
		}
	}
}

func TestBlendVectorAppliesContextWeight(t *testing.T) {
	blended := BlendVector([]float32{2, 0}, []float32{0, 1}, 0.3)
	if math.Abs(float64(blended[0])-0.6) > 1e-5 || math.Abs(float64(blended[1])-0.7) > 1e-5 {
		t.Fatalf("unexpected blend: %#v", blended)
	}
}

func TestChunkGraphExtractsEntitiesAndRelations(t *testing.T) {
	text := "La Banque Atlas emploie Davy Sieng. Atlas publie un rapport."
	passages := ChunkGraph(text, 500, 0)
	if len(passages) != 1 || passages[0].Graph == "" {
		t.Fatalf("graph missing: %#v", passages)
	}
	graph := passages[0].Graph
	for _, want := range []string{"urn:rag:entity:banque-atlas", "urn:rag:hasEntity", "relation:emploie"} {
		if !strings.Contains(graph, want) {
			t.Fatalf("graph lacks %q:\n%s", want, graph)
		}
	}
	facts := DescribeNTriples(graph, 12)
	if facts == "" || !strings.Contains(facts, "Banque Atlas") {
		t.Fatalf("unexpected facts: %q", facts)
	}
}

func TestParseAgenticChunksHandlesFence(t *testing.T) {
	pieces, err := ParseAgenticChunks("```json\n[\"un\", \"deux\"]\n```")
	if err != nil || len(pieces) != 2 || pieces[0] != "un" {
		t.Fatalf("unexpected parse: %#v err=%v", pieces, err)
	}
	if _, err := ParseAgenticChunks("no array"); err == nil {
		t.Fatal("expected parse error")
	}
}

func TestAgenticWindowsSplitLongText(t *testing.T) {
	text := "premier paragraphe assez long\n\ndeuxieme paragraphe assez long"
	if windows := AgenticWindows(text, 30); len(windows) != 2 {
		t.Fatalf("expected two windows: %#v", windows)
	}
}

func TestLexicalRerankPrefersTermOverlap(t *testing.T) {
	hits := []RetrievedChunk{
		{Chunk: Chunk{ID: "a", Text: "nothing relevant here", FileName: "notes.txt"}, Score: 1},
		{Chunk: Chunk{ID: "b", Text: "the orion protocol", FileName: "orion.txt"}, Score: 0.2},
	}
	reranked := LexicalRerank("orion protocol", hits, 2)
	if len(reranked) != 2 || reranked[0].Chunk.ID != "b" {
		t.Fatalf("lexical overlap not preferred: %#v", reranked)
	}
}

func TestFilterByMinScoreDropsLowHits(t *testing.T) {
	hits := []RetrievedChunk{{Score: 0.2}, {Score: 0.9}}
	kept := FilterByMinScore(hits, 0.5)
	if len(kept) != 1 || kept[0].Score != 0.9 {
		t.Fatalf("unexpected filter: %#v", kept)
	}
}

func TestIngestionTaskTransitions(t *testing.T) {
	now := time.Now().UTC()
	task := IngestionTask{TaskID: "t1", ProjectID: "p1", FileName: "a.txt", Status: TaskQueued, Stage: StageUpload}
	if err := task.Validate(); err != nil {
		t.Fatalf("validate: %v", err)
	}
	running := task.Started(now)
	if running.Status != TaskRunning || running.Attempts != 1 {
		t.Fatalf("started wrong: %#v", running)
	}
	failed := running.At(StageEmbed, now).Failed("boom", true, now)
	if failed.Status != TaskFailed || failed.Stage != StageEmbed || !failed.Retryable {
		t.Fatalf("failed wrong: %#v", failed)
	}
	retried := failed.Retried(now)
	if retried.Status != TaskQueued || retried.Attempts != 0 || retried.Error != "" {
		t.Fatalf("retried wrong: %#v", retried)
	}
	done := running.Succeeded(3, "doc-1", now)
	if !done.IsTerminal() || done.ChunksIndexed != 3 || done.DocumentID != "doc-1" {
		t.Fatalf("succeeded wrong: %#v", done)
	}
}
