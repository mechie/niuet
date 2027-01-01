# Decisions

What was decided, why, and what was rejected. Check here before
re-deciding anything; the date each was made or last revised ends its
heading.

## Structure

### Its own repo, sharing Butaca's `kit/` (2026-12-22)
Niuet is a sibling of [Butaca](https://github.com/mechie/butaca): Go,
SQLite, server-rendered HTML, one binary on a tailnet. The parts that are
the same and security-sensitive (the OAuth server, remote MCP's public
listener, the MCP protocol, the Markdown renderer) are imported from
Butaca's public `kit/` folder at a released version, so a fix is made
once. Smaller parts are copied and then owned here, since the two apps'
needs differ. Rejected: one repo with two binaries (releases and history
tangled together); recipes as another type inside Butaca (its data
belongs to one person each, and a film's content doesn't change); copying
everything (security fixes made twice).

### Sections that don't know each other (2026-12-22)
Cooking, lists and notes are sections: each has its own Go package,
table prefix and links (`/cooking/…`). People, sign-in, language, history,
undo, photos and export belong to the app, so another section gets them
for free. Sections never import each other. Left out: a plugin system,
section settings and any generic "item" model, until a third section
shows what they'd need.

### The demo is the app itself, in the browser (2026-12-22)
The demo site runs the real app on an invented house inside the visitor's
browser, as Butaca's does, from static files.
- **Rejected: a copy of its pages**, on which nothing could be tapped, and
  a server for it, which would be a public one to keep safe.
- **What a visitor does stays in their browser.** Nobody sees anybody
  else's, and no assistant can connect, since nothing outside reaches it.
- **It has a landing page**, because the app is several megabytes: nothing
  of it downloads until the button is pressed.

## People and data

### One shared household (2026-12-22)
Everyone on the allow list sees and can change everything, in every
section, and so can the assistants they connect. Names say who did
something; they never limit who sees it. Only account settings are
personal: language, theme and connections. So queries aren't scoped by
person, unlike Butaca's, and IDs in links are plain numbers: there's
nobody to hide a count from, and "recipe 4" is how people talk about one.

### No sign-in screen (2026-12-22)
Tailscale Serve says who a request is from, and the app allow-lists
logins. That's safe only while nothing but Serve can reach the app.

### Recipes keep every version (2026-12-22)
A change to a recipe adds a version and never edits one, and a cook points
at the version that was made, so a rating stays with what it rated.

A version also points at the one before it, so one that others were
built on can't be undone. An undone one's number isn't given to another,
since an edit says by number which version it started from.

A recipe's title, tags, status and drawing belong to no version: changing
them isn't changing how it's made.

### Ratings are half stars (2026-12-22)
Stored as whole numbers from 1 to 10; shown, entered and spoken as half
stars, so "a 4" can't be read as 4 out of 10. A recipe's rating is the
average of its newest version anyone rated, and lists say which: an older
version's stars would flatter, or damn, the one that replaced it.

### Amounts are read from what people write (2026-12-22)
An ingredient's amount is entered as text, "1½ cups", by people and
assistants alike, and `internal/cooking/amount` reads the number and the
unit. What it can't read whole stays as text, which shows as written and
neither scales nor converts, so nothing is lost by a wrong guess.
- **Units are codes**, so they're translated, and only volumes convert to
  volumes and weights to weights: a cup of flour in grams needs its
  density.
- **Scaling and converting round** to what a kitchen can measure, always
  from the amount stored, and never change it.
- An amount can be **fixed**, with why: the liquid a pressure cooker needs
  isn't halved with the recipe.

### A cooked recipe isn't queued (2026-12-22)
Logging a cook of a queued recipe makes it a keeper if it was rated four
stars or more, and one to retry otherwise, in the same action. Any other
status is changed only by someone choosing to.

### The kitchen goes by names (2026-12-22)
Tastes, stock, equipment and house notes are changed by name, not by ID,
since that's how people and assistants speak of them: "we're out of
miso". There's one of each name, whatever its accents and capitals: the
name without them is kept beside it and unique, so undoing can't bring
back a second one either. A change to something that isn't there is
refused with the names it may mean, and never guesses: "miso" may not be
the white one. Running out of something keeps its tier, which says what's
usual.

### Guests are a name and their tastes (2026-12-31)
What visitors don't eat is kept so that nobody has to ask twice. Guests
aren't people of the house: nobody signs in as one, and there are no contact
details, nor who came when.
- **They count only when they're coming**, which only whoever asks knows. So
  an assistant is shown them apart, and what every answer about a recipe
  repeats, that someone must never be given something, leaves them out.
- **A guest's "never" is as hard as anyone's** while they are. Recipes don't
  warn of it: the assistant says it when it suggests something.
- **Adding a taste adds the guest**, by name as everything in the kitchen.
  One can't have the name of someone who lives here.

### A list lives on (2026-12-22)
A list stays once everything on it is done, for the next time: the
shopping is one list every week. Ticked items drop below the rest until
someone clears them, and adding one of them again puts it back instead of
making a second. What's the same but for capitals, accents and
punctuation is the same thing, though a hyphen parts two words: "ice-cream"
is "ice cream", not "icecream". "Egg" and "eggs" aren't the same, and an
assistant is told what's close.

A tick says what the item should be, not to change it, so one that's sent
twice, or by two people at once, does no harm. Each tick is an action, as
every change is, but the history leaves out those made in the app: a
week's shopping would bury everything else.

Lists and the kitchen's stock are apart, but for one thing: ticking what the
kitchen has as out says it was bought ("Buying it puts it back").

### A list can go in shop order (2026-12-31)
Nobody sorts a list by hand before shopping, but the order things are ticked
in is the way round the shop. A list learns it, and shows it once someone
says so in its menu: off, it goes as things are added, which is right for
any list that isn't shopping.
- **A trip is one person's ticks with less than an hour between them**, and
  counts once no tick has got here for an hour, or the list would move under
  whoever is in the shop. Undoing a tick is all that unlearns it at once.
  Two people who part ways in the shop each walk their own.
- **Ticks within five seconds of each other are one stop**, whose things have
  no order among them, and a trip under a minute is none: ticking everything
  once at home teaches nothing.
- **The last eight trips that had both vote on each pair of things**
  (`shopOrder`), and between as many of each the last one wins. So one odd
  trip doesn't turn a list round, a shop that moves its shelves is learned
  again, and things that were never on a trip together find their places
  through others.
- **What has no place yet goes first**, where it's seen.

Rejected: a place in the shop for each thing, averaged over trips, since
the third thing of four and of forty aren't as far in; and aisles set up by
hand.

### Lists work without signal (2026-12-22)
In a shop the signal is poor and the other person may be adding things.
So an open list asks for itself every few seconds, and the service worker
keeps the lists' pages (any other but the recipe being cooked must be
fresh): each as it was last seen, shown when the server can't be reached
or takes too long. What's ticked or added shows at once and waits on the
phone until it can be sent, from whatever page is open then. It says how
long ago it was: if the item has changed since, from any other device,
that stands, since what was ticked may have been put back to buy again, and
what was added may have been bought, and cleared. An addition carries a key
the app keeps (`lists_received`), so one sent again because its answer was
lost isn't added twice, days or a restart later. Since means when each was
done (`made_at`), not when it arrived: two phones can be without signal at
once. What can't be added after all, to a list that's gone or archived, is
said, by whatever page is open next. Only these wait: anything else says there's no
signal and keeps what was typed. A kept page stays on a phone until its
browser's data is cleared, also on one that's no longer let in.

