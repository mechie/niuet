package demo

import (
	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/notes"
	"github.com/mechie/niuet/internal/photos"
)

// write writes notes in each colour: pinned, long, changed, archived and
// only a title.
func (sd *seeder) write() {
	paint := sd.paper(sd.alex, notes.Details{}, "Paint colour", "Hallway is the warm white, **two coats**.")
	sd.pin(sd.alex, paint, "The tin's lid", sd.photo(1200, 900, cream, gold), sd.photo(900, 1200, cream), sd.photo(1000, 1000, gold))
	trip := sd.paper(sd.sam, notes.Details{Colour: "straw"}, "Weekend trip", "Tent, stove, warm socks, cards.")
	sd.rewrite(sd.alex, trip, "- Tent and *all* the pegs\n- Stove\n- Warm socks\n- Cards\n- The good pillow\n\nThe [forecast](https://example.com/weather) says rain:\n\n> Bring a tarp. Last time we didn't.\n\n1. Pack the night before\n2. Leave by nine\n3. Pretend we planned to leave at ten")
	plants := sd.paper(sd.sam, notes.Details{Pinned: true}, "Plants", "Fern every two days.")
	sd.rewrite(sd.sam, plants, "Fern every three days. Cactus, basically never.")
	sd.paper(sd.alex, notes.Details{}, "Film night", "Pick one each; the loser of the coin toss makes popcorn.")
	sd.paper(sd.alex, notes.Details{Pinned: true, Colour: "teal"}, "Board games", "Whoever loses picks the next one. No rule-checking after midnight.")
	sd.paper(sd.sam, notes.Details{}, "The spare key is under the ugly gnome", "")
	sd.paper(sd.sam, notes.Details{Archived: true}, "Old boiler", "Press the red button twice.")
}

func (sd *seeder) paper(by house.User, d notes.Details, title, text string) (id int64) {
	if sd.err == nil {
		id, _, sd.err = sd.notes.Add(sd.ctx, house.By{User: by.ID}, d, notes.Content{Title: title, Text: text})
	}
	return id
}

// pin adds photos to a note, and a caption to the first.
func (sd *seeder) pin(by house.User, note int64, caption string, files ...photos.File) {
	if sd.err == nil {
		_, sd.err = sd.notes.AddPhotos(sd.ctx, house.By{User: by.ID}, note, files)
	}
	if sd.err == nil {
		_, sd.err = sd.notes.Caption(sd.ctx, house.By{User: by.ID}, note, 1, "", caption)
	}
}

func (sd *seeder) rewrite(by house.User, id int64, text string) {
	if sd.err == nil {
		_, sd.err = sd.notes.Edit(sd.ctx, house.By{User: by.ID}, id, 1, func(_ *notes.Details, c *notes.Content) { c.Text = text })
	}
}
