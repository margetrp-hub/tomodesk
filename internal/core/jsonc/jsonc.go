package jsonc

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

// Prop describes the byte offsets of one top-level key/value pair in JSON/JSONC.
type Prop struct {
	KeyStart int
	KeyEnd   int
	Key      string
	ColonIdx int
	ValStart int
	ValEnd   int
	HasComma bool
	CommaIdx int
}

func skipWSAndComments(s string, i int) int {
	n := len(s)
	for i < n {
		c := s[i]
		if c == ' ' || c == '\t' || c == '\r' || c == '\n' {
			i++
			continue
		}
		if c == '/' && i+1 < n {
			if s[i+1] == '/' {
				i += 2
				for i < n && s[i] != '\n' {
					i++
				}
				continue
			}
			if s[i+1] == '*' {
				i += 2
				for i+1 < n && !(s[i] == '*' && s[i+1] == '/') {
					i++
				}
				if i+1 < n {
					i += 2
				} else {
					i = n
				}
				continue
			}
		}
		break
	}
	return i
}

func scanString(s string, i int) (decoded string, endIdx int, ok bool) {
	if i >= len(s) || s[i] != '"' {
		return "", 0, false
	}
	j := i + 1
	for j < len(s) {
		if s[j] == '\\' {
			j += 2
			continue
		}
		if s[j] == '"' {
			endIdx = j + 1
			if err := json.Unmarshal([]byte(s[i:endIdx]), &decoded); err != nil {
				decoded = s[i+1 : j]
			}
			return decoded, endIdx, true
		}
		j++
	}
	return "", 0, false
}

func scanValueEnd(s string, i int) (int, bool) {
	i = skipWSAndComments(s, i)
	if i >= len(s) {
		return 0, false
	}
	switch s[i] {
	case '"':
		_, end, ok := scanString(s, i)
		return end, ok
	case '{', '[':
		depth := 1
		j := i + 1
		for j < len(s) && depth > 0 {
			if s[j] == '"' {
				_, end, ok := scanString(s, j)
				if !ok {
					return 0, false
				}
				j = end
				continue
			}
			if s[j] == '/' && j+1 < len(s) && (s[j+1] == '/' || s[j+1] == '*') {
				j = skipWSAndComments(s, j)
				continue
			}
			if s[j] == '{' || s[j] == '[' {
				depth++
			} else if s[j] == '}' || s[j] == ']' {
				depth--
			}
			j++
		}
		return j, depth == 0
	default:
		j := i
		for j < len(s) {
			c := s[j]
			if c == ' ' || c == '\t' || c == '\r' || c == '\n' || c == ',' || c == '}' || c == ']' {
				break
			}
			if c == '/' && j+1 < len(s) && (s[j+1] == '/' || s[j+1] == '*') {
				break
			}
			j++
		}
		return j, j > i
	}
}

// NormalizeToJSON strips line/block comments and trailing commas from JSONC so standard encoding/json can parse it.
func NormalizeToJSON(s string) string {
	s = strings.TrimPrefix(s, "\xEF\xBB\xBF")
	var b strings.Builder
	b.Grow(len(s))
	n := len(s)
	for i := 0; i < n; {
		if s[i] == '"' {
			_, end, ok := scanString(s, i)
			if !ok {
				b.WriteByte(s[i])
				i++
				continue
			}
			b.WriteString(s[i:end])
			i = end
			continue
		}
		if s[i] == '/' && i+1 < n {
			if s[i+1] == '/' {
				i += 2
				for i < n && s[i] != '\n' {
					i++
				}
				continue
			}
			if s[i+1] == '*' {
				i += 2
				for i+1 < n && !(s[i] == '*' && s[i+1] == '/') {
					i++
				}
				if i+1 < n {
					i += 2
				} else {
					i = n
				}
				continue
			}
		}
		b.WriteByte(s[i])
		i++
	}
	noComm := b.String()
	var out strings.Builder
	out.Grow(len(noComm))
	for i := 0; i < len(noComm); {
		if noComm[i] == '"' {
			_, end, ok := scanString(noComm, i)
			if ok {
				out.WriteString(noComm[i:end])
				i = end
				continue
			}
		}
		if noComm[i] == ',' {
			j := i + 1
			for j < len(noComm) && (noComm[j] == ' ' || noComm[j] == '\t' || noComm[j] == '\r' || noComm[j] == '\n') {
				j++
			}
			if j < len(noComm) && (noComm[j] == '}' || noComm[j] == ']') {
				i++
				continue
			}
		}
		out.WriteByte(noComm[i])
		i++
	}
	return out.String()
}

