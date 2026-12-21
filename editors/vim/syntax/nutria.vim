" Lexical highlighting; use the Nutria language server for semantic checks.
if exists('b:current_syntax')
    finish
endif
syntax case match

syntax keyword nutriaKeyword pkg import as fun let ret if elseif else for break continue match
syntax keyword nutriaReserved pub class assert
syntax keyword nutriaBoolean true false
syntax keyword nutriaNull null
syntax keyword nutriaType Int Float Bool String List Dict Set Tuple Result
syntax keyword nutriaBuiltin Main Print Println Len
syntax match nutriaType /\<datetime\.Timestamp\>/

" Contextual words must remain identifiers outside their declaration/arm shapes.
syntax match nutriaKeyword /^\s*\zs\%(rec\|enum\)\ze\_s\+\k\+\_s*{/ nextgroup=nutriaDeclaration skipwhite skipnl
syntax match nutriaKeyword /^\s*\zstest\ze\_s\+"/
syntax match nutriaDeclaration /\k\+/ contained
syntax match nutriaKeyword /\%(^\s*\|[{};]\s*\)\@<=case\ze\_s\+\%((\_[^)]*)\|[-+]\=\d\+\%(\.\d\+\)\=\%([eE][-+]\=\d\+\)\=\|"\%([^"\\]\|\\.\)*"\|\k\+\%(\.\k\+\)\{0,2}\%(\_s*(\_s*\k\+\_s*)\)\=\)\_s*\%({\|if\>\)/
syntax match nutriaKeyword /\%(^\s*\|[{};]\s*\)\@<=\%(ok\|err\)\ze\_s*(\_[^)]*)\_s*{/

syntax match nutriaNumber /\<\d\+\%(\.\d\+\)\=\%([eE][-+]\=\d\+\)\=\>/
syntax match nutriaDelimiter /[()[\]{},;:.]/
syntax match nutriaOperator /\.\.\.\|\.\.<\|\.\.\|::\|:=\|<<=\|>>=\|<<\|>>\|==\|!=\|<=\|>=\|&&\|||\|[-+*\/%&|^]=\|[-+*\/%&|^~!=<>]/
" Comments and strings are regions so their contents never acquire keyword
" or operator colors. A raw multiline string begins/ends on its own line.
syntax region nutriaString start=/"/ skip=/\\./ end=/"/ oneline
syntax region nutriaString start=/"""\s*$/ end=/^\s*"""/ keepend
syntax match nutriaComment /\/\/.*$/
syntax region nutriaComment start=/\/\*/ end=/\*\// keepend
syntax sync fromstart

highlight default link nutriaKeyword Keyword
highlight default link nutriaReserved Keyword
highlight default link nutriaBoolean Boolean
highlight default link nutriaNull Constant
highlight default link nutriaType Type
highlight default link nutriaDeclaration Type
highlight default link nutriaBuiltin Function
highlight default link nutriaNumber Number
highlight default link nutriaOperator Operator
highlight default link nutriaDelimiter Delimiter
highlight default link nutriaString String
highlight default link nutriaComment Comment
let b:current_syntax = 'nutria'
