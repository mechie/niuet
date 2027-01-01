package push

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/mechie/niuet/internal/db/dbtest"
	"github.com/mechie/niuet/internal/house"
)

func bytesOf(t *testing.T, text string) []byte {
	t.Helper()
	b, err := b64.DecodeString(text)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// The example of RFC 8291, appendix A.
func TestSeal(t *testing.T) {
	key, err := ecdh.P256().NewPrivateKey(bytesOf(t, "yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw"))
	if err != nil {
		t.Fatal(err)
	}
	const want = "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A_yl95bQpu6cVPTpK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN"
	public := bytesOf(t, "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4")
	got, err := seal([]byte("When I grow up, I want to be a watermelon"), public, bytesOf(t, "BTBZMqHH6r4Tts7J_aSIgg"), bytesOf(t, "DGv6ra1nlYgDCS1FRnbzlw"), key)
	if err != nil || b64.EncodeToString(got) != want {
		t.Errorf("%s, %v", b64.EncodeToString(got), err)
	}
	if got, err := encrypt(make([]byte, mostText), public, make([]byte, 16)); err != nil || len(got) != 4096 {
		t.Errorf("the longest: %d bytes, %v", len(got), err)
	}
	if _, err := encrypt(make([]byte, mostText+1), public, make([]byte, 16)); err == nil {
		t.Error("one too long was sealed")
	}
	if _, err := encrypt(nil, public[1:], make([]byte, 16)); err == nil {
		t.Error("sealed for no key")
	}
}

// browser is what signs up: it can read what's sent to it.
type browser struct {
	key    *ecdh.PrivateKey
	secret []byte
}

func newBrowser(t *testing.T) *browser {
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	b := &browser{key, make([]byte, 16)}
	rand.Read(b.secret)
	return b
}

func (b *browser) device(user int64, endpoint string) Device {
	return Device{User: user, Endpoint: endpoint, P256dh: b64.EncodeToString(b.key.PublicKey().Bytes()), Auth: b64.EncodeToString(b.secret), Origin: "https://house.example", Lang: "ca", Kind: "iphone"}
}

func (b *browser) read(t *testing.T, body []byte) (n struct {
	WebPush      int `json:"web_push"`
	Notification struct{ Title, Body, Lang, Tag, Navigate string }
}) {
	t.Helper()
	salt, theirs, text := body[:16], body[21:headerSize], body[headerSize:]
	public, err := ecdh.P256().NewPublicKey(theirs)
	if err != nil {
		t.Fatal(err)
	}
	shared, _ := b.key.ECDH(public)
	ikm, _ := hkdf.Key(sha256.New, shared, b.secret, "WebPush: info\x00"+string(b.key.PublicKey().Bytes())+string(theirs), 32)
	cek, _ := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: aes128gcm\x00", 16)
	nonce, _ := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: nonce\x00", 12)
	block, _ := aes.NewCipher(cek)
	gcm, _ := cipher.NewGCM(block)
	plain, err := gcm.Open(nil, nonce, text, nil)
	if err != nil || plain[len(plain)-1] != 2 {
		t.Fatalf("it can't be read: %v", err)
	}
	if err := json.Unmarshal(plain[:len(plain)-1], &n); err != nil {
		t.Fatal(err)
	}
	return n
}

type sent struct {
	path   string
	header http.Header
	body   []byte
}

// service is a push service that answers with status, and a sender to it
// with a clock of its own.
type service struct {
	*Sender
	t      *testing.T
	url    string
	mu     sync.Mutex
	status int
	got    []sent
	clock  time.Time
}

func newService(t *testing.T) *service {
	s := &service{t: t, status: http.StatusCreated, clock: time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		s.mu.Lock()
		defer s.mu.Unlock()
		s.got = append(s.got, sent{r.URL.Path, r.Header, body})
		w.WriteHeader(s.status)
		fmt.Fprint(w, "why")
	}))
	t.Cleanup(srv.Close)
	s.url = srv.URL
	s.Sender = &Sender{DB: dbtest.Migrated(t), Now: func() time.Time { return s.clock }, Log: slog.New(slog.DiscardHandler), Client: srv.Client(), Services: []string{strings.TrimPrefix(srv.URL, "https://")}}
	for _, name := range []string{"Alex", "Sam"} {
		if _, err := (&house.House{DB: s.DB}).EnsureUser(t.Context(), name+"@example.com", name); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

func (s *service) add(d Device) int64 {
	s.t.Helper()
	id, isNew, err := s.Add(s.t.Context(), d, Message{})
	if err != nil || !isNew {
		s.t.Fatalf("%t, %v", isNew, err)
	}
	return id
}

func (s *service) queue(device int64, m Message) {
	s.t.Helper()
	tx, err := s.DB.Begin()
	if err != nil {
		s.t.Fatal(err)
	}
	if m.At.IsZero() {
		m.At = s.clock
	}
	if m.Until.IsZero() {
		m.Until = s.clock.Add(time.Hour)
	}
	if err := errors.Join(Queue(s.t.Context(), tx, device, m), tx.Commit()); err != nil {
		s.t.Fatal(err)
	}
}

// send sends what's due, and returns what arrived and in how long there's
// more; 0: there isn't.
func (s *service) send() ([]sent, time.Duration) {
	s.t.Helper()
	s.got = nil
	next, err := s.Send(s.t.Context())
	if err != nil {
		s.t.Fatal(err)
	}
	if next.IsZero() {
		return s.got, 0
	}
	return s.got, next.Sub(s.clock)
}

func TestSend(t *testing.T) {
	t.Parallel()
	s, b := newService(t), newBrowser(t)
	id := s.add(b.device(1, s.url+"/a"))
	s.queue(id, Message{Tag: "x", Title: "Old"})
	s.queue(id, Message{Tag: "x", Title: "Fish", Body: "House, from Sam", Path: "/lists/1#i2"})
	s.queue(id, Message{Tag: "y", Title: "Later", At: s.clock.Add(time.Minute)})
	got, next := s.send()
	if len(got) != 1 || next != time.Minute {
		t.Fatalf("%d sent, the next in %v", len(got), next)
	}
	h := got[0].header
	for k, want := range map[string]string{"Content-Encoding": "aes128gcm", "Ttl": "3600", "Urgency": "high"} {
		if h.Get(k) != want {
			t.Errorf("%s: %q", k, h.Get(k))
		}
	}
	if len(h.Get("Topic")) != 32 {
		t.Errorf("topic %q", h.Get("Topic"))
	}
	n := b.read(t, got[0].body)
	if n.WebPush != 8030 || n.Notification.Title != "Fish" || n.Notification.Body != "House, from Sam" || n.Notification.Lang != "ca" || n.Notification.Tag != "x" || n.Notification.Navigate != "https://house.example/lists/1#i2" {
		t.Errorf("%+v", n)
	}

	// Who sends says so with the app's key, in a token good for hours.
	token, key, _ := strings.Cut(strings.TrimPrefix(h.Get("Authorization"), "vapid t="), ", k=")
	if public, err := s.PublicKey(t.Context()); err != nil || key != public {
		t.Errorf("key %q, not %q: %v", key, public, err)
	}
	public, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), bytesOf(t, key))
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(token, ".")
	sum, sig := sha256.Sum256([]byte(parts[0]+"."+parts[1])), bytesOf(t, parts[2])
	if !ecdsa.Verify(public, sum[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		t.Error("the token isn't signed with it")
	}
	if want := fmt.Sprintf(`{"aud":%q,"exp":%d,"sub":"https://github.com/mechie/niuet"}`, s.url, s.clock.Add(12*time.Hour).Unix()); string(bytesOf(t, parts[1])) != want {
		t.Errorf("it says %s, not %s", bytesOf(t, parts[1]), want)
	}
	s.clock = s.clock.Add(time.Minute)
	if got, _ := s.send(); len(got) != 1 || got[0].header.Get("Authorization") != h.Get("Authorization") {
		t.Errorf("%d sent, or another token", len(got))
	}
	s.clock = s.clock.Add(11*time.Hour - time.Minute)
	s.queue(id, Message{Tag: "z", Title: "Z"})
	if got, _ := s.send(); len(got) != 1 || got[0].header.Get("Authorization") != h.Get("Authorization") {
		t.Errorf("%d sent with an hour left, or another token", len(got))
	}
	s.clock = s.clock.Add(time.Second)
	s.queue(id, Message{Tag: "z", Title: "Z"})
	if got, next := s.send(); len(got) != 1 || got[0].header.Get("Authorization") == h.Get("Authorization") || next != 0 {
		t.Errorf("%d sent, or with the old token; the next in %v", len(got), next)
	}

	// The key outlives the process.
	again := &Sender{DB: s.DB, Now: s.Now}
	if public, err := again.PublicKey(t.Context()); err != nil || public != key {
		t.Errorf("another key, %v", err)
	}
}

