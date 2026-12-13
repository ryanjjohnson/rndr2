package main

import (
	"bytes"
	"strings"
)

// This is a deliberately small XML tag scanner written for 3MF. It is not a
// general XML parser: it has no entity or DTD support (both are refused), it
// ignores text content, and it hard-caps tag and text sizes. That is exactly
// the surface a hostile 3MF file can reach, and keeping it tiny keeps the
// attack surface auditable.

const (
	tokEOF   = iota
	tokStart // <name attrs>
	tokSelf  // <name attrs />
	tokEnd   // </name>
)

type xmlAttr struct {
	name  string
	value string
}

type xmlToken struct {
	kind  int
	name  string
	attrs []xmlAttr
}

func (t xmlToken) attr(name string) (string, bool) {
	for _, a := range t.attrs {
		if a.name == name {
			return a.value, true
		}
	}
	return "", false
}

// xmlScanner walks a byte slice, yielding tag tokens.
type xmlScanner struct {
	data    []byte
	pos     int
	maxTag  int // bytes allowed in one tag
	maxText int // bytes allowed in one text run
}

func newXMLScanner(data []byte, maxTag, maxText int) *xmlScanner {
	return &xmlScanner{data: data, maxTag: maxTag, maxText: maxText}
}

// Next returns the next token. Text, comments and processing instructions are
// consumed silently; only tags are returned. It never returns tokText.
func (s *xmlScanner) Next() (xmlToken, error) {
	for {
		if s.pos >= len(s.data) {
			return xmlToken{kind: tokEOF}, nil
		}
		if s.data[s.pos] != '<' {
			// Text run: skip it, but cap its length.
			start := s.pos
			for s.pos < len(s.data) && s.data[s.pos] != '<' {
				s.pos++
			}
			if s.pos-start > s.maxText {
				return xmlToken{}, errErr("XML text run exceeds %d bytes", s.maxText)
			}
			continue
		}
		// At a '<'.
		if s.pos+1 < len(s.data) {
			c2 := s.data[s.pos+1]
			if c2 == '!' {
				// Comment or declaration.
				if s.hasPrefix("<!--") {
					if err := s.skipComment(); err != nil {
						return xmlToken{}, err
					}
					continue
				}
				// Anything else starting with <! is a DTD (DOCTYPE, ENTITY,
				// ...), which is refused.
				return xmlToken{}, errErr("XML declarations and DTDs are not supported")
			}
			if c2 == '?' {
				if err := s.skipPI(); err != nil {
					return xmlToken{}, err
				}
				continue
			}
		}
		if s.hasPrefix("</") {
			return s.readEndTag()
		}
		return s.readStartTag()
	}
}

func (s *xmlScanner) hasPrefix(p string) bool {
	return len(s.data)-s.pos >= len(p) && string(s.data[s.pos:s.pos+len(p)]) == p
}

func (s *xmlScanner) skipComment() error {
	// s.pos is at "<!--". Find "-->".
	rest := s.data[s.pos+4:]
	idx := indexOf(rest, []byte("-->"))
	if idx < 0 {
		return errErr("unterminated XML comment")
	}
	s.pos += 4 + idx + 3
	return nil
}

func (s *xmlScanner) skipPI() error {
	// s.pos is at "<?". Find "?>".
	rest := s.data[s.pos+2:]
	idx := indexOf(rest, []byte("?>"))
	if idx < 0 {
		return errErr("unterminated XML processing instruction")
	}
	s.pos += 2 + idx + 2
	return nil
}

func (s *xmlScanner) readEndTag() (xmlToken, error) {
	s.pos += 2 // skip "</"
	nameStart := s.pos
	tagStart := s.pos - 2
	for s.pos < len(s.data) && s.data[s.pos] != '>' {
		s.pos++
		if s.pos-tagStart > s.maxTag {
			return xmlToken{}, errErr("XML tag exceeds %d bytes", s.maxTag)
		}
	}
	if s.pos >= len(s.data) {
		return xmlToken{}, errErr("unterminated XML end tag")
	}
	name := strings.TrimSpace(string(s.data[nameStart:s.pos]))
	s.pos++ // skip '>'
	if name == "" {
		return xmlToken{}, errErr("empty XML end tag")
	}
	return xmlToken{kind: tokEnd, name: localName(name)}, nil
}

