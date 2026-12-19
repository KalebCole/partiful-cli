package app

import "testing"

func TestOfflineDefinition(t *testing.T) {
	t.Run("offline defaults", func(t *testing.T) {
		got := offlineDefinition(false)
		if got.path != "events.offline" || got.kind != eventsOfflineCommand || len(got.positionals) != 0 {
			t.Fatalf("unexpected offline definition: %#v", got)
		}
		if got.inputSchema.Properties["limit"].Minimum == nil || *got.inputSchema.Properties["limit"].Minimum != 1 {
			t.Fatal("offline limit minimum should be 1")
		}
	})
	t.Run("sync requires selection", func(t *testing.T) {
		got := offlineDefinition(true)
		if got.path != "events.sync" || got.kind != eventsSyncCommand {
			t.Fatalf("unexpected sync definition: %#v", got)
		}
		if len(got.inputSchema.Required) != 1 || got.inputSchema.Required[0] != "when" {
			t.Fatalf("sync required fields = %v", got.inputSchema.Required)
		}
	})
}

func TestOfflineInputError(t *testing.T) {
	got := offlineInputError("bad limit", []int{1, 1000})
	if got.Type != "input.invalid" || got.Code != "OFFLINE_OPTIONS_INVALID" || got.Message != "bad limit" {
		t.Fatalf("unexpected input error: %#v", got)
	}
	if got.Details["validValues"] == nil {
		t.Fatal("expected valid values in error details")
	}
}

func TestOfflineIntReturnsIndependentValue(t *testing.T) {
	got := offlineInt(7)
	if got == nil || *got != 7 {
		t.Fatalf("offlineInt(7) = %v", got)
	}
	*got = 9
	if *offlineInt(7) != 7 {
		t.Fatal("offlineInt values unexpectedly share storage")
	}
}