func TestSendLong(t *testing.T) {
	t.Parallel()
	s, b := newService(t), newBrowser(t)
	id := s.add(b.device(1, s.url+"/a"))
	s.queue(id, Message{Tag: "x", Title: strings.Repeat("è", 1000), Body: strings.Repeat("è", 3000)})
	s.queue(id, Message{Tag: "y", Title: strings.Repeat("è", 3000), Body: "b"})
	got, _ := s.send()
	if len(got) != 2 {
		t.Fatalf("%d sent", len(got))
	}
	slices.SortFunc(got, func(x, y sent) int {
		return len(b.read(t, x.body).Notification.Title) - len(b.read(t, y.body).Notification.Title)
	})
	whole := queued{Message: Message{Title: "x"}}
	whole.Body = strings.Repeat("b", mostText-len(whole.payload()))
	if n := len(whole.payload()); n != mostText {
		t.Errorf("one that just fits is cut to %d", n)
	}
	x, y := b.read(t, got[0].body).Notification, b.read(t, got[1].body).Notification
	if len(x.Title) != 2000 || len(x.Body) != 1500 || len(y.Title) != 3000 || y.Body != "" {
		t.Errorf("cut to %d and %d, %d and %d", len(x.Title), len(x.Body), len(y.Title), len(y.Body))
	}
}

