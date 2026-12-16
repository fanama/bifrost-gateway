package rag

// Passage is one extracted chunk before embedding. Text is what gets embedded
// and ranked; ParentText and Graph are optional enrichment produced by the
// parent-child and graph chunking methods.
type Passage struct {
	Text       string `json:"text"`
	ParentText string `json:"parent_text,omitempty"`
	Graph      string `json:"graph,omitempty"`
}

// TextPassages wraps plain chunk texts into passages without enrichment.
func TextPassages(texts []string) []Passage {
	passages := make([]Passage, len(texts))
	for i, text := range texts {
		passages[i] = Passage{Text: text}
	}
	return passages
}
