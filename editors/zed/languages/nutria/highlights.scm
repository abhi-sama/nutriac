(keyword) @keyword
(case_keyword) @keyword
((record_declaration introducer: (identifier) @keyword)
  (#eq? @keyword "rec"))
(boolean) @boolean
(null) @constant.builtin
(number) @number
(string) @string
(comment) @comment
(operator) @operator
(bracket) @punctuation.bracket
(delimiter) @punctuation.delimiter

((identifier) @type.builtin
  (#any-of? @type.builtin "Int" "Float" "Bool" "String" "List" "Dict" "Set"))
((identifier) @function
  (#any-of? @function "Main" "Print" "Println" "Len"))
