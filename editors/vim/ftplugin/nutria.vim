if exists('b:did_ftplugin')
    finish
endif
let b:did_ftplugin = 1

setlocal tabstop=4 shiftwidth=4 softtabstop=4 expandtab
setlocal commentstring=//\ %s
setlocal comments=s1:/*,mb:*,ex:*/,://
let b:undo_ftplugin = 'setlocal tabstop< shiftwidth< softtabstop< expandtab< commentstring< comments<'
