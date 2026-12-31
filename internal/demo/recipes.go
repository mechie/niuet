package demo

import (
	"image/color"
	"strings"
	"time"

	"github.com/mechie/niuet/internal/cooking"
	"github.com/mechie/niuet/internal/cooking/amount"
	"github.com/mechie/niuet/internal/fuzzy"
	"github.com/mechie/niuet/internal/house"
	"github.com/mechie/niuet/internal/photos"
)

// The colours of what's in the photos.
var (
	brown = color.RGBA{150, 88, 42, 255}
	gold  = color.RGBA{226, 172, 74, 255}
	green = color.RGBA{96, 140, 66, 255}
	red   = color.RGBA{184, 60, 40, 255}
	cream = color.RGBA{243, 228, 192, 255}
)

func (sd *seeder) recipes() {
	if sd.err == nil {
		_, sd.err = sd.cooking.SaveIcon(sd.ctx, house.By{User: sd.sam.ID}, cooking.Icon{Name: "Cinnamon", Drawing: "spice", Words: []string{"canyella", "garam masala"}})
	}
	waffles := sd.recipe(sd.alex, cooking.Details{
		Title: "Sunday waffles", Status: cooking.Archived, Source: "The back of the flour bag",
		Dish: dish("plate bake gold berries"), Tags: tags("meal:Breakfast"),
	}, cooking.Content{
		Yield: cooking.Yield{Low: 8, Unit: "waffles"}, Active: 25, Total: 25,
		Ingredients: list("2 cups flour", "1 tbsp sugar", "2 eggs", "400 ml milk", "1 stick butter, melted"),
		Steps:       []string{"Whisk everything but the butter, then fold it in.", "Cook until they stop steaming."},
	})
	sd.cook(sd.sam, waffles, cooking.CookLog{On: "2024", Ratings: []cooking.Rating{{Score: 6}}})

	chili := sd.recipe(sd.alex, cooking.Details{
		Title: "Smoky black bean chili", Status: cooking.Queued, Source: "https://example.com/recipes/black-bean-chili",
		Dish: dish("bowl soup red beans chilli cheese"), Tags: tags("cuisine:Tex-Mex", "equipment:Pressure cooker", "diet:Vegetarian", "meal:Dinner"),
	}, cooking.Content{
		Yield: cooking.Yield{Low: 6}, Active: 20, Total: 55,
		Ingredients: list("Base", "2 onions, diced", "4-5 cloves garlic, sliced", "2 tbsp olive oil",
			"Spices", "1 tbsp smoked paprika", "1½ tsp cumin", "a pinch of cinnamon", "1 dash hot sauce (optional)",
			"Pot", "500 g dried black beans, rinsed", "1 can chopped tomatoes", "4 cups water!the cooker needs it to reach pressure", "Salt: to taste"),
		Steps: []string{
			"Fry the onions in the oil until they brown at the edges, about 8 min. Add the garlic for 1 min.",
			"Turn the heat off and stir in the spices for 30 s.",
			"Add the beans, tomatoes and water. Cook at high pressure for 35 min, and let it release on its own.",
			"Mash a ladleful against the side to thicken it. Salt at the end.",
		},
		Tips: "Better the next day. Freezes well.",
	})
	sd.cook(sd.sam, chili, cooking.CookLog{On: sd.day(-24), By: sd.both(), Notes: "Good, but it tasted mostly of tomato.",
		Ratings: []cooking.Rating{{User: sd.alex.ID, Score: 6}, {User: sd.sam.ID, Score: 5}}})
	sd.edit(sd.alex, chili, "The first one was too mild", func(c *cooking.Content) {
		for i := range c.Ingredients {
			switch g := &c.Ingredients[i]; g.Name {
			case "smoked paprika":
				g.Amount = amount.Parse("2 tbsp")
			case "cumin":
				g.Amount = amount.Parse("1 tbsp")
			}
		}
		c.Ingredients = append(c.Ingredients, cooking.Ingredient{Section: "Pot", Name: "dark chocolate", Amount: amount.Parse("20 g")})
	})
	sd.check(sd.sam, chili)
	sd.note(sd.sam, chili, "Alex's sister makes it with chickpeas. Worth a try.")

	noodles := sd.recipe(sd.sam, cooking.Details{
		Title: "Peanut noodles", Status: cooking.Queued,
		Dish: dish("pan noodles brown herbs seeds chilli"), Tags: tags("cuisine:Thai-ish", "meal:Dinner", "other:Fast"),
	}, cooking.Content{
		Yield: cooking.Yield{Low: 2, High: 3}, Active: 15, Total: 20,
		Ingredients: list("200 g wheat noodles", "Sauce", "1/4 cup peanut butter", "2 tbsp soy sauce", "1 tbsp rice vinegar", "1 tsp honey",
			"To finish", "2-3 spring onions, sliced", "1 handful coriander (optional)", "Sesame seeds"),
		Steps: []string{"Boil the noodles 1 min less than the packet says, and keep a cup of the water.", "Whisk the sauce with a splash of the water.", "Toss everything over a high heat for a minute."},
	})
	sd.cook(sd.sam, noodles, cooking.CookLog{On: sd.day(-17), By: []int64{sd.sam.ID}, Changes: "Lime instead of vinegar",
		Photos:  []photos.File{sd.photo(1200, 900, brown, gold, green, red), sd.photo(900, 1200, brown, gold, green)},
		Ratings: []cooking.Rating{{User: sd.alex.ID, Score: 9}, {User: sd.sam.ID, Score: 8}}})
	sd.edit(sd.sam, noodles, "Trying it with tahini", func(c *cooking.Content) { c.Ingredients[1].Name = "tahini" })
	sd.cook(sd.alex, noodles, cooking.CookLog{On: sd.day(-9), By: []int64{sd.alex.ID}, Notes: "Peanut was better.",
		Ratings: []cooking.Rating{{User: sd.alex.ID, Score: 4}}})
	sd.restore(sd.alex, noodles, 1)
	sd.check(sd.alex, noodles)
	sd.shots(sd.alex, noodles, sd.photo(1000, 1000, green, cream))

	bread := sd.recipe(sd.alex, cooking.Details{
		Title: "No-knead rosemary bread", Status: cooking.Queued, Source: "A library book",
		Dish: dish("tray bake brown herbs"), Tags: tags("equipment:Oven", "other:Overnight"),
	}, cooking.Content{
		Yield: cooking.Yield{Low: 1, Unit: "loaf"}, Active: 15, Total: 14 * 60,
		Ingredients: list("3 cups flour", "1.5 tsp salt", "1 g instant yeast", "1 1/3 cups water", "2 sprigs rosemary", "1 dash olive oil"),
		Steps:       []string{"Stir everything together, cover, and leave it 12 hours.", "Fold it over twice. Rest it 1 hour.", "Bake in a lidded pot at 450 °F for 30 min, then 15 min without the lid, until it's 205 °F inside."},
	})
	sd.cook(sd.alex, bread, cooking.CookLog{On: fuzzy.MonthOf(sd.now.AddDate(0, -2, 0)), By: []int64{sd.alex.ID},
		Ratings: []cooking.Rating{{User: sd.alex.ID, Score: 10}, {User: sd.sam.ID, Score: 9}}})
	sd.cook(sd.alex, bread, cooking.CookLog{On: sd.day(-6), By: []int64{sd.alex.ID}, Notes: "Forgot it for 16 hours. No harm done."})
	loaf := sd.shots(sd.alex, bread, sd.photo(1200, 800, brown, gold))
	if sd.err == nil {
		_, sd.err = sd.cooking.Caption(sd.ctx, house.By{User: sd.alex.ID}, loaf, "", "The one that rose the most")
	}
	if sd.err == nil {
		_, sd.err = sd.cooking.Cover(sd.ctx, house.By{User: sd.alex.ID}, loaf, false)
	}

	sd.recipe(sd.sam, cooking.Details{
		Title: "Mushroom fried rice", Status: cooking.Queued,
		Dish: dish("plate rice cream mushroom peas egg"), Tags: tags("meal:Dinner", "other:Fast"),
	}, cooking.Content{
		Yield: cooking.Yield{Low: 2}, Active: 15, Total: 15,
		Ingredients: list("3 cups cooked rice, cold", "250 g mushrooms", "2 eggs", "1/2 cup frozen peas", "1 tbsp soy sauce", "100 g prawns (optional)", "White pepper"),
		Steps:       []string{"Brown the mushrooms without moving them.", "Push them aside and scramble the eggs.", "Add the rice and peas, and fry until it jumps in the pan."},
	})
	sd.recipe(sd.sam, cooking.Details{
		Title: "Chicken and orange skewers", Status: cooking.Queued,
		Dish: dish("plate pieces orange seeds"), Tags: tags("meal:Dinner"),
	}, cooking.Content{
		Yield: cooking.Yield{Low: 4}, Active: 20, Total: 80,
		Ingredients: list("1.5 lb chicken thighs, cubed", "1 orange, juice and zest", "2 tbsp honey", "3 cloves garlic, grated"),
		Steps:       []string{"Marinate the chicken for an hour.", "Grill at 220 °C for 15 min, turning once, until it's 74 °C inside."},
	})
	sd.recipe(sd.alex, cooking.Details{
		Title: "Tomato and feta salad", Status: cooking.Queued,
		Dish: dish("bowl leaves green tomato cheese"), Tags: tags("diet:Vegetarian", "meal:Lunch", "other:Fast"),
	}, cooking.Content{
		Yield: cooking.Yield{Low: 2}, Active: 10, Total: 10,
		Ingredients: list("4 tomatoes", "100 g feta", "1 handful basil", "Olive oil: a good glug"),
		Steps:       []string{"Salt the tomatoes and leave them 5 min.", "Put it all together."},
	})
	sd.recipe(sd.sam, cooking.Details{
		Title: "Berry smoothie", Status: cooking.Queued,
		Dish: dish("glass soup pink berries"), Tags: tags("meal:Breakfast"),
	}, cooking.Content{
		Yield:       cooking.Yield{Low: 2},
		Ingredients: list("2 cups frozen berries", "1 banana", "200 ml yoghurt"),
		Steps:       []string{"Blend."},
	})
	sd.recipe(sd.sam, cooking.Details{Title: "That pie from the market", Status: cooking.Queued}, cooking.Content{})
}

