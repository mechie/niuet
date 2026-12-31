// Package push sends notifications to people's devices, through the
// services their browsers have them come through (web push). Those carry
// what they can't read, and learn when something is sent and to which
// device.
package push

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/mechie/niuet/internal/db"
	"github.com/mechie/niuet/internal/house"
)

// services are the hosts that carry them, by what they end in: Apple's,
// Google's, Mozilla's and Microsoft's. Nothing is sent anywhere else,
// whatever a browser says its address is.
var services = []string{".push.apple.com", "fcm.googleapis.com", ".push.services.mozilla.com", ".notify.windows.com"}

// Kinds are the kinds of device, as Kind tells them.
var Kinds = []string{"iphone", "ipad", "android", "computer"}

// A Device is a browser someone has notifications in.
type Device struct {
	ID       int64
	User     int64
	Endpoint string
	P256dh   string // base64url, as the browser gives them
	Auth     string
	Origin   string // https://<host>, where it opens the app
	Lang     string
	Kind     string // one of Kinds
	Added    time.Time
}

// A Message is a notification for a device.
type Message struct {
	Tag         string // of what it's about: one with the same takes its place
	Title, Body string
	Path        string // of the page a tap opens
	// At is when it's for: until then it can be called off. After Until,
	// one that couldn't be sent is let go.
	At, Until time.Time
}

// A Sender keeps the devices and sends them what's for them.
type Sender struct {
	DB  *sql.DB
	Now func() time.Time // nil: time.Now
	Log *slog.Logger
	// Services is another set of hosts to send to, for tests; nil: the
	// known ones.
	Services []string
	// Allowed reports whether someone with this login still gets what's for
	// them; nil: all do.
	Allowed func(login string) bool
	// Client is what sends; nil: one that follows no redirects.
	Client *http.Client

	once   sync.Once
	wake   chan struct{}
	mu     sync.Mutex
	key    *ecdsa.PrivateKey
	tokens map[string]token
}

type token struct {
	text  string
	until time.Time
}

func (s *Sender) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

// ownKey is the app's key, made the first time it's needed.
func (s *Sender) ownKey(ctx context.Context) (*ecdsa.PrivateKey, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.key != nil {
		return s.key, nil
	}
	made, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	raw, err := made.Bytes()
	if err != nil {
		return nil, err
	}
	var kept string
	if err := s.DB.QueryRowContext(ctx, `INSERT INTO push_key (one, private) VALUES (1, ?) ON CONFLICT DO UPDATE SET private = private RETURNING private`,
		b64.EncodeToString(raw)).Scan(&kept); err != nil {
		return nil, err
	}
	if raw, err = b64.DecodeString(kept); err != nil {
		return nil, err
	}
	s.key, err = ecdsa.ParseRawPrivateKey(elliptic.P256(), raw)
	return s.key, err
}

// PublicKey is the app's, as a browser wants it to sign up.
func (s *Sender) PublicKey(ctx context.Context) (string, error) {
	key, err := s.ownKey(ctx)
	if err != nil {
		return "", err
	}
	raw, err := key.PublicKey.Bytes()
	return b64.EncodeToString(raw), err
}

// check refuses a device that can't be sent anything.
func (s *Sender) check(d Device) error {
	u, err := url.Parse(d.Endpoint)
	if err != nil || len(d.Endpoint) > 2048 || u.Scheme != "https" || u.User != nil || !s.known(u.Host) {
		return house.Invalid("endpoint", "error.choice")
	}
	if at, err := url.Parse(d.Origin); err != nil || (at.Scheme != "https" && at.Scheme != "http") || at.Host == "" || len(d.Origin) > 300 || d.Origin != at.Scheme+"://"+at.Host {
		return house.Invalid("origin", "error.choice")
	}
	public, err := b64.DecodeString(d.P256dh)
	if err == nil {
		_, err = ecdsa.ParseUncompressedPublicKey(elliptic.P256(), public)
	}
	if err != nil {
		return house.Invalid("p256dh", "error.choice")
	}
	if secret, err := b64.DecodeString(d.Auth); err != nil || len(secret) != 16 {
		return house.Invalid("auth", "error.choice")
	}
	return nil
}

func (s *Sender) known(host string) bool {
	hosts := s.Services
	if hosts == nil {
		hosts = services
	}
	for _, h := range hosts {
		if host == h || strings.HasPrefix(h, ".") && strings.HasSuffix(host, h) {
			return true
		}
	}
	return false
}

