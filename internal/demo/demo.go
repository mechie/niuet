// Package demo fills a house with invented sample data, for trying the
// app locally (make demo), for the browser tests' tour of every page (make
// qa), and for design work on any page. Every person, recipe and note is
// made up.
//
// It is meant to exercise every feature: a change that adds one, or
// something a page shows, adds data showing it here, and a line to
// demo_test.go.
package demo

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/mechie/niuet/internal/cooking"
	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/lists"
	"github.com/mechie/niuet/internal/notes"
	"github.com/mechie/niuet/internal/photos"
	"github.com/mechie/niuet/internal/web"
)

// Partner is the login of the household's other person.
const Partner = "sam@example.com"

// Seed fills h, which must be empty, with a household of two: login, and
// Partner. Its photos go to files. Dates are relative to now, so the data
// looks recent whenever it runs: the same now gives the same house. After
// an error it's to be thrown away, and a new one filled.
func Seed(ctx context.Context, h *house.House, files *photos.Files, login string, now time.Time) error {
	login = strings.TrimSpace(login) // as the app reads who's asking
	if login == "" {
		return errors.New("a login is needed, to be let in with")
	}
	if strings.EqualFold(login, Partner) {
		return errors.New(Partner + " is the other person in the demo house; use another login")
	}
	if users, err := h.Users(ctx); err != nil {
		return err
	} else if len(users) > 0 {
		return errors.New("the house already has people in it; seed an empty database")
	}
	// What it adds was added over the last weeks, in the order run has it.
	at := now.AddDate(0, 0, -40)
	past := &house.House{DB: h.DB, Now: func() time.Time { at = at.Add(time.Hour); return at }}
	sd := &seeder{at: &at, ctx: ctx, h: past, files: files, cooking: &cooking.Store{House: past}, lists: &lists.Store{House: past, Stock: web.Stock{Got: cooking.Got, NotGot: cooking.NotGot}}, notes: &notes.Store{House: past}, now: now}
	sd.run(login)
	if sd.err == nil {
		_, sd.err = h.Forget(ctx, now.AddDate(0, 0, -UndoDays))
	}
	return sd.err
}

// UndoDays is for how many days what's done in the demo house can be
// undone: fewer than it's been lived in, so that its history shows both.
const UndoDays = 35

// seeder keeps the first error and skips every call after it, so run
// reads as a list of what gets added.
type seeder struct {
	ctx       context.Context
	h         *house.House
	files     *photos.Files
	cooking   *cooking.Store
	lists     *lists.Store
	notes     *notes.Store
	now       time.Time
	at        *time.Time // when the latest was done
	err       error
	alex, sam house.User
}

func (sd *seeder) run(login string) {
	sd.alex = sd.person(login, "Alex")
	sd.sam = sd.person(Partner, "Sam")
	sd.recipes()
	sd.kitchen()
	sd.icons()
	sd.toDo()
	sd.chores()
	sd.device()
	sd.write()
	sd.assistants()
}

func (sd *seeder) person(login, name string) house.User {
	if sd.err != nil {
		return house.User{}
	}
	u, err := sd.h.EnsureUser(sd.ctx, login, name)
	sd.err = err
	return u
}
