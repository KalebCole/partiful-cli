package remote

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/KalebCole/partiful-cli/internal/auth"
)

func TestRemoteAuthDecoding(t *testing.T) {
	client := AuthClient{HTTP: loopbackClient(t,
		httpFixture{method: http.MethodPost, path: "/sendAuthCodeTrusted"},
		httpFixture{method: http.MethodPost, path: "/getLoginToken", body: `{"result":{"data":{"token":"fixture-custom"}}}`},
		httpFixture{method: http.MethodPost, path: "/v1/accounts:signInWithCustomToken", body: `{"idToken":"fixture-access","refreshToken":"fixture-refresh","expiresIn":"3600","kind":"fixture"}`},
		httpFixture{method: http.MethodPost, path: "/v1/token", body: `{"access_token":"fixture-alternate","id_token":"fixture-new","refresh_token":"fixture-rotated","expires_in":"1800","token_type":"Bearer"}`, check: func(request *http.Request) {
			if request.ParseForm() != nil || request.PostForm.Get("grant_type") != "refresh_token" || request.PostForm.Get("refresh_token") != "fixture-refresh" {
				t.Error("unexpected Firebase refresh form")
			}
		}},
	).HTTP}
	ctx := context.Background()
	if err := client.SendAuthCode(ctx, auth.SendAuthCodeRequest{}); err != nil {
		t.Error("send auth code rejected the observed HTTP completion")
	}
	login, err := client.GetLoginToken(ctx, auth.GetLoginTokenRequest{})
	if err != nil || login.Token != "fixture-custom" {
		t.Error("login token did not decode")
	}
	session, err := client.SignInWithCustomToken(ctx, login.Token)
	if err != nil || session.IDToken != "fixture-access" || session.RefreshToken != "fixture-refresh" || session.ExpiresIn != time.Hour {
		t.Error("sign-in session did not decode")
	}
	refreshed, err := client.RefreshToken(ctx, session.RefreshToken)
	if err != nil || refreshed.IDToken != "fixture-new" || refreshed.RefreshToken != "fixture-rotated" || refreshed.ExpiresIn != 30*time.Minute {
		t.Error("refreshed session did not decode")
	}
}

func TestRemoteAuthErrors(t *testing.T) {
	for _, test := range []struct {
		name, path, body string
		status           int
		want             error
	}{
		{"send upstream failure", "/sendAuthCodeTrusted", `{}`, 503, auth.ErrRemoteProtocolChanged},
		{"send oversized completion", "/sendAuthCodeTrusted", strings.Repeat(" ", maximumAuthBodyBytes+1), 200, auth.ErrRemoteProtocolChanged},
		{"code rejected", "/getLoginToken", `{"error":{"message":"denied","status":"PERMISSION_DENIED","details":{"authErrorCode":"fixture"}}}`, 403, auth.ErrAuthCodeRejected},
		{"unreviewed rejection", "/getLoginToken", `{"error":{"message":"denied","status":"PERMISSION_DENIED","details":null}}`, 403, auth.ErrRemoteProtocolChanged},
		{"missing login token", "/getLoginToken", `{"result":{"data":{}}}`, 200, auth.ErrRemoteProtocolChanged},
		{"login upstream failure", "/getLoginToken", `{}`, 500, auth.ErrRemoteProtocolChanged},
		{"invalid login JSON", "/getLoginToken", `{`, 200, auth.ErrRemoteProtocolChanged},
		{"sign-in rejected", "/v1/accounts:signInWithCustomToken", `{"error":{"code":400,"message":"denied","errors":[{"domain":"fixture","reason":"invalid"}]}}`, 400, auth.ErrRemoteTokenExpired},
		{"unreviewed sign-in rejection", "/v1/accounts:signInWithCustomToken", `{"error":{"code":400,"message":"denied","errors":[null]}}`, 400, auth.ErrRemoteProtocolChanged},
		{"sign-in upstream failure", "/v1/accounts:signInWithCustomToken", `{}`, 500, auth.ErrRemoteProtocolChanged},
		{"invalid sign-in expiration", "/v1/accounts:signInWithCustomToken", `{"idToken":"fixture-access","refreshToken":"fixture-refresh","expiresIn":"1"}`, 200, auth.ErrRemoteProtocolChanged},
		{"missing sign-in fields", "/v1/accounts:signInWithCustomToken", `{}`, 200, auth.ErrRemoteProtocolChanged},
		{"expired refresh", "/v1/token", `{"error":{"code":400,"message":"denied","status":"INVALID_ARGUMENT"}}`, 400, auth.ErrRemoteTokenExpired},
		{"unreviewed expiry", "/v1/token", `{"error":{"code":400,"message":"denied","status":true}}`, 400, auth.ErrRemoteProtocolChanged},
		{"refresh upstream failure", "/v1/token", `{}`, 503, auth.ErrRemoteProtocolChanged},
		{"missing refresh fields", "/v1/token", `{"access_token":"fixture-access"}`, 200, auth.ErrRemoteProtocolChanged},
		{"overflowing refresh expiry", "/v1/token", `{"access_token":"fixture-access","id_token":"fixture-access","refresh_token":"fixture-refresh","expires_in":"9223372036854775807","token_type":"Bearer"}`, 200, auth.ErrRemoteProtocolChanged},
	} {
		t.Run(test.name, func(t *testing.T) {
			client := AuthClient{HTTP: loopbackClient(t, httpFixture{method: http.MethodPost, path: test.path, status: test.status, body: test.body}).HTTP}
			ctx := context.Background()
			var err error
			switch test.path {
			case "/sendAuthCodeTrusted":
				err = client.SendAuthCode(ctx, auth.SendAuthCodeRequest{})
			case "/getLoginToken":
				_, err = client.GetLoginToken(ctx, auth.GetLoginTokenRequest{})
			case "/v1/accounts:signInWithCustomToken":
				_, err = client.SignInWithCustomToken(ctx, "fixture-custom")
			case "/v1/token":
				_, err = client.RefreshToken(ctx, "fixture-refresh")
			}
			checkRemoteError(t, err, test.want)
		})
	}
}
