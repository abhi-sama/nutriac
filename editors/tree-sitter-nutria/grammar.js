// A lexical grammar for highlighting, not Nutria's validating parser.
// Keep colors usable while the source is incomplete.
module.exports = grammar({
  name: 'nutria',
  extras: $ => [/\s/, /\uFEFF/, $.comment],
  word: $ => $.identifier,
  conflicts: $ => [
    [$.type_declaration, $._piece], [$.test_declaration, $._piece],
    [$.function_head, $.method_head, $._piece],
    [$.import_declaration, $._piece], [$.call, $._piece],
    [$._compact_statement],
  ],
  rules: {
    source_file: $ => repeat(choice(
      $.type_declaration, $.test_declaration,
      $.function_head, $.method_head, $.import_declaration, $._piece,
    )),
    // These shapes are package declarations, not declarations guessed from case.
    function_head: $ => prec.dynamic(3, seq(
      alias('fun', $.keyword), field('name', $.identifier), $.paren_group,
    )),
    method_head: $ => prec.dynamic(3, seq(
      optional(alias('fun', $.keyword)), field('receiver', $.identifier), alias('::', $.operator),
      field('name', $.identifier), $.paren_group,
    )),
    import_declaration: $ => prec.dynamic(3, seq(
      alias('import', $.keyword),
      choice($.import_entry, seq(
        alias('(', $.bracket),
        repeat(choice($.import_entry, alias(',', $.delimiter), alias(';', $.delimiter))),
        alias(')', $.bracket),
      )),
    )),
    import_entry: $ => prec.right(seq(
      field('path', choice($.import_path, $.string)),
      optional(seq(alias('as', $.keyword), field('alias', $.identifier))),
    )),
    import_path: $ => seq($.identifier, repeat(seq('/', $.identifier))),
    // Calls are only syntactic: a dynamic callable is colored like a call.
    call: $ => prec.dynamic(1, seq(field('name', $.identifier), $.paren_group)),
    // Recognize package-scope shapes without reserving record, rec, enum or test
    // as keywords in expressions. The highlight query checks the spelling.
    type_declaration: $ => prec.dynamic(1, seq(
      field('introducer', $.identifier), field('name', $.identifier), $.brace_group,
    )),
    test_declaration: $ => prec.dynamic(1, seq(
      field('introducer', $.identifier), $.string, optional($.paren_group), $.brace_group,
    )),
    _piece: $ => choice(
      $.string, $.number, $.keyword, $.boolean, $.null, $.identifier,
      $.operator, $.delimiter, $.paren_group, $.list_group, $.brace_group,
      $.match_statement, $.call, alias('fun', $.keyword), alias('import', $.keyword), alias('as', $.keyword),
    ),
    paren_group: $ => seq(alias('(', $.bracket), repeat($._piece), alias(')', $.bracket)),
    list_group: $ => seq(alias('[', $.bracket), repeat($._piece), alias(']', $.bracket)),
    brace_group: $ => seq(alias('{', $.bracket), repeat($._piece), alias('}', $.bracket)),
    // Parse just enough structure to locate the arm list. An opening brace
    // where an operand is expected belongs to a dictionary or set subject.
    match_statement: $ => seq(
      alias('match', $.keyword),
      $._match_operand,
      repeat(seq($._match_operator, $._match_operand)),
      alias('{', $.bracket),
      repeat(choice($.value_arm, $.result_arm, $.fallback_arm, alias(';', $.delimiter))),
      alias('}', $.bracket),
    ),
    _match_operator: $ => choice($.operator, alias('in', $.operator), seq(alias('!', $.operator), alias('in', $.operator))),
    _match_operand: $ => seq(
      repeat($.operator),
      choice($.identifier, $.boolean, $.null, $.number, $.string, $.paren_group, $.list_group, $.brace_group),
      repeat(choice($.paren_group, $.list_group, seq(alias('.', $.delimiter), $.identifier))),
    ),
    value_arm: $ => seq(
      alias('case', $.case_keyword),
      choice(
        seq($.identifier, optional($.paren_group)),
        $.qualified_variant, $.paren_group,
        seq(optional($.operator), $.number),
        $.boolean, $.null, $.string,
      ),
      optional($._type_guard),
      $._arm_body,
    ),
    qualified_variant: $ => seq(
      $.identifier, alias('.', $.delimiter), $.identifier,
      optional(seq(alias('.', $.delimiter), $.identifier)),
    ),
    _type_guard: $ => seq(
      alias('if', $.keyword),
      $._match_operand,
      repeat(seq($._match_operator, $._match_operand)),
    ),
    result_arm: $ => seq($.identifier, $.paren_group, $._arm_body),
    fallback_arm: $ => seq(alias('else', $.keyword), $._arm_body),
    // A distinct arrow cannot be consumed by the guard's operator loop.
    // This is highlighting structure, not validation of statement kinds.
    _arm_body: $ => choice($.brace_group, seq(alias('->', $.arrow), $._compact_statement)),
    _compact_statement: $ => choice(
      alias('break', $.keyword), alias('continue', $.keyword),
      seq(choice(alias('return', $.keyword), alias('ret', $.keyword)), optional($._compact_expression)),
      $._compact_expression,
    ),
    _compact_expression: $ => seq($._compact_operand, repeat(seq($._match_operator, $._compact_operand))),
    // Unlike a match header, a compact expression can contain record
    // constructors and closure values; their braces are expression braces.
    _compact_operand: $ => seq(
      repeat($.operator),
      choice($.identifier, $.boolean, $.null, $.number, $.string, $.paren_group, $.list_group, $.brace_group,
        seq(alias('fun', $.keyword), $.paren_group, $.brace_group)),
      repeat(choice($.paren_group, $.list_group, $.brace_group, seq(alias('.', $.delimiter), $.identifier))),
    ),
    comment: _ => token(choice(/\/\/[^\r\n]*/, /\/\*[^*]*\*+([^/*][^*]*\*+)*\//)),
    string: _ => token(choice(
      seq('"""', /[ \t]*\r?\n/, repeat(/[ \t]*(?:[^" \t\r\n][^\r\n]*|"[^"\r\n][^\r\n]*|""[^"\r\n][^\r\n]*|"{1,2})?\r?\n/), optional(seq(/[ \t]*/, '"""'))),
      seq('"', repeat(choice(/[^"\\\r\n]+/, /\\[^\r\n]/)), optional('"')),
    )),
    number: _ => token(/[0-9]+(\.[0-9]+)?([eE][+-]?[0-9]+)?/),
    keyword: _ => token(choice(
      'pkg', 'let', 'if', 'elseif', 'else',
      'for', 'break', 'continue', 'ret', 'return', 'pub', 'class', 'assert',
    )),
    boolean: _ => token(choice('true', 'false')),
    null: _ => token('null'),
    identifier: _ => /[_\p{L}][_\p{L}\p{Nd}]*/,
    operator: _ => token(choice('::', ':=', '...', '..<', '..', '==', '!=', '<=', '>=', '&&', '||', '<<=', '>>=', '<<', '>>', '&=', '|=', '^=', '&', '|', '^', '~', '+=', '-=', '*=', '/=', '%=', '=', '+', '-', '!', '/', '%', '*', '<', '>')),
    delimiter: _ => choice(',', ';', ':', '.'),
  },
});
