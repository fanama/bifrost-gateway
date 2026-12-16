package rag

import (
	"crypto/sha1"
	"encoding/hex"
	"net/url"
	"regexp"
	"strings"
)

// RDF vocabulary minted by graph chunking, serialized as N-Triples so a stored
// graph stays plain text and survives a JSON round trip unchanged.
const (
	RDFType      = "http://www.w3.org/1999/02/22-rdf-syntax-ns#type"
	RAGNamespace = "urn:rag:"
	HasEntity    = RAGNamespace + "hasEntity"
	Description  = RAGNamespace + "description"
	ChunkClass   = RAGNamespace + "Chunk"
)

// Triple is one RDF statement. ObjectLiteral quotes and escapes the object;
// otherwise both subject, predicate and object are IRIs.
type Triple struct {
	Subject       string
	Predicate     string
	Object        string
	ObjectLiteral bool
}

var (
	nonSlug      = regexp.MustCompile(`[^a-z0-9]+`)
	iriUnsafe    = regexp.MustCompile("[\\x00-\\x20<>\"{}|^`\\\\]")
	tripleLine   = regexp.MustCompile(`^<([^>]*)>\s+<([^>]*)>\s+(?:<([^>]*)>|"((?:[^"\\]|\\.)*)")\s*\.\s*$`)
	accentFoldTo = map[rune]string{
		'à': "a", 'â': "a", 'ä': "a", 'ã': "a", 'á': "a", 'å': "a",
		'é': "e", 'è': "e", 'ê': "e", 'ë': "e", 'î': "i", 'ï': "i", 'í': "i",
		'ô': "o", 'ö': "o", 'õ': "o", 'ó': "o", 'ù': "u", 'û': "u", 'ü': "u", 'ú': "u",
		'ç': "c", 'ñ': "n", 'ÿ': "y", 'œ': "oe", 'æ': "ae",
	}
)

// foldAccents lowercases and folds accents to ASCII so spellings of the same
// name or verb land on the same key.
func foldAccents(value string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(value) {
		if r < 128 {
			b.WriteRune(r)
			continue
		}
		if folded, ok := accentFoldTo[r]; ok {
			b.WriteString(folded)
		}
	}
	return b.String()
}

func slug(value string) string {
	reduced := strings.Trim(nonSlug.ReplaceAllString(foldAccents(value), "-"), "-")
	runes := []rune(reduced)
	if len(runes) > 64 {
		runes = runes[:64]
	}
	reduced = strings.Trim(string(runes), "-")
	if reduced == "" {
		return "unnamed"
	}
	return reduced
}

func entityIRI(label string) string  { return RAGNamespace + "entity:" + slug(label) }
func typeIRI(kind string) string     { return RAGNamespace + "type:" + slug(kind) }
func relationIRI(pred string) string { return RAGNamespace + "relation:" + slug(pred) }

func chunkIRI(text string) string {
	digest := sha1.Sum([]byte(text))
	return RAGNamespace + "chunk:" + hex.EncodeToString(digest[:])[:16]
}

// SerializeNTriples writes one line per distinct statement, in input order.
func SerializeNTriples(triples []Triple) string {
	var lines []string
	seen := map[string]bool{}
	for _, triple := range triples {
		object := iriValue(triple.Object)
		if triple.ObjectLiteral {
			object = literalValue(triple.Object)
		}
		line := iriValue(triple.Subject) + " " + iriValue(triple.Predicate) + " " + object + " ."
		if !seen[line] {
			seen[line] = true
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "\n")
}

func iriValue(value string) string {
	escaped := iriUnsafe.ReplaceAllStringFunc(value, func(match string) string {
		return url.PathEscape(match)
	})
	return "<" + escaped + ">"
}

func literalValue(value string) string {
	replacer := strings.NewReplacer("\\", "\\\\", `"`, `\"`, "\n", "\\n", "\r", "\\r", "\t", "\\t")
	return `"` + replacer.Replace(value) + `"`
}

// DescribeNTriples renders a stored graph as short facts for the prompt,
// capped at limit statements (12 when limit is not positive). Chunk-to-entity
// edges are dropped because the passage itself already names its entities.
func DescribeNTriples(graph string, limit int) string {
	if limit <= 0 {
		limit = 12
	}
	var facts []string
	for _, line := range strings.Split(graph, "\n") {
		match := tripleLine.FindStringSubmatch(strings.TrimSpace(line))
		if match == nil || match[2] == HasEntity {
			continue
		}
		subject := labelOf(match[1])
		object := labelOf(match[3])
		if match[4] != "" {
			object = labelOf(unescapeLiteral(match[4]))
		}
		if match[2] == RDFType {
			facts = append(facts, subject+" is a "+object)
		} else {
			facts = append(facts, subject+" — "+labelOf(match[2])+" → "+object)
		}
		if len(facts) >= limit {
			break
		}
	}
	return strings.Join(facts, "; ")
}

func labelOf(value string) string {
	decoded, err := url.PathUnescape(value)
	if err != nil {
		decoded = value
	}
	parts := strings.FieldsFunc(decoded, func(r rune) bool {
		return r == ':' || r == '/' || r == '#'
	})
	local := decoded
	if len(parts) > 0 {
		local = parts[len(parts)-1]
	}
	return strings.TrimSpace(strings.ReplaceAll(local, "-", " "))
}

func unescapeLiteral(value string) string {
	replacer := strings.NewReplacer(`\\`, `\`, `\"`, `"`, `\n`, "\n", `\r`, "\r", `\t`, "\t")
	return replacer.Replace(value)
}