func TestSendFails(t *testing.T) {
	t.Parallel()
	s, b := newService(t), newBrowser(t)
	id := s.add(b.device(1, s.url+"/a"))
	devices := func() int {
		t.Helper()
		all, err := Devices(t.Context(), s.DB, 0)
		if err != nil {
			t.Fatal(err)
		}
		return len(all)
	}
	// What may pass is tried again, less and less often, until it's of no use.
	s.queue(id, Message{Tag: "x", Title: "X", Until: s.clock.Add(time.Hour)})
	s.status = http.StatusTooManyRequests
	var waits []time.Duration
	for {
		got, next := s.send()
		if next == 0 {
			if len(got) != 0 {
				t.Error("sent when it was too late")
			}
			break
		}
		if len(got) != 1 {
			t.Fatalf("%d sent", len(got))
		}
		waits = append(waits, next)
		s.clock = s.clock.Add(next)
	}
	if want := []time.Duration{30 * time.Second, time.Minute, 2 * time.Minute, 4 * time.Minute, 8 * time.Minute, 15 * time.Minute, 15 * time.Minute, 15 * time.Minute}; !slices.Equal(waits, want) {
		t.Errorf("tried again after %v", waits)
	}

	s.queue(id, Message{Tag: "x", Title: "X", Until: s.clock})
	if got, next := s.send(); len(got) != 0 || next != 0 {
		t.Errorf("at its last moment: %d sent, the next in %v", len(got), next)
	}

	for _, status := range []int{http.StatusBadRequest, http.StatusRequestEntityTooLarge} { // for good
		s.queue(id, Message{Tag: "x", Title: "X"})
		s.status = status
		if got, next := s.send(); len(got) != 1 || next != 0 || devices() != 1 {
			t.Errorf("%d: %d sent, the next in %v, %d devices", status, len(got), next, devices())
		}
	}
	// A redirect isn't followed.
	s.queue(id, Message{Tag: "x", Title: "X"})
	s.status = http.StatusFound
	if got, next := s.send(); len(got) != 1 || next != 30*time.Second {
		t.Errorf("a redirect: %d sent, the next in %v", len(got), next)
	}
	// Nor is anything sent to a service that isn't known any more.
	hosts := s.Services
	s.Services = nil
	s.clock = s.clock.Add(time.Minute)
	if got, next := s.send(); len(got) != 0 || next != 0 || devices() != 1 {
		t.Errorf("a stranger: %d sent, the next in %v, %d devices", len(got), next, devices())
	}
	s.Services = hosts
	// No answer at all.
	s.queue(id, Message{Tag: "x", Title: "X"})
	client := s.Client
	s.Client = &http.Client{Transport: broken{}}
	if _, next := s.send(); next != 30*time.Second {
		t.Errorf("no answer: the next in %v", next)
	}
	s.Client = client
	s.clock = s.clock.Add(time.Minute)

	for _, status := range []int{http.StatusNotFound, http.StatusGone} { // the app was removed
		s.status = status
		if _, next := s.send(); next != 0 || devices() != 0 {
			t.Errorf("%d: the next in %v, %d devices", status, next, devices())
		}
		id = s.add(b.device(1, s.url+"/a"))
		s.queue(id, Message{Tag: "x", Title: "X"})
	}
}

