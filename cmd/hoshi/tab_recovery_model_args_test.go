package main

import (
	"reflect"
	"testing"
)

func TestTabRecoveryModelArgs(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		selected string
		internal bool
		want     []string
	}{
		{"internal split", []string{"--provider", "openai", "--model", "old", "--endpoint=x"}, "new", true, []string{"--provider", "openai", "--endpoint=x", "--model", "new"}},
		{"internal duplicates", []string{"-model=old", "--model=older", "-model", "last", "--theme", "blue"}, "new", true, []string{"--theme", "blue", "--model", "new"}},
		{"values are not flags", []string{"--system-prompt", "--model", "--model=old"}, "new", true, []string{"--system-prompt", "--model", "--model", "new"}},
		{"delimiter", []string{"--model=old", "--", "--model=literal"}, "new", true, []string{"--model", "new", "--", "--model=literal"}},
		{"fresh cli wins", []string{"--model", "explicit"}, "previous", false, []string{"--model", "explicit"}},
		{"no selected model", []string{"--model=explicit"}, "", true, []string{"--model=explicit"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			original := append([]string(nil), tc.args...)
			got := tabRecoveryModelArgs(tc.args, tc.selected, tc.internal)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %q want %q", got, tc.want)
			}
			if !reflect.DeepEqual(tc.args, original) {
				t.Fatal("mutated input")
			}
		})
	}
}
