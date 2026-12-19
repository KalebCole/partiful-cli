package app

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

type cursorEntropy func([]byte) (int, error)

func (read cursorEntropy) Read(buffer []byte) (int, error) { return read(buffer) }

func TestFileCursorKeyCreateAndReuse(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config", "cursor.key")
	want := bytes.Repeat([]byte{7}, CursorKeySize)
	provider := FileCursorKeyProvider{Path: path, Random: bytes.NewReader(want)}
	key, err := provider.Key()
	if err != nil || !bytes.Equal(key, want) {
		t.Fatal("could not create key from supplied entropy")
	}
	info, err := os.Stat(path)
	if err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatal("cursor key was not created with private permissions")
	}
	key[0]++
	key, err = provider.Key()
	if err != nil || !bytes.Equal(key, want) {
		t.Fatal("existing key was not reused after entropy was exhausted")
	}
}

func TestFileCursorKeyUsesConcurrentWinner(t *testing.T) {
	for _, valid := range []bool{true, false} {
		name := "valid winner"
		winner := bytes.Repeat([]byte{9}, CursorKeySize)
		if !valid {
			name, winner = "invalid winner", []byte{9}
		}
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "cursor.key")
			provider := FileCursorKeyProvider{Path: path, Random: cursorEntropy(func(buffer []byte) (int, error) {
				return len(buffer), os.WriteFile(path, winner, 0o600)
			})}
			key, err := provider.Key()
			if valid && (err != nil || !bytes.Equal(key, winner)) || !valid && (err == nil || key != nil) {
				t.Fatal("unexpected result when another writer wins")
			}
			stored, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(stored, winner) {
				t.Fatal("concurrent winner was overwritten")
			}
			leftovers, err := filepath.Glob(filepath.Join(filepath.Dir(path), ".cursor-key-*"))
			if err != nil || len(leftovers) != 0 {
				t.Fatal("temporary key was not cleaned up")
			}
		})
	}
}

func TestFileCursorKeyDefaultEntropy(t *testing.T) {
	provider := FileCursorKeyProvider{Path: filepath.Join(t.TempDir(), "cursor.key")}
	key, err := provider.Key()
	if err != nil || len(key) != CursorKeySize {
		t.Fatal("default entropy did not produce a cursor key")
	}
}

func TestFileCursorKeyConcurrentUnreadableDestination(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cursor.key")
	provider := FileCursorKeyProvider{Path: path, Random: cursorEntropy(func(buffer []byte) (int, error) {
		return len(buffer), os.Mkdir(path, 0o700)
	})}
	if key, err := provider.Key(); err == nil || key != nil {
		t.Fatal("unreadable concurrent destination did not fail closed")
	}
}

func TestFileCursorKeyCannotCreateParent(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symbolic links can require additional privileges on Windows")
	}
	directory := t.TempDir()
	parent := filepath.Join(directory, "parent")
	if err := os.Symlink(filepath.Join(directory, "absent"), parent); err != nil {
		t.Fatal(err)
	}
	provider := FileCursorKeyProvider{Path: filepath.Join(parent, "cursor.key")}
	if key, err := provider.Key(); err == nil || key != nil {
		t.Fatal("uncreatable parent accepted")
	}
}

func TestFileCursorKeyFailures(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "cursor.key")
	if err := os.WriteFile(path, []byte{1}, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name     string
		provider FileCursorKeyProvider
		want     error
	}{
		{"missing path", FileCursorKeyProvider{}, nil},
		{"invalid existing key", FileCursorKeyProvider{Path: path}, nil},
		{"read failure", FileCursorKeyProvider{Path: directory}, nil},
		{"short entropy", FileCursorKeyProvider{Path: filepath.Join(directory, "short"), Random: bytes.NewReader([]byte{1})}, io.ErrUnexpectedEOF},
	} {
		t.Run(test.name, func(t *testing.T) {
			key, err := test.provider.Key()
			if key != nil || err == nil || test.want != nil && !errors.Is(err, test.want) {
				t.Fatal("cursor key provider did not fail closed")
			}
		})
	}
}

func TestDefaultCursorKeyPath(t *testing.T) {
	config, err := os.UserConfigDir()
	if err != nil {
		t.Skip("user config directory unavailable")
	}
	if path, err := DefaultCursorKeyPath(); err != nil || path != filepath.Join(config, "partiful", "cursor.key") {
		t.Fatal("unexpected default cursor key location")
	}
	for _, name := range []string{"HOME", "XDG_CONFIG_HOME", "AppData", "home"} {
		t.Setenv(name, "")
	}
	if path, err := DefaultCursorKeyPath(); err == nil || path != "" {
		t.Fatal("missing user config directory did not fail")
	}
}

func TestValidateCursorKey(t *testing.T) {
	for _, size := range []int{0, CursorKeySize - 1, CursorKeySize + 1} {
		if key, err := validateCursorKey(make([]byte, size)); err == nil || key != nil {
			t.Fatalf("accepted key of size %d", size)
		}
	}
	original := make([]byte, CursorKeySize)
	key, err := validateCursorKey(original)
	if err != nil || !bytes.Equal(key, original) {
		t.Fatal("valid cursor key rejected")
	}
	key[0]++
	if original[0] != 0 {
		t.Fatal("validation did not copy the cursor key")
	}
}
