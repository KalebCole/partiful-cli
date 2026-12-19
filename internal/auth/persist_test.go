package auth

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func writeFixtureCredentials(t *testing.T, files FileSystem, path string, expiry time.Time, refresh string) {
	t.Helper()
	if err := saveCredentials(files, path, credentialRecord{
		AccessToken: "fixture-access", RefreshToken: refresh, UserID: "fixture-subject", ExpiresAt: expiry,
	}); err != nil {
		t.Fatal("could not write fixture credentials")
	}
}

func TestCredentialPersistence(t *testing.T) {
	files := OSFileSystem{}
	path := filepath.Join(t.TempDir(), "auth", "credentials.json")
	now := time.Unix(1000, 0).UTC()
	writeFixtureCredentials(t, files, path, now, "fixture-refresh")
	writeFixtureCredentials(t, files, path, now.Add(time.Hour), "fixture-refresh")
	if runtime.GOOS != "windows" {
		for _, name := range []string{path, path + ".lock"} {
			info, err := os.Stat(name)
			if err != nil || info.Mode().Perm() != 0o600 {
				t.Fatal("credentials or lock did not have mode 0600")
			}
		}
	}
	state, err := Status(files, path, now)
	if err != nil || state.TokenState != "healthy" {
		t.Fatal("replacement credentials were not readable")
	}
	for range 2 {
		state, err := Logout(files, path)
		if err != nil || state.TokenState != "missing" {
			t.Fatal("logout did not return missing state")
		}
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("logout left a credential file")
	}
}

func TestCredentialStorageFailures(t *testing.T) {
	files := OSFileSystem{}
	directory := t.TempDir()
	path := filepath.Join(directory, "credentials.json")
	if err := os.WriteFile(path, []byte(`{"expiresAt":null}`), 0o600); err != nil {
		t.Fatal("could not write invalid fixture")
	}
	if _, err := Status(files, path, time.Now()); !errors.Is(err, ErrInvalid) {
		t.Fatal("invalid credentials did not fail closed")
	}
	if _, err := Status(files, directory, time.Now()); !errors.Is(err, ErrUnavailable) {
		t.Fatal("read failure did not report unavailable storage")
	}
	if err := saveCredentials(files, filepath.Join(path, "child"), credentialRecord{}); !errors.Is(err, ErrUnavailable) {
		t.Fatal("lock failure did not report unavailable storage")
	}
	if err := saveCredentials(files, filepath.Join(directory, "missing-config"), credentialRecord{ExpiresAt: time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)}); !errors.Is(err, ErrUnavailable) {
		t.Fatal("unserializable credentials did not report unavailable storage")
	}
	target := filepath.Join(directory, "existing-directory")
	if err := os.Mkdir(target, 0o700); err != nil {
		t.Fatal("could not create fixture directory")
	}
	if err := saveCredentials(files, target, credentialRecord{}); !errors.Is(err, ErrPersistence) {
		t.Fatal("atomic replacement failure did not report persistence error")
	}
	if leftovers, err := filepath.Glob(filepath.Join(directory, ".credentials-*")); err != nil || len(leftovers) != 0 {
		t.Fatal("failed atomic replacement left temporary credentials")
	}
}

func TestDefaultCredentialsPath(t *testing.T) {
	config, err := os.UserConfigDir()
	if err != nil {
		t.Skip("user config directory unavailable")
	}
	if path, err := DefaultCredentialsPath(); err != nil || path != filepath.Join(config, "partiful", "credentials.json") {
		t.Fatal("unexpected default credential location")
	}
	for _, name := range []string{"HOME", "XDG_CONFIG_HOME", "AppData", "home"} {
		t.Setenv(name, "")
	}
	if path, err := DefaultCredentialsPath(); err == nil || path != "" {
		t.Fatal("missing user config directory did not fail")
	}
}
