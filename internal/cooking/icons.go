package cooking

import (
	"html/template"
	"slices"
)

// An Icon is something in a recipe that someone may have to know of: an
// allergen, a meat, or one the house added.
type Icon struct {
	// Code is the icon's word, one of Icons, or the number of one of the
	// house's own.
	Code string
	// The rest is of the house's own.
	Name    string
	Drawing string   // one of Drawings
	Words   []string // what else to look for in the ingredients, after its name
}

// Own is whether the house added it.
func (i Icon) Own() bool { return i.Name != "" }

// The icons every house has, in the order they're shown: the 14 allergens
// that labels in the EU have to name, and four meats.
var (
	allergens = []string{"gluten", "milk", "egg", "peanuts", "nuts", "soy", "sesame", "fish", "crustaceans", "molluscs", "celery", "mustard", "lupin", "sulphites"}
	meats     = []string{"beef", "pork", "poultry", "lamb"}
	Icons     = slices.Concat(allergens, meats)
	// Drawings are what the house's own can look like.
	Drawings = []string{"spice", "fruit", "vegetable", "leaf", "mushroom", "bottle"}
	// notVegetarian is what leaving meat and fish out leaves out.
	notVegetarian = slices.Concat([]string{"fish", "crustaceans", "molluscs"}, meats)
)

func drawIcon(name string) template.HTML {
	return template.HTML(`<svg class="icon-art" viewBox="0 0 48 48" aria-hidden="true">` + iconArt[name] + `</svg>`) // #nosec G203 -- the constants below
}

