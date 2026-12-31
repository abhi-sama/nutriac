package compiler

import "golang.org/x/sys/unix"

// O_PATH opens the directory by reference, without requiring directory read
// permission; mkdirat, linkat and stat still enforce search/write permissions.
const createDirFlags = unix.O_PATH | unix.O_DIRECTORY | unix.O_CLOEXEC | unix.O_NOFOLLOW