// What can't be sealed isn't tried again, nor keeps others from being sent.
func TestSendUnsealed(t *testing.T) {
	t.Parallel()
	s, b := newService(t), newBrowser(t)
	s.queue(s.add(b.device(1, s.url+"/a")), Message{Tag: "x", Title: "X", Path: "/" + strings.Repeat("a", mostText)})
	s.queue(s.add(b.device(1, s.url+"/b")), Message{Tag: "x", Title: "X"})
	for i, column := range []string{"p256dh", "auth"} {
		id := s.add(b.device(1, fmt.Sprint(s.url, "/", i)))
		if _, err := s.DB.Exec(`UPDATE push_devices SET `+column+` = '%' WHERE id = ?`, id); err != nil {
			t.Fatal(err)
		}
		s.queue(id, Message{Tag: "x", Title: "X"})
	}
	if got, next := s.send(); len(got) != 1 || got[0].path != "/b" || next != 0 {
		t.Errorf("%d sent, the next in %v", len(got), next)
	}
}

// A device that gets another address while something goes to its old one
// keeps what's for it, and is sent it there.
func TestSendMoved(t *testing.T) {
	t.Parallel()
	s, b := newService(t), newBrowser(t)
	s.queue(s.add(b.device(1, s.url+"/a")), Message{Tag: "x", Title: "X"})
	client := s.Client
	s.Client = &http.Client{Transport: moves(func() {
		if err := s.Renew(t.Context(), s.url+"/a", b.device(1, s.url+"/b")); err != nil {
			t.Error(err)
		}
	})}
	if _, next := s.send(); next != 0 {
		t.Errorf("the next in %v", next)
	}
	s.Client = client
	if got, _ := s.send(); len(got) != 1 || got[0].path != "/b" {
		t.Errorf("%d sent", len(got))
	}
}

// moves is a service whose answer is that the address is gone, once it's
// been called.
type moves func()

