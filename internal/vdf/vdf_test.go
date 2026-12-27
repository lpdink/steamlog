package vdf

import (
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	input := "\ufeff// comment\r\n" + `Root {
		Name "Steam"
		Empty ""
		EmptyObject {}
		Path "C:\\Steam\userdata"
		Quote "a \"quoted\" name"
		URL https://example.invalid
		Name Second // repeated key
	}`
	doc, err := Parse(strings.NewReader(input))
	if err != nil {
		t.Fatal(err)
	}
	root := doc.Child("root")
	for key, want := range map[string]string{
		"name": "Steam", "empty": "", "path": `C:\Steam\userdata`,
		"quote": `a "quoted" name`, "url": "https://example.invalid",
	} {
		if got, ok := root.String(key); !ok || got != want {
			t.Errorf("%s = %q, %t; want %q, true", key, got, ok, want)
		}
	}
	if empty := root.Child("emptyobject"); empty == nil || len(empty) != 0 {
		t.Errorf("empty object = %#v", empty)
	}
	if root.Child("empty") != nil || root.Child("missing") != nil {
		t.Error("scalar or absent key returned an object")
	}
	if _, ok := root.String("emptyobject"); ok {
		t.Error("empty object returned a scalar")
	}
	if len(root) != 7 || root[6].Key != "Name" || root[6].Text != "Second" {
		t.Errorf("ordered entries = %#v", root)
	}
}

func TestRejectMalformedVDF(t *testing.T) {
	for name, input := range map[string]string{
		"missing value":   `key`,
		"unclosed object": `root { key value`,
		"unclosed quote":  `key "value`,
		"stray brace":     `root {} }`,
		"NUL":             "root { key \"val\x00ue\" }",
		"excessive depth": strings.Repeat("x { ", maxDepth+1) + strings.Repeat("}", maxDepth+1),
	} {
		t.Run(name, func(t *testing.T) {
			if doc, err := Parse(strings.NewReader(input)); err == nil || doc != nil {
				t.Fatalf("Parse() = %#v, %v; want a parse error", doc, err)
			}
		})
	}
}
