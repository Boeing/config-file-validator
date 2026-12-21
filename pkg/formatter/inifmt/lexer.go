package inifmt

import "bytes"

// TokenKind identifies the type of an INI file token.
type TokenKind int

const (
	// TokWhitespace is horizontal whitespace (spaces, tabs).
	TokWhitespace TokenKind = iota
	// TokNewline is a line ending (\n, \r\n, or bare \r).
	TokNewline
	// TokComment is a comment line (# or ; through end of line, not including newline).
	TokComment
	// TokSection is a section header ([name]).
	TokSection
	// TokKey is the key portion of a key-value pair.
	TokKey
	// TokSeparator is the key-value separator (= or :) with surrounding whitespace.
	TokSeparator
	// TokValue is the value portion of a key-value pair.
	TokValue
	// TokContinuation is a line continuing the previous value: an indented
	// line (Python configparser style), minus the key line's own indentation,
	// or a line after a value ending in a backslash, minus its indentation.
	TokContinuation
)

// Token represents a single lexical token in an INI file.
type Token struct {
	Kind TokenKind
	Raw  []byte
}

// tokenize lexes INI source into a flat token stream.
// Every byte in src is accounted for in exactly one token.
//
// INI file structure is line-based:
//   - Comment line: optional whitespace + (# or ;) + content + newline
//   - Blank line: optional whitespace + newline
//   - Section header: optional whitespace + [name] + newline
//   - Key-value line: key + separator + value + newline
//   - Continuation line: indented deeper than the key-value line above it,
//     or any line after a value that ends in a backslash
func tokenize(src []byte) []Token {
	var tokens []Token
	pos := 0
	// Indentation of the key-value line whose value is still open, or -1.
	keyIndent := -1
	// Whether the previous line ended its value with a backslash, so the
	// next line continues that value.
	backslashOpen := false

	for pos < len(src) {
		// Consume leading whitespace on this line (spaces, tabs).
		wsStart := pos
		for pos < len(src) && (src[pos] == ' ' || src[pos] == '\t') {
			pos++
		}
		lineEnd := pos >= len(src) || src[pos] == '\n' || src[pos] == '\r'

		if keyIndent >= 0 && pos-wsStart > keyIndent && !lineEnd {
			// The validator blanks this line before ini.v1 reads it, so it
			// also ends any backslash continuation.
			backslashOpen = false
			if keyIndent > 0 {
				tokens = append(tokens, Token{Kind: TokWhitespace, Raw: src[wsStart : wsStart+keyIndent]})
			}
			start := wsStart + keyIndent
			for pos < len(src) && src[pos] != '\n' && src[pos] != '\r' {
				pos++
			}
			tokens = append(tokens, Token{Kind: TokContinuation, Raw: src[start:pos]})
			pos = consumeNewline(src, pos, &tokens)
			if string(tokens[len(tokens)-1].Raw) == "\r" {
				keyIndent = -1
			}
			continue
		}
		// After a value ending in a backslash, ini.v1 (which the validator
		// uses) and git read the next line as more of that value, whatever it
		// holds, until a blank line or a line not ending in a backslash.
		// Keep it verbatim so formatting cannot change the value.
		if backslashOpen && lineEnd {
			// The blank line ends the value. Keep it with the value so the
			// line after it is not pulled into the value.
			if pos > wsStart {
				tokens = append(tokens, Token{Kind: TokWhitespace, Raw: src[wsStart:pos]})
			}
			tokens = append(tokens, Token{Kind: TokContinuation, Raw: src[pos:pos]})
			backslashOpen = false
			pos = consumeNewline(src, pos, &tokens)
			if string(tokens[len(tokens)-1].Raw) == "\r" {
				keyIndent = -1
			}
			continue
		}
		if backslashOpen {
			start := pos
			for pos < len(src) && src[pos] != '\n' && src[pos] != '\r' {
				pos++
			}
			if start > wsStart {
				tokens = append(tokens, Token{Kind: TokWhitespace, Raw: src[wsStart:start]})
			}
			line := src[start:pos]
			tokens = append(tokens, Token{Kind: TokContinuation, Raw: line})
			backslashOpen = endsWithBackslash(line)
			// Track indentation as the validator does for a line that is not
			// indented deeper than the key.
			switch line[0] {
			case '#', ';':
			case '[':
				keyIndent = -1
			default:
				keyIndent = start - wsStart
			}
			pos = consumeNewline(src, pos, &tokens)
			if string(tokens[len(tokens)-1].Raw) == "\r" {
				keyIndent = -1
				backslashOpen = false
			}
			continue
		}
		backslashOpen = false
		// A blank or comment line between continuation lines stays in the
		// value, as in Python configparser.
		if keyIndent >= 0 && (lineEnd || src[pos] == '#' || src[pos] == ';') && continuesValue(src, pos, keyIndent) {
			start := pos
			for pos < len(src) && src[pos] != '\n' && src[pos] != '\r' {
				pos++
			}
			tokens = append(tokens, Token{Kind: TokContinuation, Raw: src[start:pos]})
			pos = consumeNewline(src, pos, &tokens)
			if string(tokens[len(tokens)-1].Raw) == "\r" {
				keyIndent = -1
			}
			continue
		}
		if lineEnd || src[pos] == '#' || src[pos] == ';' || src[pos] == '[' {
			keyIndent = -1
		} else {
			keyIndent = pos - wsStart
		}

		if pos > wsStart {
			tokens = append(tokens, Token{Kind: TokWhitespace, Raw: src[wsStart:pos]})
		}

		// End of input after whitespace.
		if pos >= len(src) {
			break
		}

		// Determine line type by first non-whitespace character.
		switch src[pos] {
		case '\n':
			tokens = append(tokens, Token{Kind: TokNewline, Raw: src[pos : pos+1]})
			pos++

		case '\r':
			if pos+1 < len(src) && src[pos+1] == '\n' {
				tokens = append(tokens, Token{Kind: TokNewline, Raw: src[pos : pos+2]})
				pos += 2
			} else {
				tokens = append(tokens, Token{Kind: TokNewline, Raw: src[pos : pos+1]})
				pos++
			}

		case '#', ';':
			// Comment — consume through end of line (not including newline).
			start := pos
			for pos < len(src) && src[pos] != '\n' && src[pos] != '\r' {
				pos++
			}
			tokens = append(tokens, Token{Kind: TokComment, Raw: src[start:pos]})

		case '[':
			// Section header — consume to end of line (includes any trailing
			// content after the closing ], such as inline comments).
			start := pos
			for pos < len(src) && src[pos] != '\n' && src[pos] != '\r' {
				pos++
			}
			tokens = append(tokens, Token{Kind: TokSection, Raw: src[start:pos]})

		default:
			// Key-value line.
			kv := tokenizeKeyValue(src, &pos)
			tokens = append(tokens, kv...)
			if n := len(kv); n > 0 && kv[n-1].Kind == TokValue {
				backslashOpen = continuesOnNextLine(kv[n-1].Raw)
			}
		}
		if !lineEnd {
			pos = consumeNewline(src, pos, &tokens)
		}
		// ini.v1 only splits lines on LF, so a bare CR never starts a continuation.
		if n := len(tokens); n > 0 && tokens[n-1].Kind == TokNewline && string(tokens[n-1].Raw) == "\r" {
			keyIndent = -1
			backslashOpen = false
		}
	}

	// A value still open at the end of input gets the blank line that would
	// end it, so it cannot take in the next key if sorting moves it up. The
	// final newline handling trims that line again when the value stays last.
	if backslashOpen {
		tokens = append(tokens, Token{Kind: TokContinuation, Raw: src[pos:pos]})
	}

	return tokens
}