func (m moves) RoundTrip(*http.Request) (*http.Response, error) {
	m()
	return &http.Response{StatusCode: http.StatusGone, Body: http.NoBody}, nil
}

// A device that can't be brought up to date whole stays as it was.
func TestRenewWhole(t *testing.T) {
	t.Parallel()
	s, b := newService(t), newBrowser(t)
	s.add(b.device(1, s.url+"/a"))
	if _, err := s.DB.Exec(`CREATE TRIGGER fails BEFORE UPDATE OF auth ON push_devices BEGIN SELECT raise(ABORT, 'no'); END`); err != nil {
		t.Fatal(err)
	}
	if err := s.Renew(t.Context(), s.url+"/a", b.device(1, s.url+"/b")); err == nil {
		t.Error("renewed")
	}
	if all, err := Devices(t.Context(), s.DB, 1); err != nil || len(all) != 1 || all[0].Endpoint != s.url+"/a" {
		t.Errorf("it's %+v: %v", all, err)
	}
}

type broken struct{}

func (broken) RoundTrip(*http.Request) (*http.Response, error) { return nil, errors.New("no signal") }

func TestDevices(t *testing.T) {
	t.Parallel()
	s, b, ctx := newService(t), newBrowser(t), t.Context()
	good := b.device(1, s.url+"/a")
	for name, spoil := range map[string]func(*Device){
		"endpoint": func(d *Device) { d.Endpoint = strings.Replace(d.Endpoint, "https", "http", 1) }, "endpoint ": func(d *Device) { d.Endpoint = "https://evil.example/a" },
		"endpoint  ": func(d *Device) { d.Endpoint = strings.Replace(d.Endpoint, "://", "://me@", 1) }, "endpoint   ": func(d *Device) { d.Endpoint += strings.Repeat("a", 2048) },
		"endpoint    ": func(d *Device) { d.Endpoint = "%" }, "origin": func(d *Device) { d.Origin += "/x" }, "origin ": func(d *Device) { d.Origin = "ftp://a.example" }, "origin  ": func(d *Device) { d.Origin = "https://" }, "origin   ": func(d *Device) { d.Origin = "https://" + strings.Repeat("a", 293) },
		"p256dh": func(d *Device) { d.P256dh = d.Auth }, "p256dh ": func(d *Device) { d.P256dh = "%" }, "auth": func(d *Device) { d.Auth = d.P256dh }, "auth ": func(d *Device) { d.Auth = "%" },
	} {
		d := good
		spoil(&d)
		_, _, err := s.Add(ctx, d, Message{})
		var v *house.ValidationError
		if field := strings.TrimSpace(name); !errors.As(err, &v) || v.Field != field {
			t.Errorf("added with a bad %s: %v", field, err)
		}
		if err := s.Renew(ctx, good.Endpoint, d); !errors.As(err, &v) {
			t.Errorf("renewed with a bad %s: %v", strings.TrimSpace(name), err)
		}
	}
	for host, want := range map[string]bool{"web.push.apple.com": true, "fcm.googleapis.com": true, "x.fcm.googleapis.com": false, "push.apple.com": false, "push.apple.com.example": false, "wns2-am3p.notify.windows.com": true} {
		if (&Sender{}).known(host) != want {
			t.Errorf("known(%q) isn't %t", host, want)
		}
	}

	id := s.add(good)
	if got, next := s.send(); len(got) != 0 || next != 0 {
		t.Errorf("with nothing to say, %d sent", len(got))
	}
	changed := good
	changed.Lang = "en"
	if again, isNew, err := s.Add(ctx, changed, Message{Title: "X"}); err != nil || isNew || again != id {
		t.Errorf("added again: %d %t %v", again, isNew, err)
	}
	reads := func(user int64, want string) {
		t.Helper()
		all, err := Devices(ctx, s.DB, user)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, d := range all {
			got = append(got, fmt.Sprintf("%d %s %s", d.User, strings.TrimPrefix(d.Endpoint, s.url), d.Lang))
		}
		if strings.Join(got, ", ") != want {
			t.Errorf("devices of %d: %q, want %q", user, got, want)
		}
	}
	reads(1, "1 /a en")
	if all, err := Devices(ctx, s.DB, 1); err != nil || !all[0].Added.Equal(s.clock) {
		t.Errorf("added at %v: %v", all[0].Added, err)
	}
	longest := good
	longest.Endpoint += strings.Repeat("a", 2048-len(good.Endpoint))
	longest.Origin = "https://" + strings.Repeat("a", 292)
	if err := s.Remove(ctx, 1, s.add(longest)); err != nil {
		t.Error(err)
	}
	// The browser moved it.
	moved := b.device(1, s.url+"/b")
	for range 2 {
		if err := s.Renew(ctx, good.Endpoint, moved); err != nil {
			t.Fatal(err)
		}
		reads(0, "1 /b ca")
	}
	// Nobody else can move it, and what's asked of one turned off says so.
	if err := s.Renew(ctx, moved.Endpoint, b.device(2, s.url+"/c")); !errors.Is(err, house.ErrNotFound) {
		t.Errorf("Sam moved Alex's: %v", err)
	}
	if err := s.Remove(ctx, 2, id); !errors.Is(err, house.ErrNotFound) {
		t.Errorf("Sam turned Alex's off: %v", err)
	}
	// Signed in as another, it's theirs, and what was for the first is gone.
	s.queue(id, Message{Tag: "x", Title: "X"})
	id = s.add(b.device(2, moved.Endpoint))
	reads(0, "2 /b ca")
	if got, next := s.send(); len(got) != 0 || next != 0 {
		t.Errorf("Sam got Alex's: %d", len(got))
	}
	if err := s.Remove(ctx, 2, id); err != nil {
		t.Error(err)
	}
	reads(0, "")
}

