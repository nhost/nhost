// Package knowledge indexes local documents for keyword and semantic retrieval.
package knowledge

import (
	"context"
	"fmt"
	"io/fs"
	"path"
	"strings"
	"unicode/utf8"
)

// Chunk contains a passage and its one-based, inclusive source line range.
type Chunk struct {
	Path      string `json:"path"`
	Heading   string `json:"heading,omitempty"`
	StartLine int    `json:"start_line"`
	EndLine   int    `json:"end_line"`
	Text      string `json:"text"`
}

const maxChunkBytes = 4096

type section struct {
	start   int
	end     int
	heading string
}

func readChunks(ctx context.Context, files fs.FS) ([]Chunk, error) {
	var chunks []Chunk

	err := fs.WalkDir(files, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return fmt.Errorf("walking %q: %w", name, err)
		}

		if err := ctx.Err(); err != nil {
			return fmt.Errorf("reading documents: %w", err)
		}

		ext := strings.ToLower(path.Ext(name))
		if !entry.Type().IsRegular() || (ext != ".txt" && ext != ".md") {
			return nil
		}

		data, err := fs.ReadFile(files, name)
		if err != nil {
			return fmt.Errorf("reading %q: %w", name, err)
		}

		if !utf8.Valid(data) {
			return fmt.Errorf("%q is not valid UTF-8: %w", name, errInvalidDocument)
		}

		chunks = append(chunks, documentChunks(name, string(data), ext == ".md")...)

		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("loading document corpus: %w", err)
	}

	return chunks, nil
}

func documentChunks(name, text string, markdown bool) []Chunk {
	lines := strings.Split(text, "\n")

	var sections []section

	if markdown {
		sections = markdownSections(lines)
	} else {
		sections = textSections(lines)
	}

	var chunks []Chunk
	for _, section := range sections {
		chunks = appendSectionChunks(chunks, name, lines, section)
	}

	return chunks
}

func textSections(lines []string) []section {
	var sections []section

	start := 0

	for i, line := range lines {
		if strings.TrimSpace(line) != "" {
			continue
		}

		if start < i {
			sections = append(sections, section{start: start, end: i, heading: ""})
		}

		start = i + 1
	}

	return append(sections, section{start: start, end: len(lines), heading: ""})
}

func markdownSections(lines []string) []section {
	var (
		sections []section
		current  section
		fence    string
	)

	for i, line := range lines {
		line = markdownLine(line)
		marker := fenceMarker(line)

		if fence != "" {
			if strings.HasPrefix(marker, fence) && line == marker {
				fence = ""
			}

			continue
		}

		if marker != "" {
			fence = marker

			continue
		}

		heading, ok := markdownHeading(line)
		if !ok {
			continue
		}

		current.end = i
		sections = append(sections, current)
		current = section{start: i, end: i, heading: heading}
	}

	current.end = len(lines)

	return append(sections, current)
}

func markdownLine(line string) string {
	const maxIndent = 3

	content := strings.TrimLeft(line, " ")
	if len(line)-len(content) > maxIndent || strings.HasPrefix(content, "\t") {
		return ""
	}

	return strings.TrimRight(content, " \t\r")
}

func fenceMarker(line string) string {
	const minFenceLength = 3

	if line == "" || (line[0] != '`' && line[0] != '~') {
		return ""
	}

	marker := line[:1]
	length := len(line) - len(strings.TrimLeft(line, marker))

	if length < minFenceLength {
		return ""
	}

	return line[:length]
}

func markdownHeading(line string) (string, bool) {
	const maxHeadingLevel = 6

	rest := strings.TrimLeft(line, "#")
	level := len(line) - len(rest)

	if level == 0 || level > maxHeadingLevel || (rest != "" && rest[0] != ' ' && rest[0] != '\t') {
		return "", false
	}

	title := strings.TrimRight(rest, "#")
	if strings.HasSuffix(title, " ") || strings.HasSuffix(title, "\t") {
		rest = title
	}

	return strings.TrimSpace(rest), true
}

func appendSectionChunks(chunks []Chunk, name string, lines []string, section section) []Chunk {
	start := section.start
	size := 0

	for i := section.start; i < section.end; i++ {
		line := lines[i]
		if len(line) > maxChunkBytes {
			chunks = appendLines(chunks, name, section.heading, lines, start, i)
			chunks = appendLongLine(chunks, name, section.heading, line, i+1)
			start, size = i+1, 0

			continue
		}

		if start < i && size+1+len(line) > maxChunkBytes {
			chunks = appendLines(chunks, name, section.heading, lines, start, i)
			start, size = i, 0
		}

		if start < i {
			size++
		}

		size += len(line)
	}

	return appendLines(chunks, name, section.heading, lines, start, section.end)
}

func appendLines(chunks []Chunk, name, heading string, lines []string, start, end int) []Chunk {
	for start < end && strings.TrimSpace(lines[start]) == "" {
		start++
	}

	for start < end && strings.TrimSpace(lines[end-1]) == "" {
		end--
	}

	if start == end {
		return chunks
	}

	return append(chunks, Chunk{
		Path:      name,
		Heading:   heading,
		StartLine: start + 1,
		EndLine:   end,
		Text:      strings.Join(lines[start:end], "\n"),
	})
}

func appendLongLine(chunks []Chunk, name, heading, line string, number int) []Chunk {
	for line != "" {
		end := min(len(line), maxChunkBytes)

		for end < len(line) && !utf8.RuneStart(line[end]) {
			end--
		}

		text := line[:end]
		line = line[end:]

		if strings.TrimSpace(text) != "" {
			chunks = append(chunks, Chunk{
				Path:      name,
				Heading:   heading,
				StartLine: number,
				EndLine:   number,
				Text:      text,
			})
		}
	}

	return chunks
}
