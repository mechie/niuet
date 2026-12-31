package cooking

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"testing"

	"github.com/mechie/niuet/internal/house"
)

// update makes changes to the kitchen that have to work.
func update(t *testing.T, s *Store, changes ...KitchenChange) ([]Changed, int64) {
	t.Helper()
	did, action, err := s.UpdateKitchen(t.Context(), alex, changes...)
	if err != nil {
		t.Fatalf("%+v: %v", changes, err)
	}
	return did, action
}

func kitchen(t *testing.T, s *Store) Kitchen {
	t.Helper()
	k, err := s.Kitchen(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestStock(t *testing.T) {
	s := newStore(t)
	spices := "Spices"
	did, _ := update(t, s,
		SetStock{Name: "Cumin", Tier: "sometimes", Category: &spices},
		SetStock{Name: " white  miso ", Tier: "always", Note: new("in the door")},
		SetStock{Name: "Brown rice", Tier: "usually"},
		SetStock{Name: "Anise", Tier: "sometimes", Category: &spices, Out: new(true)},
		SetStock{Name: "miso", Tier: "sometimes"})
	if k := kind(t, s); k != "kitchen.update Cumin, white miso, Brown rice, Anise, miso" {
		t.Error(k)
	}
	if last := did[4]; !reflect.DeepEqual(last, Changed{Kind: "stock.add", Name: "miso", To: "sometimes", Like: []string{"white miso"}}) || did[0].Like != nil {
		t.Errorf("%+v", did)
	}
	want := []StockItem{
		{Name: "white miso", Tier: "always", Note: "in the door"},
		{Name: "Brown rice", Tier: "usually"},
		{Name: "miso", Tier: "sometimes"},
		{Name: "Anise", Category: "Spices", Tier: "sometimes", Out: true},
		{Name: "Cumin", Category: "Spices", Tier: "sometimes"},
	}
	if got := kitchen(t, s).Stock; !slices.Equal(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}

	for _, tc := range []struct {
		c    SetStock
		want Changed
		now  StockItem
	}{
		{SetStock{Name: "WHITE MISO", Out: new(true)}, Changed{Kind: "stock.out", Name: "white miso"}, StockItem{Name: "white miso", Tier: "always", Note: "in the door", Out: true}},
		{SetStock{Name: "white miso", Out: new(true)}, Changed{Name: "white miso"}, StockItem{Name: "white miso", Tier: "always", Note: "in the door", Out: true}},
		{SetStock{Name: "White-Mísó", Tier: "usually"}, Changed{Kind: "stock.move", Name: "white miso", From: "always", To: "usually"}, StockItem{Name: "white miso", Tier: "usually", Note: "in the door", Out: true}},
		{SetStock{Name: "white miso", Out: new(false)}, Changed{Kind: "stock.back", Name: "white miso"}, StockItem{Name: "white miso", Tier: "usually", Note: "in the door"}},
		{SetStock{Name: "white miso", Tier: "always", Out: new(true)}, Changed{Kind: "stock.out", Name: "white miso", From: "usually", To: "always"}, StockItem{Name: "white miso", Tier: "always", Note: "in the door", Out: true}},
		{SetStock{Name: "white miso", Tier: "usually", Out: new(false)}, Changed{Kind: "stock.back", Name: "white miso", From: "always", To: "usually"}, StockItem{Name: "white miso", Tier: "usually", Note: "in the door"}},
		{SetStock{Name: "white miso", Rename: "White miso", Category: new("Pastes"), Note: new("")}, Changed{Kind: "stock.edit", Name: "White miso", Was: "white miso"}, StockItem{Name: "White miso", Category: "Pastes", Tier: "usually"}},
	} {
		did, _ := update(t, s, tc.c)
		if !reflect.DeepEqual(did, []Changed{tc.want}) || !slices.Contains(kitchen(t, s).Stock, tc.now) {
			t.Errorf("%+v: %+v\n%+v", tc.c, did, kitchen(t, s).Stock)
		}
		if tc.want.Kind != "" && kind(t, s) != tc.want.Kind+" "+tc.want.Name {
			t.Error(kind(t, s))
		}
	}

	update(t, s, SetStock{Name: "cumin", Out: new(true)}, SetStock{Name: "Cumin", Out: new(false)})
	if k := kind(t, s); k != "kitchen.update Cumin" {
		t.Errorf("two changes to one thing: %s", k)
	}

	did, action := update(t, s, RemoveStock{"cumin"})
	if !reflect.DeepEqual(did, []Changed{{Kind: "stock.remove", Name: "Cumin"}}) || len(kitchen(t, s).Stock) != 4 {
		t.Errorf("%+v", did)
	}
	undo(t, s, action)
	if len(kitchen(t, s).Stock) != 5 {
		t.Error("cumin didn't come back")
	}
	if _, action := update(t, s); action != 0 {
		t.Error("no changes made an action")
	}
}

func TestKitchenRefuses(t *testing.T) {
	s := newStore(t)
	update(t, s, SetStock{Name: "White miso", Tier: "always"}, SetStock{Name: "Rice", Tier: "always"},
		SetTaste{Subject: "Olives", Strength: "never"}, SetTaste{Subject: "Anchovies", Strength: "avoid"},
		SetEquipment{Name: "Wok", Have: new(true)}, SetEquipment{Name: "Oven", Have: new(true)},
		SetHouseNote{Topic: "Lunch", Text: "Two boxes"}, SetHouseNote{Topic: "Batches", Text: "Six"})
	was := kitchen(t, s)

	for _, tc := range []struct {
		c          KitchenChange
		field, msg string
	}{
		{SetStock{Name: " ", Tier: "always"}, "name", "cooking.error.name"},
		{SetStock{Name: "Tea", Tier: "never"}, "tier", "error.choice"},
		{SetStock{Name: "Rice", Rename: "white MÍSO"}, "name", "cooking.error.taken"},
		{SetTaste{Strength: "never"}, "name", "cooking.error.name"},
		{SetTaste{Subject: "Kale", Strength: "hates"}, "strength", "error.choice"},
		{SetTaste{Subject: "Olives", Rename: "anchovies"}, "name", "cooking.error.taken"},
		{SetEquipment{}, "name", "cooking.error.name"},
		{SetEquipment{Name: "Wok", Rename: "oven"}, "name", "cooking.error.taken"},
		{SetHouseNote{Text: "x"}, "name", "cooking.error.name"},
		{SetHouseNote{Topic: "Dinner", Text: " "}, "text", "cooking.error.note"},
		{SetHouseNote{Topic: "Lunch", Rename: "batches"}, "name", "cooking.error.taken"},
		{RemoveStock{}, "name", "cooking.error.name"},
	} {
		// What came before it goes too.
		did, action, err := s.UpdateKitchen(t.Context(), alex, SetStock{Name: "Tea", Tier: "always"}, tc.c)
		refused(t, err, tc.field, tc.msg)
		if did != nil || action != 0 {
			t.Errorf("%+v: %+v", tc.c, did)
		}
	}
	for _, tc := range []struct {
		c    KitchenChange
		like []string
	}{
		{SetStock{Name: "miso", Out: new(true)}, []string{"White miso"}},
		{SetStock{Name: "basmati rice", Out: new(true)}, []string{"Rice"}},
		{RemoveStock{"tea"}, nil},
		{SetTaste{Subject: "green olives"}, []string{"Olives"}},
		{SetTaste{User: 1, Subject: "olives"}, nil}, // the household's, not Alex's
		{RemoveTaste{Subject: "Kale"}, nil},
		{RemoveEquipment{"small wok"}, []string{"Wok"}},
		// A misspelt name doesn't become a second one.
		{SetEquipment{Name: "Wokk", Note: new("dented")}, nil},
		{SetEquipment{Name: "big wok"}, []string{"Wok"}},
		{SetEquipment{Name: "Wokk", Rename: "Big wok", Have: new(true)}, nil},
		{SetStock{Name: "Basmati", Rename: "Brown rice", Tier: "always"}, nil},
		{SetTaste{Subject: "Green ones", Rename: "Green olives", Strength: "avoid"}, nil},
		{SetHouseNote{Topic: "Midday", Rename: "Dinner", Text: "Three boxes"}, nil},
		{RemoveHouseNote{"lunches at work"}, []string{"Lunch"}},
	} {
		_, _, err := s.UpdateKitchen(t.Context(), alex, tc.c)
		var u *UnknownError
		if !errors.As(err, &u) || !errors.Is(err, house.ErrNotFound) || !slices.Equal(u.Like, tc.like) {
			t.Errorf("%+v: %v, %+v", tc.c, err, u)
		}
	}
	if got := kitchen(t, s); !reflect.DeepEqual(got, was) {
		t.Errorf("changed: %+v", got)
	}
}

// Undoing a rename can't give back a name that something else has now,
// accents and capitals aside.
// Names are in order whatever their accents, and one without words isn't
// like the others.
func TestKitchenNames(t *testing.T) {
	s := newStore(t)
	did, _ := update(t, s,
		SetStock{Name: "Zest", Tier: "always"}, SetStock{Name: "Àpat", Tier: "always"}, SetStock{Name: "🍋", Tier: "always"}, SetStock{Name: "flour", Tier: "always"},
		SetTaste{Subject: "Zest", Strength: "loves"}, SetTaste{Subject: "Ànec", Strength: "loves"},
		SetEquipment{Name: "Wok", Have: new(true)}, SetEquipment{Name: "½ cup", Have: new(true)}, SetEquipment{Name: "¼ cup", Have: new(true)}, SetEquipment{Name: "Èxtractor", Have: new(true)},
		SetHouseNote{Topic: "Zest", Text: "Fine"}, SetHouseNote{Topic: "Àpats", Text: "At nine"})
	for _, d := range did {
		if d.Like != nil {
			t.Errorf("%s is like %v", d.Name, d.Like)
		}
	}
	k := kitchen(t, s)
	var got []string
	for _, i := range k.Stock {
		got = append(got, i.Name)
	}
	for _, i := range k.Tastes {
		got = append(got, i.Subject)
	}
	for _, i := range k.Equipment {
		got = append(got, i.Name)
	}
	for _, i := range k.Notes {
		got = append(got, i.Topic)
	}
	if want := []string{"Àpat", "flour", "Zest", "🍋", "Ànec", "Zest", "Èxtractor", "Wok", "¼ cup", "½ cup", "Àpats", "Zest"}; !slices.Equal(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
	var unknown *UnknownError
	if _, _, err := s.UpdateKitchen(t.Context(), alex, RemoveStock{"🍊"}); !errors.As(err, &unknown) || unknown.Like != nil {
		t.Errorf("removing what's unknown: %v", err)
	}
}

func TestKitchenNamesStayUnique(t *testing.T) {
	for _, tc := range []struct{ add, rename, other KitchenChange }{
		{SetStock{Name: "Creme", Tier: "always"}, SetStock{Name: "Creme", Rename: "Cream"}, SetStock{Name: "Crème", Tier: "always"}},
		{SetStock{Name: "🍋", Tier: "always"}, SetStock{Name: "🍋", Rename: "Lemons"}, SetStock{Name: "🍋", Tier: "always"}},
		{SetTaste{Subject: "Creme", Strength: "never"}, SetTaste{Subject: "Creme", Rename: "Cream"}, SetTaste{Subject: "Crème", Strength: "loves"}},
		{SetTaste{User: 1, Subject: "Creme", Strength: "never"}, SetTaste{User: 1, Subject: "Creme", Rename: "Cream"}, SetTaste{User: 1, Subject: "Crème", Strength: "loves"}},
		{SetEquipment{Name: "Rapé", Have: new(true)}, SetEquipment{Name: "Rapé", Rename: "Grater"}, SetEquipment{Name: "RAPE", Have: new(true)}},
		{SetHouseNote{Topic: "Cafe", Text: "Black"}, SetHouseNote{Topic: "Cafe", Rename: "Coffee"}, SetHouseNote{Topic: "Café", Text: "White"}},
	} {
		s := newStore(t)
		update(t, s, tc.add)
		_, renamed := update(t, s, tc.rename)
		_, added := update(t, s, tc.other)
		was := kitchen(t, s)
		if _, err := s.House.Undo(t.Context(), alex, renamed); !errors.Is(err, house.ErrChanged) || !reflect.DeepEqual(kitchen(t, s), was) {
			t.Errorf("%+v: %v, %+v", tc.rename, err, kitchen(t, s))
		}
		// With the other gone, the name is free.
		undo(t, s, added)
		undo(t, s, renamed)
	}

	// One's taste and the household's can be of the same.
	s := newStore(t)
	update(t, s, SetTaste{Subject: "Creme", Strength: "loves"}, SetTaste{User: 1, Subject: "Crème", Strength: "never"}, SetTaste{User: 2, Subject: "creme", Strength: "avoid"})
}

// The kitchen is read as it was at one moment.
func TestKitchenReadsOneMoment(t *testing.T) {
	s := newStore(t)
	ctx := t.Context()
	write := func(i int) error {
		n := fmt.Sprint(i)
		_, _, err := s.UpdateKitchen(ctx, alex, SetTaste{Subject: "x", Strength: "loves", Note: &n}, SetStock{Name: "x", Tier: "always", Note: &n},
			SetEquipment{Name: "x", Have: new(true), Note: &n}, SetHouseNote{Topic: "x", Text: n})
		return err
	}
	if err := write(0); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		for i := range 200 {
			if err := write(i + 1); err != nil {
				done <- err
				return
			}
		}
		done <- nil
	}()
	for writing := true; writing; {
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
			writing = false // and it's read once more
		default:
		}
		k := kitchen(t, s)
		if len(k.Tastes) != 1 || len(k.Stock) != 1 || len(k.Equipment) != 1 || len(k.Notes) != 1 ||
			k.Stock[0].Note != k.Tastes[0].Note || k.Equipment[0].Note != k.Tastes[0].Note || k.Notes[0].Text != k.Tastes[0].Note {
			t.Fatalf("a kitchen that never was: %+v", k)
		}
	}
}

func TestTastes(t *testing.T) {
	s := newStore(t)
	update(t, s,
		SetTaste{User: 2, Subject: "Coriander", Strength: "loves"},
		SetTaste{User: 2, Subject: "Blue cheese", Strength: "never", Note: new("allergic")},
		SetTaste{User: 1, Subject: "coriander", Strength: "avoid"},
		SetTaste{Subject: "Garlic", Strength: "loves"})
	if got, want := kitchen(t, s).Tastes, []Taste{
		{0, "", "", "loves", "Garlic", ""},
		{1, "", "Alex", "avoid", "coriander", ""},
		{2, "", "Sam", "never", "Blue cheese", "allergic"},
		{2, "", "Sam", "loves", "Coriander", ""},
	}; !slices.Equal(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	if never, err := s.Never(t.Context()); err != nil || len(never) != 1 || never[0].Subject != "Blue cheese" {
		t.Errorf("%+v, %v", never, err)
	}

	did, _ := update(t, s, SetTaste{User: 1, Subject: "Coriander", Strength: "never"})
	if !reflect.DeepEqual(did[0], Changed{Kind: "taste.edit", Name: "coriander", Who: "Alex", From: "avoid", To: "never"}) || kind(t, s) != "taste.edit coriander" {
		t.Errorf("%+v", did)
	}
	did, _ = update(t, s, SetTaste{User: 1, Subject: "coriander", Rename: "Fresh coriander", Note: new("cooked is fine")})
	if !reflect.DeepEqual(did[0], Changed{Kind: "taste.edit", Name: "Fresh coriander", Was: "coriander", Who: "Alex"}) {
		t.Errorf("%+v", did)
	}
	if _, action := update(t, s, SetTaste{User: 1, Subject: "Fresh coriander", Strength: "never"}); action != 0 {
		t.Error("the same again made an action")
	}
	did, _ = update(t, s, RemoveTaste{User: 2, Subject: "coriander"})
	if did[0].Kind != "taste.remove" || !slices.Equal(kitchen(t, s).Tastes, []Taste{
		{0, "", "", "loves", "Garlic", ""},
		{1, "", "Alex", "never", "Fresh coriander", "cooked is fine"},
		{2, "", "Sam", "never", "Blue cheese", "allergic"},
	}) {
		t.Errorf("%+v", kitchen(t, s).Tastes)
	}
}

func TestGuests(t *testing.T) {
	s := newStore(t)
	did, _ := update(t, s,
		SetTaste{Guest: "Kim", Subject: "Nuts", Strength: "never", Note: new("all")},
		SetTaste{Guest: "kim", Subject: "Figs", Strength: "loves"},
		SetTaste{User: 1, Subject: "Nuts", Strength: "loves"},
		SetGuest{Name: "Jo"})
	if !reflect.DeepEqual(did[1], Changed{Kind: "taste.add", Name: "Figs", Who: "Kim, a guest", To: "loves"}) || did[3].Kind != "guest.add" {
		t.Errorf("%+v", did)
	}
	want := []Guest{{Name: "Jo"}, {"Kim", []Taste{{0, "Kim", "Kim", "never", "Nuts", "all"}, {0, "Kim", "Kim", "loves", "Figs", ""}}}}
	k := kitchen(t, s)
	if !reflect.DeepEqual(k.Guests, want) || !slices.Equal(k.Tastes, []Taste{{1, "", "Alex", "loves", "Nuts", ""}}) {
		t.Errorf("%+v", k)
	}
	if never, err := s.Never(t.Context()); err != nil || len(never) != 0 {
		t.Errorf("a guest's limits are nobody's here: %+v, %v", never, err)
	}

	if _, action := update(t, s, SetGuest{Name: "jo"}); action != 0 {
		t.Error("the same again made an action")
	}
	update(t, s, SetGuest{Name: "jo", Rename: "Joan"})
	if kind(t, s) != "guest.edit Joan" {
		t.Error(kind(t, s))
	}
	fails := func(c KitchenChange, msg string) {
		t.Helper()
		_, _, err := s.UpdateKitchen(t.Context(), alex, c)
		refused(t, err, "name", msg)
	}
	fails(SetGuest{Name: "joan", Rename: "kim"}, "cooking.error.taken")
	fails(SetGuest{Name: "Joan", Only: OnlyNew}, "cooking.error.taken")
	fails(SetGuest{Name: "Joan", Rename: "ALEX"}, "cooking.error.lives_here")
	fails(SetGuest{Name: "sam"}, "cooking.error.lives_here")
	fails(SetTaste{Guest: "Sam", Subject: "Nuts", Strength: "never"}, "cooking.error.lives_here")
	for _, c := range []KitchenChange{
		SetGuest{Name: "Robin", Rename: "Rob"}, SetGuest{Name: "Robin", Only: OnlyOld}, RemoveGuest{"Robin"}, RemoveTaste{Guest: "Robin", Subject: "Nuts"},
		SetTaste{Guest: "Robin", Subject: "Nuts"}, SetTaste{Guest: "Robin", Subject: "Nuts", Strength: "never", Rename: "Figs"},
		SetTaste{Guest: "Robin", Subject: "Nuts", Strength: "never", Only: OnlyOld},
	} {
		var u *UnknownError
		if _, _, err := s.UpdateKitchen(t.Context(), alex, c); !errors.As(err, &u) || u.Name != "Robin" {
			t.Errorf("%+v: %v", c, err)
		}
	}

	// They go with their tastes, and an undo brings both back.
	_, action := update(t, s, RemoveGuest{"KIM"})
	if k := kitchen(t, s); len(k.Guests) != 1 || len(k.Tastes) != 1 || kind(t, s) != "guest.remove Kim" {
		t.Errorf("%+v", k)
	}
	if _, err := s.House.Undo(t.Context(), alex, action); err != nil {
		t.Fatal(err)
	}
	if k := kitchen(t, s); !reflect.DeepEqual(k.Guests[1], want[1]) {
		t.Errorf("%+v", k.Guests)
	}
	update(t, s, RemoveTaste{Guest: "kim", Subject: "nuts"})
	if k := kitchen(t, s); len(k.Guests[1].Tastes) != 1 || len(k.Tastes) != 1 {
		t.Errorf("%+v", k)
	}
}

func TestEquipmentAndNotes(t *testing.T) {
	s := newStore(t)
	did, _ := update(t, s,
		SetEquipment{Name: "Thermometer", Have: new(false), Note: new("say what to look for")},
		SetEquipment{Name: "Wok", Have: new(true)},
		SetEquipment{Name: "Air fryer", Have: new(true)},
		SetHouseNote{Topic: "Lunch", Text: "Two boxes\r\nof 500 ml "},
		SetHouseNote{Topic: "Batches", Text: "Six portions"},
		SetHouseNote{Topic: "Big lunch", Text: "Sundays"})
	if did[5].Kind != "house_note.add" || !slices.Equal(did[5].Like, []string{"Lunch"}) {
		t.Errorf("%+v", did)
	}
	k := kitchen(t, s)
	if want := []Equipment{{"Air fryer", true, ""}, {"Wok", true, ""}, {"Thermometer", false, "say what to look for"}}; !slices.Equal(k.Equipment, want) {
		t.Errorf("%+v", k.Equipment)
	}
	if want := []HouseNote{{"Batches", "Six portions"}, {"Big lunch", "Sundays"}, {"Lunch", "Two boxes\nof 500 ml"}}; !slices.Equal(k.Notes, want) {
		t.Errorf("%+v", k.Notes)
	}

	for _, tc := range []struct {
		c    KitchenChange
		want string
	}{
		{SetEquipment{Name: "thermometer", Have: new(true), Note: new("")}, "equipment.edit"},
		{SetEquipment{Name: "Wok", Rename: "Big wok"}, "equipment.edit"},
		{SetEquipment{Name: "Air fryer"}, ""},
		{RemoveEquipment{"Air fryer"}, "equipment.remove"},
		{SetHouseNote{Topic: "batches", Text: "Eight portions"}, "house_note.edit"},
		{SetHouseNote{Topic: "Lunch", Rename: "Lunch boxes"}, "house_note.edit"},
		{SetHouseNote{Topic: "Batches"}, ""},
		{RemoveHouseNote{"big lunch"}, "house_note.remove"},
	} {
		if did, action := update(t, s, tc.c); did[0].Kind != tc.want || (action == 0) != (tc.want == "") {
			t.Errorf("%+v: %+v, %d", tc.c, did, action)
		}
	}
	k = kitchen(t, s)
	if !slices.Equal(k.Equipment, []Equipment{{"Big wok", true, ""}, {"Thermometer", true, ""}}) ||
		!slices.Equal(k.Notes, []HouseNote{{"Batches", "Eight portions"}, {"Lunch boxes", "Two boxes\nof 500 ml"}}) {
		t.Errorf("%+v", k)
	}
}
