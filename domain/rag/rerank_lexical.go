package rag

import (
	"math"
	"sort"
	"strings"
	"unicode"
)

// Weights of the lexical reranker: the retrieval score and the lexical overlap
// score are blended into one number.
const (
	LexicalVectorWeight = 0.4
	LexicalTermWeight   = 0.6
)

// LexicalRerank replaces each hit score with a blend of the retrieval score and
// a lexical score built from query-term coverage, term frequency, exact phrase
// match and file-name match. Hits are returned ordered by the new score.
func LexicalRerank(query string, hits []RetrievedChunk, limit int) []RetrievedChunk {
	if len(hits) == 0 {
		return nil
	}
	if limit <= 0 {
		limit = DefaultTopK
	}
	terms := lexicalTerms(query)
	reranked := make([]RetrievedChunk, len(hits))
	for i, hit := range hits {
		reranked[i] = hit
		reranked[i].Score = roundScore(lexicalCombined(terms, hit))
	}
	sort.SliceStable(reranked, func(i, j int) bool {
		return reranked[i].Score > reranked[j].Score
	})
	if len(reranked) > limit {
		reranked = reranked[:limit]
	}
	return reranked
}

func lexicalTerms(text string) []string {
	raw := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	seen := map[string]bool{}
	var terms []string
	for _, term := range raw {
		if len([]rune(term)) < 2 || seen[term] {
			continue
		}
		seen[term] = true
		terms = append(terms, term)
	}
	return terms
}

func lexicalCombined(terms []string, hit RetrievedChunk) float64 {
	if len(terms) == 0 {
		return hit.Score
	}
	chunkLower := strings.ToLower(hit.Chunk.Text)
	counts := map[string]int{}
	total := 0
	for _, token := range lexicalTerms(chunkLower) {
		counts[token]++
		total++
	}
	if total == 0 {
		return hit.Score * LexicalVectorWeight
	}
	lexical := lexicalScore(terms, hit.Chunk.FileName, chunkLower, counts, total)
	if lexical > 1 {
		lexical = 1
	}
	return hit.Score*LexicalVectorWeight + lexical*LexicalTermWeight
}

func lexicalScore(terms []string, fileName, chunkLower string, counts map[string]int, total int) float64 {
	matched := 0
	bonus := 0
	for _, term := range terms {
		count := counts[term]
		if count > 0 {
			matched++
		}
		if count > 3 {
			count = 3
		}
		bonus += count
	}
	coverage := float64(matched) / float64(len(terms))
	tfBonus := float64(bonus) / float64(total+10)
	score := coverage*0.5 + tfBonus*0.2
	if strings.Contains(chunkLower, strings.Join(terms, " ")) {
		score += 0.3
	}
	if anyTermIn(fileName, terms) {
		score += 0.2
	}
	return score
}

func anyTermIn(fileName string, terms []string) bool {
	name := strings.ToLower(fileName)
	for _, term := range terms {
		if strings.Contains(name, term) {
			return true
		}
	}
	return false
}

func roundScore(value float64) float64 {
	return math.Round(value*10000) / 10000
}
