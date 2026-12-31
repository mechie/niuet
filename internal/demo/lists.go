package demo

import (
	"github.com/mechie/niuet/internal/cooking"
	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/lists"
)

// toDo makes the lists: one half done, one done, one with nothing on it
// and an archived one.
func (sd *seeder) toDo() {
	const market, hardware, party = "Market", "Hardware store", "Birthday party"
	sd.on(sd.alex, lists.Update{Create: []string{market, hardware, "Pharmacy", party}})
	sd.on(sd.sam, lists.Update{Add: []lists.On{{List: market, Items: []string{"Tomatoes", "Bleach", "Bell peppers", "Butter"}}}})
	sd.on(sd.alex, lists.Update{Add: []lists.On{
		{List: market, Items: []string{"White miso", "Carrots", "Eggs"}},
		{List: hardware, Items: []string{"PVC pipe, 40 mm", "Light bulbs"}},
		{List: party, Items: []string{"Balloons", "Candles"}},
	}})
	sd.update(sd.alex, cooking.SetStock{Name: "Butter", Out: new(true)})
	sd.on(sd.sam, lists.Update{Tick: []lists.On{{List: market, Items: []string{"Butter"}}}}) // so there's some again
	sd.on(sd.sam, lists.Update{Tick: []lists.On{
		{List: hardware, Items: []string{"PVC pipe, 40 mm", "Light bulbs"}},
	}})
	sd.on(sd.alex, lists.Update{Tick: []lists.On{{List: market, Items: []string{"Eggs"}}}})
	if sd.err != nil {
		return
	}
	var done []lists.List
	if done, sd.err = sd.lists.Lists(sd.ctx, false); sd.err == nil {
		_, sd.err = sd.lists.Archive(sd.ctx, house.By{User: sd.sam.ID}, done[len(done)-1].ID)
	}
}

func (sd *seeder) on(by house.User, u lists.Update) {
	if sd.err == nil {
		_, _, sd.err = sd.lists.Update(sd.ctx, house.By{User: by.ID}, u)
	}
}
