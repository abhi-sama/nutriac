//go:build nutria_experimental_typed_loop && cgo && (darwin || linux)

// Package loopnative is a local benchmark bridge, not a guest-callable API.
package loopnative

/*
#cgo linux LDFLAGS: -ldl
#include <stdint.h>
#include <stdlib.h>
#include <dlfcn.h>

typedef int64_t (*loopfn)(uint64_t*, int64_t, int64_t, int, int64_t);
static void *openLoop(const char *path) { return dlopen(path, RTLD_NOW | RTLD_LOCAL); }
static void *findLoop(void *handle) { return dlsym(handle, "run_loop"); }
static int64_t callLoop(void *fn, uint64_t *slots, int64_t start, int64_t end, int inclusive, int64_t budget) {
    return ((loopfn)fn)(slots, start, end, inclusive, budget);
}
*/
import "C"
import (
	"fmt"
	"unsafe"
)

type Library struct{ handle, fn unsafe.Pointer }

func Open(path string) (*Library, error) {
	p := C.CString(path)
	defer C.free(unsafe.Pointer(p))
	h := C.openLoop(p)
	if h == nil {
		return nil, fmt.Errorf("could not load compiled loop")
	}
	f := C.findLoop(h)
	if f == nil {
		C.dlclose(h)
		return nil, fmt.Errorf("missing run_loop symbol")
	}
	return &Library{h, f}, nil
}

func (l *Library) Close() { C.dlclose(l.handle) }

func (l *Library) Run(slots []uint64, start, end int64, inclusive bool, budget int64) (int64, bool) {
	var inc C.int
	if inclusive {
		inc = 1
	}
	n := int64(C.callLoop(l.fn, (*C.uint64_t)(unsafe.Pointer(&slots[0])), C.int64_t(start), C.int64_t(end), inc, C.int64_t(budget)))
	return n, n >= 0
}
