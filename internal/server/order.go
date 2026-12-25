package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"

	"go.yaml.in/yaml/v3"
)

// ordered reads a file, or one key of it, as JSON with the keys in the order they were written. Forms show fields in that order.
func ordered(path, key string) (json.RawMessage, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var document yaml.Node
	if err := yaml.Unmarshal(content, &document); err != nil {
		return nil, err
	}
	if len(document.Content) == 0 {
		return nil, errors.New(path + " is empty")
	}
	node := document.Content[0]
	for i := 0; key != "" && i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			node = node.Content[i+1]
			break
		}
	}
	var output bytes.Buffer
	err = writeOrdered(&output, node)
	return output.Bytes(), err
}

func writeOrdered(output *bytes.Buffer, node *yaml.Node) error {
	switch node.Kind {
	case yaml.AliasNode:
		return writeOrdered(output, node.Alias)
	case yaml.SequenceNode:
		output.WriteByte('[')
		for i, item := range node.Content {
			if i > 0 {
				output.WriteByte(',')
			}
			if err := writeOrdered(output, item); err != nil {
				return err
			}
		}
		output.WriteByte(']')
	case yaml.MappingNode:
		output.WriteByte('{')
		for i := 0; i+1 < len(node.Content); i += 2 {
			if i > 0 {
				output.WriteByte(',')
			}
			key, err := json.Marshal(node.Content[i].Value)
			if err != nil {
				return err
			}
			output.Write(key)
			output.WriteByte(':')
			if err := writeOrdered(output, node.Content[i+1]); err != nil {
				return err
			}
		}
		output.WriteByte('}')
	default:
		var value any
		if err := node.Decode(&value); err != nil {
			return err
		}
		scalar, err := json.Marshal(value)
		if err != nil {
			return err
		}
		output.Write(scalar)
	}
	return nil
}
