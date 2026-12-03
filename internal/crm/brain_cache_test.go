package crm

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNoteCacheBudgetEvictionAndInvalidation(t *testing.T) {
	note := cachedNote{modNano: 1, size: 100, body: strings.Repeat("x", 100), meta: map[string]any{"title": "Synthetic"}}
	single := newNoteCache(1 << 20)
	single.put("a", note)
	cost := single.used
	cache := newNoteCache(cost * 2)
	cache.put("a", note)
	cache.put("b", note)
	if _, ok := cache.get("a", 1, 100); !ok {
		t.Fatal("missing cached note")
	}
	cache.put("c", note)
	if _, ok := cache.get("b", 1, 100); ok {
		t.Fatal("least recently used note retained")
	}
	if _, ok := cache.get("a", 1, 100); !ok {
		t.Fatal("recently used note evicted")
	}
	if cache.used > cache.budget || len(cache.entries) != 2 {
		t.Fatal("invalid accounting", cache.used)
	}
	if _, ok := cache.get("a", 2, 100); ok {
		t.Fatal("stale modified note returned")
	}
	if _, ok := cache.get("a", 1, 101); ok {
		t.Fatal("stale resized note returned")
	}
	huge := note
	huge.size = cache.budget + 1
	cache.put("large", huge)
	if _, ok := cache.get("large", 1, huge.size); ok {
		t.Fatal("oversized note cached")
	}
	if cache.used > cache.budget {
		t.Fatal("oversized entry exceeded budget")
	}
	cache.put("a", note)
	if cache.used != cost*2 {
		t.Fatalf("replacement leaks accounting: %d vs %d", cache.used, cost*2)
	}
}

func TestCachedBrainStillReadsChangedFilesAndProtectsMetadata(t *testing.T) {
	ws := t.TempDir()
	if err := Init(ws); err != nil {
		t.Fatal(err)
	}
	c, err := LoadConfig(filepath.Join(ws, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(c.Root, "people", "cache.md")
	write := func(title string) {
		t.Helper()
		if err := os.WriteFile(path, []byte("---\ntype: person\nid: cache-test\ntitle: "+title+"\n---\nSynthetic body\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("First")
	first, err := ScanBrain(c)
	if err != nil || len(first.Entities) != 1 {
		t.Fatal(first, err)
	}
	first.Entities[0].Metadata["title"] = "Caller modification"
	second, err := ScanBrain(c)
	if err != nil || second.Entities[0].Metadata["title"] != "First" {
		t.Fatal("caller mutated cache", second, err)
	}
	write("Longer changed title")
	changed, err := ScanBrain(c)
	if err != nil || changed.Entities[0].Name != "Longer changed title" {
		t.Fatal("cache concealed update", changed, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	deleted, err := ScanBrain(c)
	if err != nil || len(deleted.Entities) != 0 {
		t.Fatal("cache resurrected deleted note", deleted, err)
	}
}
