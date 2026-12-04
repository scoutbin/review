package app_test

import "testing"

func TestDocCommentBelongsToItsSymbol(t *testing.T) {
	testcases := []struct {
		name       string
		file       string
		base, head string
		want       string
	}{
		{
			name: "go doc and body of a modified function",
			file: "a.go",
			base: "package a\n\nfunc A() {}\n\n// F does x.\nfunc F() int {\n\treturn 1\n}\n",
			head: "package a\n\nfunc A() {}\n\n// F does y.\n// More.\nfunc F() int {\n\treturn 2\n}\n",
			want: "modified function F() int\n@@ -4,5 +4,6 @@\n \n-// F does x.\n+// F does y.\n+// More.\n func F() int {\n-\treturn 1\n+\treturn 2\n }\n",
		},
		{
			name: "go doc only",
			file: "a.go",
			base: "package a\n\n// F does x.\nfunc F() int {\n\treturn 1\n}\n",
			head: "package a\n\n// F does y.\nfunc F() int {\n\treturn 1\n}\n",
			want: "modified function F() int\n@@ -2,3 +2,3 @@\n \n-// F does x.\n+// F does y.\n func F() int {\n",
		},
		{
			name: "go doc of an added function",
			file: "a.go",
			base: "package a\n\nfunc A() {}\n",
			head: "package a\n\nfunc A() {}\n\n// F does x.\nfunc F() {}\n",
			want: "@@ -3 +3,2 @@ package a\n func A() {}\n+\nadded function F()\n@@ +5,2 @@\n+// F does x.\n+func F() {}\n",
		},
		{
			name: "go doc of a removed function",
			file: "a.go",
			base: "package a\n\nfunc A() {}\n\n// F does x.\nfunc F() {}\n",
			head: "package a\n\nfunc A() {}\n",
			want: "@@ -3,2 +3 @@ package a\n func A() {}\n-\nremoved function F()  lines 5-6\n",
		},
		{
			name: "go two-line doc of a removed function",
			file: "a.go",
			base: "package a\n\nfunc A() {}\n\n// F does x.\n// More.\nfunc F() {}\n\nfunc B() {}\n",
			head: "package a\n\nfunc A() {}\n\nfunc B() {}\n",
			want: "@@ -8,2 +5 @@ func A() {}\n-\n func B() {}\nremoved function F()  lines 5-7\n",
		},
		{
			name: "go comment after a blank line stays outside",
			file: "a.go",
			base: "package a\n\n// note\n\nfunc F() int {\n\treturn 1\n}\n",
			head: "package a\n\n// notes\n\nfunc F() int {\n\treturn 1\n}\n",
			want: "@@ -2,3 +2,3 @@ package a\n \n-// note\n+// notes\n \n",
		},
		{
			name: "typescript block doc",
			file: "t.ts",
			base: "export function f(a: number): number {\n  return a;\n}\n\n/**\n * Builds.\n */\nexport function build(a: number): number {\n  return a;\n}\n",
			head: "export function f(a: number): number {\n  return a;\n}\n\n/**\n * Builds it.\n */\nexport function build(a: number): number {\n  return a;\n}\n",
			want: "modified function build(a: number): number\n@@ -5,3 +5,3 @@\n /**\n- * Builds.\n+ * Builds it.\n  */\n",
		},
		{
			name: "python comment above a def",
			file: "m.py",
			base: "def f():\n    pass\n\n\n# g does x\ndef g():\n    pass\n",
			head: "def f():\n    pass\n\n\n# g does y\ndef g():\n    pass\n",
			want: "modified function g()\n@@ -4,3 +4,3 @@\n \n-# g does x\n+# g does y\n def g():\n",
		},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			r := commitPair(t, map[string]string{tc.file: tc.base}, map[string]string{tc.file: tc.head}, nil, nil)
			out := r.run(t, "diff", "HEAD~1..HEAD").stdout
			checkHunks(t, out, map[string]string{tc.file: tc.base}, map[string]string{tc.file: tc.head}, nil)
			got := fromFile(out, tc.file)
			if want := tc.file + " (modified)\n" + tc.want; got != want {
				t.Errorf("got:\n%s\nwant:\n%s", got, want)
			}
		})
	}
}