// ParseObject parses top-level properties of a JSON/JSONC object without stripping comments.
func ParseObject(s string) (openBrace, closeBrace int, props []Prop, err error) {
	i := skipWSAndComments(s, 0)
	if i >= len(s) || s[i] != '{' {
		return 0, 0, nil, fmt.Errorf("JSON/JSONC 根节点不是对象")
	}
	openBrace = i
	i++
	for {
		i = skipWSAndComments(s, i)
		if i >= len(s) {
			return 0, 0, nil, fmt.Errorf("JSON/JSONC 对象缺少闭合大括号")
		}
		if s[i] == '}' {
			closeBrace = i
			return openBrace, closeBrace, props, nil
		}
		if s[i] != '"' {
			return 0, 0, nil, fmt.Errorf("JSON/JSONC 键名格式非法")
		}
		keyStart := i
		keyName, keyEnd, ok := scanString(s, i)
		if !ok {
			return 0, 0, nil, fmt.Errorf("JSON/JSONC 键名未闭合")
		}
		colon := skipWSAndComments(s, keyEnd)
		if colon >= len(s) || s[colon] != ':' {
			return 0, 0, nil, fmt.Errorf("JSON/JSONC 缺少冒号")
		}
		valStart := skipWSAndComments(s, colon+1)
		valEnd, ok := scanValueEnd(s, valStart)
		if !ok {
			return 0, 0, nil, fmt.Errorf("JSON/JSONC 属性值非法 (%s)", keyName)
		}
		p := Prop{
			KeyStart: keyStart,
			KeyEnd:   keyEnd,
			Key:      keyName,
			ColonIdx: colon,
			ValStart: valStart,
			ValEnd:   valEnd,
		}
		after := skipWSAndComments(s, valEnd)
		if after < len(s) && s[after] == ',' {
			p.HasComma = true
			p.CommaIdx = after
			i = after + 1
		} else {
			i = after
		}
		props = append(props, p)
	}
}

func detectIndent(s string, pos int, fallback string) string {
	lineStart := strings.LastIndexByte(s[:pos], '\n')
	if lineStart < 0 {
		return fallback
	}
	prefix := s[lineStart+1 : pos]
	for i := 0; i < len(prefix); i++ {
		if prefix[i] != ' ' && prefix[i] != '\t' {
			return fallback
		}
	}
	if prefix == "" {
		return fallback
	}
	return prefix
}

// GetRawField extracts the raw JSON value slice for top-level key in JSON/JSONC content.
func GetRawField(content, key string) (string, bool) {
	clean := strings.TrimPrefix(content, "\xEF\xBB\xBF")
	if strings.TrimSpace(clean) == "" {
		return "", false
	}
	_, _, props, err := ParseObject(clean)
	if err != nil {
		return "", false
	}
	for _, p := range props {
		if p.Key == key {
			return clean[p.ValStart:p.ValEnd], true
		}
	}
	return "", false
}

// GetStringField decodes a top-level string field from JSON/JSONC content.
func GetStringField(content, key string) (string, bool) {
	raw, ok := GetRawField(content, key)
	if !ok {
		return "", false
	}
	var val string
	if err := json.Unmarshal([]byte(raw), &val); err != nil {
		return "", false
	}
	return val, true
}

// MarshalInlineValue encodes v as indented inline JSON without HTML escaping or trailing newline.
func MarshalInlineValue(v any, indent string) (string, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if indent != "" {
		enc.SetIndent(indent, "  ")
	}
	if err := enc.Encode(v); err != nil {
		return "", err
	}
	return strings.TrimSuffix(buf.String(), "\n"), nil
}