// Add has a device get what's for its user from now on, and returns its
// ID. A new one is sent first, if that says anything; one there is already
// is brought up to date.
func (s *Sender) Add(ctx context.Context, d Device, first Message) (id int64, isNew bool, err error) {
	if err := s.check(d); err != nil {
		return 0, false, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, false, err
	}
	defer tx.Rollback()
	if err := tx.QueryRowContext(ctx, `SELECT NOT EXISTS (SELECT 1 FROM push_devices WHERE endpoint = ? AND user_id = ?)`, d.Endpoint, d.User).Scan(&isNew); err != nil {
		return 0, false, err
	}
	if isNew { // or what was for whoever had it before
		if _, err := tx.ExecContext(ctx, `DELETE FROM push_devices WHERE endpoint = ?`, d.Endpoint); err != nil {
			return 0, false, err
		}
	}
	err = tx.QueryRowContext(ctx, `INSERT INTO push_devices (user_id, endpoint, p256dh, auth, origin, lang, kind, added_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT DO UPDATE SET p256dh = excluded.p256dh, auth = excluded.auth, origin = excluded.origin, lang = excluded.lang RETURNING id`,
		d.User, d.Endpoint, d.P256dh, d.Auth, d.Origin, d.Lang, d.Kind, db.Time(s.now())).Scan(&id)
	if err != nil {
		return 0, false, err
	}
	if isNew && first.Title != "" {
		if err := Queue(ctx, tx, id, first); err != nil {
			return 0, false, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, false, err
	}
	s.Wake()
	return id, isNew, nil
}

// Renew brings up to date the device a user had at the address was, whose
// browser may have given it another since. It's house.ErrNotFound if they
// don't have it any more: it was turned off.
func (s *Sender) Renew(ctx context.Context, was string, d Device) error {
	if err := s.check(d); err != nil {
		return err
	}
	tx, err := s.DB.BeginTx(ctx, nil) // or something is sent in between, sealed for its old key
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if was != d.Endpoint { // it may have been told already
		if _, err := tx.ExecContext(ctx, `UPDATE OR REPLACE push_devices SET endpoint = ? WHERE endpoint = ? AND user_id = ?`, d.Endpoint, was, d.User); err != nil {
			return err
		}
	}
	if err := found(tx.ExecContext(ctx, `UPDATE push_devices SET p256dh = ?, auth = ?, origin = ?, lang = ? WHERE endpoint = ? AND user_id = ?`,
		d.P256dh, d.Auth, d.Origin, d.Lang, d.Endpoint, d.User)); err != nil {
		return err
	}
	return tx.Commit()
}

// Remove has one of a user's devices get nothing more.
func (s *Sender) Remove(ctx context.Context, user, id int64) error {
	return found(s.DB.ExecContext(ctx, `DELETE FROM push_devices WHERE id = ? AND user_id = ?`, id, user))
}

func found(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return house.ErrNotFound
	}
	return nil
}

// Devices are a user's, or with 0 everyone's, the oldest first.
func Devices(ctx context.Context, q db.Querier, user int64) ([]Device, error) {
	return db.Collect(ctx, q, func(r *sql.Rows, d *Device) (err error) {
		var added string
		if err = r.Scan(&d.ID, &d.User, &d.Endpoint, &d.P256dh, &d.Auth, &d.Origin, &d.Lang, &d.Kind, &added); err == nil {
			d.Added, err = time.Parse(db.TimeLayout, added)
		}
		return err
	}, `SELECT id, user_id, endpoint, p256dh, auth, origin, lang, kind, added_at FROM push_devices WHERE ? IN (0, user_id) ORDER BY id`, user)
}

// Queue has a message go to a device, in the transaction of what it's
// about. Call Wake once that's saved.
func Queue(ctx context.Context, tx *sql.Tx, device int64, m Message) error {
	_, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO push_messages (device_id, tag, title, body, path, at, until) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		device, m.Tag, m.Title, m.Body, m.Path, db.Time(m.At), db.Time(m.Until))
	return err
}

// Later has a message go to the device a user has at an address, and
// CallOff has the one with a tag not go, if it hasn't yet. Both are
// house.ErrNotFound if they have no device there.
func (s *Sender) Later(ctx context.Context, user int64, endpoint string, m Message) error {
	return s.at(ctx, user, endpoint, func(tx *sql.Tx, device int64) error { return Queue(ctx, tx, device, m) })
}

func (s *Sender) CallOff(ctx context.Context, user int64, endpoint, tag string) error {
	return s.at(ctx, user, endpoint, func(tx *sql.Tx, device int64) error {
		_, err := tx.ExecContext(ctx, `DELETE FROM push_messages WHERE device_id = ? AND tag = ?`, device, tag)
		return err
	})
}

