package demo

import (
	"slices"

	"github.com/mechie/niuet/internal/cooking"
	"github.com/mechie/niuet/internal/house"
)

func (sd *seeder) kitchen() {
	alex, sam := sd.alex.ID, sd.sam.ID
	sd.update(sd.alex,
		cooking.SetTaste{User: sam, Subject: "Hazelnuts", Strength: "never", Note: new("allergic; other nuts are fine")},
		cooking.SetTaste{User: sam, Subject: "Raw onion", Strength: "avoid"},
		cooking.SetTaste{User: sam, Subject: "Anything with lime", Strength: "loves"},
		cooking.SetTaste{User: alex, Subject: "Liver", Strength: "never"},
		cooking.SetTaste{User: alex, Subject: "Prawns", Strength: "never"},
		cooking.SetTaste{User: alex, Subject: "Very sweet mains", Strength: "avoid", Note: new("a spoonful of honey is fine")},
		cooking.SetTaste{User: alex, Subject: "Black pepper", Strength: "loves"},
		cooking.SetTaste{Subject: "Soups that are a whole dinner", Strength: "loves"},
		cooking.SetTaste{Guest: "Kim", Subject: "Walnuts", Strength: "never", Note: new("and anything fried with them")},
		cooking.SetTaste{Guest: "Jo", Subject: "Meat", Strength: "never"},
		cooking.SetTaste{Guest: "Jo", Subject: "Aubergine", Strength: "avoid"},
		cooking.SetTaste{Guest: "Jo", Subject: "Mushrooms", Strength: "loves"},
		cooking.SetGuest{Name: "Robin"},
	)
	stock := func(tier, category string, names ...string) {
		var cs []cooking.KitchenChange
		for _, n := range names {
			cs = append(cs, cooking.SetStock{Name: n, Tier: tier, Category: &category})
		}
		sd.update(sd.sam, cs...)
	}
	stock("always", "Basics", "Olive oil", "Flour", "Basmati rice", "Eggs")
	stock("always", "Tins", "Chopped tomatoes", "Chickpeas")
	stock("always", "Spices", "Smoked paprika", "Cumin", "Black pepper")
	stock("usually", "Fridge", "Butter", "Yoghurt", "White miso")
	stock("usually", "Freezer", "Peas", "Chicken thighs", "Berries")
	stock("sometimes", "Fridge", "Feta", "Tahini")
	stock("sometimes", "", "Dark chocolate", "Peanut butter")
	sd.update(sd.sam, cooking.SetStock{Name: "White miso", Out: new(true)})
	sd.update(sd.sam, cooking.SetStock{Name: "Chicken thighs", Note: new("in bags of 500 g")})
	sd.update(sd.alex, cooking.SetStock{Name: "Tahini", Tier: "usually"})
	sd.update(sd.alex,
		cooking.SetEquipment{Name: "Pressure cooker", Have: new(true), Note: new("6 litres; needs a cup of liquid")},
		cooking.SetEquipment{Name: "Cast iron pan", Have: new(true)},
		cooking.SetEquipment{Name: "Stick blender", Have: new(true)},
		cooking.SetEquipment{Name: "Meat thermometer", Have: new(false), Note: new("say what it should look like")},
		cooking.SetEquipment{Name: "Microwave", Have: new(false)},
		cooking.SetHouseNote{Topic: "Batches", Text: "Cook for four on weekdays: two for dinner, two for lunch the next day."},
		cooking.SetHouseNote{Topic: "Lunch boxes", Text: "They hold 500 ml. No raw salad in them: it wilts."},
		cooking.SetHouseNote{Topic: "How to answer", Text: "Keep it short. Ask first what's in the fridge."},
	)
}

// icons hides one this house has no use for.
func (sd *seeder) icons() {
	if sd.err == nil {
		shown := slices.DeleteFunc(slices.Clone(cooking.Icons), func(code string) bool { return code == "lupin" })
		_, sd.err = sd.cooking.ShowIcons(sd.ctx, house.By{User: sd.sam.ID}, shown)
	}
}

func (sd *seeder) update(by house.User, changes ...cooking.KitchenChange) {
	if sd.err == nil {
		_, _, sd.err = sd.cooking.UpdateKitchen(sd.ctx, house.By{User: by.ID}, changes...)
	}
}
