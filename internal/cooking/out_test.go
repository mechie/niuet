package cooking

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"

	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/web"
	"github.com/mechie/niuet/internal/web/webtest"
)

// What's out can go on another section's list: the toast and its row
// offer it, unless it's on one.
func TestRanOut(t *testing.T) {
	t.Parallel()
	to := web.Link{URL: "/shop/1/put", Label: "Market"}
	var broken error
	b := webtest.New(t, Section(), web.Section{Name: "shop", Shopping: func(context.Context, *house.House) (web.Shopping, error) {
		return web.Shopping{To: to, On: func(thing string) web.Link {
			if thing == "Rice" {
				return web.Link{URL: "/shop/2", Label: "DIY"}
			}
			return web.Link{}
		}}, broken
	}})
	const stock = "/cooking/kitchen/stock"
	do := func(form url.Values) *webtest.Response {
		t.Helper()
		b.Post(stock, form)
		return b.Get("/cooking/kitchen").OK(200)
	}
	const offer, there = `data-hook="put"`, `href="/shop/2"`
	do(url.Values{"name": {"Rice"}, "tier": {"always"}}).Lacks(offer, there)
	do(url.Values{"name": {"Miso"}, "tier": {"always"}}).Lacks(offer, there)
	do(url.Values{"was": {"Rice"}, "out": {"yes"}}).Has(there, "On DIY").Lacks(offer, "toast offers")
	do(url.Values{"was": {"Miso"}, "out": {"yes"}}).Has("toast offers", `<span class="clip">Add to Market</span>`,
		`<form method="post" action="/shop/1/put">
    <input type="hidden" name="text" value="Miso"><input type="hidden" name="back" value="/cooking/kitchen">`, // the toast's
		`name="back" value="/cooking/kitchen/stock"`) // the row's
	long := strings.Repeat("Miso", 60) // the toast clips it
	do(url.Values{"name": {long}, "tier": {"always"}})
	do(url.Values{"was": {long}, "out": {"yes"}}).Has(`<input type="hidden" name="text" value="`+long+`"><input type="hidden" name="back" value="/cooking/kitchen">`, long[:199]+"…")
	b.Post(stock+"/remove", url.Values{"was": {long}})
	b.Get("/cooking/kitchen").Lacks(long)
	b.Get("/cooking/kitchen").Has(offer).Lacks("toast")
	do(url.Values{"was": {"Miso"}, "out": {"no"}}).Has("toast").Lacks(offer)

	to = web.Link{}
	do(url.Values{"was": {"Miso"}, "out": {"yes"}}).Has("toast").Lacks(offer, "toast offers")

	b.Post(stock, url.Values{"was": {"Miso"}, "out": {"no"}})
	b.Post(stock, url.Values{"was": {"Miso"}, "out": {"yes"}})
	broken = errors.New("locked")
	b.Get("/cooking/kitchen/tastes").OK(200).Has("Out of Miso").Lacks(offer) // the toast does without
	b.Get("/cooking/kitchen").OK(500)
}
