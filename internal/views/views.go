// Package views holds the framework's views, by namespace: mail's layout
// and components, the auth emails, and the pagination links. An
// application replaces one with its own file in
// resources/views/vendor/<namespace>/.
package views

import (
	"embed"
	"io/fs"
)

//go:embed mail auth pagination
var files embed.FS

// Namespaces returns the framework's views, by namespace.
func Namespaces() map[string]fs.FS {
	namespaces := map[string]fs.FS{}
	for _, namespace := range []string{"mail", "auth", "pagination"} {
		sub, _ := fs.Sub(files, namespace)
		namespaces[namespace] = sub
	}

	return namespaces
}
