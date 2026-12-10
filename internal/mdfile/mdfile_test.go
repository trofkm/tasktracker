package mdfile

import (
	"errors"
	"strings"
	"testing"
)

const sample = `---
title: Bug
type: bug
priority: high
labels: [physics, level-2]
created: 2026-12-10T13:40:00+03:00
order: 1000
custom: keep-me
---

## Описание

Text.
`

func TestParseFields(t *testing.T) {
	doc, err := Parse([]byte(sample))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}

	fields := doc.Fields()
	if got := fields["title"]; got != "Bug" {
		t.Errorf("title = %v, want Bug", got)
	}
	if got := fields["custom"]; got != "keep-me" {
		t.Errorf("custom = %v, want keep-me", got)
	}

	const wantBody = "\n## Описание\n\nText.\n"
	if got := doc.Body(); got != wantBody {
		t.Errorf("body = %q, want %q", got, wantBody)
	}
}

func TestUntouchedMarshalReturnsRaw(t *testing.T) {
	doc, err := Parse([]byte(sample))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}

	out, err := doc.Marshal()
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	if string(out) != sample {
		t.Errorf("untouched document was reformatted:\n%s", out)
	}
}

func TestSetPreservesUnknownFieldsAndBody(t *testing.T) {
	doc, err := Parse([]byte(sample))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}

	if err := doc.Set("order", 2000.0); err != nil {
		t.Fatalf("Set order: %v", err)
	}
	if err := doc.Set("extra", "v"); err != nil {
		t.Fatalf("Set extra: %v", err)
	}

	out, err := doc.Marshal()
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	text := string(out)

	titleAt := strings.Index(text, "title:")
	orderAt := strings.Index(text, "order:")
	customAt := strings.Index(text, "custom:")
	extraAt := strings.Index(text, "extra:")
	if titleAt < 0 || orderAt < 0 || customAt < 0 || extraAt < 0 {
		t.Fatalf("missing keys in output:\n%s", text)
	}
	if !(titleAt < orderAt && orderAt < customAt && customAt < extraAt) {
		t.Errorf("key order changed: title=%d order=%d custom=%d extra=%d", titleAt, orderAt, customAt, extraAt)
	}
	if !strings.Contains(text, "custom: keep-me") {
		t.Errorf("unknown field lost:\n%s", text)
	}
	if !strings.HasSuffix(text, "\n## Описание\n\nText.\n") {
		t.Errorf("body changed:\n%s", text)
	}
}

func TestNewDocumentMarshal(t *testing.T) {
	doc := New()
	if err := doc.Set("title", "X"); err != nil {
		t.Fatalf("Set title: %v", err)
	}
	if err := doc.Set("labels", []string{"a", "b"}); err != nil {
		t.Fatalf("Set labels: %v", err)
	}
	doc.SetBody("body")

	out, err := doc.Marshal()
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	const want = "---\ntitle: X\nlabels: [a, b]\n---\nbody"
	if string(out) != want {
		t.Errorf("output = %q, want %q", out, want)
	}
}

func TestNoFrontmatter(t *testing.T) {
	const input = "# Title\n\nbody\n"
	doc, err := Parse([]byte(input))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if got := doc.Body(); got != input {
		t.Errorf("body = %q, want %q", got, input)
	}
	if fields := doc.Fields(); len(fields) != 0 {
		t.Errorf("fields = %v, want empty", fields)
	}

	out, err := doc.Marshal()
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	if string(out) != input {
		t.Errorf("round trip changed input: %q", out)
	}
}

func TestInvalidFrontmatterKeepsWholeFile(t *testing.T) {
	const input = "---\ntitle: [unclosed\n---\nbody\n"
	doc, err := Parse([]byte(input))
	if !errors.Is(err, ErrInvalidFrontmatter) {
		t.Fatalf("err = %v, want ErrInvalidFrontmatter", err)
	}
	if got := doc.Body(); got != input {
		t.Errorf("body = %q, want whole file", got)
	}

	out, marshalErr := doc.Marshal()
	if marshalErr != nil {
		t.Fatalf("Marshal: %v", marshalErr)
	}
	if string(out) != input {
		t.Errorf("round trip changed invalid input: %q", out)
	}
}

func TestNonMappingFrontmatterIsInvalid(t *testing.T) {
	const input = "---\n- a\n- b\n---\n"
	if _, err := Parse([]byte(input)); !errors.Is(err, ErrInvalidFrontmatter) {
		t.Fatalf("err = %v, want ErrInvalidFrontmatter", err)
	}
}

func TestEmptyFrontmatter(t *testing.T) {
	doc, err := Parse([]byte("---\n---\nbody"))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if got := doc.Body(); got != "body" {
		t.Errorf("body = %q, want body", got)
	}
	if fields := doc.Fields(); len(fields) != 0 {
		t.Errorf("fields = %v, want empty", fields)
	}
}
