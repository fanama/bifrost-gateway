package rag

// ParentChildChildRatio is the fraction of the chunk size used for the indexed
// child passages; the parent keeps the full target size as context.
const ParentChildChildRatio = 3

// ChunkParentChild cuts parent passages with the recursive hierarchy, then
// small children out of each parent. Children sharpen vector matching while
// the parent text is kept for the answer prompt.
func ChunkParentChild(text string, size, overlap int) []Passage {
	parents := SplitText(text, size, overlap)
	childSize := size / ParentChildChildRatio
	if childSize < 100 {
		childSize = 100
	}
	var passages []Passage
	for _, parent := range parents {
		for _, child := range SplitText(parent, childSize, 0) {
			passages = append(passages, Passage{Text: child, ParentText: parent})
		}
	}
	return passages
}