// iconArt are the icons' shapes, on a 48-unit square.
var iconArt = map[string]string{
	"gluten":      `<path d="M24 44V14" stroke="#b07a1e" stroke-width="3" stroke-linecap="round"/><path d="M24 37c-8 0-11-4-11-9 7 0 11 3 11 9zM24 37c8 0 11-4 11-9-7 0-11 3-11 9z" fill="#e2a93b" stroke="#b07a1e" stroke-width="1.6" stroke-linejoin="round"/><path d="M24 28c-8 0-11-4-11-9 7 0 11 3 11 9zM24 28c8 0 11-4 11-9-7 0-11 3-11 9z" fill="#e2a93b" stroke="#b07a1e" stroke-width="1.6" stroke-linejoin="round"/><path d="M24 19c-8 0-11-4-11-9 7 0 11 3 11 9zM24 19c8 0 11-4 11-9-7 0-11 3-11 9z" fill="#e2a93b" stroke="#b07a1e" stroke-width="1.6" stroke-linejoin="round"/><path d="M24 12c-4-3-4-7 0-10 4 3 4 7 0 10z" fill="#e2a93b" stroke="#b07a1e" stroke-width="1.6"/>`,
	"milk":        `<path d="M17 4h14v7l5 8v21a4 4 0 0 1-4 4H16a4 4 0 0 1-4-4V19l5-8z" fill="#fffdf6" stroke="#6f8f9c" stroke-width="2.6" stroke-linejoin="round"/><path d="M13.3 26h21.4v13a3.7 3.7 0 0 1-3.7 3.7H17a3.7 3.7 0 0 1-3.7-3.7z" fill="#a9cfdd"/><path d="M17 10.5h14" stroke="#6f8f9c" stroke-width="2.6"/>`,
	"egg":         `<path d="M24 4c8 0 15 13 15 23a15 16 0 0 1-30 0C9 17 16 4 24 4z" fill="#f3d9b4" stroke="#b98a55" stroke-width="2.4"/><circle cx="24" cy="29" r="8" fill="#f4b52e"/>`,
	"peanuts":     `<path d="M31 5c7 0 11 6 9 12-1 4-5 6-6 9-1 4 1 6-2 11-4 7-14 8-19 3-5-6-3-14 3-18 3-2 5-3 6-7 1-5 4-10 9-10z" fill="#d9a35c" stroke="#94622a" stroke-width="2.4"/><path d="M29 12l2 3M35 13l-2 4M27 20l3 2M17 28l3 3M25 28l-1 4M15 35l4 1M24 37l3-2" stroke="#94622a" stroke-width="2.2" stroke-linecap="round"/>`,
	"nuts":        `<path d="M9 21h30c0 12-7 20-15 24C16 41 9 33 9 21z" fill="#b8743a" stroke="#6f3d1a" stroke-width="2.2" stroke-linejoin="round"/><path d="M6 21C6 11 14 7 24 7s18 4 18 14c-12 4-24 4-36 0z" fill="#8a4f2b" stroke="#6f3d1a" stroke-width="2.2" stroke-linejoin="round"/><path d="M24 7V2" stroke="#6f3d1a" stroke-width="3.4" stroke-linecap="round"/>`,
	"soy":         `<path d="M40 6c4 14-8 34-28 37-5 1-8-4-5-8C18 30 24 20 27 9c2-7 11-9 13-3z" fill="#8fb84a" stroke="#557a25" stroke-width="2.4"/><circle cx="33" cy="13" r="4.6" fill="#d8e6a4"/><circle cx="27.5" cy="24" r="4.6" fill="#d8e6a4"/><circle cx="18" cy="34" r="4.6" fill="#d8e6a4"/>`,
	"sesame":      `<path transform="translate(15 13) rotate(-35)" d="M0-8c4 4 5 8 0 13-5-5-4-9 0-13z" fill="#f2dfae" stroke="#a3803a" stroke-width="2"/><path transform="translate(33 12) rotate(30)" d="M0-8c4 4 5 8 0 13-5-5-4-9 0-13z" fill="#f2dfae" stroke="#a3803a" stroke-width="2"/><path transform="translate(24 25) rotate(5)" d="M0-8c4 4 5 8 0 13-5-5-4-9 0-13z" fill="#f2dfae" stroke="#a3803a" stroke-width="2"/><path transform="translate(12 34) rotate(40)" d="M0-8c4 4 5 8 0 13-5-5-4-9 0-13z" fill="#f2dfae" stroke="#a3803a" stroke-width="2"/><path transform="translate(36 33) rotate(-40)" d="M0-8c4 4 5 8 0 13-5-5-4-9 0-13z" fill="#f2dfae" stroke="#a3803a" stroke-width="2"/><path transform="translate(24 41) rotate(85)" d="M0-8c4 4 5 8 0 13-5-5-4-9 0-13z" fill="#f2dfae" stroke="#a3803a" stroke-width="2"/>`,
	"fish":        `<path d="M4 24c6-10 20-14 30-3l9-7c-2 7-2 13 0 20l-9-7C24 38 10 34 4 24z" fill="#6fa3b8" stroke="#33677c" stroke-width="2.4" stroke-linejoin="round"/><circle cx="13" cy="22" r="2.4" fill="#1f3f4c"/><path d="M20 17c3 4 3 10 0 14" fill="none" stroke="#33677c" stroke-width="2.2" stroke-linecap="round"/>`,
	"crustaceans": `<path d="M36 10C22 4 7 12 7 26c0 11 9 17 18 16l2-7c-6 0-10-3-10-8 0-6 6-9 13-8 5 0 8-4 6-9z" fill="#ee8a63" stroke="#a9492a" stroke-width="2.4" stroke-linejoin="round"/><path d="M25 42l9 3-1-7-6-3z" fill="#ee8a63" stroke="#a9492a" stroke-width="2.2" stroke-linejoin="round"/><path d="M21 8l3 11M11 15l8 6M8 28l9-1M14 39l6-6" stroke="#a9492a" stroke-width="2.2" stroke-linecap="round"/><circle cx="31" cy="13" r="2.2" fill="#4d1c0d"/><path d="M36 11c4 0 6 3 7 8" fill="none" stroke="#a9492a" stroke-width="2.2" stroke-linecap="round"/>`,
	"molluscs":    `<path d="M24 42L6 24C5 11 15 6 24 6s19 5 18 18z" fill="#e7b7a4" stroke="#9a5a48" stroke-width="2.4" stroke-linejoin="round"/><path d="M24 41V7M24 41L14 10M24 41L34 10M24 41L7 20M24 41L41 20" stroke="#9a5a48" stroke-width="2"/><path d="M17 38h14v5H17z" fill="#e7b7a4" stroke="#9a5a48" stroke-width="2.2" stroke-linejoin="round"/>`,
	"celery":      `<path d="M15 44c-1-11 0-18 2-25h4l1 25zM23 44l-1-28h5l1 28zM29 44l-1-25h4c2 8 2 15 1 25z" fill="#b5d483" stroke="#5f8a34" stroke-width="2.2" stroke-linejoin="round"/><path d="M24 18c-5 3-13 2-14-4 0-3 2-5 5-5 0-4 5-7 9-4 4-3 9 0 9 4 3 0 5 2 5 5-1 6-9 7-14 4z" fill="#5f9a3c" stroke="#3f7027" stroke-width="2.2" stroke-linejoin="round"/>`,
	"mustard":     `<path d="M20 3h8l2 11H18z" fill="#8f6a10"/><path d="M15 14h18a4 4 0 0 1 4 4v22a4 4 0 0 1-4 4H15a4 4 0 0 1-4-4V18a4 4 0 0 1 4-4z" fill="#e9b91f" stroke="#8f6a10" stroke-width="2.4"/><path d="M12 23h24v13H12z" fill="#fff4cf"/><circle cx="18.5" cy="29.5" r="2.5" fill="#b98812"/><circle cx="25" cy="27.5" r="2.5" fill="#b98812"/><circle cx="29.5" cy="32" r="2.5" fill="#b98812"/>`,
	"lupin":       `<path d="M24 45V20" stroke="#4c7535" stroke-width="3" stroke-linecap="round"/><path d="M24 41c-7 1-11-2-13-7 6-1 11 1 13 7zM24 41c7 1 11-2 13-7-6-1-11 1-13 7z" fill="#6d9a4f"/><circle cx="24" cy="6" r="3.6" fill="#a898dc" stroke="#4b3a86" stroke-width="1.6"/><circle cx="19" cy="12" r="4.2" fill="#8f7bd0" stroke="#4b3a86" stroke-width="1.6"/><circle cx="29" cy="12" r="4.2" fill="#8f7bd0" stroke="#4b3a86" stroke-width="1.6"/><circle cx="17" cy="20" r="4.8" fill="#8f7bd0" stroke="#4b3a86" stroke-width="1.6"/><circle cx="31" cy="20" r="4.8" fill="#8f7bd0" stroke="#4b3a86" stroke-width="1.6"/><circle cx="24" cy="17" r="4.6" fill="#a898dc" stroke="#4b3a86" stroke-width="1.6"/><circle cx="19" cy="28" r="5" fill="#8f7bd0" stroke="#4b3a86" stroke-width="1.6"/><circle cx="29" cy="28" r="5" fill="#8f7bd0" stroke="#4b3a86" stroke-width="1.6"/>`,
	"sulphites":   `<path d="M13 4h22c2 13-1 23-11 24C14 27 11 17 13 4z" fill="#fffdf6" stroke="#7d5560" stroke-width="2.4" stroke-linejoin="round"/><path d="M13.5 13h21c0 8-3 13.7-10.5 13.7S13.5 21 13.5 13z" fill="#a8415c"/><path d="M24 28v14M15 43.5h18" stroke="#7d5560" stroke-width="3" stroke-linecap="round"/>`,
	"beef":        `<path d="M10 14c8-9 25-9 31 2 5 10-2 15-8 17-5 1-6 9-14 9C8 42 4 24 10 14z" fill="#c4473a" stroke="#7c241b" stroke-width="2.4"/><path d="M15 18c6-6 17-6 21 1 3 6-2 8-6 9-5 2-6 8-11 8-7 0-8-13-4-18z" fill="none" stroke="#f3cfc2" stroke-width="2.6"/><circle cx="21" cy="22" r="4" fill="#fff4e6" stroke="#f3cfc2" stroke-width="1.5"/>`,
	"pork":        `<path d="M10 7l9 5M38 7l-9 5" stroke="#b05c6c" stroke-width="9" stroke-linecap="round"/><circle cx="24" cy="26" r="17" fill="#f0a9b0" stroke="#b05c6c" stroke-width="2.4"/><ellipse cx="24" cy="31" rx="8.5" ry="6.5" fill="#f8cdd0" stroke="#b05c6c" stroke-width="2"/><circle cx="21" cy="31" r="1.9" fill="#7d3543"/><circle cx="27" cy="31" r="1.9" fill="#7d3543"/><circle cx="16.5" cy="21" r="2.2" fill="#3b1e24"/><circle cx="31.5" cy="21" r="2.2" fill="#3b1e24"/>`,
	"poultry":     `<path d="M15 33L8 40" stroke="#efe2cb" stroke-width="6" stroke-linecap="round"/><circle cx="6.5" cy="37.5" r="3.6" fill="#efe2cb"/><circle cx="10.5" cy="42" r="3.6" fill="#efe2cb"/><path d="M29 5c9 0 14 7 13 14-1 9-9 13-17 14-4 0-6 3-9 3l-4-5c1-3 3-4 4-8 1-10 5-18 13-18z" fill="#cf8536" stroke="#824a12" stroke-width="2.4"/><path d="M25 12c2-2 5-3 8-2" fill="none" stroke="#f0b873" stroke-width="3" stroke-linecap="round"/>`,
	"lamb":        `<path d="M12 18c-6-1-9 2-8 5 4 2 8 0 10-3zM36 18c6-1 9 2 8 5-4 2-8 0-10-3z" fill="#5b4c44"/><path d="M14 17c-2 14 3 27 10 27s12-13 10-27z" fill="#75645a"/><path d="M12 19c-4-4 0-10 4-9 1-6 8-8 11-4 5-2 9 2 8 6 4 2 3 8-1 8-3 2-6 1-7-1-3 3-7 3-9 0-2 1-4 1-6 0z" fill="#fffaf0" stroke="#b5a690" stroke-width="2"/><circle cx="19" cy="27" r="1.9" fill="#1f1a16"/><circle cx="29" cy="27" r="1.9" fill="#1f1a16"/><path d="M21.5 37h5" stroke="#1f1a16" stroke-width="2.6" stroke-linecap="round"/>`,
	"spice":       `<path d="M8 33L33 8l8 8-25 25z" fill="#b5692f" stroke="#6e3a13" stroke-width="2.4" stroke-linejoin="round"/><path d="M13 36.5L37 12.5" stroke="#6e3a13" stroke-width="2.2"/><circle cx="12" cy="37" r="5.5" fill="#d08a4c" stroke="#6e3a13" stroke-width="2.2"/><path d="M12 34.5a2.5 2.5 0 1 0 2.3 3.2" fill="none" stroke="#6e3a13" stroke-width="1.9" stroke-linecap="round"/>`,
	"fruit":       `<path d="M24 14c10-7 19 0 17 12-1 10-9 19-17 16-8 3-16-6-17-16C5 14 14 7 24 14z" fill="#d95b4a" stroke="#8c2a19" stroke-width="2.4"/><path d="M24 14c0-5 2-8 5-10" fill="none" stroke="#6f3d1a" stroke-width="3" stroke-linecap="round"/>`,
	"vegetable":   `<path d="M31 14c4 4 3 9-1 14L10 43c-3 2-6-1-4-4l14-21c4-5 8-7 11-4z" fill="#ec8a35" stroke="#a9561a" stroke-width="2.4"/><path d="M30 16c-2-6 0-11 4-13 0 4 0 5 2 7 3-2 6-1 9 1-4 3-9 6-15 5z" fill="#6d9a4f" stroke="#3f7027" stroke-width="2"/>`,
	"leaf":        `<path d="M7 41C5 20 18 6 42 6c1 23-12 36-29 31" fill="#6d9a4f" stroke="#3f7027" stroke-width="2.4" stroke-linejoin="round"/><path d="M7 42c6-12 13-19 24-26" fill="none" stroke="#dfe9c8" stroke-width="2.6" stroke-linecap="round"/>`,
	"mushroom":    `<path d="M18 26h12l2 14a4 4 0 0 1-4 4h-8a4 4 0 0 1-4-4z" fill="#efe2cb" stroke="#8a6a4a" stroke-width="2.2"/><path d="M5 26C5 13 13 5 24 5s19 8 19 21z" fill="#a9795a" stroke="#6b452b" stroke-width="2.4" stroke-linejoin="round"/>`,
	"bottle":      `<path d="M20 3h8v11c6 3 8 7 8 12v15a4 4 0 0 1-4 4H16a4 4 0 0 1-4-4V26c0-5 2-9 8-12z" fill="#7a9b6e" stroke="#3f5a35" stroke-width="2.4" stroke-linejoin="round"/><path d="M13 28h22v10H13z" fill="#fffaf0"/>`,
}
