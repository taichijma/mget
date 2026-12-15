package nfo

import (
	"strings"
	"unicode/utf8"
)

// attr is one XML attribute; attributes keep their declared order.
type attr struct{ key, value string }

// xmlWriter is a minimal indented XML writer for NFO documents.
type xmlWriter struct {
	b     strings.Builder
	depth int
}

// document builds a complete document with an XML declaration and one root.
func document(root string, build func(*xmlWriter)) string {
	w := &xmlWriter{}
	w.b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`)
	w.block(root, nil, build)
	w.b.WriteByte('\n')
	return w.b.String()
}

// text writes <name>value</name>, omitted when value is empty.
func (w *xmlWriter) text(name, value string) *xmlWriter {
	if value != "" {
		w.element(name, nil, value)
	}
	return w
}

// element writes <name attrs>value</name>, even when value is empty.
func (w *xmlWriter) element(name string, attrs []attr, value string) *xmlWriter {
	w.open(name, attrs)
	escapeText(&w.b, value)
	w.b.WriteString("</" + name + ">")
	return w
}

// block writes <name attrs> with children indented one level deeper.
func (w *xmlWriter) block(name string, attrs []attr, children func(*xmlWriter)) *xmlWriter {
	w.open(name, attrs)
	w.depth++
	before := w.b.Len()
	children(w)
	w.depth--
	if w.b.Len() != before {
		w.newline()
	}
	w.b.WriteString("</" + name + ">")
	return w
}

func (w *xmlWriter) open(name string, attrs []attr) {
	w.newline()
	w.b.WriteString("<" + name)
	for _, a := range attrs {
		w.b.WriteString(" " + a.key + `="`)
		escapeAttr(&w.b, a.value)
		w.b.WriteByte('"')
	}
	w.b.WriteByte('>')
}

func (w *xmlWriter) newline() {
	w.b.WriteByte('\n')
	w.b.WriteString(strings.Repeat("  ", w.depth))
}

func escapeText(b *strings.Builder, s string) { escape(b, s, false) }
func escapeAttr(b *strings.Builder, s string) { escape(b, s, true) }

// escape writes s with markup characters escaped. Characters that XML 1.0
// forbids (most C0 controls, which do show up in TMDB overviews) are dropped
// because a single one makes Kodi reject the whole file.
func escape(b *strings.Builder, s string, inAttr bool) {
	for _, r := range s {
		switch {
		case r == '&':
			b.WriteString("&amp;")
		case r == '<':
			b.WriteString("&lt;")
		case r == '>':
			b.WriteString("&gt;")
		case r == '"' && inAttr:
			b.WriteString("&quot;")
		case !isXMLChar(r):
		default:
			b.WriteRune(r)
		}
	}
}

func isXMLChar(r rune) bool {
	switch {
	case r == utf8.RuneError:
		return false
	case r == '\t' || r == '\n' || r == '\r':
		return true
	case r < 0x20:
		return false
	case r >= 0xD800 && r <= 0xDFFF, r == 0xFFFE, r == 0xFFFF:
		return false
	}
	return true
}