// A message can be for later, and be called off till then.
func TestLater(t *testing.T) {
	t.Parallel()
	s, b, ctx := newService(t), newBrowser(t), t.Context()
	at := s.url + "/a"
	s.add(b.device(1, at))
	<-s.waking() // for the device
	later := func(tag string, in time.Duration) {
		t.Helper()
		if err := s.Later(ctx, 1, at, Message{Tag: tag, Title: tag, At: s.clock.Add(in), Until: s.clock.Add(time.Hour)}); err != nil {
			t.Fatal(err)
		}
	}
	later("x", time.Minute)
	later("y", 2*time.Minute)
	if len(s.waking()) != 1 {
		t.Error("nothing wakes Run, which may wait too long")
	}
	if got, next := s.send(); len(got) != 0 || next != time.Minute {
		t.Errorf("%d sent early, the next in %v", len(got), next)
	}
	if err := s.CallOff(ctx, 1, "x"); err != nil {
		t.Fatal(err)
	}
	if err := s.CallOff(ctx, 1, "never"); err != nil {
		t.Errorf("one there isn't: %v", err)
	}
	if got, next := s.send(); len(got) != 0 || next != 2*time.Minute {
		t.Errorf("%d sent, the next in %v", len(got), next)
	}
	if err := s.Later(ctx, 2, at, Message{Tag: "x", Title: "X"}); !errors.Is(err, house.ErrNotFound) {
		t.Errorf("to another's: %v", err)
	}
	if err := s.CallOff(ctx, 2, "y"); err != nil { // which is another's
		t.Error(err)
	}
	s.clock = s.clock.Add(2 * time.Minute)
	if got, _ := s.send(); len(got) != 1 || b.read(t, got[0].body).Notification.Title != "y" {
		t.Errorf("%d sent", len(got))
	}
	// Wherever the device is by then.
	later("z", time.Minute)
	if err := errors.Join(s.Renew(ctx, at, b.device(1, at+"b")), s.CallOff(ctx, 1, "z")); err != nil {
		t.Fatal(err)
	}
	if got, next := s.send(); len(got) != 0 || next != 0 {
		t.Errorf("%d sent, the next in %v", len(got), next)
	}
	at += "b"
	s.DB.Exec(`DROP TABLE push_messages`)
	if err := s.CallOff(ctx, 1, "y"); err == nil {
		t.Error("it says it was called off")
	}
	if err := s.Later(ctx, 1, at, Message{Tag: "x", Title: "X"}); err == nil {
		t.Error("it says it's queued")
	}
	s.DB.Exec(`DROP TABLE push_devices`)
	if err := s.Later(ctx, 1, at, Message{}); err == nil || errors.Is(err, house.ErrNotFound) {
		t.Errorf("with no database: %v", err)
	}
}