// continuesOnNextLine reports whether ini.v1 reads the line after a value as
// more of it: the value ends in a backslash and is not a """ or ` quoted
// value, which ini.v1 reads by its own rules.
func continuesOnNextLine(value []byte) bool {
	if bytes.HasPrefix(value, []byte(`"""`)) || bytes.HasPrefix(value, []byte("`")) {
		return false
	}
	return endsWithBackslash(value)
}

// endsWithBackslash reports whether line, ignoring surrounding whitespace,
// ends in a backslash.
func endsWithBackslash(line []byte) bool {
	line = bytes.TrimSpace(line)
	return len(line) > 0 && line[len(line)-1] == '\\'
}

// continuesValue reports whether the first line after the one at pos that
// is not blank or a comment is indented deeper than keyIndent.
func continuesValue(src []byte, pos, keyIndent int) bool {
	for {
		for pos < len(src) && src[pos] != '\n' {
			pos++
		}
		if pos >= len(src) {
			return false
		}
		pos++
		start := pos
		for pos < len(src) && (src[pos] == ' ' || src[pos] == '\t') {
			pos++
		}
		if pos >= len(src) {
			return false
		}
		if src[pos] == '\n' || src[pos] == '\r' {
			continue
		}
		if pos-start > keyIndent {
			return true
		}
		if src[pos] != '#' && src[pos] != ';' {
			return false
		}
	}
}

