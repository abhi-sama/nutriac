" Lexical highlighting; use the Nutria language server for semantic checks.
if exists('b:current_syntax')
    finish
endif
syntax case match

syntax keyword nutriaKeyword pkg as fun let ret return if elseif else for break continue match
syntax keyword nutriaReserved pub class assert
syntax keyword nutriaBoolean true false
syntax keyword nutriaNull null
syntax keyword nutriaType Int Float Bool String List Dict Set Tuple Result
" Match names at call sites, function declarations and record method heads.
" Later contextual keyword matches win for match arms.
syntax match nutriaFunction /\<\k\+\ze\_s*(/
syntax keyword nutriaImport import nextgroup=nutriaImportPath,nutriaImportString,nutriaImportGroup skipwhite skipnl
syntax match nutriaImportPath /\k\+\%(\/\k\+\)*/ contained nextgroup=nutriaImportAs skipwhite
syntax region nutriaImportString start=/"/ skip=/\\./ end=/"/ oneline contained nextgroup=nutriaImportAs skipwhite
syntax keyword nutriaImportAs as contained nextgroup=nutriaImportAlias skipwhite
syntax match nutriaImportAlias /\k\+/ contained
syntax region nutriaImportGroup matchgroup=nutriaDelimiter start=/(/ end=/)/ contained contains=nutriaImportPath,nutriaImportString,nutriaImportAs,nutriaComment,nutriaDelimiter
syntax match nutriaType /\<datetime\.Timestamp\>/

" Contextual words must remain identifiers outside their declaration/arm shapes.
syntax match nutriaKeyword /^\s*\zs\%(record\|rec\|enum\)\ze\_s\+\k\+\_s*{/ nextgroup=nutriaDeclaration skipwhite skipnl
syntax match nutriaKeyword /^\s*\zstest\ze\_s\+"/
syntax match nutriaDeclaration /\k\+/ contained
syntax match nutriaKeyword /\%(^\s*\|[{};]\s*\)\@<=case\ze\_s\+\%((\_[^)]*)\|[-+]\=\d\+\%(\.\d\+\)\=\%([eE][-+]\=\d\+\)\=\|"\%([^"\\]\|\\.\)*"\|\k\+\%(\.\k\+\)\{0,2}\%(\_s*(\_s*\k\+\_s*)\)\=\)\_s*\%({\|->\|if\>\)/
syntax match nutriaKeyword /\%(^\s*\|[{};]\s*\)\@<=\%(ok\|err\)\ze\_s*(\_[^)]*)\_s*\%({\|->\)/

syntax match nutriaNumber /\<\d\+\%(\.\d\+\)\=\%([eE][-+]\=\d\+\)\=\>/
syntax match nutriaDelimiter /[()[\]{},;:.]/
syntax match nutriaOperator /->\|\.\.\.\|\.\.<\|\.\.\|::\|:=\|<<=\|>>=\|<<\|>>\|==\|!=\|<=\|>=\|&&\|||\|[-+*\/%&|^]=\|[-+*\/%&|^~!=<>]/
" Contextual word operators: prefer an operand-shaped left boundary and
" avoid declaration/return keywords. Leave ambiguous incomplete text plain.
syntax match nutriaOperator /\%([[:alnum:]_\])}\"]\s*\)\@<=\%(\<\%(return\|ret\|if\|elseif\|for\|match\|case\)\s\+\)\@<!!in\>\ze\s*\%([[:alnum:]_([{"!+~\-]\)/
syntax match nutriaOperator /\%([[:alnum:]_\])}\"]\s\+\)\@<=\%(\<\%(pkg\|let\|fun\|return\|ret\|if\|elseif\|for\|match\|case\|as\|import\|enum\|record\|rec\)\s\+\)\@<!\<in\>\ze\s*\%([[:alnum:]_([{"!+~\-]\)/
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
highlight default link nutriaFunction Function
highlight default link nutriaImport Keyword
highlight default link nutriaImportAs Keyword
highlight default link nutriaImportPath String
highlight default link nutriaImportString String
highlight default link nutriaImportAlias Identifier
highlight default link nutriaNumber Number
highlight default link nutriaOperator Operator
highlight default link nutriaDelimiter Delimiter
highlight default link nutriaString String
highlight default link nutriaComment Comment
let b:current_syntax = 'nutria'
