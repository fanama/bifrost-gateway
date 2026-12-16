package rag

import "strings"

// ChunkGraph cuts passages and attaches the RDF facts each passage states:
// its entities, their types, one-line descriptions and the relations found in
// the one-hop neighbourhood of the document graph. Serialized as N-Triples.
func ChunkGraph(text string, size, overlap int) []Passage {
	texts := SplitText(text, size, overlap)
	if len(texts) == 0 {
		return nil
	}
	lowercase := lowercaseWords(strings.Join(texts, " "))
	extractions := make([]graphExtraction, len(texts))
	knowledge := newKnowledgeGraph()
	for i, passage := range texts {
		extractions[i] = readGraphPassage(passage, lowercase, graphMaxRelations)
		knowledge.add(extractions[i])
	}
	passages := make([]Passage, len(texts))
	for i, passage := range texts {
		passages[i] = Passage{Text: passage, Graph: knowledge.fragment(extractions[i], passage)}
	}
	return passages
}

type knowledgeGraph struct {
	entities  map[string]graphEntity
	relations []graphRelation
}

func newKnowledgeGraph() *knowledgeGraph {
	return &knowledgeGraph{entities: map[string]graphEntity{}}
}

func (g *knowledgeGraph) add(extraction graphExtraction) {
	for _, entity := range extraction.entities {
		existing, seen := g.entities[entity.key]
		if !seen {
			g.entities[entity.key] = entity
			continue
		}
		if existing.kind == "" {
			existing.kind = entity.kind
		}
		if existing.description == "" {
			existing.description = entity.description
		}
		g.entities[entity.key] = existing
	}
	for _, relation := range extraction.relations {
		if !containsRelation(g.relations, relation) {
			g.relations = append(g.relations, relation)
		}
	}
}

func (g *knowledgeGraph) fragment(extraction graphExtraction, text string) string {
	if len(extraction.entities) == 0 {
		return ""
	}
	node := chunkIRI(text)
	mentioned := map[string]bool{}
	triples := []Triple{{Subject: node, Predicate: RDFType, Object: ChunkClass}}
	for _, entity := range extraction.entities {
		mentioned[entity.key] = true
		triples = append(triples, Triple{Subject: node, Predicate: HasEntity, Object: entity.iri})
		if entity.kind != "" {
			triples = append(triples, Triple{Subject: entity.iri, Predicate: RDFType, Object: typeIRI(entity.kind)})
		}
		if entity.description != "" {
			triples = append(triples, Triple{Subject: entity.iri, Predicate: Description, Object: entity.description, ObjectLiteral: true})
		}
	}
	triples = g.appendRelations(triples, mentioned)
	return SerializeNTriples(triples)
}

func (g *knowledgeGraph) appendRelations(triples []Triple, mentioned map[string]bool) []Triple {
	for _, relation := range g.relations {
		if !mentioned[relation.subject] && !mentioned[relation.object] {
			continue
		}
		subject, okSubject := g.entities[relation.subject]
		object, okObject := g.entities[relation.object]
		if !okSubject || !okObject {
			continue
		}
		triples = append(triples, Triple{
			Subject:   subject.iri,
			Predicate: relationIRI(relation.predicate),
			Object:    object.iri,
		})
	}
	return triples
}
