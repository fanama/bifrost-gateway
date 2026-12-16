package rag

import (
	"regexp"
	"strings"
)

var htmlHeadingPattern = regexp.MustCompile(`(?is)<h([1-6])[^>]*>(.*?)</h[1-6]>`)
var htmlTagPattern = regexp.MustCompile(`<[^>]+>`)

type structuralSegment struct {
	heading bool
	level   int
	text    string
}

// ChunkStructural groups text under its Markdown or HTML heading hierarchy.
// Every passage carries the full heading path ("Guide › Install") as its first
// line and the section body is split recursively when it exceeds the size.
func ChunkStructural(text string, size, overlap int) []string {
	size, overlap = normalizeWindow(size, overlap)
	builder := &structuralBuilder{size: size, overlap: overlap}
	for _, segment := range structuralSegments(text) {
		if segment.heading {
			builder.enter(segment.level, segment.text)
			continue
		}
		builder.pending = joinParagraph(builder.pending, segment.text)
	}
	builder.emit()
	return builder.chunks
}

type structuralBuilder struct {
	size    int
	overlap int
	chunks  []string
	stack   []string
	pending string
}

func (b *structuralBuilder) enter(level int, title string) {
	b.emit()
	keep := level - 1
	if keep < 0 {
		keep = 0
	}
	if keep > len(b.stack) {
		keep = len(b.stack)
	}
	b.stack = append(append([]string{}, b.stack[:keep]...), title)
}

func (b *structuralBuilder) emit() {
	if strings.TrimSpace(b.pending) == "" {
		return
	}
	heading := strings.Join(b.stack, " › ")
	for _, piece := range SplitText(b.pending, b.size, b.overlap) {
		b.chunks = append(b.chunks, joinHeading(heading, piece))
	}
	b.pending = ""
}

func joinParagraph(current, addition string) string {
	addition = strings.TrimSpace(addition)
	if addition == "" {
		return current
	}
	if current == "" {
		return addition
	}
	return current + "\n\n" + addition
}

func structuralSegments(text string) []structuralSegment {
	segments := markdownSegments(text)
	for _, segment := range segments {
		if segment.heading {
			return segments
		}
	}
	if html := htmlSegments(text); hasHeading(html) {
		return html
	}
	return segments
}

func hasHeading(segments []structuralSegment) bool {
	for _, segment := range segments {
		if segment.heading {
			return true
		}
	}
	return false
}

func markdownSegments(text string) []structuralSegment {
	var segments []structuralSegment
	var body []string
	fence := ""
	flush := func() {
		if len(body) > 0 {
			segments = append(segments, structuralSegment{text: strings.Join(body, "\n")})
			body = nil
		}
	}
	for _, line := range strings.Split(text, "\n") {
		fence = fenceAfter(line, fence)
		if fence == "" && isHeadingLine(line) {
			flush()
			level, title := headingParts(line)
			segments = append(segments, structuralSegment{heading: true, level: level, text: title})
			continue
		}
		body = append(body, line)
	}
	flush()
	return segments
}

func headingParts(line string) (int, string) {
	trimmed := strings.TrimSpace(line)
	level := 0
	for level < len(trimmed) && trimmed[level] == '#' {
		level++
	}
	title := strings.TrimSpace(strings.TrimRight(strings.TrimSpace(trimmed[level:]), "#"))
	return level, title
}

func htmlSegments(text string) []structuralSegment {
	var segments []structuralSegment
	cursor := 0
	for _, match := range htmlHeadingPattern.FindAllStringSubmatchIndex(text, -1) {
		if before := strings.TrimSpace(text[cursor:match[0]]); before != "" {
			segments = append(segments, structuralSegment{text: before})
		}
		level := int(text[match[2]] - '0')
		title := htmlTagPattern.ReplaceAllString(text[match[4]:match[5]], " ")
		segments = append(segments, structuralSegment{heading: true, level: level, text: strings.Join(strings.Fields(title), " ")})
		cursor = match[1]
	}
	if tail := strings.TrimSpace(text[cursor:]); tail != "" {
		segments = append(segments, structuralSegment{text: tail})
	}
	return segments
}
