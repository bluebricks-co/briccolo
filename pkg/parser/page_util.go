package parser

import "strings"

// SanitizePagePart replaces characters that are not alphanumeric, dash, underscore,
// or dot with underscores, producing a safe page ID segment.
func SanitizePagePart(value string) string {
	var b strings.Builder
	for _, r := range value {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '-', r == '_', r == '.':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "item"
	}
	return b.String()
}

// PageID builds a colon-separated page ID from a node ID and path segments.
// Each segment is sanitized before joining.
func PageID(nodeID string, parts ...string) string {
	var b strings.Builder
	b.WriteString("page:")
	b.WriteString(nodeID)
	for _, part := range parts {
		b.WriteByte(':')
		b.WriteString(SanitizePagePart(part))
	}
	return b.String()
}

// AppendPath returns a new slice with each part sanitized and appended.
func AppendPath(path []string, parts ...string) []string {
	next := append([]string{}, path...)
	for _, part := range parts {
		next = append(next, SanitizePagePart(part))
	}
	return next
}
