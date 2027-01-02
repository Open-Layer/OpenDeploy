package api

import (
	"context"
	"net"
	"net/http"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/auth"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/rbac"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
)

// SecondFactor says how the second factor of the user of the session is.
type SecondFactor struct {
	Enabled bool `json:"enabled"`
	Codes   int  `json:"codes" doc:"How many codes to recover the access are left."`
}

// SecondFactorStart asks for a new second factor.
type SecondFactorStart struct {
	Password string `json:"password" maxLength:"512" format:"password" doc:"The current password of the user."`
}

// SecondFactorPairing is what an application of codes needs.
type SecondFactorPairing struct {
	Secret  string `json:"secret" doc:"For whoever writes it by hand in the application."`
	Address string `json:"address" doc:"What the QR code has, as an address otpauth."`
}

// SecondFactorConfirm has the first code of the application.
type SecondFactorConfirm struct {
	Code string `json:"code" maxLength:"64" example:"123456"`
}

// SecondFactorProof is what turning off the second factor needs, or asking for
// other codes.
type SecondFactorProof struct {
	Password string `json:"password" maxLength:"512" format:"password" doc:"The current password of the user."`
	Code     string `json:"code" maxLength:"64" example:"123456" doc:"The one of the application, or one to recover the access."`
}

// RecoveryCodes are the codes for whoever loses the phone.
type RecoveryCodes struct {
	Codes []string `json:"codes" doc:"Each one works once. The panel does not show them again."`
}

// Token lets a program use the API in the name of a user.
type Token struct {
	ID         int64      `json:"id"`
	Name       string     `json:"name"`
	Start      string     `json:"start" example:"odp_Zk3v7w" doc:"The first letters of the token, to tell it apart."`
	Scope      string     `json:"scope" enum:"sandboxes,viewer,operator,all" doc:"The most that it can do. It never does more than its user."`
	Server     int64      `json:"server" doc:"The only server that it reaches, or zero for every one of its user."`
	Restart    bool       `json:"restart" doc:"Whether it can also restart a whole server, while its user is an administrator."`
	CreatedAt  time.Time  `json:"createdAt"`
	ExpiresAt  *time.Time `json:"expiresAt" doc:"Null when it does not end."`
	Expired    bool       `json:"expired"`
	LastUsedAt *time.Time `json:"lastUsedAt" doc:"Null when nobody used it. It can be one minute late."`
	LastRemote string     `json:"lastRemote" doc:"The address that used it last."`
}

// NewAccessToken is what a new token needs.
type NewAccessToken struct {
	Name    string `json:"name" minLength:"1" maxLength:"64" example:"Deployments"`
	Scope   string `json:"scope" enum:"sandboxes,viewer,operator,all" doc:"\"sandboxes\" only opens sandboxes and works in them, \"viewer\" only sees, \"operator\" does what an operator can, and \"all\" everything that the user can."`
	Server  int64  `json:"server,omitempty" doc:"The only server that it reaches. Without it, every one of the user."`
	Restart bool   `json:"restart,omitempty" doc:"Lets it restart a whole server too. Only an administrator gives it, to one with the scope \"operator\"."`
	Days    int    `json:"days,omitempty" minimum:"0" maximum:"3650" example:"90" doc:"How long it works. Zero, or nothing, is a token that does not end."`
}

// CreatedToken is a token that was just created.
type CreatedToken struct {
	Token Token  `json:"token"`
	Text  string `json:"text" doc:"What goes in the header Authorization, after Bearer. The panel does not show it again."`
}

func tokenOf(t store.AccessToken) Token {
	return Token{
		ID: t.ID, Name: t.Name, Start: t.Start, Scope: t.Scope, Server: t.Server, Restart: t.Restart, CreatedAt: t.CreatedAt,
		ExpiresAt: moment(t.ExpiresAt), Expired: !t.ExpiresAt.IsZero() && !time.Now().Before(t.ExpiresAt),
		LastUsedAt: moment(t.LastUsedAt), LastRemote: t.LastRemote,
	}
}

func tokensOf(stored []store.AccessToken) []Token {
	out := make([]Token, 0, len(stored))
	for _, t := range stored {
		out = append(out, tokenOf(t))
	}
	return out
}