func TestKind(t *testing.T) {
	for agent, want := range map[string]string{
		"Mozilla/5.0 (iPhone; CPU iPhone OS 18_7 like Mac OS X)": "iphone", "Mozilla/5.0 (iPad; CPU OS 18_7)": "ipad",
		"Mozilla/5.0 (Linux; Android 16; K)": "android", "Mozilla/5.0 (X11; Linux x86_64)": "computer",
	} {
		if got := Kind(agent); got != want {
			t.Errorf("%s is %s", agent, got)
		}
	}
}

type arrivals struct {
	start time.Time
	at    []time.Duration
}

func (a *arrivals) RoundTrip(*http.Request) (*http.Response, error) {
	a.at = append(a.at, time.Since(a.start))
	return &http.Response{StatusCode: http.StatusCreated, Body: http.NoBody}, nil
}

// Run looks each minute, when a message is due and when it's woken.
func TestRun(t *testing.T) {
	ready, b := newService(t), newBrowser(t)
	d, id := ready.DB, ready.add(b.device(1, ready.url+"/a"))
	// The clock in the test starts in 2000.
	start := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	ready.queue(id, Message{Tag: "x", Title: "X", At: start.Add(65 * time.Second), Until: start.Add(time.Hour)})
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		var at []time.Duration
		looks, arrive := 0, &arrivals{start: start}
		var log bytes.Buffer
		s := &Sender{DB: d, Log: slog.New(slog.NewTextHandler(&log, nil)), Services: ready.Services, Client: &http.Client{Transport: arrive},
			Now: func() time.Time { looks++; return time.Now() }}
		ctx, cancel := context.WithCancel(t.Context())
		over := make(chan struct{})
		go func() {
			s.Run(ctx, func(context.Context) { at = append(at, time.Since(start)) })
			close(over)
		}()
		time.Sleep(90 * time.Second)
		s.Wake()
		s.Wake()
		time.Sleep(31 * time.Second)
		cancel()
		<-over
		if want := []time.Duration{0, time.Minute, 2 * time.Minute}; !slices.Equal(at, want) {
			t.Errorf("looked at %v", at)
		}
		if want := []time.Duration{65 * time.Second}; !slices.Equal(arrive.at, want) {
			t.Errorf("it arrived at %v", arrive.at)
		}
		if looks > 30 {
			t.Errorf("it looked at the clock %d times", looks)
		}
		if log.Len() > 0 {
			t.Errorf("logged %s", &log)
		}
		// What goes wrong is logged, and not that it's stopping.
		d.Exec(`DROP TABLE push_messages`)
		for _, stopped := range []bool{false, true} {
			log.Reset()
			ctx, cancel := context.WithCancel(t.Context())
			s.Run(ctx, func(context.Context) {
				if stopped {
					cancel()
				} else {
					time.AfterFunc(time.Second, cancel)
				}
			})
			cancel()
			if got := strings.Contains(log.String(), "no such table"); got == stopped {
				t.Errorf("stopped %t, logged %q", stopped, &log)
			}
		}
	})
}
