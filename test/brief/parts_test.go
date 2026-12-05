package brief_test

import (
	"slices"
	"testing"

	"github.com/scoutbin/review/internal/brief"
	"github.com/scoutbin/review/internal/change"
	"github.com/scoutbin/review/internal/patch"
)

func values(p change.Parts) []string {
	var out []string
	for _, x := range p {
		if x.Value {
			out = append(out, x.Text)
		}
	}
	return out
}

func TestPartsSetApartTheValuesOfTheChange(t *testing.T) {
	removed := file("new/name.go", patch.Renamed, 1, change.API{Status: change.SymbolRemoved, Kind: "method", Container: "Server", Name: "Close", Line: 7})
	removed.OldPath = "old/name.go"
	uses := change.Parts{}.Plain("uses not pinned to a commit: ").Value("actions/checkout@v4").Plain(", added")
	c := change.Change{
		Files: []change.File{removed},
		Sensitive: []change.SensitiveFile{
			{Path: ".github/workflows/ci.yml", Status: patch.Modified, Kinds: []change.Kind{change.CI}, WorkflowState: change.ManifestParsed,
				Workflow: []change.WorkflowFinding{{Rule: "uses", Job: "build", Detail: uses.String(), Parts: uses, Line: 12, Notable: true}}},
			{Path: "package.json", Status: patch.Modified, Kinds: []change.Kind{change.Dependency}, Manifest: change.ManifestParsed,
				Dependencies: []change.DependencyChange{{Name: "left-pad", Change: change.DependencyChanged, From: "1.0.0", To: "github:x/y", Scope: "dependencies", Source: "git", Origin: "x/y"}}},
		},
		Secrets: []change.Secret{{Path: "env.txt", Line: 3, Detector: "aws key", Prefix: "AKIA", Size: 20}},
	}
	testcases := []struct {
		name       string
		kind       brief.Kind
		wantSymbol []string
		wantDetail []string
	}{
		{"workflow job and action ref", brief.Workflow, []string{"build"}, []string{"actions/checkout@v4"}},
		{"dependency name, scope, source and versions", brief.Dependency, []string{"left-pad"}, []string{"dependencies", "git", "1.0.0", "github:x/y", "x/y"}},
		{"api container and name", brief.APIRemoved, []string{"Server.Close"}, nil},
		{"secret prefix", brief.Secret, nil, []string{"AKIA"}},
	}
	facts := brief.Range(c)
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			i := slices.IndexFunc(facts, func(f brief.Fact) bool { return f.Kind == tc.kind })
			if i < 0 {
				t.Fatalf("no %s fact in %v", tc.kind, facts)
			}
			f := facts[i]
			if got := values(f.SymbolParts); !slices.Equal(got, tc.wantSymbol) {
				t.Errorf("symbol values = %q, want %q", got, tc.wantSymbol)
			}
			if got := values(f.DetailParts); !slices.Equal(got, tc.wantDetail) {
				t.Errorf("detail values = %q, want %q", got, tc.wantDetail)
			}
			if f.SymbolParts.String() != f.Symbol || f.DetailParts.String() != f.Detail {
				t.Errorf("text %q %q differs from the parts %q %q", f.Symbol, f.Detail, f.SymbolParts, f.DetailParts)
			}
		})
	}
}

func TestFactsKeepTheSideOfTheirLine(t *testing.T) {
	removed := file("new/name.go", patch.Renamed, 1, change.API{Status: change.SymbolRemoved, Kind: "function", Name: "Gone", Line: 7},
		change.API{Status: change.SymbolAdded, Kind: "function", Name: "Fresh", Line: 2})
	removed.OldPath = "old/name.go"
	c := change.Change{Files: []change.File{removed}, Sensitive: []change.SensitiveFile{
		{Path: "go.mod", Status: patch.Deleted, Kinds: []change.Kind{change.Dependency}},
		{Path: "Makefile", OldPath: "build.mk", Status: patch.Renamed, Kinds: []change.Kind{change.Build}},
	}}
	type side struct {
		old     bool
		oldPath string
		line    int
	}
	got := map[string]side{}
	for _, f := range brief.Range(c) {
		got[string(f.Kind)+" "+f.Path] = side{f.OldSide, f.OldPath, f.Line}
	}
	want := map[string]side{
		"api-removed new/name.go": {true, "old/name.go", 7},
		"api-added new/name.go":   {false, "", 2},
		"sensitive go.mod":        {true, "", 0},
		"sensitive Makefile":      {false, "build.mk", 0},
	}
	for k, w := range want {
		if got[k] != w {
			t.Errorf("%s = %+v, want %+v", k, got[k], w)
		}
	}
}
