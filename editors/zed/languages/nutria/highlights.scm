(keyword) @keyword
(case_keyword) @keyword
((type_declaration
   introducer: (identifier) @keyword
   name: (identifier) @type)
  (#any-of? @keyword "rec" "enum"))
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
(bracket) @punctuation.bracket
(delimiter) @punctuation.delimiter

((identifier) @type.builtin
  (#any-of? @type.builtin "Int" "Float" "Bool" "String" "List" "Dict" "Set" "Tuple" "Result"))
((identifier) @function
  (#any-of? @function "Main" "Print" "Println" "Len"))
