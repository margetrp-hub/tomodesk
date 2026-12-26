package knowledgegraph

import "testing"

func TestParseMarkdownWikilinksTagsAndFences(t *testing.T) {
	doc := "---\ntitle: Architecture Note\ntags: [golang, react]\n---\n# Ignored H1\nThis references [[TomoDesk Core]] and [design](./arch.md) with #layering.\n```md\n[[IgnoredInCodeFence]] #ffffff\n```\n"
	meta := ParseMarkdown(doc, "fallback")
	if meta.Title != "Architecture Note" {
		t.Fatalf("unexpected title: %q", meta.Title)
	}
	if len(meta.WikiLinks) != 1 || meta.WikiLinks[0] != "TomoDesk Core" {
		t.Fatalf("unexpected wikilinks: %+v", meta.WikiLinks)
	}
	if len(meta.MdLinks) != 1 || meta.MdLinks[0] != "./arch.md" {
		t.Fatalf("unexpected mdlinks: %+v", meta.MdLinks)
	}
	if len(meta.Tags) != 3 {
		t.Fatalf("expected 3 tags (golang, react, layering), got %+v", meta.Tags)
	}
}
