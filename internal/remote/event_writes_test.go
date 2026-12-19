package remote

import (
	"context"
	"net/http"
	"slices"
	"testing"
)

func TestEventMutationDispatch(t *testing.T) {
	ctx := context.Background()
	const access, subject = "fixture-access", "fixture-subject"
	t.Run("create", func(t *testing.T) {
		testMutationDispatch(t, http.MethodPost, "/createEvent", `{"result":{"data":"event-example"}}`, `{"result":{"data":false}}`, func(client Client) error {
			id, err := client.CreateEvent(ctx, access, subject, CreateEventParams{})
			if err == nil && id != "event-example" || err != nil && id != "" {
				t.Error("unexpected created event ID")
			}
			return err
		})
	})
	t.Run("cancel", func(t *testing.T) {
		testMutationDispatch(t, http.MethodPost, "/cancelEvent", `{"result":{}}`, `{"unexpected":{}}`, func(client Client) error {
			return client.CancelEvent(ctx, access, subject, CancelEventParams{EventID: "event-example"})
		})
	})
	t.Run("delete", func(t *testing.T) {
		testMutationDispatch(t, http.MethodPost, "/deleteEvent", `{"data":{}}`, `{"unexpected":{}}`, func(client Client) error {
			return client.DeleteEvent(ctx, access, subject, DeleteEventParams{EventID: "event-example"})
		})
	})
}

func TestCreateEventCompletionVariants(t *testing.T) {
	for _, test := range []struct {
		name, body string
		want       error
	}{
		{"bare ID", `{"result":"event-example"}`, nil},
		{"nested event", `{"result":{"event":{"id":"event-example"}}}`, nil},
		{"missing ID", `{"result":{}}`, ErrProtocolChanged},
		{"wrong completion shape", `{"result":true}`, ErrProtocolChanged},
		{"wrong outer shape", `[]`, ErrProtocolChanged},
	} {
		t.Run(test.name, func(t *testing.T) {
			client := loopbackClient(t, httpFixture{method: http.MethodPost, path: "/createEvent", body: test.body})
			id, err := client.CreateEvent(context.Background(), "fixture-access", "", CreateEventParams{})
			checkRemoteError(t, err, test.want)
			if test.want == nil && id != "event-example" {
				t.Error("unexpected created event ID")
			}
		})
	}
}

func TestFirestorePatchEventDispatch(t *testing.T) {
	testMutationDispatch(t, http.MethodPatch, firestoreFixturePath,
		`{"name":"fixture-document","createTime":"2026-01-02T03:04:05Z","updateTime":"2026-01-02T03:04:06Z","fields":{"count":{"integerValue":"2"},"metadata":{"mapValue":{"fields":{"tags":{"arrayValue":{"values":[{"stringValue":"fixture"},{"nullValue":null},{"booleanValue":true},{"doubleValue":0.5},{"doubleValue":"NaN"},{"timestampValue":"2026-01-02T03:04:05Z"},{"geoPointValue":{"latitude":0,"longitude":0}}]}}}}}}}`,
		`{"fields":{"changed":{"futureValue":true}}}`, func(client Client) error {
			return client.FirestorePatchEvent(context.Background(), "fixture-access", "event-example", []string{"count", "metadata"}, FirestoreWriteDocument{})
		})
}

func TestFirestorePatchEventValidation(t *testing.T) {
	for _, test := range []struct{ name, body string }{
		{"unknown document field", `{"extra":true}`},
		{"invalid update timestamp", `{"updateTime":"yesterday"}`},
		{"invalid document fields", `{"fields":[]}`},
		{"ambiguous value", `{"fields":{"count":{"integerValue":"2","doubleValue":2}}}`},
		{"invalid integer", `{"fields":{"count":{"integerValue":2}}}`},
		{"invalid nested value", `{"fields":{"tags":{"arrayValue":{"values":[{"booleanValue":1}]}}}}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			client := loopbackClient(t, httpFixture{method: http.MethodPatch, path: firestoreFixturePath, body: test.body, check: func(request *http.Request) {
				query := request.URL.Query()
				if query.Get("currentDocument.exists") != "true" || !slices.Equal(query["updateMask.fieldPaths"], []string{"count", "tags"}) {
					t.Error("patch omitted the existence precondition or update mask")
				}
			}})
			err := client.FirestorePatchEvent(context.Background(), "fixture-access", "event-example", []string{"count", "tags"}, FirestoreWriteDocument{})
			checkRemoteError(t, err, ErrProtocolChanged)
		})
	}
}
