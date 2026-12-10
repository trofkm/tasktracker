// Package mdfile parses and serializes the frontmatter and markdown body of desc.md.
package mdfile

import (
	"bytes"
	"errors"
	"fmt"

	"gopkg.in/yaml.v3"
)

// ErrInvalidFrontmatter reports frontmatter that is not a YAML mapping.
var ErrInvalidFrontmatter = errors.New("invalid frontmatter")

const delimiter = "---"

// Document is a parsed desc.md: a frontmatter mapping plus the markdown body.
type Document struct {
	raw    []byte
	node   *yaml.Node
	fields map[string]any
	body   string
	dirty  bool
}

// New returns an empty document with no frontmatter and no body.
func New() *Document {
	return &Document{fields: map[string]any{}}
}

// Parse splits data into frontmatter and body. Without frontmatter the whole
// file is the body; invalid frontmatter adds ErrInvalidFrontmatter.
func Parse(data []byte) (*Document, error) {
	frontmatter, body, ok := splitFrontmatter(data)
	doc := &Document{raw: data, body: body, fields: map[string]any{}}
	if !ok {
		return doc, nil
	}

	var root yaml.Node
	if err := yaml.Unmarshal(frontmatter, &root); err != nil {
		doc.body = string(data)
		return doc, fmt.Errorf("%w: %v", ErrInvalidFrontmatter, err)
	}

	node, ok := mappingNode(&root)
	if !ok {
		doc.body = string(data)
		return doc, fmt.Errorf("%w: frontmatter is not a mapping", ErrInvalidFrontmatter)
	}
	if node == nil {
		return doc, nil
	}

	fields := map[string]any{}
	if err := node.Decode(&fields); err != nil {
		doc.body = string(data)
		return doc, fmt.Errorf("%w: %v", ErrInvalidFrontmatter, err)
	}
	if fields == nil {
		fields = map[string]any{}
	}

	doc.node = node
	doc.fields = fields
	return doc, nil
}

// Fields returns a copy of the frontmatter mapping.
func (d *Document) Fields() map[string]any {
	out := make(map[string]any, len(d.fields))
	for key, value := range d.fields {
		out[key] = value
	}
	return out
}

// Body returns the markdown body exactly as it appears after the frontmatter.
func (d *Document) Body() string { return d.body }

// SetBody replaces the body.
func (d *Document) SetBody(body string) {
	if body == d.body {
		return
	}
	d.body = body
	d.dirty = true
}

// Set replaces or appends a frontmatter field, preserving the order of the
// existing keys.
func (d *Document) Set(key string, value any) error {
	if d.node == nil {
		d.node = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	}

	valueNode, err := encodeNode(value)
	if err != nil {
		return fmt.Errorf("encode %q: %w", key, err)
	}

	for i := 0; i+1 < len(d.node.Content); i += 2 {
		if d.node.Content[i].Value == key {
			d.node.Content[i+1] = valueNode
			d.fields[key] = value
			d.dirty = true
			return nil
		}
	}

	d.node.Content = append(d.node.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key},
		valueNode,
	)
	d.fields[key] = value
	d.dirty = true
	return nil
}

// Delete removes a frontmatter field. Unknown keys are ignored.
func (d *Document) Delete(key string) {
	if d.node == nil {
		return
	}
	for i := 0; i+1 < len(d.node.Content); i += 2 {
		if d.node.Content[i].Value != key {
			continue
		}
		d.node.Content = append(d.node.Content[:i], d.node.Content[i+2:]...)
		delete(d.fields, key)
		d.dirty = true
		return
	}
}

// Marshal serializes the document. An unedited document returns its original
// bytes, so an unedited file is never reformatted.
func (d *Document) Marshal() ([]byte, error) {
	if !d.dirty && d.raw != nil {
		return append([]byte(nil), d.raw...), nil
	}
	if d.node == nil || len(d.node.Content) == 0 {
		return []byte(d.body), nil
	}

	frontmatter, err := yaml.Marshal(d.node)
	if err != nil {
		return nil, fmt.Errorf("marshal frontmatter: %w", err)
	}

	var buf bytes.Buffer
	buf.WriteString(delimiter)
	buf.WriteByte('\n')
	buf.Write(frontmatter)
	buf.WriteString(delimiter)
	buf.WriteByte('\n')
	buf.WriteString(d.body)
	return buf.Bytes(), nil
}

func encodeNode(value any) (*yaml.Node, error) {
	node := &yaml.Node{}
	if err := node.Encode(value); err != nil {
		return nil, err
	}
	if node.Kind == yaml.DocumentNode && len(node.Content) == 1 {
		node = node.Content[0]
	}
	if node.Kind == yaml.SequenceNode {
		node.Style = yaml.FlowStyle
	}
	return node, nil
}

func splitFrontmatter(data []byte) (frontmatter []byte, body string, ok bool) {
	lines := bytes.SplitAfter(data, []byte("\n"))
	if len(lines) == 0 || trimLine(lines[0]) != delimiter {
		return nil, string(data), false
	}
	for i := 1; i < len(lines); i++ {
		if trimLine(lines[i]) == delimiter {
			return bytes.Join(lines[1:i], nil), string(bytes.Join(lines[i+1:], nil)), true
		}
	}
	return nil, string(data), false
}

func trimLine(line []byte) string {
	return string(bytes.TrimRight(line, "\r\n"))
}

func mappingNode(root *yaml.Node) (*yaml.Node, bool) {
	if root == nil || root.Kind == 0 || len(root.Content) == 0 {
		return nil, true
	}
	node := root
	if node.Kind == yaml.DocumentNode {
		if len(node.Content) == 0 {
			return nil, true
		}
		node = node.Content[0]
	}
	if node.Kind != yaml.MappingNode {
		return nil, false
	}
	return node, true
}