Rejected: a server that pushes changes, since a question every few
seconds is nothing to a server for one household and survives a bad
network better; a list the script draws from data, a second copy of
the page to keep in step; and numbering an item's versions to say which of
two changes came first. "Ago" is off by the seconds a request takes, which
only matters if someone changed the same item twice within them, shows at
once and is one tap to put right.

### A reminder is a thing on a list (2026-12-31)
"Descale the kettle every 3 months" is something to do with a day on it, so
it's an item of a list, with a reminder, rather than a section or a calendar
of its own.
- **What repeats comes back by itself.** Ticked, it waits among what's
  done, says when it's again, and goes back on the list then. It counts
  from the day it's ticked, as a kettle does, or stays on its days, as the
  bins do. Clearing what's ticked leaves it.
- **Everyone's phones are told by default**, or one person's, and once
  someone ticks it, it's done for all. It's said once; one on fixed days
  that nobody ticks, on each of them. Later it only shows on its list.
- **The time is the clock's where it was set**, and with none it's 9:00.
  Months too short for its day use their last, without losing the day.
- **Its row is apart from the item's**, so that a tick made without signal
  stands though the reminder was changed since.
- **A form saves the reminder only if it was changed in it**, or saving a
  new name would put back what the other person had changed.
- The app looks at the start of each minute. After being off for a day or
  more it doesn't tell of what has passed.