// day is the date n days from now.
func (sd *seeder) day(n int) fuzzy.Date { return fuzzy.DayOf(sd.now.AddDate(0, 0, n)) }

func (sd *seeder) both() []int64 { return []int64{sd.alex.ID, sd.sam.ID} }

func (sd *seeder) recipe(by house.User, d cooking.Details, c cooking.Content) int64 {
	if sd.err != nil {
		return 0
	}
	out, err := sd.cooking.Add(sd.ctx, house.By{User: by.ID}, d, c, false)
	sd.err = err
	return out.Recipe
}

func (sd *seeder) edit(by house.User, recipe int64, reason string, change func(*cooking.Content)) {
	if sd.err != nil {
		return
	}
	r, err := sd.cooking.Recipe(sd.ctx, recipe, 0)
	if err == nil {
		_, err = sd.cooking.Edit(sd.ctx, house.By{User: by.ID}, recipe, r.Current, reason, func(_ *cooking.Details, c *cooking.Content) { change(c) })
	}
	sd.err = err
}

func (sd *seeder) restore(by house.User, recipe int64, version int) {
	if sd.err == nil {
		_, sd.err = sd.cooking.Restore(sd.ctx, house.By{User: by.ID}, recipe, version)
	}
}

// cook logs a cook in the evening of its day, if it has one that is still
// to come.
func (sd *seeder) cook(by house.User, recipe int64, l cooking.CookLog) {
	if day, err := time.ParseInLocation(time.DateOnly, string(l.On), sd.now.Location()); err == nil {
		if evening := day.Add(20 * time.Hour); evening.After(*sd.at) {
			*sd.at = evening
		}
	}
	if sd.err == nil {
		_, _, sd.err = sd.cooking.LogCook(sd.ctx, house.By{User: by.ID}, recipe, l)
	}
}

