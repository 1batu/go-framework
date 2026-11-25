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

// Namespaces returns the framework's views, by namespace, one for each
// directory.
func Namespaces() map[string]fs.FS {
	dirs, _ := fs.ReadDir(files, ".")
	namespaces := make(map[string]fs.FS, len(dirs))
	for _, dir := range dirs {
		namespaces[dir.Name()], _ = fs.Sub(files, dir.Name())
	}

	return namespaces
}
