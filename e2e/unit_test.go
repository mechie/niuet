package e2e

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/chromedp/chromedp"
)

// TestUnits runs the scripts that work without signal by themselves, with
// no app behind them: the tests are in testdata/unit, one file for each.
func TestUnits(t *testing.T) {
	if skipReason != "" {
		t.Skip(skipReason)
	}
	t.Parallel()
	const app = `const APP = {cache: "niuet-x", shell: [], kept: [["/lists", "^/lists(/[0-9]+)?$"]], share: "/shared", patience: 100};`
	for name, before := range map[string]string{"static/waiting.js": "", "sw.js": app} {
		t.Run(filepath.Base(name), func(t *testing.T) {
			t.Parallel()
			script := ""
			for _, file := range []string{"testdata/unit/lib.js", filepath.Join("../internal/web", name), "testdata/unit/" + filepath.Base(name)} {
				b, err := os.ReadFile(file)
				if err != nil {
					t.Fatal(err)
				}
				script += string(b) + "\n"
			}
			mux := http.NewServeMux()
			mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, _ *http.Request) {
				fmt.Fprint(w, `<!doctype html><title>Unit</title><script src="/all.js"></script>`)
			})
			mux.HandleFunc("GET /all.js", func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
				fmt.Fprintln(w, before+"\n"+script)
			})
			srv := httptest.NewServer(mux)
			t.Cleanup(srv.Close)
			ctx, cancel := chromedp.NewContext(browserCtx, chromedp.WithNewBrowserContext())
			t.Cleanup(cancel)
			if err := chromedp.Do(ctx); err != nil { // the tab, for all of them
				t.Fatal(err)
			}
			s := &session{t: t, ctx: ctx, base: srv.URL}
			step(s, "load the scripts", chromedp.Navigate(srv.URL))
			names := step(s, "the tests", chromedp.Evaluate[[]string](`Object.keys(tests)`))
			if len(names) == 0 {
				t.Fatal("no tests")
			}
			for _, n := range names {
				t.Run(n, func(t *testing.T) {
					s.t = t
					if failed := step(s, n, chromedp.Evaluate[string](fmt.Sprintf(`run(%q)`, n), chromedp.EvalAwaitPromise)); failed != "" {
						t.Error(failed)
					}
				})
			}
		})
	}
}
