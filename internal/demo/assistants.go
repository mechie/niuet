package demo

import (
	"github.com/mechie/butaca/kit/oauth"

	"github.com/mechie/niuet/internal/cooking"
	"github.com/mechie/niuet/internal/db"
	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/web"
)

// assistants connects Alex's Claude, which has changed something, and
// one that only reads and was never used.
func (sd *seeder) assistants() {
	if sd.err != nil {
		return
	}
	const read, write = "household:read", "household:read household:write"
	since, used := db.Time(sd.now.AddDate(0, 0, -19)), db.Time(sd.now.AddDate(0, 0, -1))
	if _, sd.err = sd.h.DB.ExecContext(sd.ctx, `INSERT INTO oauth_clients (id, name, redirect_uris, created_at) VALUES
			('demo-claude', 'Claude', '["https://claude.ai/api/mcp/auth_callback"]', ?1),
			('demo-code', 'Claude Code', '["http://127.0.0.1/callback"]', ?1)`, since); sd.err != nil {
		return
	}
	if _, sd.err = sd.h.DB.ExecContext(sd.ctx, `INSERT INTO oauth_grants (id, user_id, client_id, scope, resource, created_at, expires_at, used_at) VALUES
			(1, ?1, 'demo-claude', ?2, 'https://niuet-mcp.example.ts.net/mcp', ?4, ?6, ?5),
			(2, ?1, 'demo-code', ?3, 'https://niuet-mcp.example.ts.net/mcp', ?4, ?6, NULL)`,
		sd.alex.ID, write, read, since, used, db.Time(oauth.NoEnd)); sd.err != nil {
		return
	}
	_, _, sd.err = sd.cooking.UpdateKitchen(sd.ctx, house.By{User: sd.alex.ID, Grant: 1},
		cooking.SetStock{Name: "Berries", Out: new(true)})
	for _, tool := range cooking.Tools(sd.h, web.Caller{By: house.By{User: sd.alex.ID, Grant: 1}, Name: "Alex"}) {
		if tool.Name == "edit_recipe" && sd.err == nil {
			_, sd.err = tool.Call(sd.ctx, []byte(`{"recipe": 9, "contains": [{"icon": "gluten", "because": "the crust"}, {"icon": "milk", "because": "butter in the crust"}]}`))
		}
	}
}