// consumeNewline appends the line ending at pos, if any, and returns the
// position after it.
func consumeNewline(src []byte, pos int, tokens *[]Token) int {
	switch {
	case pos+1 < len(src) && src[pos] == '\r' && src[pos+1] == '\n':
		*tokens = append(*tokens, Token{Kind: TokNewline, Raw: src[pos : pos+2]})
		return pos + 2
	case pos < len(src) && (src[pos] == '\n' || src[pos] == '\r'):
		*tokens = append(*tokens, Token{Kind: TokNewline, Raw: src[pos : pos+1]})
		return pos + 1
	}
	return pos
}

// tokenizeKeyValue lexes a key-value line starting at the key.
// Returns tokens for: key, separator, value.
// Advances pos past the entire entry (not including the trailing newline).
func tokenizeKeyValue(src []byte, pos *int) []Token {
	var tokens []Token

	// Lex key: characters until separator (=, :) or whitespace before separator.
	// INI keys do not support escape sequences — backslashes are literal.
	keyStart := *pos
	for *pos < len(src) {
		b := src[*pos]
		if b == '=' || b == ':' || b == '\n' || b == '\r' {
			break
		}
		// Whitespace might be before separator — lookahead.
		if b == ' ' || b == '\t' {
			// Look ahead past whitespace for a separator.
			ahead := *pos
			for ahead < len(src) && (src[ahead] == ' ' || src[ahead] == '\t') {
				ahead++
			}
			if ahead < len(src) && (src[ahead] == '=' || src[ahead] == ':') {
				break // whitespace is part of separator
			}
			// No separator found ahead — this whitespace is embedded in the key.
			// ini.v1 allows keys with spaces (e.g., "my key = val").
			// Include the whitespace in the key token and continue scanning.
			*pos++
			continue
		}
		*pos++
	}
	if *pos > keyStart {
		tokens = append(tokens, Token{Kind: TokKey, Raw: src[keyStart:*pos]})
	}

	// Lex separator: optional whitespace + (= or :) + optional whitespace.
	sepStart := *pos
	// Skip whitespace before separator character.
	for *pos < len(src) && (src[*pos] == ' ' || src[*pos] == '\t') {
		*pos++
	}
	// Consume separator character.
	if *pos < len(src) && (src[*pos] == '=' || src[*pos] == ':') {
		*pos++
		// Skip whitespace after separator character.
		for *pos < len(src) && (src[*pos] == ' ' || src[*pos] == '\t') {
			*pos++
		}
	}
	if *pos > sepStart {
		tokens = append(tokens, Token{Kind: TokSeparator, Raw: src[sepStart:*pos]})
	}

	// Lex value: everything until end of line.
	// Quoted values may contain CR/LF — scan to matching close quote first.
	valueStart := *pos
	if *pos < len(src) && (src[*pos] == '"' || src[*pos] == '\'') {
		// Quoted value — scan to closing quote. CR/LF inside are content.
		quote := src[*pos]
		*pos++ // skip opening quote
		for *pos < len(src) && src[*pos] != quote {
			*pos++
		}
		if *pos < len(src) {
			*pos++ // skip closing quote
		}
		// After closing quote, consume remainder to end of line.
		for *pos < len(src) && src[*pos] != '\n' && src[*pos] != '\r' {
			*pos++
		}
	} else {
		// Unquoted value — scan to line end.
		for *pos < len(src) && src[*pos] != '\n' && src[*pos] != '\r' {
			*pos++
		}
	}
	if *pos > valueStart {
		tokens = append(tokens, Token{Kind: TokValue, Raw: src[valueStart:*pos]})
	}

	return tokens
}

// withoutContinuations rebuilds the source with continuation lines left
// empty, so ini.v1 checks the keys while continuations stay part of their value.
func withoutContinuations(tokens []Token) []byte {
	var buf []byte
	for _, t := range tokens {
		if t.Kind != TokContinuation {
			buf = append(buf, t.Raw...)
		}
	}
	return buf
}
