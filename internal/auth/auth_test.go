package auth

import (
	"context"
	"encoding/base64"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type terminalStub func(string) (string, error)

func (read terminalStub) ReadSecret(prompt string) (string, error) { return read(prompt) }

type loginStub struct {
	RemoteAuth
	t     *testing.T
	calls []string
	fail  string
}

func (stub *loginStub) SendAuthCode(_ context.Context, req SendAuthCodeRequest) error {
	stub.calls = append(stub.calls, "send")
	if req.PhoneNumber != "+1"+"202555"+"0100" || len(req.AmplitudeDeviceID) != 22 || req.AmplitudeSessionID != 1000 {
		stub.t.Error("unexpected send request")
	}
	if stub.fail == "send" {
		return ErrRemoteUnavailable
	}
	return nil
}

func (stub *loginStub) GetLoginToken(_ context.Context, req GetLoginTokenRequest) (LoginTokenResponse, error) {
	stub.calls = append(stub.calls, "exchange")
	if req.PhoneNumber != "+1"+"202555"+"0100" || req.AuthCode != "fixture-code" || len(req.AmplitudeDeviceID) != 22 || req.AmplitudeSessionID != 1000 {
		stub.t.Error("unexpected exchange request")
	}
	if stub.fail == "exchange" {
		return LoginTokenResponse{}, ErrAuthCodeRejected
	}
	return LoginTokenResponse{Token: "fixture-custom"}, nil
}

func (stub *loginStub) SignInWithCustomToken(_ context.Context, token string) (SignInResponse, error) {
	stub.calls = append(stub.calls, "sign-in")
	if token != "fixture-custom" {
		stub.t.Error("unexpected sign-in input")
	}
	if stub.fail == "sign-in" {
		return SignInResponse{}, ErrRemoteTokenExpired
	}
	return SignInResponse{IDToken: fixtureSubjectToken(), RefreshToken: "fixture-refresh", ExpiresIn: time.Hour}, nil
}

func fixtureSubjectToken() string {
	return "fixture." + base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"fixture-subject"}`)) + ".fixture"
}

type refreshStub struct {
	RemoteAuth
	calls int
	err   error
}

func (stub *refreshStub) RefreshToken(_ context.Context, token string) (RefreshResponse, error) {
	stub.calls++
	if token != "fixture-refresh" {
		return RefreshResponse{}, errors.New("unexpected refresh input")
	}
	return RefreshResponse{IDToken: "fixture-new", RefreshToken: "fixture-rotated", ExpiresIn: time.Hour}, stub.err
}

func TestLogin(t *testing.T) {
	files := OSFileSystem{}
	path := filepath.Join(t.TempDir(), "credentials.json")
	now := func() time.Time { return time.Unix(1, 0).UTC() }
	remote := &loginStub{t: t}
	terminal := terminalStub(func(prompt string) (string, error) {
		switch prompt {
		case "Phone number: ":
			return " (202) 555-" + "0100 ", nil
		case "Verification code: ":
			return " fixture-code ", nil
		default:
			t.Fatal("unexpected terminal prompt")
			return "", nil
		}
	})
	state, err := Login(context.Background(), files, path, terminal, now, strings.NewReader(strings.Repeat("d", 16)), remote)
	if err != nil || !state.Authenticated || state.TokenState != "healthy" || state.ExpiresAt == nil || !state.ExpiresAt.Equal(now().Add(time.Hour)) {
		t.Fatal("login did not return a healthy session with the expected expiry")
	}
	if strings.Join(remote.calls, ",") != "send,exchange,sign-in" {
		t.Fatal("unexpected login call sequence")
	}
	session, err := AcquireSession(context.Background(), files, path, now, nil)
	if err != nil || session.AccessToken != fixtureSubjectToken() || session.UserID != "fixture-subject" {
		t.Fatal("login session was not persisted")
	}
}

func TestLoginStopsAtFailure(t *testing.T) {
	for _, test := range []struct {
		name, calls string
		inputErr    error
		want        error
	}{
		{"send", "send", nil, ErrRemoteUnavailable},
		{"exchange", "send,exchange", nil, ErrAuthCodeRejected},
		{"sign-in", "send,exchange,sign-in", nil, ErrRemoteTokenExpired},
		{"terminal lost", "send", ErrHumanRequired, ErrHumanRequired},
		{"invalid code input", "send", ErrInputInvalid, ErrInputInvalid},
		{"code read failed", "send", errors.New("fixture error"), ErrUnavailable},
		{"empty code", "send", nil, ErrInputInvalid},
	} {
		t.Run(test.name, func(t *testing.T) {
			files := OSFileSystem{}
			path := filepath.Join(t.TempDir(), "credentials.json")
			now := func() time.Time { return time.Unix(1, 0) }
			remote := &loginStub{t: t, fail: test.name}
			terminal := terminalStub(func(prompt string) (string, error) {
				if prompt == "Phone number: " {
					return "+1" + "202555" + "0100", nil
				}
				if test.name == "empty code" {
					return " ", nil
				}
				return "fixture-code", test.inputErr
			})
			_, err := Login(context.Background(), files, path, terminal, now, strings.NewReader(strings.Repeat("d", 16)), remote)
			if !errors.Is(err, test.want) || strings.Join(remote.calls, ",") != test.calls {
				t.Fatal("login did not stop at the failed step")
			}
			if state, err := Status(files, path, now()); err != nil || state.TokenState != "missing" {
				t.Fatal("failed login wrote credentials")
			}
		})
	}
}

func TestLoginInputFailures(t *testing.T) {
	for _, test := range []struct {
		name string
		read PrivateTerminal
		want error
	}{
		{"no terminal", nil, ErrHumanRequired},
		{"closed terminal", terminalStub(func(string) (string, error) { return "", ErrHumanRequired }), ErrHumanRequired},
		{"invalid terminal input", terminalStub(func(string) (string, error) { return "", ErrInputInvalid }), ErrInputInvalid},
		{"terminal unavailable", terminalStub(func(string) (string, error) { return "", errors.New("read failed") }), ErrUnavailable},
		{"blank", terminalStub(func(string) (string, error) { return " ", nil }), ErrInputInvalid},
		{"invalid phone", terminalStub(func(string) (string, error) { return "invalid", nil }), ErrPhoneInvalid},
		{"short entropy", terminalStub(func(string) (string, error) { return "202555" + "0100", nil }), ErrUnavailable},
	} {
		t.Run(test.name, func(t *testing.T) {
			files := OSFileSystem{}
			path := filepath.Join(t.TempDir(), "credentials.json")
			_, err := Login(context.Background(), files, path, test.read, time.Now, strings.NewReader(""), nil)
			if !errors.Is(err, test.want) {
				t.Fatal("unexpected login error category")
			}
			if state, err := Status(files, path, time.Now()); err != nil || state.TokenState != "missing" {
				t.Fatal("failed login wrote credentials")
			}
		})
	}
}

func TestStatus(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, test := range []struct {
		name   string
		offset time.Duration
		active bool
	}{
		{"missing", 0, false},
		{"expired", 0, false},
		{"expiring", 5 * time.Minute, true},
		{"healthy", 5*time.Minute + time.Second, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			files := OSFileSystem{}
			path := filepath.Join(t.TempDir(), "credentials.json")
			expiry := now.Add(test.offset)
			if test.name != "missing" {
				writeFixtureCredentials(t, files, path, expiry, "")
			}
			state, err := Status(files, path, now)
			if err != nil || state.TokenState != test.name || state.Authenticated != test.active {
				t.Fatal("unexpected credential state")
			}
			if test.name == "missing" && state.ExpiresAt != nil || test.name != "missing" && (state.ExpiresAt == nil || !state.ExpiresAt.Equal(expiry)) {
				t.Fatal("unexpected credential expiry")
			}
		})
	}
}

func TestExpiredSessionRefresh(t *testing.T) {
	now := func() time.Time { return time.Unix(1000, 0).UTC() }
	for _, test := range []struct {
		name      string
		status    bool
		transient bool
		remoteErr error
		noRefresh bool
		wantErr   error
	}{
		{name: "status persists refresh", status: true},
		{name: "session persists refresh"},
		{name: "transient session leaves disk untouched", transient: true},
		{name: "refresh failure leaves disk untouched", status: true, remoteErr: ErrRemoteUnavailable, wantErr: ErrRemoteUnavailable},
		{name: "session rejects failed refresh", remoteErr: ErrRemoteTokenExpired, wantErr: ErrRemoteTokenExpired},
		{name: "session refuses expired access without refresh", noRefresh: true, wantErr: ErrExpired},
		{name: "status reports expiry without refresh", status: true, noRefresh: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			files := OSFileSystem{}
			path := filepath.Join(t.TempDir(), "credentials.json")
			refresh := "fixture-refresh"
			wantCalls := 1
			if test.noRefresh {
				refresh, wantCalls = "", 0
			}
			writeFixtureCredentials(t, files, path, now().Add(-time.Minute), refresh)
			stub := &refreshStub{err: test.remoteErr}
			if test.status {
				state, err := StatusWithRefresh(context.Background(), files, path, now, stub)
				if !errors.Is(err, test.wantErr) || (err == nil && state.Authenticated == test.noRefresh) {
					t.Fatal("unexpected status refresh outcome")
				}
			} else {
				acquire := AcquireSession
				if test.transient {
					acquire = AcquireSessionWithoutPersistence
				}
				session, err := acquire(context.Background(), files, path, now, stub)
				if !errors.Is(err, test.wantErr) || (err == nil && (session.AccessToken != "fixture-new" || session.UserID != "fixture-subject")) || (err != nil && session != (Session{})) {
					t.Fatal("unexpected refreshed session or identity fallback")
				}
			}
			if stub.calls != wantCalls {
				t.Fatalf("got %d refresh calls, want %d", stub.calls, wantCalls)
			}
			after, err := loadCredentials(files, path)
			if err != nil {
				t.Fatal("could not read credential record after refresh")
			}
			if wantCalls == 1 && test.wantErr == nil && !test.transient {
				if after.AccessToken != "fixture-new" || after.RefreshToken != "fixture-rotated" || after.UserID != "fixture-subject" || !after.ExpiresAt.Equal(now().Add(time.Hour)) {
					t.Fatal("refreshed credential record was not persisted")
				}
			} else if after.AccessToken != "fixture-access" || after.RefreshToken != refresh || !after.ExpiresAt.Equal(now().Add(-time.Minute)) {
				t.Fatal("credentials changed on a non-persisting refresh path")
			}
		})
	}
}

func TestAuthRequiresCredentialStorage(t *testing.T) {
	ctx := context.Background()
	if _, err := Login(ctx, nil, "", nil, nil, nil, nil); !errors.Is(err, ErrNotConfigured) {
		t.Error("login did not reject missing storage")
	}
	if _, err := Status(nil, "", time.Now()); !errors.Is(err, ErrNotConfigured) {
		t.Error("status did not reject missing storage")
	}
	if _, err := StatusWithRefresh(ctx, nil, "", time.Now, nil); !errors.Is(err, ErrNotConfigured) {
		t.Error("refresh did not reject missing storage")
	}
	if _, err := AcquireSession(ctx, nil, "", time.Now, nil); !errors.Is(err, ErrNotConfigured) {
		t.Error("session acquisition did not reject missing storage")
	}
	if _, err := Logout(nil, ""); !errors.Is(err, ErrNotConfigured) {
		t.Error("logout did not reject missing storage")
	}
}

func TestAcquireSessionMissingAndExpiring(t *testing.T) {
	files := OSFileSystem{}
	path := filepath.Join(t.TempDir(), "credentials.json")
	now := func() time.Time { return time.Unix(1000, 0).UTC() }
	if _, err := AcquireSession(context.Background(), files, path, now, nil); !errors.Is(err, ErrRequired) {
		t.Fatal("missing credentials did not require authentication")
	}
	writeFixtureCredentials(t, files, path, now().Add(time.Minute), "")
	session, err := AcquireSession(context.Background(), files, path, now, nil)
	if err != nil || session.AccessToken != "fixture-access" || session.UserID != "fixture-subject" {
		t.Fatal("valid expiring credential without refresh was not returned")
	}
}
