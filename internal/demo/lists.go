package demo

import (
	"time"

	"github.com/mechie/niuet/internal/cooking"
	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/lists"
	"github.com/mechie/niuet/internal/push"
)

// toDo makes the lists: one half done, one done, one with nothing on it
// and an archived one. The market's goes in shop order, learned on a trip.
func (sd *seeder) toDo() {
	const market, hardware, party = "Market", "Hardware store", "Birthday party"
	sd.on(sd.alex, lists.Update{Create: []string{market, hardware, "Pharmacy", party}})
	round := []string{"Carrots", "Tomatoes", "Bell peppers", "Eggs", "Butter", "Bleach"}
	sd.on(sd.sam, lists.Update{Add: []lists.On{{List: market, Items: round}}})
	for _, thing := range round {
		*sd.at = sd.at.Add(-58 * time.Minute) // they're ticked two minutes apart
		sd.on(sd.sam, lists.Update{Tick: []lists.On{{List: market, Items: []string{thing}}}})
	}
	sd.byShop(market)
	sd.on(sd.sam, lists.Update{Remove: []lists.On{{List: market, Items: round}}})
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

// chores are on a list with reminders of each kind: late, for today, for
// another day, for one of the two, and of what's done and comes again.
func (sd *seeder) chores() {
	const home = "House"
	day := func(n int) string { return sd.now.AddDate(0, 0, n).Format(time.DateOnly) }
	on := func(thing string) lists.On { return lists.On{List: home, Items: []string{thing}} }
	sd.on(sd.alex, lists.Update{Create: []string{home}, Add: []lists.On{
		{List: home, Items: []string{"Water the plants", "Put the bins out", "Descale the kettle", "Renew the parking permit", "Clean the hood's filter", "Fix the loose shelf"}},
	}, Remind: []lists.ToRemind{
		{On: on("Water the plants"), Reminder: lists.Reminder{Day: day(-1), Every: 3, Unit: "day"}},
		{On: on("Put the bins out"), Reminder: lists.Reminder{Day: day(0), Time: "23:30", Every: 1, Unit: "week", Fixed: true}},
		{On: on("Descale the kettle"), Reminder: lists.Reminder{Day: day(1), Every: 3, Unit: "month"}},
		{On: on("Renew the parking permit"), Reminder: lists.Reminder{Day: day(40)}, For: "Sam"},
		{On: on("Clean the hood's filter"), Reminder: lists.Reminder{Day: day(0), Every: 3, Unit: "month"}},
	}})
	sd.on(sd.sam, lists.Update{Tick: []lists.On{on("Clean the hood's filter")}})
}

// device is a phone with notifications, at an address nothing is sent to.
func (sd *seeder) device() {
	if sd.err != nil {
		return
	}
	s := &push.Sender{DB: sd.h.DB, Now: sd.h.Now, Services: []string{"push.example.com"}}
	_, _, sd.err = s.Add(sd.ctx, push.Device{
		User: sd.alex.ID, Endpoint: "https://push.example.com/alex", Origin: "https://niuet.example.com", Lang: "en", Kind: "iphone",
		// The key in RFC 8291's example.
		P256dh: "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4", Auth: "AAAAAAAAAAAAAAAAAAAAAA",
	}, push.Message{})
}

func (sd *seeder) byShop(name string) {
	if sd.err != nil {
		return
	}
	var all []lists.List
	all, sd.err = sd.lists.Lists(sd.ctx, false)
	for _, l := range all {
		if l.Name == name && sd.err == nil {
			_, sd.err = sd.lists.InShopOrder(sd.ctx, house.By{User: sd.sam.ID}, l.ID, true)
		}
	}
}

func (sd *seeder) on(by house.User, u lists.Update) {
	if sd.err == nil {
		_, _, sd.err = sd.lists.Update(sd.ctx, house.By{User: by.ID}, u)
	}
}
