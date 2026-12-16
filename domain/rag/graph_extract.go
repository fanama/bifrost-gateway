package rag

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

type graphEntity struct {
	key         string
	iri         string
	label       string
	kind        string
	description string
}

type graphRelation struct {
	subject   string
	predicate string
	object    string
}

type graphExtraction struct {
	entities  []graphEntity
	relations []graphRelation
}

type graphMention struct {
	name  string
	key   string
	start int
	end   int
}

// readGraphPassage reads the names a passage spells and the relations a
// sentence states between two names in sequence.
func readGraphPassage(text string, lowercase map[string]bool, maxRelations int) graphExtraction {
	entities := map[string]graphEntity{}
	var order []string
	var relations []graphRelation
	for _, sentence := range looseSentences(text) {
		tokens := graphTokens.FindAllString(sentence, -1)
		stated := statedMentions(tokens, lowercase)
		for _, mention := range stated {
			if _, seen := entities[mention.key]; !seen {
				entities[mention.key] = newGraphEntity(mention, sentence)
				order = append(order, mention.key)
			}
		}
		relations = appendRelations(relations, tokens, stated, maxRelations)
	}
	out := make([]graphEntity, 0, len(order))
	for _, key := range order {
		out = append(out, entities[key])
	}
	return graphExtraction{entities: out, relations: relations}
}

func newGraphEntity(mention graphMention, sentence string) graphEntity {
	return graphEntity{
		key:         mention.key,
		iri:         entityIRI(mention.name),
		label:       mention.name,
		kind:        graphKind(mention.name),
		description: graphSummary(sentence),
	}
}

func statedMentions(tokens []string, lowercase map[string]bool) []graphMention {
	var stated []graphMention
	seen := map[string]bool{}
	for index := 0; index < len(tokens) && len(stated) < graphMaxMentions; {
		name, start, end, cursor := nameAt(tokens, index)
		index = cursor
		if name == "" || !isGraphName(name, lowercase) {
			continue
		}
		key := slug(name)
		if seen[key] {
			continue
		}
		seen[key] = true
		stated = append(stated, graphMention{name: name, key: key, start: start, end: end})
	}
	return stated
}

func nameAt(tokens []string, index int) (string, int, int, int) {
	if index >= len(tokens) || !capitalized(tokens[index]) {
		return "", index, index, index + 1
	}
	span := []string{tokens[index]}
	cursor := index + 1
	for cursor < len(tokens) {
		following := tokens[cursor]
		if capitalized(following) {
			span = append(span, following)
			cursor++
			continue
		}
		if graphConnectors[strings.ToLower(following)] && cursor+1 < len(tokens) && capitalized(tokens[cursor+1]) {
			span = append(span, following, tokens[cursor+1])
			cursor += 2
			continue
		}
		break
	}
	start, stop := trimSpan(span)
	name := strings.Join(span[start:stop], " ")
	if name == "" {
		return "", index + start, index + stop, cursor
	}
	return name, index + start, index + stop, cursor
}

func trimSpan(span []string) (int, int) {
	start, stop := 0, len(span)
	for start < stop {
		word := strings.ToLower(span[start])
		if !graphConnectors[word] && !graphStopwords[word] {
			break
		}
		start++
	}
	for stop > start && graphConnectors[strings.ToLower(span[stop-1])] {
		stop--
	}
	return start, stop
}

func isGraphName(name string, lowercase map[string]bool) bool {
	words := strings.Fields(name)
	if len(words) == 0 || len([]rune(name)) > graphMaxLabel {
		return false
	}
	if len(words) != 1 {
		return true
	}
	word := words[0]
	if len([]rune(word)) < 2 {
		return false
	}
	lower := strings.ToLower(word)
	return !graphStopwords[lower] && !graphStopwords[foldAccents(lower)] && !lowercase[lower]
}

func graphKind(name string) string {
	for _, word := range strings.Fields(name) {
		if graphOrgWords[strings.ToLower(word)] {
			return "Organisation"
		}
	}
	if !strings.Contains(name, " ") && acronymPattern.MatchString(name) {
		return "Acronym"
	}
	return ""
}

func graphSummary(sentence string) string {
	text := strings.Join(strings.Fields(sentence), " ")
	runes := []rune(text)
	if len(runes) > graphMaxDescription {
		runes = runes[:graphMaxDescription]
	}
	return strings.TrimSpace(string(runes))
}

func appendRelations(relations []graphRelation, tokens []string, stated []graphMention, max int) []graphRelation {
	for i := 0; i+1 < len(stated) && len(relations) < max; i++ {
		relation, ok := relationBetween(tokens, stated[i], stated[i+1])
		if ok && !containsRelation(relations, relation) {
			relations = append(relations, relation)
		}
	}
	return relations
}

func relationBetween(tokens []string, left, right graphMention) (graphRelation, bool) {
	if left.key == right.key {
		return graphRelation{}, false
	}
	predicate, passive, known := graphStatement(tokens[left.end:right.start])
	if !known {
		subject, object := left.key, right.key
		if object < subject {
			subject, object = object, subject
		}
		return graphRelation{subject: subject, predicate: coOccurrence, object: object}, true
	}
	if passive {
		return graphRelation{subject: right.key, predicate: predicate, object: left.key}, true
	}
	return graphRelation{subject: left.key, predicate: predicate, object: right.key}, true
}

func graphStatement(words []string) (string, bool, bool) {
	if len(words) == 0 || len(words) > graphMaxGap {
		return "", false, false
	}
	folded := make([]string, len(words))
	for i, word := range words {
		folded[i] = foldAccents(word)
	}
	for index, word := range folded {
		predicate, ok := graphVerbForms[word]
		if !ok {
			continue
		}
		after := folded[index+1:]
		if sliceHas(after, "par") {
			return predicate, true, true
		}
		if len(after) > 0 && graphParticles[after[0]] {
			return predicate + "-" + after[0], false, true
		}
		return predicate, false, true
	}
	return "", false, false
}

func containsRelation(relations []graphRelation, relation graphRelation) bool {
	for _, existing := range relations {
		if existing == relation {
			return true
		}
	}
	return false
}

func sliceHas(words []string, value string) bool {
	for _, word := range words {
		if word == value {
			return true
		}
	}
	return false
}

func lowercaseWords(text string) map[string]bool {
	set := map[string]bool{}
	for _, token := range graphTokens.FindAllString(text, -1) {
		first, _ := utf8.DecodeRuneInString(token)
		if unicode.IsLower(first) {
			set[strings.ToLower(token)] = true
		}
	}
	return set
}

func capitalized(token string) bool {
	first, _ := utf8.DecodeRuneInString(token)
	return unicode.IsUpper(first)
}

func looseSentences(text string) []string {
	var out []string
	var current []rune
	runes := []rune(text)
	flush := func() {
		if sentence := strings.TrimSpace(string(current)); sentence != "" {
			out = append(out, sentence)
		}
		current = nil
	}
	for i, r := range runes {
		if r == '\n' {
			flush()
			continue
		}
		current = append(current, r)
		if strings.ContainsRune(".!?…", r) && (i+1 >= len(runes) || unicode.IsSpace(runes[i+1])) {
			flush()
		}
	}
	flush()
	return out
}
