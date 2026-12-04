package complexity

// spec lists the node kinds of a language by role. Kinds are the names the
// grammar gives its nodes, and tokens are the anonymous ones.
type spec struct {
	branch, loop, catch, ternary []string
	// function lists the kinds of function nodes. The function of a symbol is
	// the outermost of them within its lines.
	function []string
	// elif lists the branch kinds that continue a chain: they count as a branch
	// but do not nest.
	elif []string
	// elseNodes lists the kinds that hold the else part of a branch. The token
	// else marks one too.
	elseNodes []string
	cases     []caseSpec
	// defaults lists the kinds that are a default arm by themselves.
	defaults []string
	// logical lists the operator tokens that count when their parent is one of
	// logicalIn.
	logical, logicalIn []string
}

// caseSpec is a kind of case arm. The arm is the default, and does not count,
// when it has a direct child of kind child and, if only is set, that child
// has just one child, of kind only. With text set the child must also read as
// text.
type caseSpec struct{ kind, child, only, text string }

var ecmascript = spec{
	branch: []string{"if_statement"}, loop: []string{"for_statement", "for_in_statement", "while_statement", "do_statement"},
	catch: []string{"catch_clause"}, ternary: []string{"ternary_expression"},
	function:  []string{"function_declaration", "function_expression", "generator_function_declaration", "arrow_function", "method_definition"},
	elseNodes: []string{"else_clause"},
	cases:     []caseSpec{{kind: "switch_case"}},
	defaults:  []string{"switch_default"},
	logical:   []string{"&&", "||", "??"}, logicalIn: []string{"binary_expression"},
}

var specs = map[string]spec{
	"go": {
		branch: []string{"if_statement"}, loop: []string{"for_statement"},
		function: []string{"function_declaration", "method_declaration", "func_literal"},
		cases:    []caseSpec{{kind: "expression_case"}, {kind: "type_case"}, {kind: "communication_case"}},
		defaults: []string{"default_case"},
		logical:  []string{"&&", "||"}, logicalIn: []string{"binary_expression"},
	},
	"typescript": ecmascript,
	"javascript": ecmascript,
	"python": {
		branch: []string{"if_statement", "elif_clause", "if_clause"}, loop: []string{"for_statement", "while_statement", "for_in_clause"},
		catch: []string{"except_clause"}, ternary: []string{"conditional_expression"},
		function: []string{"function_definition", "lambda"}, elif: []string{"elif_clause"}, elseNodes: []string{"else_clause"},
		cases:   []caseSpec{{kind: "case_clause", child: "case_pattern", only: "_"}},
		logical: []string{"and", "or"}, logicalIn: []string{"boolean_operator"},
	},
	"rust": {
		branch: []string{"if_expression"}, loop: []string{"for_expression", "while_expression", "loop_expression"},
		function: []string{"function_item", "closure_expression"}, elseNodes: []string{"else_clause"},
		cases:   []caseSpec{{kind: "match_arm", child: "match_pattern", only: "_"}},
		logical: []string{"&&", "||"}, logicalIn: []string{"binary_expression"},
	},
	"java": {
		branch: []string{"if_statement"}, loop: []string{"for_statement", "enhanced_for_statement", "while_statement", "do_statement"},
		catch: []string{"catch_clause"}, ternary: []string{"ternary_expression"},
		function: []string{"method_declaration", "constructor_declaration", "lambda_expression"},
		cases:    []caseSpec{{kind: "switch_label", child: "default"}},
		logical:  []string{"&&", "||"}, logicalIn: []string{"binary_expression"},
	},
	"csharp": {
		branch: []string{"if_statement"}, loop: []string{"for_statement", "foreach_statement", "while_statement", "do_statement"},
		catch: []string{"catch_clause"}, ternary: []string{"conditional_expression"},
		function: []string{"method_declaration", "constructor_declaration", "local_function_statement", "lambda_expression", "anonymous_method_expression"},
		cases:    []caseSpec{{kind: "switch_section", child: "default"}, {kind: "switch_expression_arm", child: "discard"}},
		logical:  []string{"&&", "||", "??"}, logicalIn: []string{"binary_expression"},
	},
	"bash": {
		branch: []string{"if_statement", "elif_clause"}, loop: []string{"for_statement", "c_style_for_statement", "while_statement"},
		ternary: []string{"ternary_expression"}, function: []string{"function_definition"},
		elif: []string{"elif_clause"}, elseNodes: []string{"else_clause"},
		cases:   []caseSpec{{kind: "case_item", child: "extglob_pattern", text: "*"}},
		logical: []string{"&&", "||"}, logicalIn: []string{"list", "binary_expression"},
	},
}
