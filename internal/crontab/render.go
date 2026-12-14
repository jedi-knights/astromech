package crontab

import (
	"bytes"
	"fmt"

	"github.com/jedi-knights/astromech/internal/config"
	"gopkg.in/yaml.v3"
)

// Render formats a conversion as astromech YAML: a header naming the source
// and listing the notes, then the config with each command on one line.
// The output is checked with config.Parse, so what Render returns loads.
func Render(res Result, source string) ([]byte, error) {
	var node yaml.Node
	if err := node.Encode(res.Config); err != nil {
		return nil, fmt.Errorf("crontab: render: %w", err)
	}
	flowCommands(&node)

	var buf bytes.Buffer
	fmt.Fprintf(&buf, "# Converted from %s by `astromech convert`. Review before use.\n", source)
	if len(res.Notes) > 0 {
		buf.WriteString("#\n# Notes:\n")
		for _, n := range res.Notes {
			fmt.Fprintf(&buf, "# %s\n", n)
		}
	}
	buf.WriteString("\n")
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(&node); err != nil {
		return nil, fmt.Errorf("crontab: render: %w", err)
	}
	if err := enc.Close(); err != nil {
		return nil, fmt.Errorf("crontab: render: %w", err)
	}

	if _, err := config.Parse(buf.Bytes()); err != nil {
		return nil, fmt.Errorf("crontab: rendered config does not load: %w", err)
	}
	return buf.Bytes(), nil
}

// flowCommands renders every "command" list in flow style, ["/bin/sh",
// "-c", "..."], matching how the docs and examples write commands.
func flowCommands(n *yaml.Node) {
	if n.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(n.Content); i += 2 {
			if n.Content[i].Value == "command" && n.Content[i+1].Kind == yaml.SequenceNode {
				n.Content[i+1].Style = yaml.FlowStyle
			}
		}
	}
	for _, c := range n.Content {
		flowCommands(c)
	}
}
