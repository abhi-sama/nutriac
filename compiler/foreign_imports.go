package compiler

import "strings"

// Familiar Go and Python standard packages, one per line. After "=" comes the
// Nutria package that does the same job, or a space and a sentence to add, or
// nothing. Kept as data for release size.
const foreignImports = `
argparse=os/cli
bufio=io/text
csv=
encoding/csv=
encoding/json=enc/json
errors=
flag=os/cli
fmt= Print and Println are built in.
fnmatch=glob
http=net/http
io=
io/ioutil=io/text
json=enc/json
log=
logging=
math/rand=random
math/rand/v2=random
os=
os/exec= Nutria has no subprocess API.
path/filepath=
pathlib=
re=regex
regexp=regex
slices=collections/list
sort=collections/list
strings=io/text
subprocess= Nutria has no subprocess API.
sync=
sys=os/cli
testing=core/test
time=datetime
unittest=core/test
urllib=net/http
`

// foreignImportHint answers an import of a package in foreignImports.
// Use it only for a path that did not resolve, so local packages keep any name.
func foreignImportHint(path string) string {
	_, rest, listed := strings.Cut(foreignImports, "\n"+path+"=")
	if !listed || strings.ContainsAny(path, "=\n") {
		return ""
	}
	note, _, _ := strings.Cut(rest, "\n")
	if note != "" && note[0] != ' ' {
		note = " The closest is \"" + note + "\"."
	}
	return "No standard package \"" + path + "\" exists." + note
}
