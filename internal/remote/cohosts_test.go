package remote

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

const firestoreFixturePath = "/v1/projects/getpartiful/databases/(default)/documents/events/event-example"

func TestCohostMutationDispatch(t *testing.T) {
	ctx := context.Background()
	const access, device, subject = "fixture-access", "fixture-device", "fixture-subject"
	target := CohostTargetParams{EventID: "event-example", TargetUserID: "fixture-target"}
	link := CohostLinkParams{EventID: "event-example"}
	for _, operation := range []struct {
		path, success, drift string
		call                 func(Client) error
	}{
		{"/createCohostRequest", `{"result":{}}`, `{}`, func(client Client) error { return client.CreateCohostRequest(ctx, access, device, subject, target) }},
		{"/deleteCohostRequest", `{"data":{}}`, `{}`, func(client Client) error { return client.DeleteCohostRequest(ctx, access, device, subject, target) }},
		{"/removeCohost", `{"result":{}}`, `{}`, func(client Client) error { return client.RemoveCohost(ctx, access, device, subject, target) }},
		{"/generateEventCohostLink", `{"result":{"data":{"path":"/fixture-link"}}}`, `{"result":{"data":{"path":" "}}}`, func(client Client) error {
			path, err := client.GenerateEventCohostLink(ctx, access, device, subject, link)
			if err == nil && path != "/fixture-link" {
				t.Error("unexpected cohost link projection")
			}
			return err
		}},
		{"/revokeEventCohostLink", `{"result":{}}`, `{}`, func(client Client) error { return client.RevokeEventCohostLink(ctx, access, device, subject, link) }},
	} {
		t.Run(strings.TrimPrefix(operation.path, "/"), func(t *testing.T) {
			testMutationDispatch(t, http.MethodPost, operation.path, operation.success, operation.drift, operation.call)
		})
	}
}

func TestGetCohostRequests(t *testing.T) {
	const body = `{"documents":[{"name":"fixture-document","fields":{"target":{"referenceValue":"projects/getpartiful/databases/(default)/documents/users/fixture-target"},"status":{"stringValue":"PENDING"}}}],"nextPageToken":""}`
	for _, test := range []struct {
		name, body string
		count      int
		want       error
	}{
		{"pending request", body, 1, nil},
		{"empty collection", `{}`, 0, nil},
		{"unsupported pagination", `{"nextPageToken":"next-page"}`, 0, ErrProtocolChanged},
		{"unknown status", strings.Replace(body, "PENDING", "NEW", 1), 0, ErrProtocolChanged},
		{"wrong reference collection", strings.Replace(body, "/users/", "/events/", 1), 0, ErrProtocolChanged},
		{"invalid documents", `{"documents":null}`, 0, ErrProtocolChanged},
	} {
		t.Run(test.name, func(t *testing.T) {
			client := loopbackClient(t, httpFixture{method: http.MethodGet, path: firestoreFixturePath + "/cohostRequests", body: test.body, check: func(request *http.Request) {
				if request.URL.Query().Get("pageSize") != "100" {
					t.Error("unexpected cohost request page size")
				}
			}})
			requests, err := client.GetCohostRequests(context.Background(), "fixture-access", "event-example")
			checkRemoteError(t, err, test.want)
			if len(requests) != test.count || test.count == 1 && requests[0] != (CohostRequest{TargetUserID: "fixture-target", Status: "PENDING"}) {
				t.Error("unexpected cohost request projection")
			}
		})
	}
}

func TestGetCohostLink(t *testing.T) {
	for _, test := range []struct {
		name, body string
		status     int
		present    bool
		want       error
	}{
		{"active link", `{"name":"fixture-document","fields":{"path":{"stringValue":"/fixture-link"}}}`, 200, true, nil},
		{"missing link", `{"error":{"status":"NOT_FOUND"}}`, 404, false, nil},
		{"unreviewed 404", `{}`, 404, false, ErrProtocolChanged},
		{"server error", `{}`, 500, false, ErrProtocolChanged},
		{"missing link path", `{"name":"fixture-document","fields":{}}`, 200, false, ErrProtocolChanged},
	} {
		t.Run(test.name, func(t *testing.T) {
			client := loopbackClient(t, httpFixture{method: http.MethodGet, path: firestoreFixturePath + "/private/cohostSecret", body: test.body, status: test.status})
			link, err := client.GetCohostLink(context.Background(), "fixture-access", "event-example")
			checkRemoteError(t, err, test.want)
			if link.Present != test.present || test.present && link.Path != "/fixture-link" {
				t.Error("unexpected stored cohost link projection")
			}
		})
	}
}
