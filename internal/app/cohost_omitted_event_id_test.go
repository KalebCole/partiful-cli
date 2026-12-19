package app

import "testing"

func TestCohostParsersOmittedEventIDReturnsInputErrorWithoutPanic(t *testing.T) {
	tests := []struct {
		name       string
		definition commandDefinition
		argv       []string
		parse      func(commandDefinition, []string) *errorBody
	}{
		{
			name:       "cohosts.invite",
			definition: commandDefinition{invocation: []string{"cohosts", "invite"}},
			argv:       []string{"cohosts", "invite"},
			parse: func(definition commandDefinition, argv []string) *errorBody {
				_, inputError := parseCohostActionOptions(definition, argv)
				return inputError
			},
		},
		{
			name:       "cohosts.invite with contact flag in event slot",
			definition: commandDefinition{invocation: []string{"cohosts", "invite"}},
			argv:       []string{"cohosts", "invite", "--contact", "Alice"},
			parse: func(definition commandDefinition, argv []string) *errorBody {
				_, inputError := parseCohostActionOptions(definition, argv)
				return inputError
			},
		},
		{
			name:       "cohosts.revoke-invite",
			definition: commandDefinition{invocation: []string{"cohosts", "revoke-invite"}},
			argv:       []string{"cohosts", "revoke-invite"},
			parse: func(definition commandDefinition, argv []string) *errorBody {
				_, inputError := parseCohostActionOptions(definition, argv)
				return inputError
			},
		},
		{
			name:       "cohosts.revoke-invite with contact flag in event slot",
			definition: commandDefinition{invocation: []string{"cohosts", "revoke-invite"}},
			argv:       []string{"cohosts", "revoke-invite", "--contact", "Alice"},
			parse: func(definition commandDefinition, argv []string) *errorBody {
				_, inputError := parseCohostActionOptions(definition, argv)
				return inputError
			},
		},
		{
			name:       "cohosts.remove",
			definition: commandDefinition{invocation: []string{"cohosts", "remove"}},
			argv:       []string{"cohosts", "remove"},
			parse: func(definition commandDefinition, argv []string) *errorBody {
				_, inputError := parseCohostActionOptions(definition, argv)
				return inputError
			},
		},
		{
			name:       "cohosts.remove with contact flag in event slot",
			definition: commandDefinition{invocation: []string{"cohosts", "remove"}},
			argv:       []string{"cohosts", "remove", "--contact", "Alice"},
			parse: func(definition commandDefinition, argv []string) *errorBody {
				_, inputError := parseCohostActionOptions(definition, argv)
				return inputError
			},
		},
		{
			name:       "cohosts.link.create",
			definition: commandDefinition{invocation: []string{"cohosts", "link", "create"}},
			argv:       []string{"cohosts", "link", "create"},
			parse: func(definition commandDefinition, argv []string) *errorBody {
				_, inputError := parseCohostLinkOptions(definition, argv)
				return inputError
			},
		},
		{
			name:       "cohosts.link.create with flag in event slot",
			definition: commandDefinition{invocation: []string{"cohosts", "link", "create"}},
			argv:       []string{"cohosts", "link", "create", "--force"},
			parse: func(definition commandDefinition, argv []string) *errorBody {
				_, inputError := parseCohostLinkOptions(definition, argv)
				return inputError
			},
		},
		{
			name:       "cohosts.link.revoke",
			definition: commandDefinition{invocation: []string{"cohosts", "link", "revoke"}},
			argv:       []string{"cohosts", "link", "revoke"},
			parse: func(definition commandDefinition, argv []string) *errorBody {
				_, inputError := parseCohostLinkOptions(definition, argv)
				return inputError
			},
		},
		{
			name:       "cohosts.link.revoke with flag in event slot",
			definition: commandDefinition{invocation: []string{"cohosts", "link", "revoke"}},
			argv:       []string{"cohosts", "link", "revoke", "--force"},
			parse: func(definition commandDefinition, argv []string) *errorBody {
				_, inputError := parseCohostLinkOptions(definition, argv)
				return inputError
			},
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			defer func() {
				if recovered := recover(); recovered != nil {
					t.Fatalf("parser panicked: %v", recovered)
				}
			}()

			inputError := tc.parse(tc.definition, tc.argv)
			if inputError == nil {
				t.Fatal("inputError = nil, want EVENT_ID_REQUIRED")
			}
			if inputError.Code != "EVENT_ID_REQUIRED" {
				t.Fatalf("inputError.Code = %q, want %q", inputError.Code, "EVENT_ID_REQUIRED")
			}
		})
	}
}
