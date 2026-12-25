package schema

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/santhosh-tekuri/jsonschema/v6"
	yamlv3 "go.yaml.in/yaml/v3"
	"sigs.k8s.io/yaml"
)

type Schema struct {
	compiled *jsonschema.Schema
}

func Load(path string) (*Schema, error) {
	document, err := ReadYAML(path)
	if err != nil {
		return nil, err
	}
	return Compile(path, document)
}

func Compile(name string, document any) (*Schema, error) {
	compiler := jsonschema.NewCompiler()
	compiler.DefaultDraft(jsonschema.Draft7)
	if err := compiler.AddResource(name, document); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	compiled, err := compiler.Compile(name)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return &Schema{compiled: compiled}, nil
}

func (s *Schema) Validate(document any) error {
	return s.compiled.Validate(document)
}

func ReadYAML(path string) (any, error) {
	var document any
	err := Decode(path, &document)
	return document, err
}

// Decode reads a file that holds one YAML document. A second one would otherwise be ignored without notice.
func Decode(path string, into any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	documents := yamlv3.NewDecoder(bytes.NewReader(data))
	for count := 0; ; count++ {
		var document any
		err := documents.Decode(&document)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		if count > 0 {
			return fmt.Errorf("%s: only one YAML document is allowed, so remove the --- between them", path)
		}
	}
	if err := yaml.UnmarshalStrict(data, into); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}
