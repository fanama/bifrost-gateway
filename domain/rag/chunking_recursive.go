package rag

import "strings"

// recursiveSeparators go from the coarsest boundary to the finest. Paragraphs
// are handled before this list is used, so a short paragraph stays its own
// passage instead of being glued to the next one.
var recursiveSeparators = []string{"\n", ". ", "! ", "? ", "; ", ", ", " ", ""}

// ChunkRecursive splits text paragraph-first, then on sentences, words and
// finally characters: a passage ends where the document itself breaks.
func ChunkRecursive(text string, size, overlap int) []string {
	return SplitText(text, size, overlap)
}

// SplitText applies recursive chunking paragraph by paragraph and carries the
// overlap tail into the next passage of the same paragraph.
func SplitText(text string, size, overlap int) []string {
	size, overlap = normalizeWindow(size, overlap)
	text = strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n"))
	if text == "" {
		return nil
	}
	var chunks []string
	for _, paragraph := range strings.Split(text, "\n\n") {
		paragraph = strings.TrimSpace(paragraph)
		if paragraph == "" {
			continue
		}
		pieces := recursivePieces(paragraph, size, recursiveSeparators)
		chunks = append(chunks, mergePieces(pieces, size, overlap)...)
	}
	return chunks
}

func recursivePieces(text string, size int, separators []string) []string {
	if len([]rune(text)) <= size {
		if strings.TrimSpace(text) == "" {
			return nil
		}
		return []string{text}
	}
	for index, separator := range separators {
		if separator == "" || !strings.Contains(text, separator) {
			continue
		}
		return splitRecursive(text, separator, size, separators[index+1:])
	}
	return hardCut(text, size)
}

func splitRecursive(text, separator string, size int, finer []string) []string {
	parts := strings.Split(text, separator)
	var pieces []string
	for index, part := range parts {
		value := part
		if index < len(parts)-1 {
			value += separator
		}
		if strings.TrimSpace(value) == "" {
			continue
		}
		if len([]rune(value)) <= size {
			pieces = append(pieces, value)
			continue
		}
		pieces = append(pieces, recursivePieces(value, size, finer)...)
	}
	return pieces
}

func hardCut(text string, size int) []string {
	runes := []rune(text)
	var pieces []string
	for start := 0; start < len(runes); start += size {
		end := start + size
		if end > len(runes) {
			end = len(runes)
		}
		if piece := strings.TrimSpace(string(runes[start:end])); piece != "" {
			pieces = append(pieces, piece)
		}
	}
	return pieces
}

func mergePieces(pieces []string, size, overlap int) []string {
	var merged []string
	current := ""
	for _, piece := range pieces {
		width := len([]rune(current)) + len([]rune(piece))
		if current == "" {
			current = piece
			continue
		}
		if width <= size {
			current += piece
			continue
		}
		if trimmed := strings.TrimSpace(current); trimmed != "" {
			merged = append(merged, trimmed)
		}
		current = piece
	}
	if trimmed := strings.TrimSpace(current); trimmed != "" {
		merged = append(merged, trimmed)
	}
	if overlap > 0 {
		applyOverlap(merged, size, overlap)
	}
	return merged
}

func applyOverlap(merged []string, size, overlap int) {
	for i := 1; i < len(merged); i++ {
		room := size - len([]rune(merged[i]))
		if room <= 0 {
			continue
		}
		take := overlap
		if take > room {
			take = room
		}
		previous := []rune(merged[i-1])
		if take > len(previous) {
			take = len(previous)
		}
		merged[i] = strings.TrimSpace(string(previous[len(previous)-take:]) + merged[i])
	}
}
