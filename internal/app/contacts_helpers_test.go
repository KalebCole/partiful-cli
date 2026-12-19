package app

import (
	"bytes"
	"encoding/base64"
	"io"
	"reflect"
	"testing"

	"github.com/KalebCole/partiful-cli/internal/remote"
)

func TestRandomDeviceID(t *testing.T) {
	first := bytes.Repeat([]byte{0x2a}, 16)
	long := append(append([]byte(nil), first...), 0xff, 0xee)
	tests := []struct {
		name    string
		reader  io.Reader
		want    string
		wantErr bool
	}{
		{name: "nil reader", reader: nil, wantErr: true},
		{name: "reader error", reader: bytes.NewReader(nil), wantErr: true},
		{name: "short read", reader: bytes.NewReader(first[:15]), wantErr: true},
		{name: "uses exactly sixteen bytes", reader: bytes.NewReader(long), want: base64.RawURLEncoding.EncodeToString(first)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := randomDeviceID(tt.reader)
			if (err != nil) != tt.wantErr {
				t.Fatalf("error = %v, wantErr %v", err, tt.wantErr)
			}
			if !tt.wantErr && (got != tt.want || len(got) != 22) {
				t.Fatalf("id = %q, want %q", got, tt.want)
			}
		})
	}
	got1, err := randomDeviceID(bytes.NewReader(bytes.Repeat([]byte{1}, 16)))
	if err != nil {
		t.Fatal(err)
	}
	got2, err := randomDeviceID(bytes.NewReader(bytes.Repeat([]byte{2}, 16)))
	if err != nil {
		t.Fatal(err)
	}
	if got1 == got2 {
		t.Fatal("different bytes produced the same ID")
	}
}

func TestFilterContacts(t *testing.T) {
	contacts := []remote.Contact{{ID: "a", Name: "Alice"}, {ID: "b", Name: "Bob"}, {ID: "a", Name: "Alicia"}, {ID: "c", Name: "Carol"}}
	tests := []struct {
		name  string
		input []remote.Contact
		query string
		want  []remote.Contact
	}{
		{name: "empty query preserves first IDs and order", input: contacts, want: []remote.Contact{contacts[0], contacts[1], contacts[3]}},
		{name: "case insensitive substring", input: contacts, query: "ali", want: []remote.Contact{contacts[0]}},
		{name: "no match returns empty slice", input: contacts, query: "missing", want: []remote.Contact{}},
		{name: "empty input", input: []remote.Contact{}, want: []remote.Contact{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := filterContacts(tt.input, tt.query)
			if got == nil {
				t.Fatal("result is nil")
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %#v, want %#v", got, tt.want)
			}
		})
	}
}
