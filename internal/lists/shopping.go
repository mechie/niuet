package lists

import (
	"context"
	"database/sql"
	"slices"

	"github.com/mechie/niuet/internal/db"
	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/web"
)

// lastPut is the list that what was last put on one is on, also if it was
// moved there since, or was on when it was taken off.
const lastPut = `SELECT (SELECT coalesce(l.after, l.before) ->> 'list_id' FROM change_log l
		WHERE l.table_name = c.table_name AND l.row_id = c.row_id ORDER BY l.id DESC LIMIT 1)
	FROM change_log c WHERE c.table_name = 'lists_items' AND c.action_id =
		(SELECT id FROM actions WHERE kind = 'item.put' AND undone_by IS NULL ORDER BY id DESC LIMIT 1)`

// Shopping says where to put what the house has run out of: the list the
// last such thing went to, so that it's enough to move one to the right
// list, and at first the oldest.
func Shopping(ctx context.Context, h *house.House) (web.Shopping, error) {
	var all []List
	var last []int64
	open, err := house.Read(ctx, h, func(tx *sql.Tx) (open []Item, err error) {
		if all, err = lists(ctx, tx, `WHERE NOT l.archived ORDER BY l.id`); err != nil {
			return nil, err
		}
		if last, err = db.Collect(ctx, tx, func(r *sql.Rows, id *int64) error { return r.Scan(id) }, lastPut); err != nil {
			return nil, err
		}
		return items(ctx, tx, `WHERE i.ticked_at IS NULL`)
	})
	if err != nil {
		return web.Shopping{}, err
	}
	on := map[int64][]Item{} // by list, as a thing can be on several, an archived one among them
	for _, i := range open {
		on[i.List] = append(on[i.List], i)
	}
	link := func(l List, at string) web.Link { return web.Link{URL: listURL(l.ID) + at, Label: l.Name} }
	shopping := web.Shopping{On: func(thing string) web.Link {
		for _, l := range all {
			if pick(on[l.ID], itemText, thing).ID != 0 {
				return link(l, "")
			}
		}
		return web.Link{}
	}}
	if len(all) == 0 {
		return shopping, nil
	}
	to := slices.IndexFunc(all, func(l List) bool { return slices.Contains(last, l.ID) })
	shopping.To = link(all[max(to, 0)], "/put")
	return shopping, nil
}
