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
(bracket) @punctuation.bracket
(delimiter) @punctuation.delimiter

((identifier) @type.builtin
  (#any-of? @type.builtin "Int" "Float" "Bool" "String" "List" "Dict" "Set" "Tuple" "Result"))
