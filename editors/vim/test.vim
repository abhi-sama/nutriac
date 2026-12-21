" Run with a clean editor. Failure exits nonzero (Vim and Neovim).
execute 'set runtimepath^=' . fnameescape($NUTRIA_VIM)
filetype plugin on
syntax on
execute 'edit ' . fnameescape($NUTRIA_FIXTURE)
call assert_equal('nutria', &filetype)
call assert_equal('nutria', b:current_syntax)
call assert_equal(4, &l:shiftwidth)
call assert_equal(1, &l:expandtab)
call assert_equal('// %s', &l:commentstring)

function! Check(line_pattern, word, expected)
    let lnum = search(a:line_pattern, 'nw')
    call assert_true(lnum > 0, 'Missing line: ' . a:line_pattern)
    let col = stridx(getline(lnum), a:word) + 1
    call assert_true(col > 0, 'Missing token: ' . a:word)
    for offset in range(strlen(a:word))
        call assert_equal(a:expected, synIDattr(synID(lnum, col + offset, 1), 'name'), a:line_pattern . ' : ' . a:word)
    endfor
endfunction

call Check('^enum Phase ', 'enum', 'nutriaKeyword')
call Check('^enum Phase ', 'Phase', 'nutriaDeclaration')
call Check('^rec Job ', 'rec', 'nutriaKeyword')
call Check('^rec Job ', 'Job', 'nutriaDeclaration')
call Check('^Job::Attempt(', '::', 'nutriaOperator')
call Check('let rec = ', 'rec', '')
call Check('let enum = ', 'enum', '')
call Check('let case = ', 'case', '')
call Check('let ok = ', 'ok', '')
call Check('let err = ', 'err', '')
call Check('case (Phase.Idle, Event.Start)', 'case', 'nutriaKeyword')
call Check('case (Phase.Running, _)', 'case', 'nutriaKeyword')
call Check('case (Phase.Idle, Event.Start)', 'if', 'nutriaKeyword')
call Check('ret Job { ...job', '...', 'nutriaOperator')
call Check('^test "all transitions"', 'test', 'nutriaKeyword')
call Check('^test "all transitions"', 'all transitions', 'nutriaString')
call Check('phase := Phase,', ':=', 'nutriaOperator')
call Check('attempt := -2..2,', '..', 'nutriaOperator')
call Check('enabled := Bool,', 'Bool', 'nutriaType')
call Check('test.Equal', 'test', '')
call Check('values\[0\] += 1', '+=', 'nutriaOperator')

" Even a line beginning with a contextual word is an ordinary function
" call when it is not in the matching declaration shape.
call append(line('$'), ['// enum', 'let text = "case"', 'case = 12', 'ok(value)', 'match true { case true {} else {} }', 'let raw = """', '    enum Foo { X }', '    """'])
call Check('^// enum', 'enum', 'nutriaComment')
call Check('^let text =', 'case', 'nutriaString')
call Check('^case = 12', 'case', '')
call Check('^ok(value)', 'ok', '')
call Check('^match true', 'case', 'nutriaKeyword')
call Check('enum Foo', 'enum', 'nutriaString')
if !empty(v:errors)
    call writefile(v:errors, $NUTRIA_TEST_ERRORS)
    cquit
endif
qa!
