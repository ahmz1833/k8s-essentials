package schema

import (
	"fmt"
	"os"

	"github.com/santhosh-tekuri/jsonschema/v6"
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
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var document any
	if err := yaml.UnmarshalStrict(data, &document); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return document, nil
}