No snoozing, places or calendars: ticking, changing the day and the list
itself cover them.

### Notifications are web push, sent by the app itself (2026-12-31)
They reach an iPhone with the app closed, with no app store or account, by
the browsers' own services (`docs/self-hosting.md` lists them).
- **The standard library does the encryption** (RFC 8291 and 8292: ECDH,
  HKDF, AES-GCM and ES256), in one file checked against the RFC's example,
  so there's no dependency to trust with what they say.
- **What's to send is in the database**, in the transaction of what it's
  about, so a restart loses nothing, and one about the same thing takes the
  last one's place.
- **Safari's declarative form**: it shows them by itself, and `sw.js` does
  in other browsers from the same text.
- **They're turned on with a button**, as browsers ask, one device at a
  time, and the first one arrives right then, to show that they do. A phone
  tells the app its address again each day, since browsers change it.
- They can't have buttons ("Done", "Later") on an iPhone, so none do.

This is the app's only traffic of its own. Rejected: a notification service
or app (ntfy, Pushover), another account and app for each person; and email,
which needs a sender and isn't seen in time.

### The recipe being cooked is on the phone (2026-12-23)
A kitchen may have no signal, and flour on one's hands is no time to wait.
So opening a recipe step by step reads all its steps onto the phone, for
the servings chosen, with the recipe itself, for as many, and the page that
says how it went. Going from step to step then waits for nothing: what's kept is of the
version being cooked, which doesn't change. The recipe's own page can, so
its copy says that it's one, and a change to the recipe lets go of it. After
twelve hours none is shown. Saying how it went still needs
signal, and what was typed stays until there is.

Rejected: keeping every recipe that's opened, since one read a day ago may
have changed and nothing would say so; and one page with every step for a
script to show in turns, which would be a second way to draw them.

### What ran out can go on a list (2026-12-22)
Saying that something is out is when someone thinks of buying it. The
toast and the thing itself offer a list to put it on, in one tap; the
thing says which it's on already. It's an offer: not everything that runs
out is bought again.
- **Which list**: the one the last such thing is on now. Moving one to the
  right list teaches it, without a setting or a question on every tap. At
  first it's the oldest list, and again once the log has forgotten where the
  last such thing was put and moved to since.
- The kitchen and the lists still don't know each other: a section can say
  which of its actions mean that something ran out, another where the
  shopping goes (`web.Shopping`), and the shell connects them.

### Buying it puts it back (2026-12-31)
Ticking something the kitchen has as out, by the same name and on any list,
has it there again, without asking: a question on every tick gets old in a
shop. The toast says so, with Undo, and so does the history, which leaves
other ticks out.
- **Only what's out**: a tick adds nothing to the kitchen, and what isn't
  the same name isn't guessed.
