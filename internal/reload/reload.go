// Package reload reloads pages in the browser during development: when the
// application restarts with new code, and when templ's watch mode changes
// a view's text without a restart.
//
// Each page that loads Vite's development server gets a script with the
// version it was rendered at. The script listens to [Path], which sends
// the current version when it connects and whenever templ changes a text.
// A version that differs from the page's reloads the page, unless a
// listener of the document's cancelable laravel:reload event prevents it.
// When the application restarts, the stream drops, and the script
// reconnects to the new process, whose version differs.
package reload

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/a-h/templ/runtime"
)

// Path is the stream's path, served in debug mode.
const Path = "/_laravel/reload"

// Interval is how often the stream checks templ's texts.
const Interval = 200 * time.Millisecond

// boot identifies this process.
var boot = func() string {
	bytes := make([]byte, 8)
	_, _ = rand.Read(bytes)

	return hex.EncodeToString(bytes)
}()

// Version returns the application's current version: the process, and
// when templ's development mode is on, the last change to a view's text.
func Version(base string) string {
	if os.Getenv("TEMPL_DEV_MODE") != "true" {
		return boot
	}

	return fmt.Sprintf("%s-%d", boot, textsChanged(base).UnixNano())
}

// skipped are directories that hold no views, which the walk skips.
var skipped = map[string]bool{"node_modules": true, "storage": true, "public": true, ".git": true, "vendor": true}

// textsChanged returns when templ last wrote the text of one of the views
// under base. In development mode, templ's watch writes each view's text
// to a file that the running application reads, so a change to the text
// needs no restart.
func textsChanged(base string) time.Time {
	var latest time.Time
	_ = filepath.WalkDir(base, func(path string, entry fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return nil
		case entry.IsDir():
			if path != base && (skipped[entry.Name()] || strings.HasPrefix(entry.Name(), ".")) {
				return filepath.SkipDir
			}
		case strings.HasSuffix(path, ".templ"):
			if info, err := os.Stat(runtime.GetDevModeTextFileName(path)); err == nil && info.ModTime().After(latest) {
				latest = info.ModTime()
			}
		}

		return nil
	})

	return latest
}

// Script returns the script that reloads the page, with the version the
// page renders at.
func Script(base string) string {
	return `<script type="module">
if (!window.__laravelReload) {
    window.__laravelReload = true;
    let version = "` + Version(base) + `";
    const connect = () => {
        const source = new EventSource("` + Path + `");
        source.addEventListener("version", (event) => {
            if (event.data === version) return;
            version = event.data;
            if (document.dispatchEvent(new Event("laravel:reload", { cancelable: true }))) location.reload();
        });
        source.onerror = () => {
            source.close();
            setTimeout(connect, 500);
        };
    };
    connect();
}
</script>`
}