// check says that a recipe has what it seems to.
func (sd *seeder) check(by house.User, recipe int64) {
	if sd.err != nil {
		return
	}
	r, err := sd.cooking.Recipe(sd.ctx, recipe, 0)
	if sd.err = err; err != nil {
		return
	}
	var has []string
	for _, i := range r.Has {
		has = append(has, i.Code)
	}
	_, sd.err = sd.cooking.Check(sd.ctx, house.By{User: by.ID}, recipe, r.Current, has, has)
}

func (sd *seeder) note(by house.User, recipe int64, text string) {
	if sd.err == nil {
		_, sd.err = sd.cooking.AddNote(sd.ctx, house.By{User: by.ID}, recipe, text)
	}
}

// dish reads "bowl soup red beans": a vessel, a food, a colour and the
// toppings.
func dish(words string) cooking.Dish {
	w := strings.Fields(words)
	return cooking.Dish{Vessel: w[0], Food: w[1], Colour: w[2], Toppings: w[3:]}
}

// tags reads "kind:Name".
func tags(ts ...string) []cooking.Tag {
	var out []cooking.Tag
	for _, t := range ts {
		kind, name, _ := strings.Cut(t, ":")
		out = append(out, cooking.Tag{Kind: kind, Name: name})
	}
	return out
}

// sections are the lines of a list that head a group.
var sections = map[string]bool{"Base": true, "Spices": true, "Pot": true, "Sauce": true, "To finish": true}

// list reads ingredients written as "2 onions, diced", "Salt: to taste",
// with "(optional)" or "!why it doesn't scale" after. A line in sections
// heads the ones that follow.
func list(lines ...string) []cooking.Ingredient {
	var out []cooking.Ingredient
	section := ""
	for _, l := range lines {
		if sections[l] {
			section = l
			continue
		}
		g := cooking.Ingredient{Section: section}
		l, g.WhyFixed, _ = strings.Cut(l, "!")
		l, g.Optional = strings.CutSuffix(l, " (optional)")
		l, g.Note, _ = strings.Cut(l, ", ")
		if name, how, ok := strings.Cut(l, ": "); ok {
			g.Name, g.Amount = name, amount.Parse(how)
		} else {
			g.Amount, g.Name = amount.Cut(l)
		}
		out = append(out, g)
	}
	return out
}
