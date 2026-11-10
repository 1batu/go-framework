package routing

import (
	"net/http"
	"strings"

	"github.com/laravel/go-framework/web"
)

// A Resource is the handlers for the conventional actions on one kind of
// thing. An action left nil has no route.
//
//	route.Resource("photos", routing.Resource{
//		Index: photos.Index,
//		Show:  photos.Show,
//		Store: photos.Store,
//	})
type Resource struct {
	// Index lists the resources: GET /photos, named photos.index.
	Index web.Handler
	// Create shows the form for a new resource: GET /photos/create.
	Create web.Handler
	// Store saves a new resource: POST /photos.
	Store web.Handler
	// Show shows one resource: GET /photos/{photo}.
	Show web.Handler
	// Edit shows the form for a resource: GET /photos/{photo}/edit.
	Edit web.Handler
	// Update saves a resource: PUT or PATCH /photos/{photo}.
	Update web.Handler
	// Destroy deletes a resource: DELETE /photos/{photo}.
	Destroy web.Handler

	// Parameter names the path parameter. Empty means the singular of the
	// resource's name, with dashes as underscores: blog-posts is blog_post.
	Parameter string
}

// Resource registers a route for each action the resource handles. Each is
// named after the resource and the action, such as photos.show.
func (rt *Router) Resource(name string, resource Resource) {
	name = strings.Trim(name, "/")
	parameter := resource.Parameter
	if parameter == "" {
		parameter = strings.ReplaceAll(singular(name), "-", "_")
	}

	collection := "/" + name
	member := collection + "/{" + parameter + "}"

	actions := []struct {
		action  string
		methods []string
		uri     string
		handler web.Handler
	}{
		{"index", []string{http.MethodGet}, collection, resource.Index},
		{"create", []string{http.MethodGet}, collection + "/create", resource.Create},
		{"store", []string{http.MethodPost}, collection, resource.Store},
		{"show", []string{http.MethodGet}, member, resource.Show},
		{"edit", []string{http.MethodGet}, member + "/edit", resource.Edit},
		{"update", []string{http.MethodPut, http.MethodPatch}, member, resource.Update},
		{"destroy", []string{http.MethodDelete}, member, resource.Destroy},
	}
	for _, action := range actions {
		if action.handler != nil {
			rt.Match(action.methods, action.uri, action.handler).Name(name + "." + action.action)
		}
	}
}

var irregular = map[string]string{
	"children": "child",
	"men":      "man",
	"people":   "person",
	"women":    "woman",
}

// singular returns the singular of an English plural, for the common
// shapes. [Resource.Parameter] names the rest.
func singular(word string) string {
	prefix := ""
	if i := strings.LastIndexAny(word, "-_"); i >= 0 {
		prefix, word = word[:i+1], word[i+1:]
	}

	if single, ok := irregular[word]; ok {
		return prefix + single
	}

	for _, rule := range [][2]string{
		{"ies", "y"}, {"sses", "ss"}, {"ches", "ch"}, {"shes", "sh"}, {"xes", "x"}, {"ss", "ss"}, {"us", "us"}, {"s", ""},
	} {
		if stem, ok := strings.CutSuffix(word, rule[0]); ok && stem != "" {
			return prefix + stem + rule[1]
		}
	}

	return prefix + word
}