- **It's one action**, so undoing it takes back both. Unticking puts it out
  again if that tick was what changed it and nobody has said otherwise
  since. Adding it to the list again doesn't: that's the next one to buy.
- **A tick that waited for signal** changes nothing in the kitchen if the
  thing ran out after it was made, or may have: the log has forgotten
  something done since.
- Lists tell whichever section keeps the stock through the shell
  (`web.Stock`), so they still don't know each other.

### Notes keep every version (2026-12-22)
As recipes do, and for the same reasons; the assistant that changes one
says which version it read. The title is part of a version, unlike a
recipe's: a note is what it says. One written without a title takes its
first line for it, so that jotting something down takes no more than
typing it. Text is Markdown, the little of it `kit/markdown` reads, shown
as written where it reads none. Photos are the note's, not a version's:
going back to an earlier text loses none.

### Search reads everything (2026-12-22)
A household has hundreds of recipes, so finding some loads them all and
matches in Go, where accents, plurals and "egg isn't eggplant" are a few
lines. Rejected for now: SQLite's full-text index, which knows none of
those.

### Every change is an action (2026-12-22)
Whatever someone does (save a recipe, tick an item) is one action: who did
it, through which assistant if any, what it's called and when, with every
row it wrote (`house.Do`, triggers in `internal/db/audit.go`). The history
and the undo of every section come from that, and nothing a section adds
can forget to take part: a write to its tables outside an action fails.
- **Undo is whole or not at all.** It puts every row back as it was, and
  refuses when one has changed since or something new depends on it,
  rather than taking someone else's later work along. Undo is an action
  too, so it can be undone.
- **An assistant undoes only its own connection's actions**; a person,
  anyone's.
- **Rows are really deleted**, and the log brings them back. Rejected:
  Butaca's `deleted_at` on every table, which every query must remember.
- **Undo ends after 180 days** (`NIUET_UNDO_DAYS`; 0: never), so that what
  was thrown away doesn't pile up: the log forgets which rows older actions
  wrote. They're counted back from the last action, so in a house where
  nobody does anything it all stays. The history still says what was done,
  without the button.
- **Foreign keys never cascade between audited tables**: undoing "added a
  recipe" must fail, not delete the notes others left on it.
- Personal settings aren't actions: nobody wants them in the shared
  history.

## Assistants

### Assistants are told the hard limits every time (2026-12-22)
A connector's context isn't loaded by itself: an assistant has to call
`kitchen_context`, which the server's instructions and the tool's
description both ask it to. In case it doesn't, every answer about a
recipe, read or written, ends with what someone must never be given.
Stock and tastes left unread make a poor suggestion; an allergy left
unread makes a dangerous one.

### Tools speak as people do (2026-12-22)
Recipes by number, everything else by name, ratings in stars, amounts as
written. Every change answers with what it did, for whom, and an action
number that undoes it. Something not found is answered with what's close,
so the assistant asks instead of guessing. An edit says which version it
started from and is refused if there's a newer one. Deleting a recipe for
good is only in the app; assistants can archive.
A cook with the same day, version, words and cooks as one that's there is
the same call sent again: the answer shows that one, stars included, and
says nothing changed. Other stars don't make it another cook, since they
are more often a correction, which is made in the app.

### A section brings its own tools (2026-12-22)
A `web.Section` has `Tools`, made for one caller, and `Instructions` for
when to use them; the shell joins them into one MCP server and adds
`undo_action`. A tool without annotations only reads, and those are all a
read-only connection gets.

### Assistants connect at an address of their own (2026-12-22)
Claude calls from its maker's servers, so its address has to be public,
and nothing else of the app may be. The app listens on a second socket
that answers `/mcp` and the sign-in routes only, published by a second
sidecar that never sees the first socket. Allowing a connection happens
in the app, on the tailnet, so only someone already let in can. Rejected:
a public path on the app's own node, where one mistake in a proxy rule
publishes the house.

