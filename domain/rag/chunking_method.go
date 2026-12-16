package rag

import "strings"

// Chunking methods selectable per project. Each one is a different way of
// turning an extracted document into the passages that get embedded.
const (
	// ChunkingFixed is the historical sliding window over raw runes.
	ChunkingFixed = "fixed"
	// ChunkingSentence groups whole sentences up to the target size.
	ChunkingSentence = "sentence"
	// ChunkingMarkdown splits on Markdown headings, then on sentences.
	ChunkingMarkdown = "markdown"
	// ChunkingRecursive cuts on the coarsest separator that fits, recursively.
	ChunkingRecursive = "recursive"
	// ChunkingStructural follows the Markdown/HTML heading hierarchy.
	ChunkingStructural = "structural"
	// ChunkingParentChild indexes small children and keeps their parent as context.
	ChunkingParentChild = "parent_child"
	// ChunkingLate blends a whole-document vector into each passage vector.
	ChunkingLate = "late"
	// ChunkingGraph attaches the RDF facts each passage states.
	ChunkingGraph = "graph"
	// ChunkingAgentic lets the chat model decide where passages end.
	ChunkingAgentic = "agentic"
	// ChunkingSemantic groups adjacent sentences whose embeddings are close.
	ChunkingSemantic = "semantic"
	// DefaultChunkingMethod preserves the behaviour of existing projects.
	DefaultChunkingMethod = ChunkingFixed
)

// ChunkingChoice is one selectable method with the label and hint shown by the
// settings page.
type ChunkingChoice struct {
	Value string
	Label string
	Hint  string
}

// ChunkingChoices is the single source of truth for the methods the UI offers
// and the domain accepts. Hierarchical chunking is absent on purpose: it needs
// several indexes per document, which the single-index retrieval does not
// model yet.
var ChunkingChoices = []ChunkingChoice{
	{
		Value: ChunkingFixed,
		Label: "Fixe (fenêtre glissante)",
		Hint:  "Blocs de N caractères avec chevauchement, sans tenir compte des phrases.",
	},
	{
		Value: ChunkingSentence,
		Label: "Ponctuation (phrases et paragraphes)",
		Hint:  "Coupe aux fins de phrases et paragraphes, puis regroupe jusqu'à la taille cible.",
	},
	{
		Value: ChunkingMarkdown,
		Label: "Balises (titres Markdown)",
		Hint:  "Une section par titre ; chaque passage garde son titre en tête.",
	},
	{
		Value: ChunkingSemantic,
		Label: "Sémantique (embeddings de phrases)",
		Hint:  "Regroupe les phrases voisines dont les vecteurs sont proches ; un embedding supplémentaire à l'import.",
	},
	{
		Value: ChunkingRecursive,
		Label: "Récursif (paragraphes, phrases, mots)",
		Hint:  "Découpe sur le séparateur le plus grossier qui tient : paragraphe, ligne, phrase, mot, puis caractère.",
	},
	{
		Value: ChunkingStructural,
		Label: "Structurel (hiérarchie Markdown/HTML)",
		Hint:  "Une section par titre, chaque passage porte le chemin complet des titres (Guide › Install).",
	},
	{
		Value: ChunkingParentChild,
		Label: "Parent-enfant (petits passages, parent en contexte)",
		Hint:  "Indexe de petits passages pour la précision et envoie au modèle le passage parent comme contexte.",
	},
	{
		Value: ChunkingLate,
		Label: "Late (vecteur du document mélangé)",
		Hint:  "Ajoute un peu du vecteur de tout le document dans chaque passage ; un embedding supplémentaire à l'import.",
	},
	{
		Value: ChunkingGraph,
		Label: "Graphe (entités et relations RDF)",
		Hint:  "Extrait les entités nommées et leurs relations (N-Triples) et les joint au passage et au prompt.",
	},
	{
		Value: ChunkingAgentic,
		Label: "Agentique (découpage par le modèle)",
		Hint:  "Le modèle de chat actif découpe le document en passages cohérents ; un appel par fenêtre de 6000 caractères.",
	},
}

// NormalizeChunkingMethod trims and lowercases a method, mapping an empty value
// to the default.
func NormalizeChunkingMethod(method string) string {
	method = strings.ToLower(strings.TrimSpace(method))
	if method == "" {
		return DefaultChunkingMethod
	}
	return method
}

// ValidChunkingMethod reports whether method is one of ChunkingChoices.
func ValidChunkingMethod(method string) bool {
	method = NormalizeChunkingMethod(method)
	for _, choice := range ChunkingChoices {
		if choice.Value == method {
			return true
		}
	}
	return false
}

// ChunkingLabel returns the display label of a method, or the value itself for
// an unknown one.
func ChunkingLabel(method string) string {
	method = NormalizeChunkingMethod(method)
	for _, choice := range ChunkingChoices {
		if choice.Value == method {
			return choice.Label
		}
	}
	return method
}
