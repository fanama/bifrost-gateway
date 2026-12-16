package rag

import "strings"

const (
	// LateContextChars bounds the document text embedded as global context.
	LateContextChars = 6000
	// LateContextWeight is the share of the document vector blended into each
	// passage vector; the passage's own vector keeps the rest.
	LateContextWeight = 0.3
)

// DocumentContext returns the leading document text used as the global vector
// of late chunking, bounded to LateContextChars runes.
func DocumentContext(text string) string {
	runes := []rune(strings.TrimSpace(text))
	if len(runes) > LateContextChars {
		runes = runes[:LateContextChars]
	}
	return string(runes)
}

// BlendVector interpolates the global document vector and the local passage
// vector: weight*global + (1-weight)*local. A width mismatch uses the common
// prefix, like CosineSimilarity.
func BlendVector(global, local []float32, weight float64) []float32 {
	width := len(local)
	if len(global) < width {
		width = len(global)
	}
	if width == 0 {
		return nil
	}
	out := make([]float32, width)
	for i := 0; i < width; i++ {
		out[i] = float32(weight*float64(global[i]) + (1-weight)*float64(local[i]))
	}
	return out
}
