package app

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/KalebCole/partiful-cli/internal/remote"
)

func TestBlastAudienceHelpers(t *testing.T) {
	t.Run("snapshot and invited statuses", func(t *testing.T) {
		got := buildBlastGuestSnapshot([]remote.EventGuest{{Status: "GOING", CheckedIn: true}, {Status: "GOING"}, {Status: "READY_TO_SEND"}})
		if got.Total != 3 || got.CheckedInCount != 1 || got.StatusCounts["GOING"] != 2 || got.StatusCounts["READY_TO_SEND"] != 1 {
			t.Fatalf("snapshot = %#v", got)
		}
		for _, status := range []string{"READY_TO_SEND", "SENDING", "SENT", "SEND_ERROR", "DELIVERY_ERROR"} {
			if !remoteInvitedGuestStatus(status) {
				t.Errorf("%q should be invited", status)
			}
		}
		for _, status := range []string{"", "GOING", "UNKNOWN"} {
			if remoteInvitedGuestStatus(status) {
				t.Errorf("%q should not be invited", status)
			}
		}
	})
	t.Run("modes and audiences", func(t *testing.T) {
		cases := []struct {
			name   string
			event  remote.Event
			want   string
			groups []string
		}{
			{"rsvp", remote.Event{RawFields: map[string]json.RawMessage{"findATime": json.RawMessage(`null`)}, Safeguards: remote.EventSafeguards{EnableWaitlist: remote.BooleanField{State: remote.FieldValue, Value: true}}}, "rsvp", []string{"invited", "checkedIn", "GOING", "MAYBE", "DECLINED", "WAITLIST"}},
			{"apply", remote.Event{Safeguards: remote.EventSafeguards{GuestAction: remote.StringField{State: remote.FieldValue, Value: "APPLY"}}}, "apply", []string{"invited", "checkedIn", "APPROVED", "PENDING_APPROVAL", "WAITLISTED_FOR_APPROVAL", "WITHDRAWN", "REJECTED"}},
			{"find-time", remote.Event{RawFields: map[string]json.RawMessage{"findATime": json.RawMessage(`{"enabled":true,"optionMap":{}}`)}}, "find-a-time", []string{"invited", "checkedIn", "RESPONDED_TO_FIND_A_TIME"}},
		}
		snapshot := blastGuestSnapshot{CheckedInCount: 1, StatusCounts: map[string]int{"SENT": 2, "GOING": 1, "MAYBE": 1, "DECLINED": 1, "WAITLIST": 1, "APPROVED": 1, "PENDING_APPROVAL": 1, "WAITLISTED_FOR_APPROVAL": 1, "WITHDRAWN": 1, "REJECTED": 1, "RESPONDED_TO_FIND_A_TIME": 1}}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				mode, err := blastAudienceMode(tc.event)
				if err != nil || mode != tc.want {
					t.Fatalf("mode = %q, %v", mode, err)
				}
				groups, err := deriveBlastAudience(tc.event, snapshot)
				if err != nil || !reflect.DeepEqual(groups, tc.groups) {
					t.Fatalf("groups = %v, %v, want %v", groups, err, tc.groups)
				}
			})
		}
	})
	tests := []struct {
		name    string
		raw     string
		want    bool
		wantErr bool
	}{{"missing", "", false, true}, {"null", `null`, false, false}, {"active", `{"enabled":true,"optionMap":{}}`, true, false}, {"selected", `{"enabled":true,"optionMap":{},"selectedOptionId":"x"}`, false, false}, {"bad", `[]`, false, true}}
	for _, tc := range tests {
		t.Run("find-time-"+tc.name, func(t *testing.T) {
			e := remote.Event{RawFields: map[string]json.RawMessage{}}
			if tc.name != "missing" {
				e.RawFields["findATime"] = json.RawMessage(tc.raw)
			}
			got, err := blastFindATimeActive(e)
			if got != tc.want || (err != nil) != tc.wantErr {
				t.Fatalf("got %v, %v", got, err)
			}
		})
	}
	for _, tc := range []struct {
		raw string
		bad bool
	}{{`{"x":1}`, false}, {`null`, true}, {`{} {}`, true}} {
		_, err := blastDecodeObject([]byte(tc.raw))
		if (err != nil) != tc.bad {
			t.Errorf("decode %q error = %v", tc.raw, err)
		}
	}
	t.Run("expiry and preconditions", func(t *testing.T) {
		now := time.Date(2025, 5, 1, 0, 0, 0, 0, time.UTC)
		start := "2025-01-01T00:00:00Z"
		expired, err := blastEventExpired(remote.Event{Start: &start}, now)
		if err != nil || !expired {
			t.Fatalf("expired = %v, %v", expired, err)
		}
		valid := "2025-04-30T00:00:00Z"
		groups, failure := validateBlastPreconditions("blasts.send", remote.Event{Start: &valid, RawFields: map[string]json.RawMessage{"findATime": json.RawMessage(`null`)}}, []remote.EventGuest{{Status: "GOING"}}, 0, now, false)
		if failure != nil || !reflect.DeepEqual(groups, []string{"GOING"}) {
			t.Fatalf("preconditions = %v, %v", groups, failure)
		}
	})
}
