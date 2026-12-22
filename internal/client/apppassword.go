package client

import (
	"context"
	"net/http"
	"net/url"

	"github.com/felixfaassen/fluyo/internal/mail"
)

// NewAppPassword is an app password just made: the user name and password to sign in with.
type NewAppPassword struct {
	mail.AppPassword
	User   string `json:"user"`
	Secret string `json:"secret"`
}

// AppPasswords lists the account's app passwords. The token needs Stalwart's security scope.
func (c *Client) AppPasswords(ctx context.Context) ([]mail.AppPassword, []byte, error) {
	var out struct{ Items []mail.AppPassword }
	raw, err := c.do(ctx, "list-app-passwords", "", http.MethodGet, "/app-passwords", nil, &out)
	return out.Items, raw, err
}

// CreateAppPassword makes an app password for one device. The token needs Stalwart's security scope.
func (c *Client) CreateAppPassword(ctx context.Context, device string) (NewAppPassword, []byte, error) {
	var out NewAppPassword
	raw, err := c.do(ctx, "create-app-password", "", http.MethodPost, "/app-passwords", map[string]string{"device": device}, &out)
	return out, raw, err
}

// DeleteAppPassword revokes an app password. The token needs Stalwart's security scope.
func (c *Client) DeleteAppPassword(ctx context.Context, id string) error {
	_, err := c.do(ctx, "delete-app-password", id, http.MethodDelete, "/app-passwords/"+url.PathEscape(id), nil, nil)
	return err
}
