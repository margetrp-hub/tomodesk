package knowledgegraph

import (
	"regexp"
	"strings"
)

const MaxParseScanBytes = 64 * 1024

var (
	wikiLinkRe  = regexp.MustCompile(`\[\[([^\]|#]+)(?:#[^\]|]*)?(?:\|[^\]]*)?\]\]`)
	mdLinkRe    = regexp.MustCompile(`\[[^\]]+\]\(([^)#\s]+\.(?:md|markdown|mdc))(?:#[^)\s]*)?\)`)
	inlineTagRe = regexp.MustCompile(`(?:^|[\s,(（\[])#([\p{L}\p{N}_\-\/]{2,36})`)
	hexColorRe  = regexp.MustCompile(`^[0-9a-fA-F]{3,8}$`)
)

// ParsedMarkdown holds extracted Obsidian/Markdown graph metadata.
type ParsedMarkdown struct {
	Title     string
	Summary   string
	Tags      []string
	WikiLinks []string
	MdLinks   []string
}

func StripMarkdownFences(raw string) string {
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	var sb strings.Builder
	inFence := false
	for _, line := range lines {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "```") || strings.HasPrefix(trim, "~~~") {
			inFence = !inFence
			continue
		}
		if !inFence {
			sb.WriteString(line)
			sb.WriteByte('\n')
		}
	}
	return sb.String()
}

// ParseMarkdown extracts YAML frontmatter title/tags, H1 heading, summary, [[wikilinks]],
// relative Markdown links, and inline #tags while ignoring fenced code blocks.
func ParseMarkdown(raw, fallbackTitle string) ParsedMarkdown {
	res := ParsedMarkdown{Title: fallbackTitle}
	if len(raw) > MaxParseScanBytes {
		raw = raw[:MaxParseScanBytes]
	}
	norm := strings.ReplaceAll(raw, "\r\n", "\n")
	body := norm

	tagSet := map[string]bool{}
	addTag := func(t string) {
		t = strings.TrimSpace(strings.TrimPrefix(t, "#"))
		t = strings.Trim(t, `"'[](),;`)
		if len(t) < 2 || len(t) > 36 || hexColorRe.MatchString(t) {
			return
		}
		low := strings.ToLower(t)
		if !tagSet[low] {
			tagSet[low] = true
			res.Tags = append(res.Tags, t)
		}
	}

	if strings.HasPrefix(norm, "---\n") {
		if endIdx := strings.Index(norm[4:], "\n---"); endIdx >= 0 {
			fm := norm[4 : 4+endIdx]
			body = norm[4+endIdx+4:]
			inTagsList := false
			for _, fl := range strings.Split(fm, "\n") {
				trimmed := strings.TrimSpace(fl)
				if inTagsList {
					if strings.HasPrefix(trimmed, "- ") {
						addTag(strings.TrimPrefix(trimmed, "- "))
						continue
					}
					if trimmed != "" && !strings.HasPrefix(trimmed, "#") {
						inTagsList = false
					}
				}
				low := strings.ToLower(trimmed)
				if strings.HasPrefix(low, "title:") {
					val := strings.Trim(strings.TrimSpace(trimmed[6:]), `"'`)
					if val != "" {
						res.Title = val
					}
				} else if strings.HasPrefix(low, "tags:") {
					rest := strings.TrimSpace(trimmed[5:])
					if rest == "" {
						inTagsList = true
					} else {
						rest = strings.Trim(rest, "[]")
						for _, part := range strings.Split(rest, ",") {
							addTag(part)
						}
					}
				}
			}
		}
	}

	cleanBody := StripMarkdownFences(body)

	for _, line := range strings.Split(cleanBody, "\n") {
		t := strings.TrimSpace(line)
		if t == "" {
			continue
		}
		if strings.HasPrefix(t, "# ") {
			h := strings.TrimSpace(strings.TrimPrefix(t, "# "))
			if h != "" && res.Title == fallbackTitle {
				res.Title = h
			}
			continue
		}
		if res.Summary == "" && !strings.HasPrefix(t, "#") && !strings.HasPrefix(t, "<!--") && !strings.HasPrefix(t, "|") {
			s := strings.TrimLeft(t, "-*> ")
			runes := []rune(s)
			if len(runes) > 120 {
				s = string(runes[:120]) + "…"
			}
			res.Summary = s
		}
		if res.Summary != "" && res.Title != fallbackTitle {
			break
		}
	}

	seenWL := map[string]bool{}
	for _, m := range wikiLinkRe.FindAllStringSubmatch(cleanBody, 80) {
		if len(m) > 1 {
			t := strings.TrimSpace(m[1])
			low := strings.ToLower(t)
			if t != "" && !seenWL[low] {
				seenWL[low] = true
				res.WikiLinks = append(res.WikiLinks, t)
			}
		}
	}

	seenML := map[string]bool{}
	for _, m := range mdLinkRe.FindAllStringSubmatch(cleanBody, 80) {
		if len(m) > 1 {
			t := strings.TrimSpace(m[1])
			if strings.HasPrefix(t, "http://") || strings.HasPrefix(t, "https://") || strings.HasPrefix(t, "mailto:") {
				continue
			}
			low := strings.ToLower(t)
			if t != "" && !seenML[low] {
				seenML[low] = true
				res.MdLinks = append(res.MdLinks, t)
			}
		}
	}

	for _, m := range inlineTagRe.FindAllStringSubmatch(cleanBody, 24) {
		if len(m) > 1 {
			addTag(m[1])
			if len(res.Tags) >= 12 {
				break
			}
		}
	}
	return res
}
