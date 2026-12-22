package server

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/felixfaassen/fluyo/internal/mail"
)

const appPasswordPrefix = "/api/v1/app-passwords" //nolint:gosec // G101: a URL path, no credential

// appPasswordErr maps the errors of the app password operations. A token without Stalwart's
// security scope (the CLI's stored token, an agent's) gets a 403 that says which sign-in may.
func appPasswordErr(ctx context.Context, err error) error {
	switch {
	case errors.Is(err, mail.ErrForbidden):
		return huma.Error403Forbidden("this sign-in may not manage app passwords: use the web app, or fluyo app-password, " +
			"which signs in for it each time")
	case errors.Is(err, mail.ErrDeviceTaken):
		return huma.Error409Conflict("this device already has an app password: revoke it first, or name the device differently")
	case errors.Is(err, mail.ErrNotFound):
		return huma.Error404NotFound("no app password by this id")
	}
	return apiErr(ctx, err)
}

// AppPasswordList is the body of list-app-passwords.
type AppPasswordList struct {
	Items []mail.AppPassword `json:"items" doc:"Oldest first"`
}

// NewAppPassword is the body of create-app-password's answer.
type NewAppPassword struct {
	mail.AppPassword
	User   string `json:"user" doc:"The user name to sign in with, beside the password"`
	Secret string `json:"secret" doc:"The password; the mail server keeps only a hash, so it is shown this once"`
}

func registerAppPasswords(api huma.API, c Config) {
	const why = "An app password signs in one device's programs that cannot use Fluyo's login: the system's own WebDAV " +
		"mount (Finder, Windows Explorer, davfs2), Office over WebDAV, DAVx5 and mail apps. "
	const scope = "It needs a sign-in that may manage credentials (Stalwart's security scope): the web app's, or the " +
		"one-off sign-in of fluyo app-password; the CLI's stored token and agents get 403."

	huma.Register(api, huma.Operation{
		OperationID: "list-app-passwords", Method: http.MethodGet, Path: appPasswordPrefix,
		Summary: "List your app passwords", Tags: []string{"App passwords"},
		Description: why + "The list shows each one's device and dates, never the password. " + scope,
	}, func(ctx context.Context, _ *struct{}) (*struct{ Body AppPasswordList }, error) {
		ps, err := c.Open(ctx.Value(tokenKey{}).(string)).AppPasswords(ctx)
		if err != nil {
			return nil, appPasswordErr(ctx, err)
		}
		return &struct{ Body AppPasswordList }{AppPasswordList{Items: ps}}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "create-app-password", Method: http.MethodPost, Path: appPasswordPrefix, DefaultStatus: http.StatusCreated,
		Summary: "Make an app password for one device", Tags: []string{"App passwords"},
		Description: why + "One per device: a device name you already have one for answers 409. The password is in this " +
			"answer only. " + scope,
	}, func(ctx context.Context, in *struct {
		Body struct {
			Device string `json:"device" minLength:"1" maxLength:"100" doc:"The device or program it is for, e.g. Office on the laptop"`
		}
	}) (*struct{ Body NewAppPassword }, error) {
		target(ctx, in.Body.Device)
		p, secret, err := c.Open(ctx.Value(tokenKey{}).(string)).CreateAppPassword(ctx, in.Body.Device)
		if err != nil {
			return nil, appPasswordErr(ctx, err)
		}
		user := ctx.Value(identityKey{}).(Identity).User
		return &struct{ Body NewAppPassword }{NewAppPassword{AppPassword: p, User: user, Secret: secret}}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "delete-app-password", Method: http.MethodDelete, Path: appPasswordPrefix + "/{id}",
		DefaultStatus: http.StatusNoContent,
		Summary:       "Revoke an app password", Tags: []string{"App passwords"},
		Description: "The device signed in with it is refused from then on; the drive may let it in for up to 30 seconds more. " +
			"An id you have no app password by answers 404. " + scope,
	}, func(ctx context.Context, in *struct {
		ID string `path:"id" maxLength:"255" doc:"The app password's id, as list-app-passwords gives it"`
	}) (*struct{}, error) {
		target(ctx, in.ID)
		return nil, appPasswordErr(ctx, c.Open(ctx.Value(tokenKey{}).(string)).DeleteAppPassword(ctx, in.ID))
	})
}
