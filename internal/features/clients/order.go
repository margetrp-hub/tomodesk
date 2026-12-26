package clients

import "strings"

// SanitizeOrder deduplicates, normalizes, and filters user-dragged platform IDs
// against the registered platform predicate.
func SanitizeOrder(raw []string, isValid func(id string) (canonical string, ok bool), maxItems int) []string {
	if maxItems <= 0 {
		maxItems = 64
	}
	seen := make(map[string]bool, len(raw))
	out := make([]string, 0, len(raw))
	for _, r := range raw {
		id := strings.ToLower(strings.TrimSpace(r))
		if id == "" || seen[id] {
			continue
		}
		canonical := id
		if isValid != nil {
			c, ok := isValid(id)
			if !ok {
				continue
			}
			canonical = c
		}
		if seen[canonical] {
			continue
		}
		seen[canonical] = true
		out = append(out, canonical)
		if len(out) >= maxItems {
			break
		}
	}
	return out
}
