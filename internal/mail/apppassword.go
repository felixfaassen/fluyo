package mail

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/felixfaassen/fluyo/internal/jmap"
)

// AppPassword is one of the account's app passwords: the sign-in of one device for the programs
// that cannot sign in with Fluyo's login (the system's own WebDAV mount, Office over WebDAV,
// DAVx5, mail apps). Stalwart keeps only a hash; the secret is shown once, when it is made.
type AppPassword struct {
	ID      string     `json:"id" doc:"The app password's id, for delete-app-password"`
	Device  string     `json:"device" doc:"The device or program it is for, as named when it was made"`
	Created time.Time  `json:"created" doc:"When it was made"`
	Expires *time.Time `json:"expires,omitempty" doc:"When it stops working; absent: never"`
}

// ErrDeviceTaken: the account already has an app password for this device name.
var ErrDeviceTaken = errors.New("an app password for this device exists")

// MaxDeviceName is the longest device name of an app password, in characters.
const MaxDeviceName = 100

// appPasswordErr maps Stalwart's refusal of a token without its security scope to ErrForbidden.
func appPasswordErr(err error) error {
	if err != nil && strings.HasSuffix(err.Error(), ": forbidden") {
		return ErrForbidden
	}
	return err
}

// AppPasswords lists the account's app passwords, oldest first. Stalwart-specific: x:AppPassword is
// Stalwart's own object, and a token needs the scope in oidc.WebScopes for it; without it
// AppPasswords returns ErrForbidden.
func (m *Mail) AppPasswords(ctx context.Context) ([]AppPassword, error) {
	res, err := m.c.Call(ctx, jmap.Invocation{"x:AppPassword/get", map[string]any{
		"properties": []string{"id", "description", "createdAt", "expiresAt"}}, "0"})
	if err != nil {
		return nil, appPasswordErr(err)
	}
	var g struct {
		List []struct {
			ID          string     `json:"id"`
			Description string     `json:"description"`
			CreatedAt   time.Time  `json:"createdAt"`
			ExpiresAt   *time.Time `json:"expiresAt"`
		} `json:"list"`
	}
	if err := decode(res[0], &g); err != nil {
		return nil, err
	}
	out := make([]AppPassword, 0, len(g.List))
	for _, p := range g.List {
		out = append(out, AppPassword{ID: p.ID, Device: p.Description, Created: p.CreatedAt.UTC(), Expires: p.ExpiresAt})
	}
	slices.SortFunc(out, func(a, b AppPassword) int {
		return cmp.Or(a.Created.Compare(b.Created), cmp.Compare(a.ID, b.ID))
	})
	return out, nil
}

// CheckDevice trims a device name and checks it: 1 to MaxDeviceName characters, on one line.
func CheckDevice(device string) (string, error) {
	d := strings.TrimSpace(device)
	if d == "" || len([]rune(d)) > MaxDeviceName || strings.ContainsAny(d, "\r\n\t") {
		return "", fmt.Errorf("%w: name the device in 1 to %d characters on one line", ErrInvalid, MaxDeviceName)
	}
	return d, nil
}

// CreateAppPassword makes an app password for one device and returns it with its secret, which
// Stalwart never shows again. One per device: a device name the account already has an app password
// for (case ignored) returns ErrDeviceTaken; revoke that one first.
func (m *Mail) CreateAppPassword(ctx context.Context, device string) (AppPassword, string, error) {
	d, err := CheckDevice(device)
	if err != nil {
		return AppPassword{}, "", err
	}
	have, err := m.AppPasswords(ctx)
	if err != nil {
		return AppPassword{}, "", err
	}
	for _, p := range have {
		if strings.EqualFold(strings.TrimSpace(p.Device), d) {
			return AppPassword{}, "", ErrDeviceTaken
		}
	}
	res, err := m.c.Call(ctx, jmap.Invocation{"x:AppPassword/set", map[string]any{"create": map[string]any{
		"a": map[string]any{"description": d}}}, "0"})
	if err != nil {
		return AppPassword{}, "", appPasswordErr(err)
	}
	var s struct {
		setResult
		Created map[string]struct {
			ID        string    `json:"id"`
			Secret    string    `json:"secret"`
			CreatedAt time.Time `json:"createdAt"`
		} `json:"created"`
	}
	if err := decode(res[0], &s); err != nil {
		return AppPassword{}, "", err
	}
	if err := s.err(); err != nil {
		return AppPassword{}, "", err
	}
	c := s.Created["a"]
	if c.Secret == "" || c.ID == "" {
		return AppPassword{}, "", fmt.Errorf("%w: no app password secret", jmap.ErrServer)
	}
	created := c.CreatedAt.UTC()
	if created.IsZero() {
		created = time.Now().UTC().Truncate(time.Second)
	}
	return AppPassword{ID: c.ID, Device: d, Created: created}, c.Secret, nil
}

// DeleteAppPassword revokes an app password: the device signed in with it is refused from then on.
// An id the account has no app password by returns ErrNotFound.
func (m *Mail) DeleteAppPassword(ctx context.Context, id string) error {
	res, err := m.c.Call(ctx, jmap.Invocation{"x:AppPassword/set", map[string]any{"destroy": []string{id}}, "0"})
	if err != nil {
		return appPasswordErr(err)
	}
	var s setResult
	if err := decode(res[0], &s); err != nil {
		return err
	}
	return s.err()
}
