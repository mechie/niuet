package house

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// A User is one of the household's people.
type User struct {
	ID     int64
	Login  string
	Name   string
	Locale string // "": from the browser
	Theme  string // "light", "dark" or "": the device's
}

const userColumns = `id, auth_subject, display_name, coalesce(locale, ''), coalesce(theme, '')`

func scanUser(row interface{ Scan(...any) error }) (User, error) {
	var u User
	err := row.Scan(&u.ID, &u.Login, &u.Name, &u.Locale, &u.Theme)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return u, err
}

// EnsureUser returns the person with login, adding them the first time
// they're seen and keeping their name as Tailscale gives it. Without a
// name, theirs is the login's first part.
func (h *House) EnsureUser(ctx context.Context, login, name string) (User, error) {
	name = strings.TrimSpace(name)
	u, err := scanUser(h.DB.QueryRowContext(ctx, `SELECT `+userColumns+` FROM users WHERE auth_subject = ?`, login))
	if err == nil && (name == "" || name == u.Name) {
		return u, nil
	}
	if err != nil && !errors.Is(err, ErrNotFound) {
		return User{}, err
	}
	given := name
	if name == "" {
		name, _, _ = strings.Cut(login, "@")
	}
	return scanUser(h.DB.QueryRowContext(ctx, `INSERT INTO users (auth_subject, display_name) VALUES (?, ?)
		ON CONFLICT (auth_subject) DO UPDATE SET display_name = coalesce(nullif(?, ''), display_name)
		RETURNING `+userColumns, login, name, given))
}

// Users returns everyone, in the order they first came.
func (h *House) Users(ctx context.Context) ([]User, error) {
	rows, err := h.DB.QueryContext(ctx, `SELECT `+userColumns+` FROM users ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// SetLocale sets the language user reads the app in; "" is the browser's.
func (h *House) SetLocale(ctx context.Context, user int64, locale string) error {
	_, err := h.DB.ExecContext(ctx, `UPDATE users SET locale = nullif(?, '') WHERE id = ?`, locale, user)
	return err
}

// SetTheme sets user's theme: light, dark or "", the device's.
func (h *House) SetTheme(ctx context.Context, user int64, theme string) error {
	if theme != "" && theme != "light" && theme != "dark" {
		return &ValidationError{Field: "theme", Msg: "error.choice"}
	}
	_, err := h.DB.ExecContext(ctx, `UPDATE users SET theme = nullif(?, '') WHERE id = ?`, theme, user)
	return err
}