func registerAccess(reg *spec.Registry, deps Dependencies) {
	clientOf := func(ctx context.Context) auth.Client { return auth.ClientOf(spec.Request(ctx)) }

	spec.Handle(reg, spec.Operation{
		ID: "secondFactor.get", Method: http.MethodGet, Path: "/account/second-factor", Tag: tagAccess, Permission: spec.Authenticated, SessionOnly: true,
		Summary: "Says whether the user of the session has a second factor.",
	}, func(ctx context.Context, _ *struct{}) (SecondFactor, error) {
		user, err := deps.Auth.Account(ctx)
		if err != nil {
			return SecondFactor{}, err
		}
		codes, err := deps.Auth.RecoveryCodes(ctx, user.ID)
		return SecondFactor{Enabled: user.SecondFactor, Codes: codes}, err
	})

	spec.Handle(reg, spec.Operation{
		ID: "secondFactor.start", Method: http.MethodPost, Path: "/account/second-factor", Tag: tagAccess, Permission: spec.Authenticated, SessionOnly: true,
		Summary:     "Creates a secret for an application of codes.",
		Description: "It changes nothing until `secondFactor.confirm` receives the first code of the application, in the next 15 minutes.",
	}, func(ctx context.Context, in *struct{ Body SecondFactorStart }) (SecondFactorPairing, error) {
		host := spec.Request(ctx).Host
		if name, _, err := net.SplitHostPort(host); err == nil {
			host = name
		}
		pairing, err := deps.Auth.StartSecondFactor(ctx, in.Body.Password, host, clientOf(ctx))
		return SecondFactorPairing{Secret: pairing.Secret, Address: pairing.Address}, err
	})

	spec.Handle(reg, spec.Operation{
		ID: "secondFactor.confirm", Method: http.MethodPost, Path: "/account/second-factor/confirm", Tag: tagAccess, Permission: spec.Authenticated, SessionOnly: true,
		Summary:     "Turns on the second factor of the user of the session.",
		Description: "From then on, a login needs a code too. The other sessions of the user end.",
	}, func(ctx context.Context, in *struct{ Body SecondFactorConfirm }) (RecoveryCodes, error) {
		codes, err := deps.Auth.ConfirmSecondFactor(ctx, in.Body.Code, clientOf(ctx))
		return RecoveryCodes{Codes: list(codes)}, err
	})

	spec.Handle(reg, spec.Operation{
		ID: "secondFactor.renewCodes", Method: http.MethodPost, Path: "/account/second-factor/codes", Tag: tagAccess, Permission: spec.Authenticated, SessionOnly: true,
		Summary: "Replaces the codes to recover the access. The ones of before stop working.",
	}, func(ctx context.Context, in *struct{ Body SecondFactorProof }) (RecoveryCodes, error) {
		codes, err := deps.Auth.RenewRecoveryCodes(ctx, in.Body.Password, in.Body.Code, clientOf(ctx))
		return RecoveryCodes{Codes: list(codes)}, err
	})

	spec.Handle(reg, spec.Operation{
		ID: "secondFactor.stop", Method: http.MethodPost, Path: "/account/second-factor/stop", Tag: tagAccess, Permission: spec.Authenticated, SessionOnly: true,
		Summary: "Turns off the second factor of the user of the session.",
	}, func(ctx context.Context, in *struct{ Body SecondFactorProof }) (spec.None, error) {
		return spec.None{}, deps.Auth.StopSecondFactor(ctx, in.Body.Password, in.Body.Code, clientOf(ctx))
	})

	spec.Handle(reg, spec.Operation{
		ID: "tokens.list", Method: http.MethodGet, Path: "/account/tokens", Tag: tagAccess, Permission: spec.Authenticated, SessionOnly: true,
		Summary: "Lists the tokens of the user of the session.",
	}, func(ctx context.Context, _ *struct{}) ([]Token, error) {
		tokens, err := deps.Auth.Tokens(ctx, auth.PrincipalFrom(ctx).UserID)
		return tokensOf(tokens), err
	})

	spec.Handle(reg, spec.Operation{
		ID: "tokens.create", Method: http.MethodPost, Path: "/account/tokens", Tag: tagAccess, Permission: spec.Authenticated, SessionOnly: true, Status: http.StatusCreated,
		Summary: "Creates a token for a program.",
		Description: "The token goes in the header `Authorization: Bearer`, without a cookie and without a key. It does what its user can, or less, and it stops working when the user cannot log in. " +
			"It never changes who enters the panel: those operations need a session.",
	}, func(ctx context.Context, in *struct{ Body NewAccessToken }) (CreatedToken, error) {
		text, token, err := deps.Auth.CreateToken(ctx, auth.NewToken{Name: in.Body.Name, Scope: in.Body.Scope, Server: in.Body.Server, Restart: in.Body.Restart, Days: in.Body.Days})
		if err != nil {
			return CreatedToken{}, err
		}
		return CreatedToken{Token: tokenOf(token), Text: text}, nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "tokens.delete", Method: http.MethodDelete, Path: "/account/tokens/{id}", Tag: tagAccess, Permission: spec.Authenticated, SessionOnly: true,
		Summary: "Deletes a token of the user of the session. The programs that use it stop working.",
	}, func(ctx context.Context, in *struct {
		ID int64 `path:"id" doc:"The identifier of the token."`
	}) (spec.None, error) {
		return spec.None{}, deps.Auth.DeleteToken(ctx, auth.PrincipalFrom(ctx).UserID, in.ID)
	})

	manage := string(rbac.UsersManage)

	spec.Handle(reg, spec.Operation{
		ID: "users.tokens", Method: http.MethodGet, Path: "/users/{id}/tokens", Tag: tagUsers, Permission: manage, SessionOnly: true,
		Summary: "Lists the tokens of a user.",
	}, func(ctx context.Context, in *userInput) ([]Token, error) {
		if _, err := deps.Auth.User(ctx, in.ID); err != nil {
			return nil, err
		}
		tokens, err := deps.Auth.Tokens(ctx, in.ID)
		return tokensOf(tokens), err
	})

	spec.Handle(reg, spec.Operation{
		ID: "users.deleteToken", Method: http.MethodDelete, Path: "/users/{id}/tokens/{token}", Tag: tagUsers, Permission: manage, SessionOnly: true,
		Summary: "Deletes a token of a user.",
	}, func(ctx context.Context, in *struct {
		ID    int64 `path:"id" doc:"The identifier of the user."`
		Token int64 `path:"token" doc:"The identifier of the token."`
	}) (spec.None, error) {
		return spec.None{}, deps.Auth.DeleteToken(ctx, in.ID, in.Token)
	})

	spec.Handle(reg, spec.Operation{
		ID: "users.resetSecondFactor", Method: http.MethodDelete, Path: "/users/{id}/second-factor", Tag: tagUsers, Permission: manage, SessionOnly: true,
		Summary: "Turns off the second factor of another user, who lost the phone and the codes.",
	}, func(ctx context.Context, in *userInput) (spec.None, error) {
		return spec.None{}, deps.Auth.ResetSecondFactor(ctx, in.ID)
	})
}
