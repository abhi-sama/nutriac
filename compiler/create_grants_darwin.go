package compiler

import "golang.org/x/sys/unix"

// Darwin's sys/fcntl.h defines O_SEARCH as O_EXEC (0x40000000) | O_DIRECTORY.
// x/sys does not currently expose O_EXEC/O_SEARCH on Darwin.
const createDirFlags = 0x40000000 | unix.O_DIRECTORY | unix.O_CLOEXEC | unix.O_NOFOLLOW