func (s *Sender) at(ctx context.Context, user int64, endpoint string, do func(tx *sql.Tx, device int64) error) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var id int64
	if err := tx.QueryRowContext(ctx, `SELECT id FROM push_devices WHERE endpoint = ? AND user_id = ?`, endpoint, user).Scan(&id); errors.Is(err, sql.ErrNoRows) {
		return house.ErrNotFound
	} else if err != nil {
		return err
	}
	if err := do(tx, id); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.Wake() // Run may have to wait less now
	return nil
}

// waking is what Wake tells Run through.
func (s *Sender) waking() chan struct{} {
	s.once.Do(func() { s.wake = make(chan struct{}, 1) })
	return s.wake
}

// Wake has Run look at what there is to send now.
func (s *Sender) Wake() {
	select {
	case s.waking() <- struct{}{}:
	default: // it's about to
	}
}

// Run sends what's queued when it's time to, and calls due as each minute
// begins, for what that queues. It ends with ctx.
func (s *Sender) Run(ctx context.Context, due func(context.Context)) {
	for minute := (time.Time{}); ctx.Err() == nil; {
		now := s.now()
		if !now.Before(minute) {
			due(ctx)
			minute = now.Truncate(time.Minute).Add(time.Minute)
		}
		next, err := s.Send(ctx)
		if err != nil && ctx.Err() == nil {
			s.Log.Error("sending notifications", "err", err)
		}
		if next.IsZero() || next.After(minute) {
			next = minute
		}
		t := time.NewTimer(max(next.Sub(s.now()), time.Second/10))
		select {
		case <-ctx.Done():
		case <-s.waking():
		case <-t.C:
		}
		t.Stop()
	}
}

type queued struct {
	Message
	id, tries int64
	device    Device
	login     string
}

// Send sends what it's time for, and returns when there's something next;
// zero: there's nothing.
func (s *Sender) Send(ctx context.Context) (next time.Time, err error) {
	now := s.now()
	due, err := db.Collect(ctx, s.DB, func(r *sql.Rows, q *queued) (err error) {
		var until string
		if err = r.Scan(&q.id, &q.Tag, &q.Title, &q.Body, &q.Path, &until, &q.tries, &q.device.ID, &q.device.Endpoint, &q.device.P256dh, &q.device.Auth, &q.device.Origin, &q.device.Lang, &q.login); err == nil {
			q.Until, err = time.Parse(db.TimeLayout, until)
		}
		return err
	}, `SELECT m.id, m.tag, m.title, m.body, m.path, m.until, m.tries, d.id, d.endpoint, d.p256dh, d.auth, d.origin, d.lang, u.auth_subject
		FROM push_messages m JOIN push_devices d ON d.id = m.device_id JOIN users u ON u.id = d.user_id WHERE m.at <= ? ORDER BY m.at, m.id`, db.Time(now))
	if err != nil {
		return next, err
	}
	errs := make([]error, len(due))
	var wg sync.WaitGroup
	for i, q := range due { // a household's worth
		wg.Go(func() { errs[i] = s.deliver(ctx, q, now) })
	}
	wg.Wait()
	var at sql.NullString
	if err := s.DB.QueryRowContext(ctx, `SELECT min(at) FROM push_messages`).Scan(&at); err != nil {
		return next, errors.Join(append(errs, err)...)
	}
	if at.Valid {
		next, err = time.Parse(db.TimeLayout, at.String)
	}
	return next, errors.Join(append(errs, err)...)
}

// deliver sends one, and has it gone from the queue, or tried again later.
func (s *Sender) deliver(ctx context.Context, q queued, now time.Time) error {
	left := q.Until.Sub(now)
	if left <= 0 {
		s.Log.Warn("a notification couldn't be sent in time", "tries", q.tries)
		return s.done(ctx, q)
	}
	if u, err := url.Parse(q.device.Endpoint); err != nil || !s.known(u.Host) {
		s.Log.Warn("a notification is for a service that isn't known", "device", q.device.ID)
		return s.done(ctx, q)
	}
	if s.Allowed != nil && !s.Allowed(q.login) { // since it was queued
		return s.done(ctx, q)
	}
	status, err := s.post(ctx, q, left)
	switch {
	case err == nil && status < 300:
		return s.done(ctx, q)
	case status == http.StatusNotFound || status == http.StatusGone: // the app was removed, or can't notify any more
		s.Log.Info("a device gets no more notifications", "status", status)
		// Unless it has another address since.
		_, err := s.DB.ExecContext(ctx, `DELETE FROM push_devices WHERE id = ? AND endpoint = ?`, q.device.ID, q.device.Endpoint)
		return err
	case status == http.StatusBadRequest || status == http.StatusRequestEntityTooLarge: // as it would be again
		s.Log.Error("a notification was refused", "err", err)
		return s.done(ctx, q)
	}
	if ctx.Err() != nil { // the app is stopping: it goes when it starts
		return nil
	}
	again := now.Add(min(30*time.Second<<min(q.tries, 6), 15*time.Minute))
	s.Log.Warn("a notification couldn't be sent", "err", err, "again", again)
	_, err = s.DB.ExecContext(ctx, `UPDATE push_messages SET tries = tries + 1, at = ? WHERE id = ?`, db.Time(again), q.id)
	return err
}

