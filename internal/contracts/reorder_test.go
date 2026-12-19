package contracts

import (
	"testing"
)

func TestProviderReorderCommandsValidateAndClone(t *testing.T) {
	valid := ReorderInput{SourceID: "third", TargetID: "first", After: true}
	for _, tc := range []struct {
		name    string
		command interface{ Validate() error }
		wantErr bool
	}{
		{name: "providers", command: ReorderProvider{Action: MoveProvider, Reorder: &valid}},
		{name: "project conversations", command: ReorderProjectSession{Reorder: &valid}},
		{name: "project missing target", command: ReorderProjectSession{Reorder: &ReorderInput{SourceID: "a"}}, wantErr: true},
		{name: "project group scope", command: ReorderProjectSession{Reorder: &ReorderInput{SourceID: "a", TargetID: "b", GroupID: "g"}}, wantErr: true},
		{name: "project provider scope", command: ReorderProjectSession{Reorder: &ReorderInput{SourceID: "a", TargetID: "b", ProviderID: "p"}}, wantErr: true},
		{name: "models", command: ReorderProvider{Action: MoveModel, Reorder: &ReorderInput{
			ProviderID: "custom", SourceID: "model/third", TargetID: "model/first",
		}}},
		{name: "missing payload", command: ReorderProvider{Action: MoveProvider}, wantErr: true},
		{name: "missing target", command: ReorderProvider{Action: MoveProvider, Reorder: &ReorderInput{
			SourceID: "first",
		}}, wantErr: true},
		{name: "empty source", command: ReorderProvider{Action: MoveProvider, Reorder: &ReorderInput{
			SourceID: "  ", TargetID: "first",
		}}, wantErr: true},
		{name: "missing provider", command: ReorderProvider{Action: MoveModel, Reorder: &valid}, wantErr: true},
		{name: "extra provider scope", command: ReorderProvider{Action: MoveProvider, Reorder: &ReorderInput{
			ProviderID: "custom", SourceID: "third", TargetID: "first",
		}}, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.command.Validate(); (err != nil) != tc.wantErr {
				t.Fatalf("Validate() = %v, want error %t", err, tc.wantErr)
			}
			if tc.wantErr {
				return
			}
			switch c := tc.command.(type) {
			case ReorderProvider:
				assertIndependentReorder(t, c.Reorder, c.Clone().Reorder)
			case ReorderProjectSession:
				assertIndependentReorder(t, c.Reorder, c.Clone().Reorder)
			default:
				t.Fatalf("unexpected reorder type %T", c)
			}
		})
	}
}

func assertIndependentReorder(t *testing.T, original, copied *ReorderInput) {
	t.Helper()
	if copied == nil || copied == original || *copied != *original {
		t.Fatal("clone lost or shared reorder payload")
	}
}
