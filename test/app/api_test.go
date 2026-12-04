package app_test

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestAPIFacts(t *testing.T) {
	testcases := []struct {
		name string
		base map[string]string
		head map[string]string
		want []string
	}{
		{
			name: "go function in an internal package",
			base: map[string]string{"internal/x/a.go": "package x\n"},
			head: map[string]string{"internal/x/a.go": "package x\n\nfunc B() {}\n"},
		},
		{
			name: "go function in a public package",
			base: map[string]string{"x/a.go": "package x\n"},
			head: map[string]string{"x/a.go": "package x\n\nfunc B() {}\n"},
			want: []string{"added function B"},
		},
		{
			name: "go field and methods of an unexported type",
			base: map[string]string{"a.go": "package a\n\ntype t struct{}\n\ntype g[T any] struct{}\n"},
			head: map[string]string{"a.go": "package a\n\ntype t struct{ Field int }\n\ntype g[T any] struct{}\n\nfunc (x *t) Ptr() {}\n\nfunc (x t) Val() {}\n\nfunc (x *g[T]) Gen() {}\n"},
		},
		{
			name: "go methods of an exported type",
			base: map[string]string{"a.go": "package a\n\ntype T struct{}\n"},
			head: map[string]string{"a.go": "package a\n\ntype T struct{}\n\nfunc (x *T) Ptr() {}\n"},
			want: []string{"added method T.Ptr"},
		},
		{
			name: "bash function",
			base: map[string]string{"run.sh": "#!/bin/bash\n"},
			head: map[string]string{"run.sh": "#!/bin/bash\n\nBuild() { :; }\n"},
		},
		{
			name: "python method of a private class",
			base: map[string]string{"m.py": "class _C:\n    pass\n"},
			head: map[string]string{"m.py": "class _C:\n    def run(self):\n        pass\n"},
		},
		{
			name: "python method of a public class",
			base: map[string]string{"m.py": "class C:\n    pass\n"},
			head: map[string]string{"m.py": "class C:\n    def run(self):\n        pass\n"},
			want: []string{"added method C.run"},
		},
		{
			name: "python constant and function under scripts",
			base: map[string]string{"scripts/x.py": "A = 1\n"},
			head: map[string]string{"scripts/x.py": "A = 1\nB = 2\n\ndef run():\n    pass\n"},
		},
		{
			name: "python constant and function outside scripts",
			base: map[string]string{"pkg/x.py": "A = 1\n"},
			head: map[string]string{"pkg/x.py": "A = 1\nB = 2\n\ndef run():\n    pass\n"},
			want: []string{"added constant B", "added function run"},
		},
		{
			name: "python function in a nested scripts directory",
			base: map[string]string{"pkg/scripts/x.py": "A = 1\n"},
			head: map[string]string{"pkg/scripts/x.py": "A = 1\n\ndef run():\n    pass\n"},
			want: []string{"added function run"},
		},
		{
			name: "typescript type reflowed with a trailing comma",
			base: map[string]string{"t.ts": "export function f(a: string, b: number) {}\n"},
			head: map[string]string{"t.ts": "export function f(\n  a: string,\n  b: number,\n) {}\n"},
		},
		{
			name: "typescript parameter change",
			base: map[string]string{"t.ts": "export function f(a: string) {}\n"},
			head: map[string]string{"t.ts": "export function f(a: string, b: number) {}\n"},
			want: []string{"changed function f"},
		},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			r := commitPair(t, tc.base, tc.head, nil, nil)
			var out struct {
				Results struct {
					API []struct{ Status, Kind, Container, Name string }
				}
			}
			if err := json.Unmarshal([]byte(r.run(t, "summary", "--json", "HEAD~1..HEAD").stdout), &out); err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, a := range out.Results.API {
				name := a.Name
				if a.Container != "" {
					name = a.Container + "." + a.Name
				}
				got = append(got, strings.ToLower(a.Status)+" "+a.Kind+" "+name)
			}
			if strings.Join(got, ";") != strings.Join(tc.want, ";") {
				t.Errorf("API facts = %v, want %v", got, tc.want)
			}
		})
	}
}
