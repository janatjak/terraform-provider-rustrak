// SPDX-License-Identifier: MPL-2.0

// Command specstrip removes prose (descriptions, summaries, titles and
// examples) from an OpenAPI document, keeping only its structure.
//
// Rustrak's OpenAPI document is licensed AGPL-3.0-only and is never committed
// to this repository. Stripping the prose before code generation keeps the
// generated client down to names and types, the facts needed to talk to the
// API.
//
// Usage: specstrip <input.json> <output.json>
package main

import (
	"encoding/json"
	"fmt"
	"os"
)

// proseKeys are annotation keywords whose string values are free text.
var proseKeys = map[string]bool{
	"description": true,
	"summary":     true,
	"title":       true,
}

// exampleKeys are annotation keywords that hold sample values.
var exampleKeys = map[string]bool{
	"example":  true,
	"examples": true,
}

// nameMaps are keywords whose children are keyed by field or type names, not
// by keywords, so a property called "description" must survive.
var nameMaps = map[string]bool{
	"properties":        true,
	"patternProperties": true,
	"schemas":           true,
}

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: specstrip <input.json> <output.json>")
		os.Exit(2)
	}

	if err := run(os.Args[1], os.Args[2]); err != nil {
		fmt.Fprintln(os.Stderr, "specstrip:", err)
		os.Exit(1)
	}
}

func run(in, out string) error {
	raw, err := os.ReadFile(in)
	if err != nil {
		return err
	}

	var doc any

	if err := json.Unmarshal(raw, &doc); err != nil {
		return fmt.Errorf("parse %s: %w", in, err)
	}

	strip(doc, "")

	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}

	return os.WriteFile(out, append(data, '\n'), 0o644)
}

// strip removes annotation keywords from node in place.
func strip(node any, parentKey string) {
	switch value := node.(type) {
	case map[string]any:
		stripObject(value, parentKey)

	case []any:
		for _, child := range value {
			strip(child, parentKey)
		}
	}
}

func stripObject(object map[string]any, parentKey string) {
	keysAreNames := nameMaps[parentKey]

	for key, child := range object {
		if !keysAreNames && isAnnotation(key, child) {
			delete(object, key)
			continue
		}

		strip(child, key)
	}
}

func isAnnotation(key string, value any) bool {
	if exampleKeys[key] {
		return true
	}

	_, isString := value.(string)

	return isString && proseKeys[key]
}
