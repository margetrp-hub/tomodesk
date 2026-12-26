package jsonc

import (
	"strings"
	"testing"
)

func TestJSONCPreserveCommentsRoundTrip(t *testing.T) {
	src := "{\n  // keep comment\n  \"a\": \"hello\",\n}\n"
	out, err := SetField(src, "b", "world", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "// keep comment") {
		t.Fatalf("comment lost: %s", out)
	}
	if got, ok := GetStringField(out, "b"); !ok || got != "world" {
		t.Fatalf("expected b=world, got %q %v", got, ok)
	}
	del, err := DeleteField(out, "b")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := GetStringField(del, "b"); ok {
		t.Fatalf("expected b deleted: %s", del)
	}
}