func (s *xmlScanner) readStartTag() (xmlToken, error) {
	s.pos++ // skip '<'
	tagStart := s.pos - 1
	// Read the name.
	nameStart := s.pos
	for s.pos < len(s.data) && !isXMLSpace(s.data[s.pos]) && s.data[s.pos] != '>' && s.data[s.pos] != '/' {
		s.pos++
		if s.pos-tagStart > s.maxTag {
			return xmlToken{}, errErr("XML tag exceeds %d bytes", s.maxTag)
		}
	}
	name := string(s.data[nameStart:s.pos])
	if name == "" {
		return xmlToken{}, errErr("empty XML tag name")
	}
	tok := xmlToken{kind: tokStart, name: localName(name)}
	// Read attributes until '>' or '/>'.
	for {
		s.skipXMLSpace()
		if s.pos >= len(s.data) {
			return xmlToken{}, errErr("unterminated XML tag")
		}
		if s.data[s.pos] == '>' {
			s.pos++
			return tok, nil
		}
		if s.data[s.pos] == '/' {
			// Self-closing, but only if followed by '>'.
			if s.pos+1 < len(s.data) && s.data[s.pos+1] == '>' {
				s.pos += 2
				tok.kind = tokSelf
				return tok, nil
			}
			// A stray '/': treat it as part of the next attribute name boundary.
			s.pos++
			continue
		}
		a, err := s.readAttr(tagStart)
		if err != nil {
			return xmlToken{}, err
		}
		tok.attrs = append(tok.attrs, a)
	}
}

func (s *xmlScanner) readAttr(tagStart int) (xmlAttr, error) {
	nameStart := s.pos
	for s.pos < len(s.data) && !isXMLSpace(s.data[s.pos]) && s.data[s.pos] != '=' &&
		s.data[s.pos] != '>' && s.data[s.pos] != '/' {
		s.pos++
		if s.pos-tagStart > s.maxTag {
			return xmlAttr{}, errErr("XML tag exceeds %d bytes", s.maxTag)
		}
	}
	name := string(s.data[nameStart:s.pos])
	if name == "" {
		return xmlAttr{}, errErr("empty XML attribute name")
	}
	s.skipXMLSpace()
	if s.pos >= len(s.data) || s.data[s.pos] != '=' {
		// Attribute without a value: not valid in the data we care about, but
		// skip it rather than fail the whole file.
		return xmlAttr{name: localName(name)}, nil
	}
	s.pos++ // '='
	s.skipXMLSpace()
	if s.pos >= len(s.data) {
		return xmlAttr{}, errErr("unterminated XML attribute")
	}
	quote := s.data[s.pos]
	if quote != '"' && quote != '\'' {
		return xmlAttr{}, errErr("XML attribute value must be quoted")
	}
	s.pos++
	valStart := s.pos
	for s.pos < len(s.data) && s.data[s.pos] != quote {
		s.pos++
		if s.pos-tagStart > s.maxTag {
			return xmlAttr{}, errErr("XML tag exceeds %d bytes", s.maxTag)
		}
	}
	if s.pos >= len(s.data) {
		return xmlAttr{}, errErr("unterminated XML attribute value")
	}
	value := string(s.data[valStart:s.pos])
	s.pos++ // closing quote
	return xmlAttr{name: localName(name), value: value}, nil
}

func (s *xmlScanner) skipXMLSpace() {
	for s.pos < len(s.data) && isXMLSpace(s.data[s.pos]) {
		s.pos++
	}
}

func isXMLSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r'
}

// localName strips an optional namespace prefix: "p:path" -> "path".
func localName(name string) string {
	if i := strings.IndexByte(name, ':'); i >= 0 {
		return name[i+1:]
	}
	return name
}

func indexOf(haystack, needle []byte) int {
	return bytes.Index(haystack, needle)
}