Claude's connectors accept only port 443, so the second address is a
node of its own rather than a port.

### A connection is one yes (2026-12-22)
The page that allows one asks a single thing, whether it may change
things, and starts at yes: that's what connecting is for, and every change
is named in the history and can be undone. It lasts until it's
disconnected in Settings, or its person is no longer let in. Butaca also
asks for how long, and makes tokens to paste; neither is needed for
Claude, and a connection that lapses on its own fails in the shop.

## The interface

### A shell the sections plug into (2026-12-22)
`internal/web` is the shell: who is asking, the layout and its shared
parts, Settings, the history, the installable app. A section gives it a
`web.Section` (its pages, their data types, messages, tabs and kinds of
action), and `cmd/niuet` lists the sections. The shell checks at startup
that they fit together, and never names one.

### English and Catalan from the first screen (2026-12-22)
Templates hold no text of their own: they ask for a message by ID, and
tests fail on one missing from either language. What people write is
never translated.

### One undo everywhere (2026-12-22)
The toast after a tap, the history and assistants all undo by action ID,
through one route. A section only says, once per kind of action, how it
reads: "Added %s".

### The app opens where it was left (2026-12-22)
A phone closes an app it hasn't shown for a while, and going out of a
recipe to answer a message shouldn't lose the place in it. For three hours
the app opens on the same page, if it's one of a tab's (not the settings
or the history), and after that on the same tab: by then it's another
errand. The browser remembers it, in cookies, so each phone
has its own; without JavaScript, or on a new phone, it opens on the first
tab. Without signal it goes there too, since the page may be a list that's
kept.

### Scaling is a link (2026-12-22)
How much a recipe is made for is in its page's address (`?for=6`), so it
works without JavaScript and can be sent to someone, and the server does
the arithmetic it already does for assistants. JavaScript only puts the
new amounts where the old ones were, keeping the other system wherever one
was tapped. Amounts that can't be split sensibly in steps ("mash a
ladleful") are why the steps' text isn't scaled.

### Timers are the phone's, and it rings when it's away (2026-12-31)
Each time in a step starts a timer of its own, called what the step says is
done meanwhile ("Simmer"), and it's in sight on every page until stopped.
- **They're kept on the phone that starts them**, and only it rings: the
  one in the kitchen.
- **A page can't ring with the phone locked**, so the server is asked to
  send that phone a notification for when it ends, and not to if it's
  stopped. One that ends with the page in sight rings there and calls it
  off: notifications go three seconds late for that.
- It's a notification's sound, not an alarm, and may be a little late: the
  oven's own timer is for what burns in a minute.
- **The name is read from the words**, like the time, and at worst is
  "Step 2 of 4".

### Dishes are drawn, not photographed (2026-12-22)
A recipe's picture comes from four stored words (what it's served in, the
food, its colour, up to three toppings), as SVG written into the page by
`internal/cooking/draw.go`. Every recipe has one from the moment it's
saved, an assistant can pick it, and it follows the design in light and
dark. Left out: artwork from an assistant, and drawings picked at random.

### A recipe is sent as a picture or as text (2026-12-31)
For someone who has no access to the app: the version and servings on screen,
without ratings, notes, cooks, its source or who wrote it. It goes through
the phone's own share menu, or is saved or copied where there's none.

The script draws the picture from the page as it's laid out, word by word,
always light, so that what's sent is what's shown and no server has to know
fonts. The drawn dish is an image of its own there (`dish.svg`), since the
content policy refuses the one a script would make of the page's.

Rejected: a public link. Nothing of the house is on the internet, and what
was sent can't change later.

### Icons say what's in a recipe, and a person checks them (2026-12-31)
A row of icons atop a recipe says which of the EU's 14 allergens and which
meats it has. The app reads them from the ingredients' names, an assistant
adds what a name doesn't say, and a person confirms them.
- **Dashed until a person has checked that version.** A new version with
  the same ingredients keeps the check; with others, what was confirmed is
  a suggestion again.