// done takes one from the queue. By its ID: another may have taken its
// place while it was sent.
func (s *Sender) done(ctx context.Context, q queued) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM push_messages WHERE id = ?`, q.id)
	return err
}

// post gives one to its device's service. The status is its answer, 0 if
// there was none, and 400 for one that can't be sealed.
func (s *Sender) post(ctx context.Context, q queued, left time.Duration) (status int, err error) {
	public, err := b64.DecodeString(q.device.P256dh)
	if err != nil {
		return http.StatusBadRequest, err
	}
	secret, err := b64.DecodeString(q.device.Auth)
	if err != nil {
		return http.StatusBadRequest, err
	}
	body, err := encrypt(q.payload(), public, secret)
	if err != nil {
		return http.StatusBadRequest, err
	}
	who, err := s.authorization(ctx, q.device.Endpoint)
	if err != nil {
		return 0, err
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, q.device.Endpoint, bytes.NewReader(body)) // #nosec G704 -- check allows only the known services
	if err != nil {
		return 0, err
	}
	topic := sha256.Sum256([]byte(q.Tag))
	for k, v := range map[string]string{
		"Authorization": who, "Content-Encoding": "aes128gcm", "Content-Type": "application/octet-stream",
		"TTL": fmt.Sprint(int(left.Seconds())), "Urgency": "high",
		"Topic": b64.EncodeToString(topic[:24]), // 32 characters, which is the most
	} {
		req.Header.Set(k, v)
	}
	client := s.Client
	if client == nil {
		client = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	res, err := client.Do(req)
	if err != nil {
		// Not the address, which is the device's secret.
		var u *url.Error
		if errors.As(err, &u) {
			err = u.Err
		}
		return 0, fmt.Errorf("%s: %w", req.URL.Host, err)
	}
	defer res.Body.Close()
	why, _ := io.ReadAll(io.LimitReader(res.Body, 512))
	if res.StatusCode >= 300 {
		return res.StatusCode, fmt.Errorf("%s: %s: %s", req.URL.Host, res.Status, why)
	}
	return res.StatusCode, nil
}

// payload is what the device reads: Safari shows it by itself, since iOS
// 18.4, and elsewhere sw.js does. What it says is cut to fit.
func (q queued) payload() []byte {
	make := func(title, body string) []byte {
		b, _ := json.Marshal(map[string]any{
			"web_push": 8030, // which tells Safari to
			"notification": map[string]any{
				"title": title, "body": body, "lang": q.device.Lang, "tag": q.Tag, "navigate": q.device.Origin + q.Path,
			},
		})
		return b
	}
	b := make(q.Title, q.Body)
	for title, body := []rune(q.Title), []rune(q.Body); len(b) > mostText && len(title) > 0; b = make(string(title), string(body)) {
		if len(body) > 0 {
			body = body[:len(body)/2]
		} else {
			title = title[:len(title)/2]
		}
	}
	return b
}

// authorization is the header that says who's sending to an address. The
// token in it is good for hours: a service may refuse one that's new each
// time.
func (s *Sender) authorization(ctx context.Context, endpoint string) (string, error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return "", err
	}
	key, err := s.ownKey(ctx)
	if err != nil {
		return "", err
	}
	public, err := s.PublicKey(ctx)
	if err != nil {
		return "", err
	}
	service := u.Scheme + "://" + u.Host
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	t := s.tokens[service]
	if t.until.Sub(now) < time.Hour {
		t.until = now.Add(12 * time.Hour) // of the day it could be at most
		if t.text, err = signed(key, service, t.until); err != nil {
			return "", err
		}
		if s.tokens == nil {
			s.tokens = map[string]token{}
		}
		s.tokens[service] = t
	}
	return "vapid t=" + t.text + ", k=" + public, nil
}

// Kind is what kind of device a browser says it's on.
func Kind(userAgent string) string {
	for _, k := range []struct{ has, kind string }{{"iPhone", "iphone"}, {"iPad", "ipad"}, {"Android", "android"}} {
		if strings.Contains(userAgent, k.has) {
			return k.kind
		}
	}
	return "computer"
}