// SetRawField updates or appends top-level key in JSON/JSONC while preserving comments and formatting.
func SetRawField(content, key, rawValJSON, defaultIndent string) (string, error) {
	hasBOM := strings.HasPrefix(content, "\xEF\xBB\xBF")
	s := strings.TrimPrefix(content, "\xEF\xBB\xBF")
	nl := "\n"
	if strings.Contains(s, "\r\n") {
		nl = "\r\n"
	}
	if strings.TrimSpace(s) == "" {
		s = "{}" + nl
	}
	openBrace, closeBrace, props, err := ParseObject(s)
	if err != nil {
		return "", err
	}
	for _, p := range props {
		if p.Key == key {
			out := s[:p.ValStart] + rawValJSON + s[p.ValEnd:]
			if hasBOM {
				out = "\xEF\xBB\xBF" + out
			}
			return out, nil
		}
	}

	keyBytes, _ := json.Marshal(key)
	keyLit := string(keyBytes)
	if defaultIndent == "" {
		defaultIndent = "  "
	}

	var out string
	if len(props) == 0 {
		inner := s[openBrace+1 : closeBrace]
		closeIndent := strings.TrimSuffix(defaultIndent, "  ")
		if strings.TrimSpace(inner) == "" {
			out = s[:openBrace+1] + nl + defaultIndent + keyLit + ": " + rawValJSON + nl + closeIndent + s[closeBrace:]
		} else {
			trimmedRight := strings.TrimRight(inner, " \t\r\n")
			out = s[:openBrace+1] + trimmedRight + nl + defaultIndent + keyLit + ": " + rawValJSON + nl + closeIndent + s[closeBrace:]
		}
	} else {
		last := props[len(props)-1]
		indent := detectIndent(s, last.KeyStart, defaultIndent)
		closeIndent := ""
		if lineStart := strings.LastIndexByte(s[:closeBrace], '\n'); lineStart >= 0 {
			cand := s[lineStart+1 : closeBrace]
			if strings.Trim(cand, " \t") == "" {
				closeIndent = cand
			}
		}
		entry := indent + keyLit + ": " + rawValJSON
		if last.HasComma {
			beforeClose := strings.TrimRight(s[:closeBrace], " \t")
			if !strings.HasSuffix(beforeClose, "\n") {
				beforeClose += nl
			}
			out = beforeClose + entry + nl + closeIndent + s[closeBrace:]
		} else {
			tail := s[last.ValEnd:closeBrace]
			tailTrimRight := strings.TrimRight(tail, " \t")
			if !strings.HasSuffix(tailTrimRight, "\n") {
				tailTrimRight += nl
			}
			out = s[:last.ValEnd] + "," + tailTrimRight + entry + nl + closeIndent + s[closeBrace:]
		}
	}
	if hasBOM {
		out = "\xEF\xBB\xBF" + out
	}
	return out, nil
}

// SetField encodes val and updates/inserts key in JSON/JSONC content while preserving comments.
func SetField(content, key string, val any, defaultIndent string) (string, error) {
	if defaultIndent == "" {
		defaultIndent = "  "
	}
	raw, err := MarshalInlineValue(val, defaultIndent)
	if err != nil {
		return "", err
	}
	return SetRawField(content, key, raw, defaultIndent)
}

// DeleteField removes a top-level key from JSON/JSONC content while preserving surrounding comments.
func DeleteField(content, key string) (string, error) {
	hasBOM := strings.HasPrefix(content, "\xEF\xBB\xBF")
	s := strings.TrimPrefix(content, "\xEF\xBB\xBF")
	if strings.TrimSpace(s) == "" {
		return content, nil
	}
	_, _, props, err := ParseObject(s)
	if err != nil {
		return "", err
	}
	idx := -1
	for i, p := range props {
		if p.Key == key {
			idx = i
			break
		}
	}
	if idx < 0 {
		return content, nil
	}
	target := props[idx]
	delStart := target.KeyStart
	if lineStart := strings.LastIndexByte(s[:delStart], '\n'); lineStart >= 0 {
		if strings.Trim(s[lineStart+1:delStart], " \t") == "" {
			delStart = lineStart
		}
	}
	delEnd := target.ValEnd
	if target.HasComma {
		delEnd = target.CommaIdx + 1
	} else if idx > 0 && props[idx-1].HasComma {
		prevComma := props[idx-1].CommaIdx
		s = s[:prevComma] + s[prevComma+1:]
		delStart--
		delEnd--
	}
	for delEnd < len(s) && (s[delEnd] == ' ' || s[delEnd] == '\t') {
		delEnd++
	}
	out := s[:delStart] + s[delEnd:]
	if hasBOM {
		out = "\xEF\xBB\xBF" + out
	}
	return out, nil
}