- **It never says a recipe is safe**, nor that it's free of something:
  names don't tell traces, or what's in a stock cube. Leaving something out
  of the list counts suggestions as if they were confirmed, and lists the
  recipes nobody has checked apart.
- **The reading knows English and Catalan words** (`reading.go`) and errs
  towards showing an icon: one too many is a tap to take off.
- **What someone here never eats comes first**, under their initial, even
  when its icon is hidden.
- **An icon of the house's own is a name, words and one of a few
  drawings**: nobody has to draw one, and it looks like the rest.

### Photos are made small, and lose where they were taken (2026-12-22)
A photo is of a recipe, of one cook of it, or of a note. The first a
recipe gets replaces its drawing until someone picks another, or the
drawing.
- **Two JPEGs are kept**, 1600 pixels on the long side and a square of
  400, encoded again whatever came in. That drops the location a phone
  writes in them, and years of photos stay a small backup. The original
  isn't kept: it's on the phone.
- **The browser makes them small first**, so one goes up quickly on poor
  signal and a phone's 48 megapixels don't have to fit in the server's
  memory. The server doesn't rely on it.
- **No HEIC decoder.** An iPhone turns its own format into JPEG for a page
  that only asks for JPEG, PNG and WebP, as the field does. The decoders
  there are for Go need cgo or a large Wasm module. A HEIC file sent some
  other way is refused with a sentence that says what works.
- **Files beside the database**, not in it: every nightly snapshot would
  hold them all again. A file never changes, so a backup only copies the
  new ones, and browsers keep them.
- **A photo goes when no undo can bring it back**: when neither a row nor
  the log names it. Files no change ever named (shared to the app and left
  there) go after a day. The backup folder's copy goes with the last
  snapshot that names it: each is asked, since a file's age doesn't say.
- **Shared from the gallery, the app asks what it's of**, the latest cooks
  first. Only Android offers an installed web app for that; on an iPhone the
  way is the button on the recipe.
- **The table is the section's**, so that its photos point at its own rows
  and undo knows what depends on what; `internal/photos` only
  deals in files.

### The export is for people first (2026-12-22)
One zip with the photos, Markdown for each recipe and note, and one JSON
file.
- **Each section writes its own Markdown**, in full: every version of a
  recipe with why it changed, and every cook. It's in English whoever asks,
  as what programs and assistants read is.
- **The JSON is the audited tables as they are**, so a new table is in it
  without anyone remembering, and nothing an app understands is lost. The
  schema doc explains them.
- **No logins, connections or change log** in it: it may be passed on, and
  snapshots keep those. It does say who did what, by the names shown.
- **Everyone in the house can download all of it**, since they can already
  read all of it.

### An import is a file in the assistant's words (2026-12-22)
Recipes kept elsewhere come in every shape, so the app reads one, and
whoever has the recipes, usually an assistant, writes it.
- **The words are the assistant's tools'**, so it already knows them, and
  one reader checks both.
- **It's one action**, though what it adds carries the days and the people
  the file gives: it goes in whole or not at all, and one undo takes it out.
- **It's a command, not a page or a tool**: it's for moving in, and can
  say who did what in the past, which nobody can in the app.

### A recipe is written as text (2026-12-22)
The form has one box for the ingredients, a line each, and one for the
steps, rather than a row of fields for every ingredient: it's quicker on a
phone, takes a pasted recipe, and needs no JavaScript. A line that still
reads as the form wrote it is the ingredient it was, whole, so saving
without touching anything changes nothing, and what a line can't tell is
only read again on the lines someone changed.

### Step by step, the server finds what a step needs (2026-12-22)
Cooking mode shows each step with the ingredients it uses and a timer for
each time it gives. Recipes don't store either: both are read from the
step's own words, which keeps writing one simple, works for every recipe
already saved, and at worst shows an ingredient too many or leaves one out
("everything but the butter"). The whole list is always one tap away.
