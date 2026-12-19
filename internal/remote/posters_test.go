package remote

import (
	"context"
	"crypto/sha256"
	"net/http"
	"strings"
	"testing"
)

const posterFixture = `[{"id":"poster-example","name":"Fixture","url":"https://example.invalid/art","contentType":"image/png","blurHash":"fixture","width":100,"height":null,"tags":["party"],"categories":[]}]`

func TestPosterCatalog(t *testing.T) {
	client := loopbackClient(t, httpFixture{method: http.MethodGet, path: "/posters.json", body: posterFixture})
	result, err := client.GetPosterCatalog(context.Background())
	if err != nil || len(result.Posters) != 1 || result.PayloadSHA256 != sha256.Sum256([]byte(posterFixture)) {
		t.Fatal("poster catalog or payload digest did not decode")
	}
	poster := result.Posters[0]
	if poster.ID != "poster-example" || poster.Width == nil || *poster.Width != 100 || poster.Height != nil || poster.BlurHash == nil || *poster.BlurHash != "fixture" || len(poster.Tags) != 1 || poster.Categories == nil {
		t.Fatal("unexpected poster projection")
	}
}

func TestPosterCatalogErrors(t *testing.T) {
	for _, test := range []struct {
		name, body, contentType string
		status                  int
		truncated               bool
		want                    error
	}{
		{name: "not found", status: 404, want: ErrProtocolChanged},
		{name: "server error", status: 500, want: ErrProtocolChanged},
		{name: "wrong media type", contentType: "text/html", want: ErrProtocolChanged},
		{name: "interrupted read", body: `[]`, truncated: true, want: ErrUnavailable},
		{name: "not a list", body: `{}`, want: ErrProtocolChanged},
		{name: "invalid UTF-8", body: "\xff", want: ErrProtocolChanged},
		{name: "missing id", body: `[{}]`, want: ErrProtocolChanged},
		{name: "relative URL", body: strings.Replace(posterFixture, "https://example.invalid/art", "/art", 1), want: ErrProtocolChanged},
		{name: "wrong dimension type", body: strings.Replace(posterFixture, `100`, `"100"`, 1), want: ErrProtocolChanged},
		{name: "null categories", body: strings.Replace(posterFixture, `"categories":[]`, `"categories":null`, 1), want: ErrProtocolChanged},
	} {
		t.Run(test.name, func(t *testing.T) {
			client := loopbackClient(t, httpFixture{method: http.MethodGet, path: "/posters.json", status: test.status, body: test.body, contentType: test.contentType, truncated: test.truncated})
			result, err := client.GetPosterCatalog(context.Background())
			checkRemoteError(t, err, test.want)
			if len(result.Posters) != 0 {
				t.Error("returned a partial poster catalog")
			}
		})
	}
}
