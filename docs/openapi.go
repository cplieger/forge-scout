// Package docs has the API's document and its page as the app serves them. Both are
// written by cmd/wiregen.
package docs

import _ "embed" // the two files

var (
	// OpenAPI is the API's OpenAPI document.
	//
	//go:embed openapi.json
	OpenAPI []byte
	// Reference is its page for a person.
	//
	//go:embed api-reference.html
	Reference []byte
)
