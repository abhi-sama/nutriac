(function_head name: (identifier) @function)
(method_head receiver: (identifier) @type name: (identifier) @function.method)
(call name: (identifier) @function)
(import_path) @string
(import_entry alias: (identifier) @namespace)
(keyword) @keyword
(case_keyword) @keyword
((type_declaration
   introducer: (identifier) @keyword
   name: (identifier) @type)
  (#any-of? @keyword "record" "rec" "enum"))
((test_declaration introducer: (identifier) @keyword)
  (#eq? @keyword "test"))
((result_arm (identifier) @keyword)
  (#any-of? @keyword "ok" "err"))
(boolean) @boolean
(null) @constant.builtin
(number) @number
(string) @string
(comment) @comment
(operator) @operator
(arrow) @operator
(bracket) @punctuation.bracket
(delimiter) @punctuation.delimiter

((identifier) @type.builtin
  (#any-of? @type.builtin "Int" "Float" "Bool" "String" "List" "Dict" "Set" "Tuple" "Result"))

; The editor grammar is intentionally lexical. Only color contextual in
; when a value-shaped sibling precedes it and a value-shaped sibling
; follows it. Declaration names, standalone identifiers, and selectors
; retain their existing colors. The validating parser resolves edge cases.
(([(identifier) (number) (boolean) (null) (string) (paren_group) (list_group) (brace_group) (call)]
  . (identifier) @operator
  . [(identifier) (number) (boolean) (null) (string) (paren_group) (list_group) (brace_group) (call) (operator)])
 (#eq? @operator "in"))
(([(identifier) (number) (boolean) (null) (string) (paren_group) (list_group) (brace_group) (call)]
  . (operator) @_bang
  . (identifier) @operator
  . [(identifier) (number) (boolean) (null) (string) (paren_group) (list_group) (brace_group) (call) (operator)])
 (#eq? @_bang "!")
 (#eq? @operator "in"))
(([(identifier) (number) (boolean) (null) (string) (paren_group) (list_group) (brace_group) (call)]
  . (call name: (identifier) @operator))
 (#eq? @operator "in"))
(([(identifier) (number) (boolean) (null) (string) (paren_group) (list_group) (brace_group) (call)]
  . (operator) @_bang
  . (call name: (identifier) @operator))
 (#eq? @_bang "!")
 (#eq? @operator "in"))

; Compact arm operands reuse the lexical match operand shape. Recover call
; coloring for a direct call immediately following an arrow or return.
(_ (arrow) . (keyword)? . (identifier) @function . (paren_group))
((_ (arrow) . (keyword)? . (identifier) . (delimiter) @_dot . (identifier) @function . (paren_group))
 (#eq? @_dot "."))
